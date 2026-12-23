-- name: ListNotificationPreferences :many
-- The rows a user has saved. A type without a row is delivered on both channels.
SELECT type, in_app, email
FROM notification_preferences
WHERE user_id = $1;

-- name: GetNotificationPreference :one
SELECT in_app, email
FROM notification_preferences
WHERE user_id = @user_id AND type = @type;

-- name: UpsertNotificationPreference :exec
INSERT INTO notification_preferences (user_id, type, in_app, email)
VALUES (@user_id, @type, @in_app, @email)
ON CONFLICT (user_id, type) DO UPDATE
SET in_app = EXCLUDED.in_app, email = EXCLUDED.email;
