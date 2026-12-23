-- name: ListCasesForSettlement :many
-- The cases about a sale, newest first.
SELECT id, case_number, type, status, details, opened_by_user_id, opened_by_kind,
       resolution_code, resolution_reason, resolved_at, created_at
FROM cases
WHERE settlement_id = $1
ORDER BY created_at DESC, case_number DESC;

-- name: GetCaseForSettlementByNumber :one
SELECT id, case_number, type, status, opened_by_user_id
FROM cases
WHERE settlement_id = @settlement_id AND case_number = @case_number
  AND type IN ('dispute', 'default_review', 'settlement_exception');

-- name: CountActiveCasesOfType :one
SELECT count(*) FROM cases
WHERE settlement_id = @settlement_id AND type = @type
  AND status IN ('open', 'in_review', 'awaiting_approval')
  AND id <> @except_id;

-- name: CasePartyCanSee :one
-- A party may write in a case of their sale when it is the dispute, or when staff
-- have written to the parties in it, or when the party has already written there.
SELECT (c.type = 'dispute'
        OR EXISTS (SELECT 1 FROM case_events e
                   WHERE e.case_id = c.id AND e.kind = 'message'
                     AND ((e.visible_to_parties AND e.actor_kind <> 'user') OR e.actor_user_id = @user_id)))::boolean
FROM cases c
WHERE c.id = @case_id;

-- name: ListPartyMessages :many
-- The correspondence a party may read: what staff wrote to both parties and what
-- the party wrote to staff. Never what the other party wrote, and never a note.
SELECT c.case_number, c.type, e.actor_kind, e.actor_user_id, e.body, e.created_at
FROM case_events e
JOIN cases c ON c.id = e.case_id
WHERE c.settlement_id = @settlement_id
  AND c.type IN ('dispute', 'default_review', 'settlement_exception')
  AND e.kind = 'message'
  AND e.body IS NOT NULL
  AND ((e.visible_to_parties AND e.actor_kind <> 'user') OR e.actor_user_id = @user_id)
ORDER BY e.created_at, e.id;

-- name: CountCasesOfType :one
-- Every case of a type the sale has had, open or closed.
SELECT count(*) FROM cases
WHERE settlement_id = @settlement_id AND type = @type;

-- name: ListStaffRoles :many
SELECT role FROM staff_roles WHERE user_id = $1 ORDER BY role;
