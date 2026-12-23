-- name: GetUser :one
-- The account record behind a user id.
SELECT id, email, email_verified_at, phone_e164, phone_verified_at, display_name,
       status, last_login_at, created_at
FROM users
WHERE id = $1;
