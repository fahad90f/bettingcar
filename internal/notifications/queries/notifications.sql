-- name: CountUnreadNotifications :one
-- The unread badge for one user.
SELECT count(*)
FROM notifications
WHERE user_id = $1 AND read_at IS NULL;
