-- name: CountUnreadNotifications :one
-- The unread badge for one user.
SELECT count(*)
FROM notifications
WHERE user_id = $1 AND read_at IS NULL;

-- name: UnreadNotificationsNow :one
-- The unread badge together with the database clock, for the first event of a
-- stream.
SELECT count(*) AS unread, clock_timestamp()::timestamptz AS server_time
FROM notifications
WHERE user_id = $1 AND read_at IS NULL;

-- name: ListNotifications :many
-- One page of a user's inbox, newest first. The id breaks ties between
-- notifications created in the same transaction.
SELECT id, type, title, body, link_path, read_at, created_at
FROM notifications
WHERE user_id = @user_id
  AND (NOT @unread_only::boolean OR read_at IS NULL)
ORDER BY created_at DESC, id DESC
LIMIT @page_limit OFFSET @page_offset;

-- name: CountNotifications :one
SELECT count(*)
FROM notifications
WHERE user_id = @user_id
  AND (NOT @unread_only::boolean OR read_at IS NULL);

-- name: MarkNotificationRead :one
-- Ownership is part of the statement: another user's notification matches no row.
-- A notification that is already read keeps the time it was first read.
UPDATE notifications
SET read_at = COALESCE(read_at, now())
WHERE id = @id AND user_id = @user_id
RETURNING id;

-- name: MarkAllNotificationsRead :execrows
UPDATE notifications
SET read_at = now()
WHERE user_id = $1 AND read_at IS NULL;

-- name: InsertNotification :one
-- No row comes back when the user already has a notification with this dedupe
-- key: the occurrence was dispatched before.
INSERT INTO notifications (user_id, type, title, body, link_path, data, dedupe_key)
VALUES (@user_id, @type, @title, @body, @link_path, @data, @dedupe_key)
ON CONFLICT (user_id, dedupe_key) DO NOTHING
RETURNING id, type, title, body, link_path, read_at, created_at;

-- name: PruneReadNotifications :execrows
-- Deletes one batch of notifications that were read and are older than the
-- retention period. Unread notifications are kept: nobody has seen them yet.
DELETE FROM notifications
WHERE id IN (
  SELECT n.id
  FROM notifications n
  WHERE n.read_at IS NOT NULL
    AND n.created_at < now() - make_interval(months => @retention_months::int)
  LIMIT @batch_size
);
