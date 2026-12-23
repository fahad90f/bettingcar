-- name: InsertPayoutDestination :one
-- Always pending: the database refuses any other starting status, and a second
-- pending destination for the same seller.
INSERT INTO payout_destinations (id, seller_user_id, bank_name, account_title, iban_encrypted, iban_hmac, iban_last4)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, method, bank_name, account_title, iban_last4, status, requested_at, activated_at;

-- name: ListSellerPayoutDestinations :many
-- What the seller is shown: the destination in force, the one waiting and the
-- rejected ones, newest first. The reason for a rejection is the one the second
-- member of staff gave.
SELECT p.id, p.method, p.bank_name, p.account_title, p.iban_last4, p.status, p.requested_at, p.activated_at,
       d.decision_reason AS rejection_reason
FROM payout_destinations p
LEFT JOIN dual_approvals d ON d.id = p.approval_id AND d.status = 'rejected'
WHERE p.seller_user_id = $1 AND p.status IN ('active', 'pending_approval', 'rejected')
ORDER BY p.requested_at DESC, p.id;

-- name: MarkRejectedPayoutDestinations :many
-- A rejected approval request closes the destination it was for. The approval is
-- decided in the admin domain, which does not write this table, so the status is
-- brought in line here: before the destinations are read, and by a periodic task.
UPDATE payout_destinations p
SET status = 'rejected'
FROM dual_approvals d
WHERE d.id = p.approval_id
  AND d.action = 'change_payout_destination'
  AND d.status = 'rejected'
  AND p.status = 'pending_approval'
  AND (sqlc.narg(seller_user_id)::uuid IS NULL OR p.seller_user_id = sqlc.narg(seller_user_id)::uuid)
RETURNING p.id, p.seller_user_id, p.bank_name, p.iban_last4, d.id AS approval_id, d.decision_reason;

-- name: LockPayoutDestination :one
SELECT id, seller_user_id, bank_name, account_title, iban_last4, status, approval_id
FROM payout_destinations
WHERE id = $1
FOR UPDATE;

-- name: SupersedeActivePayoutDestination :exec
UPDATE payout_destinations SET status = 'superseded'
WHERE seller_user_id = $1 AND status = 'active';

-- name: ActivatePayoutDestination :exec
-- The database lets this through only with an approved two-person approval whose
-- two seats are different people.
UPDATE payout_destinations SET status = 'active', approval_id = $2, activated_at = now()
WHERE id = $1;

-- name: SetPayoutDestinationApproval :exec
UPDATE payout_destinations SET approval_id = $2 WHERE id = $1;

-- name: ListAdminPayoutDestinations :many
-- replaces is the seller's destination in force, which a pending one would
-- supersede.
SELECT p.id, p.seller_user_id, u.display_name AS seller_display_name, u.email AS seller_email,
       sp.legal_name AS seller_legal_name, sp.business_name AS seller_business_name,
       p.method, p.bank_name, p.account_title, p.iban_last4, p.status, p.requested_at, p.activated_at,
       d.id AS approval_id, d.action AS approval_action, d.status AS approval_status,
       r.id AS replaces_id, r.bank_name AS replaces_bank_name, r.account_title AS replaces_account_title,
       r.iban_last4 AS replaces_iban_last4, r.status AS replaces_status
FROM payout_destinations p
JOIN users u ON u.id = p.seller_user_id
LEFT JOIN seller_profiles sp ON sp.user_id = p.seller_user_id
LEFT JOIN dual_approvals d ON d.id = p.approval_id
LEFT JOIN payout_destinations r
       ON r.seller_user_id = p.seller_user_id AND r.status = 'active' AND r.id <> p.id AND p.status = 'pending_approval'
WHERE (sqlc.narg(status)::text IS NULL OR p.status = sqlc.narg(status)::text)
  AND (sqlc.narg(id)::uuid IS NULL OR p.id = sqlc.narg(id)::uuid)
ORDER BY p.requested_at DESC, p.id
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountAdminPayoutDestinations :one
SELECT count(*) FROM payout_destinations p
WHERE (sqlc.narg(status)::text IS NULL OR p.status = sqlc.narg(status)::text);
