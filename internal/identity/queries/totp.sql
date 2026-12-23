-- name: GetTotpFactor :one
SELECT user_id, secret_encrypted, confirmed_at, last_used_step FROM totp_factors WHERE user_id = $1 FOR UPDATE;

-- name: SavePendingTotp :execrows
-- Replaces a secret that was never confirmed; a confirmed factor is left alone.
INSERT INTO totp_factors (user_id, secret_encrypted)
VALUES ($1, $2)
ON CONFLICT (user_id) DO UPDATE
SET secret_encrypted = EXCLUDED.secret_encrypted, last_used_step = NULL, created_at = now()
WHERE totp_factors.confirmed_at IS NULL;

-- name: ConfirmTotp :execrows
UPDATE totp_factors SET confirmed_at = clock_timestamp(), last_used_step = sqlc.arg(step)
WHERE user_id = sqlc.arg(user_id) AND confirmed_at IS NULL;

-- name: UseTotpStep :execrows
-- A time step is accepted once: the condition refuses the step last used and
-- every one before it.
UPDATE totp_factors SET last_used_step = sqlc.arg(step)
WHERE user_id = sqlc.arg(user_id) AND confirmed_at IS NOT NULL
  AND (last_used_step IS NULL OR last_used_step < sqlc.arg(step));

-- name: DeleteTotp :execrows
DELETE FROM totp_factors WHERE user_id = $1;

-- name: DeleteRecoveryCodes :exec
DELETE FROM recovery_codes WHERE user_id = $1;

-- name: InsertRecoveryCodes :exec
INSERT INTO recovery_codes (user_id, code_hash)
SELECT sqlc.arg(user_id), unnest(sqlc.arg(code_hashes)::bytea[]);

-- name: UseRecoveryCode :execrows
UPDATE recovery_codes SET used_at = clock_timestamp()
WHERE id = (SELECT r.id FROM recovery_codes r
            WHERE r.user_id = sqlc.arg(user_id) AND r.code_hash = sqlc.arg(code_hash) AND r.used_at IS NULL
            LIMIT 1 FOR UPDATE);
