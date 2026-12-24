-- name: ListCases :many
-- One page of the work queue: most urgent first, then longest waiting. total is the
-- number of cases the filters match, repeated on every row.
SELECT c.id, c.case_number, c.type, c.status, c.priority, c.title, c.summary,
       c.subject_user_id, c.auction_id, c.listing_id, c.settlement_id, c.assigned_to,
       c.opened_by_kind, c.created_at, c.updated_at, c.resolved_at, c.resolution_code,
       count(*) OVER () AS total
FROM cases c
WHERE c.type = ANY(sqlc.arg(types)::text[])
  AND (sqlc.narg(status)::text IS NULL OR c.status = sqlc.narg(status)::text)
  AND (NOT sqlc.arg(active)::boolean OR c.status IN ('open', 'in_review', 'awaiting_approval'))
  AND (sqlc.narg(assigned_to)::uuid IS NULL OR c.assigned_to = sqlc.narg(assigned_to)::uuid)
  AND (NOT sqlc.arg(unassigned)::boolean OR c.assigned_to IS NULL)
  AND (sqlc.narg(pattern)::text IS NULL
       OR c.title ILIKE sqlc.narg(pattern)::text
       OR c.summary ILIKE sqlc.narg(pattern)::text
       OR c.case_number = sqlc.narg(number)::integer)
ORDER BY array_position(ARRAY['urgent', 'high', 'normal', 'low'], c.priority), c.created_at, c.case_number
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: LockCase :one
-- Locks a case for the rest of the transaction, so that the permission check, the
-- change and its audit entry all describe the same row.
SELECT c.id, c.case_number, c.type, c.status, c.assigned_to
FROM cases c
WHERE c.id = $1
FOR UPDATE;

-- name: HasStakeInCase :one
-- Whether a member of staff is somebody the case is about, or is on the seller's side
-- of the lot it is about.
SELECT EXISTS (
  SELECT 1 FROM cases c
  LEFT JOIN auctions a ON a.id = c.auction_id
  LEFT JOIN listings l ON l.id = c.listing_id
  WHERE c.id = sqlc.arg(case_id)
    AND (c.subject_user_id = sqlc.arg(staff)::uuid
         OR a.seller_user_id = sqlc.arg(staff)::uuid
         OR l.seller_user_id = sqlc.arg(staff)::uuid
         OR EXISTS (SELECT 1 FROM seller_team_members t
                    WHERE t.member_user_id = sqlc.arg(staff)::uuid
                      AND t.seller_user_id IN (a.seller_user_id, l.seller_user_id))
         OR EXISTS (SELECT 1 FROM bidding_flags f
                    WHERE f.case_id = c.id AND sqlc.arg(staff)::uuid = ANY (f.subject_user_ids))));

-- name: GetCaseReport :one
-- The report about a lot that opened a case.
SELECT r.id, r.reason_code, r.details, r.reporter_user_id, r.reporter_email, r.created_at
FROM listing_reports r
WHERE r.case_id = $1
ORDER BY r.created_at, r.id
LIMIT 1;

-- name: GetCaseSupportRequest :one
-- The message from the public support form that opened a case.
SELECT s.id, s.user_id, s.name, s.email, s.topic, s.message, s.created_at
FROM support_requests s
WHERE s.case_id = $1
ORDER BY s.created_at, s.id
LIMIT 1;

-- name: ListCaseFlags :many
-- The suspicious-bidding flags reviewed in a case.
SELECT f.id, f.auction_id, f.rule_code, f.evidence, f.status, f.created_at
FROM bidding_flags f
WHERE f.case_id = $1
ORDER BY f.created_at, f.id;

-- name: ListCaseFlagSubjects :many
-- The accounts each flag of a case concerns, in the order the flag lists them, with
-- the alias each has in the flagged auction when it has bid there.
SELECT f.id AS flag_id, u.id AS user_id, u.display_name, u.email, ab.alias_no
FROM bidding_flags f
JOIN users u ON u.id = ANY(f.subject_user_ids)
LEFT JOIN auction_bidders ab ON ab.auction_id = f.auction_id AND ab.user_id = u.id
WHERE f.case_id = $1
ORDER BY f.id, array_position(f.subject_user_ids, u.id);
