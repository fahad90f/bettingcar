-- name: ListApprovals :many
-- One page of two-person requests, newest first. A pending request whose time has
-- passed is reported as expired even before the sweeper has marked it. total is the
-- number of requests the filters match, repeated on every row.
SELECT d.id, d.action, d.target_type, d.target_id, d.reason, d.requested_by, d.requested_at,
       (CASE WHEN d.status = 'pending' AND d.expires_at <= clock_timestamp() THEN 'expired' ELSE d.status END)::text AS status,
       d.decided_by, d.decided_at, d.decision_reason, d.executed_at, d.expires_at,
       count(*) OVER () AS total
FROM dual_approvals d
WHERE d.action = ANY(sqlc.arg(actions)::text[])
  AND (sqlc.narg(status)::text IS NULL
       OR (CASE WHEN d.status = 'pending' AND d.expires_at <= clock_timestamp() THEN 'expired' ELSE d.status END)
          = sqlc.narg(status)::text)
ORDER BY d.requested_at DESC, d.id DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: GetApproval :one
SELECT d.id, d.action, d.target_type, d.target_id, d.reason, d.requested_by, d.requested_at,
       (CASE WHEN d.status = 'pending' AND d.expires_at <= clock_timestamp() THEN 'expired' ELSE d.status END)::text AS status,
       d.decided_by, d.decided_at, d.decision_reason, d.executed_at, d.expires_at
FROM dual_approvals d
WHERE d.id = $1;

-- name: LockApproval :one
-- Locks a request for the rest of the transaction and returns it as stored.
SELECT d.id, d.action, d.target_type, d.target_id, d.requested_by, d.status
FROM dual_approvals d
WHERE d.id = $1
FOR UPDATE;

-- name: ListPayoutDestinations :many
-- Payout destinations as staff see them: the account number only as its last four
-- characters, with the seller's names to compare the account title with and the
-- active destination each would supersede.
SELECT p.id, p.seller_user_id, u.display_name AS seller_display_name, u.email AS seller_email,
       sp.legal_name AS seller_legal_name, sp.business_name AS seller_business_name,
       p.method, p.bank_name, p.account_title, p.iban_last4, p.status, p.requested_at, p.activated_at,
       r.id AS replaces_id, r.bank_name AS replaces_bank_name, r.account_title AS replaces_account_title,
       r.iban_last4 AS replaces_iban_last4, r.status AS replaces_status
FROM payout_destinations p
JOIN users u ON u.id = p.seller_user_id
LEFT JOIN seller_profiles sp ON sp.user_id = p.seller_user_id
LEFT JOIN payout_destinations r ON r.seller_user_id = p.seller_user_id AND r.status = 'active' AND r.id <> p.id
WHERE p.id = ANY(sqlc.arg(destination_ids)::uuid[]);

-- name: ListLatestPayoutApprovals :many
-- The newest approval request of each payout destination.
SELECT DISTINCT ON (d.target_id) d.target_id, d.id, d.action,
       (CASE WHEN d.status = 'pending' AND d.expires_at <= clock_timestamp() THEN 'expired' ELSE d.status END)::text AS status
FROM dual_approvals d
WHERE d.action = 'change_payout_destination'
  AND d.target_id = ANY(sqlc.arg(destination_ids)::uuid[])
ORDER BY d.target_id, d.requested_at DESC, d.id DESC;
