-- name: ListPasskeys :many
SELECT c.id, c.name, c.backup_state, c.created_at, c.last_used_at, count(*) OVER () AS total
FROM webauthn_credentials c
WHERE c.user_id = sqlc.arg(user_id)
ORDER BY c.created_at DESC, c.id
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountPasskeys :one
SELECT count(*) FROM webauthn_credentials WHERE user_id = $1;

-- name: ListCredentials :many
-- Everything the WebAuthn library needs to verify an assertion.
SELECT c.id, c.credential_id, c.public_key, c.attestation_type, c.aaguid, c.sign_count, c.transports,
       c.backup_eligible, c.backup_state
FROM webauthn_credentials c
WHERE c.user_id = $1
ORDER BY c.created_at;

-- name: InsertPasskey :one
INSERT INTO webauthn_credentials (user_id, credential_id, public_key, attestation_type, aaguid, sign_count,
                                  transports, backup_eligible, backup_state, name)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING id, name, backup_state, created_at, last_used_at;

-- name: RenamePasskey :one
UPDATE webauthn_credentials SET name = sqlc.arg(name)
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id)
RETURNING id, name, backup_state, created_at, last_used_at;

-- name: DeletePasskey :execrows
DELETE FROM webauthn_credentials WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);

-- name: PasskeyExists :one
SELECT EXISTS (SELECT 1 FROM webauthn_credentials WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id));

-- name: RecordPasskeyUse :execrows
-- The stored counter is part of the condition: of two assertions that carry the
-- same counter only the first is recorded.
UPDATE webauthn_credentials
SET sign_count = sqlc.arg(sign_count), backup_state = sqlc.arg(backup_state), last_used_at = clock_timestamp()
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND sign_count = sqlc.arg(previous_sign_count);

-- name: CreateChallenge :one
INSERT INTO webauthn_challenges (user_id, purpose, session_data, expires_at)
VALUES (sqlc.narg(user_id), sqlc.arg(purpose), sqlc.arg(session_data), clock_timestamp() + sqlc.arg(ttl)::interval)
RETURNING id, expires_at;

-- name: TakeChallenge :one
-- A challenge is used by deleting it, whatever comes of the attempt.
DELETE FROM webauthn_challenges
WHERE id = sqlc.arg(id)
RETURNING purpose, user_id, session_data, (expires_at > clock_timestamp())::boolean AS live;
