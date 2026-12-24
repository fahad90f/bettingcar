-- name: ListActiveSessions :many
-- The sessions authn would still accept, most recently used first. The conditions
-- mirror authn's lookup, including the shorter limits of staff accounts.
SELECT s.id, s.auth_method, s.mfa_verified_at, s.ip, s.user_agent, s.created_at, s.last_seen_at,
       LEAST(s.idle_expires_at, s.absolute_expires_at,
             CASE WHEN staff.yes THEN s.last_seen_at + sqlc.arg(staff_idle)::interval END,
             CASE WHEN staff.yes THEN s.created_at + sqlc.arg(staff_absolute)::interval END)::timestamptz AS expires_at,
       count(*) OVER () AS total
FROM sessions s,
     LATERAL (SELECT EXISTS (SELECT 1 FROM staff_roles r WHERE r.user_id = s.user_id) AS yes) staff
WHERE s.user_id = sqlc.arg(user_id)
  AND s.revoked_at IS NULL
  AND s.idle_expires_at > now()
  AND s.absolute_expires_at > now()
  AND (sqlc.arg(demo_allowed)::boolean OR s.auth_method <> 'demo')
  AND (NOT staff.yes OR (s.last_seen_at > now() - sqlc.arg(staff_idle)::interval
                         AND s.created_at > now() - sqlc.arg(staff_absolute)::interval))
ORDER BY s.last_seen_at DESC, s.created_at DESC, s.id
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: RevokeOwnSession :execrows
-- Ownership is part of the statement: another account's session id matches nothing.
UPDATE sessions SET revoked_at = clock_timestamp(), revoked_reason = sqlc.arg(reason)
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id)
  AND revoked_at IS NULL AND idle_expires_at > now() AND absolute_expires_at > now();

-- name: ListRecentSessions :many
SELECT s.id, s.auth_method, s.mfa_method, s.mfa_verified_at, s.ip, s.user_agent, s.created_at, s.last_seen_at,
       s.idle_expires_at, s.absolute_expires_at, s.revoked_at, s.revoked_reason
FROM sessions s
WHERE s.user_id = $1
ORDER BY s.created_at DESC, s.id
LIMIT 20;
