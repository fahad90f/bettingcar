-- name: CreateAuthToken :one
INSERT INTO auth_tokens (id, user_id, purpose, token_hash, target, return_path, expires_at)
VALUES (sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(purpose), sqlc.arg(token_hash), sqlc.narg(target), sqlc.narg(return_path),
        clock_timestamp() + sqlc.arg(ttl)::interval)
RETURNING id, expires_at;

-- name: CreateAuthTokenExpiringAt :exec
INSERT INTO auth_tokens (id, user_id, purpose, token_hash, target, return_path, expires_at)
VALUES (sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(purpose), sqlc.arg(token_hash), sqlc.narg(target), sqlc.narg(return_path),
        sqlc.arg(expires_at));

-- name: WithdrawAuthTokens :exec
-- Ends every unused token of one purpose for an account: a new link replaces the
-- old one, and a suspended account's links stop working.
UPDATE auth_tokens SET consumed_at = clock_timestamp()
WHERE user_id = sqlc.arg(user_id) AND purpose = ANY(sqlc.arg(purposes)::text[]) AND consumed_at IS NULL;

-- name: GetAuthTokenByHash :one
-- The token row is locked: two requests with the same token are judged one after
-- the other, and the second finds it consumed.
SELECT t.id, t.user_id, t.purpose, t.target, t.return_path, t.attempts,
       (t.consumed_at IS NOT NULL)::boolean AS consumed,
       (t.expires_at <= clock_timestamp())::boolean AS expired,
       u.status AS user_status, u.email AS user_email
FROM auth_tokens t
JOIN users u ON u.id = t.user_id
WHERE t.token_hash = sqlc.arg(token_hash) AND t.purpose = ANY(sqlc.arg(purposes)::text[])
FOR UPDATE OF t;

-- name: GetActiveAuthToken :one
-- The newest unused token of one purpose for an account (a phone code is found by
-- its account, not by its value).
SELECT t.id, t.token_hash, t.target, t.attempts, (t.expires_at <= clock_timestamp())::boolean AS expired
FROM auth_tokens t
WHERE t.user_id = sqlc.arg(user_id) AND t.purpose = sqlc.arg(purpose) AND t.consumed_at IS NULL
ORDER BY t.created_at DESC
LIMIT 1
FOR UPDATE;

-- name: ConsumeAuthToken :execrows
UPDATE auth_tokens SET consumed_at = clock_timestamp() WHERE id = $1 AND consumed_at IS NULL;

-- name: CountAuthTokenAttempt :one
UPDATE auth_tokens SET attempts = attempts + 1 WHERE id = $1 RETURNING attempts;

-- name: LatestReturnPath :one
SELECT t.return_path FROM auth_tokens t
WHERE t.user_id = sqlc.arg(user_id) AND t.purpose = sqlc.arg(purpose)
ORDER BY t.created_at DESC
LIMIT 1;

-- name: DeleteStaleAuthTokens :execrows
DELETE FROM auth_tokens WHERE expires_at < now() - sqlc.arg(keep)::interval
   OR (consumed_at IS NOT NULL AND consumed_at < now() - sqlc.arg(keep)::interval);

-- name: DeleteStaleChallenges :execrows
DELETE FROM webauthn_challenges WHERE expires_at < now() - sqlc.arg(keep)::interval;

-- name: DeleteOldAuthEvents :execrows
DELETE FROM auth_events WHERE occurred_at < now() - sqlc.arg(keep)::interval;

-- name: DeleteEndedSessions :execrows
DELETE FROM sessions
WHERE (revoked_at IS NOT NULL AND revoked_at < now() - sqlc.arg(keep)::interval)
   OR absolute_expires_at < now() - sqlc.arg(keep)::interval
   OR idle_expires_at < now() - sqlc.arg(keep)::interval;
