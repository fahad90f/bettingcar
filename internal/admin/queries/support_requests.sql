-- name: GetSupportRequest :one
-- One message from the public support form and the case opened for it.
SELECT id, user_id, name, email, topic, message, case_id, created_at
FROM support_requests
WHERE id = $1;

-- name: CreateSupportRequest :one
INSERT INTO support_requests (user_id, name, email, topic, message)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, created_at;

-- name: LinkSupportRequestCase :exec
UPDATE support_requests SET case_id = $2 WHERE id = $1;
