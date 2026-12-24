-- name: ListAdminUsers :many
SELECT u.id, u.email, u.display_name, u.status,
       (u.email_verified_at IS NOT NULL)::boolean AS email_verified,
       (u.phone_verified_at IS NOT NULL)::boolean AS phone_verified,
       staff.roles AS staff_roles, b.status AS bidder_status, s.status AS seller_status,
       u.is_demo, u.last_login_at, u.created_at, count(*) OVER () AS total
FROM users u
LEFT JOIN bidder_profiles b ON b.user_id = u.id
LEFT JOIN seller_profiles s ON s.user_id = u.id,
     LATERAL (SELECT COALESCE(array_agg(r.role ORDER BY r.role), '{}')::text[] AS roles
              FROM staff_roles r WHERE r.user_id = u.id) staff
WHERE (sqlc.arg(q)::text = ''
       OR strpos(lower(u.email::text), lower(sqlc.arg(q)::text)) > 0
       OR strpos(lower(u.display_name), lower(sqlc.arg(q)::text)) > 0
       OR strpos(lower(COALESCE(u.legal_name, '')), lower(sqlc.arg(q)::text)) > 0
       OR strpos(COALESCE(u.phone_e164, ''), sqlc.arg(q)::text) > 0)
ORDER BY u.created_at DESC, u.id
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: GetAdminUser :one
SELECT u.id, u.email, u.email_verified_at, u.phone_e164, u.phone_verified_at, u.display_name, u.legal_name, u.city,
       u.status, u.status_reason, u.status_changed_at,
       u.locked_until, COALESCE(u.locked_until > now(), false)::boolean AS locked_now, u.failed_login_count,
       (u.password_hash IS NOT NULL)::boolean AS has_password, u.password_changed_at,
       (SELECT count(*) FROM webauthn_credentials c WHERE c.user_id = u.id) AS passkey_count,
       EXISTS (SELECT 1 FROM totp_factors t WHERE t.user_id = u.id AND t.confirmed_at IS NOT NULL) AS totp_enabled,
       u.last_login_at, u.is_demo, u.created_at, u.updated_at,
       b.status AS bidder_status, b.bid_limit_minor AS bidder_bid_limit_minor, b.decided_at AS bidder_decided_at,
       s.status AS seller_status, s.seller_type, s.decided_at AS seller_decided_at
FROM users u
LEFT JOIN bidder_profiles b ON b.user_id = u.id
LEFT JOIN seller_profiles s ON s.user_id = u.id
WHERE u.id = $1;

-- name: LockUserStanding :one
SELECT u.id, u.status, u.email, u.display_name,
       EXISTS (SELECT 1 FROM staff_roles r WHERE r.user_id = u.id) AS is_staff
FROM users u
WHERE u.id = $1
FOR UPDATE OF u;

-- name: SetUserStatus :exec
UPDATE users SET status = sqlc.arg(status), status_reason = sqlc.narg(status_reason), status_changed_at = clock_timestamp()
WHERE id = sqlc.arg(id);

-- name: ListRoleGrants :many
SELECT r.role, r.granted_by, g.display_name AS granted_by_name, r.granted_at
FROM staff_roles r
LEFT JOIN users g ON g.id = r.granted_by
WHERE r.user_id = $1
ORDER BY r.granted_at, r.role;

-- name: ListSellerTeams :many
-- The sellers this account acts for.
SELECT s.id, s.display_name, s.email, m.role
FROM seller_team_members m
JOIN users s ON s.id = m.seller_user_id
WHERE m.member_user_id = $1
ORDER BY m.added_at, s.id;

-- name: ListRecentAudit :many
-- The newest audit entries by an account or about it.
SELECT a.id, a.occurred_at, a.actor_user_id, actor.display_name AS actor_display_name, actor.email AS actor_email,
       a.actor_kind, a.actor_roles, a.action, a.target_type, a.target_id, a.reason, a.metadata, a.request_id,
       COALESCE(host(a.ip), '')::text AS ip
FROM audit_log a
LEFT JOIN users actor ON actor.id = a.actor_user_id
WHERE a.actor_user_id = sqlc.arg(user_id)
   OR (a.target_type IN ('user', 'bidder_profile', 'seller_profile') AND a.target_id = sqlc.arg(user_id)::uuid::text)
ORDER BY a.id DESC
LIMIT 20;

-- name: ListStaff :many
SELECT u.id, u.display_name, u.email, u.status, u.last_login_at,
       (EXISTS (SELECT 1 FROM totp_factors t WHERE t.user_id = u.id AND t.confirmed_at IS NOT NULL)
        OR EXISTS (SELECT 1 FROM webauthn_credentials c WHERE c.user_id = u.id))::boolean AS mfa_enrolled,
       count(*) OVER () AS total
FROM users u
WHERE EXISTS (SELECT 1 FROM staff_roles r WHERE r.user_id = u.id)
ORDER BY lower(u.display_name), u.id
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: GetStaffMember :one
SELECT u.id, u.display_name, u.email, u.status, u.last_login_at,
       (EXISTS (SELECT 1 FROM totp_factors t WHERE t.user_id = u.id AND t.confirmed_at IS NOT NULL)
        OR EXISTS (SELECT 1 FROM webauthn_credentials c WHERE c.user_id = u.id))::boolean AS mfa_enrolled
FROM users u
WHERE u.id = $1;

-- name: ListRoleGrantsForUsers :many
SELECT r.user_id, r.role, r.granted_by, g.display_name AS granted_by_name, r.granted_at
FROM staff_roles r
LEFT JOIN users g ON g.id = r.granted_by
WHERE r.user_id = ANY(sqlc.arg(user_ids)::uuid[])
ORDER BY r.granted_at, r.role;

-- name: ListRoles :many
SELECT role FROM staff_roles WHERE user_id = $1 ORDER BY role;

-- name: GrantRole :exec
INSERT INTO staff_roles (user_id, role, granted_by) VALUES ($1, $2, $3);

-- name: RevokeRole :exec
DELETE FROM staff_roles WHERE user_id = $1 AND role = $2;

-- name: CountActiveAdmins :one
SELECT count(*) FROM staff_roles r JOIN users u ON u.id = r.user_id
WHERE r.role = 'admin' AND u.status = 'active';

-- name: LockStaffRoles :exec
-- Role changes happen one at a time, so that two of them cannot each remove the
-- other's admin and leave none.
SELECT pg_advisory_xact_lock(sqlc.arg(key)::bigint);
