-- name: GetSupportRequest :one
-- One message from the public support form and the case opened for it.
SELECT id, user_id, name, email, topic, message, case_id, created_at
FROM support_requests
WHERE id = $1;
