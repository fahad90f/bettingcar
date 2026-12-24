-- name: GetSellerProfile :one
SELECT * FROM seller_profiles WHERE user_id = $1;

-- name: LockSellerProfile :one
SELECT * FROM seller_profiles WHERE user_id = $1 FOR UPDATE;

-- name: GetSellerStatus :one
SELECT status FROM seller_profiles WHERE user_id = $1;

-- name: UpsertSellerProfileDraft :one
-- Saving always leaves a draft: a rejected profile that is corrected starts again,
-- and the decision that rejected it stays in the audit log.
INSERT INTO seller_profiles (user_id, seller_type, legal_name, business_name, address_line, city, id_document_asset_id, status)
VALUES ($1, $2, $3, $4, $5, $6, $7, 'draft')
ON CONFLICT (user_id) DO UPDATE SET
  seller_type = EXCLUDED.seller_type,
  legal_name = EXCLUDED.legal_name,
  business_name = EXCLUDED.business_name,
  address_line = EXCLUDED.address_line,
  city = EXCLUDED.city,
  id_document_asset_id = EXCLUDED.id_document_asset_id,
  status = 'draft',
  submitted_at = NULL,
  decided_at = NULL,
  decided_by = NULL,
  decision_reason = NULL
RETURNING *;

-- name: SetSellerNationalID :one
UPDATE seller_profiles
SET national_id_encrypted = $2, national_id_hmac = $3, national_id_last4 = $4
WHERE user_id = $1
RETURNING *;

-- name: MarkSellerProfileSubmitted :one
UPDATE seller_profiles SET status = 'pending', submitted_at = now()
WHERE user_id = $1
RETURNING *;

-- name: DecideSellerProfile :one
UPDATE seller_profiles
SET status = $2, decided_at = now(), decided_by = $3, decision_reason = $4
WHERE user_id = $1
RETURNING *;

-- name: GetUserRef :one
SELECT id, display_name, email, status,
       (email_verified_at IS NOT NULL)::boolean AS email_verified,
       (phone_verified_at IS NOT NULL)::boolean AS phone_verified
FROM users
WHERE id = $1;

-- name: ListUserRefs :many
SELECT id, display_name, email FROM users WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: FindAccountByEmail :one
-- A closed account is gone as far as anyone else can tell.
SELECT id, email FROM users WHERE email = sqlc.arg(email)::citext AND status <> 'closed';

-- name: ListStaffRoles :many
SELECT role FROM staff_roles WHERE user_id = $1 ORDER BY role;

-- name: ListTeamMembers :many
SELECT u.email, t.role, t.added_at
FROM seller_team_members t
JOIN users u ON u.id = t.member_user_id
WHERE t.seller_user_id = sqlc.arg(seller_user_id)
ORDER BY t.added_at DESC, u.email
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountTeamMembers :one
SELECT count(*) FROM seller_team_members WHERE seller_user_id = $1;

-- name: AddTeamMember :one
INSERT INTO seller_team_members (seller_user_id, member_user_id, role)
VALUES ($1, $2, $3)
ON CONFLICT (seller_user_id, member_user_id) DO NOTHING
RETURNING added_at;

-- name: RemoveTeamMember :one
DELETE FROM seller_team_members t
USING users u
WHERE t.seller_user_id = sqlc.arg(seller_user_id)
  AND t.member_user_id = u.id
  AND u.email = sqlc.arg(email)::citext
RETURNING t.member_user_id;

-- name: IsTeamMember :one
SELECT EXISTS (
  SELECT 1 FROM seller_team_members
  WHERE seller_user_id = sqlc.arg(seller_user_id) AND member_user_id = sqlc.arg(member_user_id));

-- name: ListAdminTeamMembers :many
SELECT u.id, u.display_name, u.email, t.role, t.added_at
FROM seller_team_members t
JOIN users u ON u.id = t.member_user_id
WHERE t.seller_user_id = $1
ORDER BY t.added_at DESC, u.email;

-- name: ListSameIdentityAccounts :many
-- Other accounts whose bidder or seller profile carries the same identity number.
-- The numbers are compared through their keyed hashes and never decrypted.
SELECT u.id, u.display_name, u.email
FROM users u
WHERE u.id <> sqlc.arg(user_id)::uuid
  AND (EXISTS (SELECT 1 FROM seller_profiles s
               WHERE s.user_id = u.id AND s.national_id_hmac = sqlc.arg(national_id_hmac)::bytea)
       OR EXISTS (SELECT 1 FROM bidder_profiles b
                  WHERE b.user_id = u.id AND b.national_id_hmac = sqlc.arg(national_id_hmac)::bytea))
ORDER BY u.display_name, u.id;

-- name: ListAdminSellerProfiles :many
-- The review queue (status pending) is oldest submission first; any other selection
-- is newest first. Without a status, drafts are left out: nobody has submitted them.
SELECT sp.user_id, u.display_name, u.email, sp.seller_type, sp.status, sp.legal_name, sp.business_name,
       sp.city, sp.submitted_at, sp.decided_at
FROM seller_profiles sp
JOIN users u ON u.id = sp.user_id
WHERE (CASE WHEN sqlc.narg(status)::text IS NULL THEN sp.status <> 'draft' ELSE sp.status = sqlc.narg(status)::text END)
  AND (sqlc.narg(pattern)::text IS NULL
       OR u.display_name ILIKE sqlc.narg(pattern)::text
       OR u.email::text ILIKE sqlc.narg(pattern)::text
       OR sp.legal_name ILIKE sqlc.narg(pattern)::text
       OR sp.business_name ILIKE sqlc.narg(pattern)::text)
ORDER BY
  CASE WHEN sqlc.narg(status)::text = 'pending' THEN sp.submitted_at END ASC NULLS LAST,
  CASE WHEN sqlc.narg(status)::text IS DISTINCT FROM 'pending' THEN coalesce(sp.submitted_at, sp.updated_at) END DESC NULLS LAST,
  sp.user_id
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountAdminSellerProfiles :one
SELECT count(*)
FROM seller_profiles sp
JOIN users u ON u.id = sp.user_id
WHERE (CASE WHEN sqlc.narg(status)::text IS NULL THEN sp.status <> 'draft' ELSE sp.status = sqlc.narg(status)::text END)
  AND (sqlc.narg(pattern)::text IS NULL
       OR u.display_name ILIKE sqlc.narg(pattern)::text
       OR u.email::text ILIKE sqlc.narg(pattern)::text
       OR sp.legal_name ILIKE sqlc.narg(pattern)::text
       OR sp.business_name ILIKE sqlc.narg(pattern)::text);
