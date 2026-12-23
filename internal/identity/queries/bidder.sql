-- name: GetBidderProfile :one
SELECT user_id, status, legal_name, (national_id_hmac IS NOT NULL)::boolean AS has_national_id, national_id_last4,
       address_line, city, id_document_asset_id, submitted_at, decided_at, decision_reason, bid_limit_minor
FROM bidder_profiles
WHERE user_id = $1;

-- name: LockBidderProfile :one
SELECT user_id, status, legal_name, (national_id_hmac IS NOT NULL)::boolean AS has_national_id, national_id_last4,
       address_line, city, id_document_asset_id, submitted_at, decided_at, decision_reason, bid_limit_minor
FROM bidder_profiles
WHERE user_id = $1
FOR UPDATE;

-- name: EnsureBidderProfile :exec
INSERT INTO bidder_profiles (user_id) VALUES ($1) ON CONFLICT (user_id) DO NOTHING;

-- name: SaveBidderProfile :exec
-- Saving returns a rejected profile to draft and forgets the decision it answers.
UPDATE bidder_profiles
SET status = 'draft',
    legal_name = sqlc.narg(legal_name),
    address_line = sqlc.narg(address_line),
    city = sqlc.narg(city),
    id_document_asset_id = sqlc.narg(id_document_asset_id),
    national_id_encrypted = CASE WHEN sqlc.arg(set_national_id)::boolean THEN sqlc.narg(national_id_encrypted)::bytea ELSE national_id_encrypted END,
    national_id_hmac      = CASE WHEN sqlc.arg(set_national_id)::boolean THEN sqlc.narg(national_id_hmac)::bytea ELSE national_id_hmac END,
    national_id_last4     = CASE WHEN sqlc.arg(set_national_id)::boolean THEN sqlc.narg(national_id_last4)::text ELSE national_id_last4 END,
    decided_at = NULL, decided_by = NULL, decision_reason = NULL
WHERE user_id = sqlc.arg(user_id) AND status IN ('draft', 'rejected');

-- name: SubmitBidderProfile :execrows
UPDATE bidder_profiles SET status = 'pending', submitted_at = clock_timestamp()
WHERE user_id = $1 AND status = 'draft';

-- name: GetOwnIdentityDocument :one
-- The caller's own upload, and only when it was made as an identity document.
SELECT a.id, a.status, a.scan_status
FROM media_assets a
WHERE a.id = sqlc.arg(id) AND a.owner_user_id = sqlc.arg(owner_user_id) AND a.purpose = 'identity_document';

-- name: ListAdminBidderProfiles :many
SELECT b.user_id, u.display_name, u.email, b.status, b.legal_name, b.city, b.bid_limit_minor,
       b.submitted_at, b.decided_at, count(*) OVER () AS total
FROM bidder_profiles b
JOIN users u ON u.id = b.user_id
WHERE (CASE WHEN sqlc.arg(status)::text = '' THEN b.status <> 'draft' ELSE b.status = sqlc.arg(status)::text END)
  AND (sqlc.arg(q)::text = ''
       OR strpos(lower(u.display_name), lower(sqlc.arg(q)::text)) > 0
       OR strpos(lower(COALESCE(b.legal_name, '')), lower(sqlc.arg(q)::text)) > 0
       OR strpos(lower(u.email::text), lower(sqlc.arg(q)::text)) > 0)
ORDER BY CASE WHEN sqlc.arg(status)::text = 'pending' THEN b.submitted_at END ASC NULLS LAST,
         COALESCE(b.submitted_at, b.created_at) DESC, b.user_id
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: GetAdminBidderProfile :one
SELECT b.user_id, u.display_name, u.email, u.status AS account_status,
       (u.email_verified_at IS NOT NULL)::boolean AS email_verified,
       (u.phone_verified_at IS NOT NULL)::boolean AS phone_verified,
       EXISTS (SELECT 1 FROM staff_roles r WHERE r.user_id = b.user_id) AS is_staff_account,
       b.status, b.legal_name, b.national_id_last4, b.national_id_hmac, b.address_line, b.city,
       b.id_document_asset_id, b.bid_limit_minor, b.submitted_at, b.decided_at, b.decided_by,
       d.display_name AS decided_by_name, b.decision_reason, b.created_at, b.updated_at,
       a.purpose AS document_purpose, a.status AS document_status, a.scan_status AS document_scan_status,
       a.created_at AS document_created_at
FROM bidder_profiles b
JOIN users u ON u.id = b.user_id
LEFT JOIN users d ON d.id = b.decided_by
LEFT JOIN media_assets a ON a.id = b.id_document_asset_id
WHERE b.user_id = $1;

-- name: LockAdminBidderProfile :one
SELECT b.status, b.bid_limit_minor, b.id_document_asset_id,
       EXISTS (SELECT 1 FROM staff_roles r WHERE r.user_id = b.user_id) AS is_staff_account,
       EXISTS (SELECT 1 FROM media_assets a
               WHERE a.id = b.id_document_asset_id AND a.purpose = 'identity_document'
                 AND a.status = 'ready' AND a.scan_status IN ('clean', 'skipped_local')) AS document_checked
FROM bidder_profiles b
WHERE b.user_id = $1
FOR UPDATE OF b;

-- name: DecideBidderProfile :one
UPDATE bidder_profiles
SET status = sqlc.arg(status), bid_limit_minor = sqlc.narg(bid_limit_minor),
    decided_at = clock_timestamp(), decided_by = sqlc.arg(decided_by), decision_reason = sqlc.arg(decision_reason)
WHERE user_id = sqlc.arg(user_id)
RETURNING decided_at;

-- name: ListSameIdentityAccounts :many
-- Other accounts whose bidder or seller profile carries the same identity number,
-- found through the blind index.
SELECT u.id, u.display_name, u.email
FROM users u
WHERE u.id <> sqlc.arg(user_id)
  AND (EXISTS (SELECT 1 FROM bidder_profiles b WHERE b.user_id = u.id AND b.national_id_hmac = sqlc.arg(national_id_hmac))
       OR EXISTS (SELECT 1 FROM seller_profiles s WHERE s.user_id = u.id AND s.national_id_hmac = sqlc.arg(national_id_hmac)))
ORDER BY u.created_at, u.id
LIMIT 50;
