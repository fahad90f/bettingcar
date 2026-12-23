-- name: SMSDispatched :one
-- Whether the text message of a notice was already handed to the outbox.
-- sms_messages has no dedupe key of its own, so the delivery job's key stands in.
SELECT EXISTS (SELECT 1 FROM jobs WHERE dedupe_key = @dedupe_key);

-- name: FailAbandonedNotificationEmails :execrows
-- A notification email that is still "queued" long after it was stored, with no
-- delivery job left to send it, will never be sent. Saying so is more honest than
-- leaving it queued for ever.
UPDATE email_messages e
SET status = 'failed',
    error  = 'Delivery was abandoned: no delivery job is left for this message.'
WHERE e.status = 'queued'
  AND e.template LIKE 'notification\_%'
  AND e.created_at < now() - make_interval(mins => @grace_minutes::int)
  AND e.created_at > now() - make_interval(days => @window_days::int)
  AND NOT EXISTS (
    SELECT 1 FROM jobs j
    WHERE j.dedupe_key = 'mail.deliver_email:' || e.id::text
      AND j.status IN ('queued', 'running', 'failed'));

-- name: RecordFailedNotificationEmails :execrows
-- Writes the final outcome of an email that failed for good (its delivery job is
-- dead or gone) on the notification it was sent for. The email and the
-- notification share the notice's key.
UPDATE notifications n
SET data = jsonb_set(n.data, '{email}',
                     jsonb_build_object('status', 'failed', 'message_id', e.id::text), true)
FROM email_messages e
WHERE e.status = 'failed'
  AND e.template LIKE 'notification\_%'
  AND e.created_at > now() - make_interval(days => @window_days::int)
  AND n.user_id = e.user_id
  -- The email's key is "notify:<user id>:" followed by the notification's key.
  -- Cutting the prefix off, instead of building the email's key from the
  -- notification, lets the lookup use the unique index on (user_id, dedupe_key).
  AND e.dedupe_key LIKE 'notify:' || e.user_id::text || ':%'
  AND n.dedupe_key = substr(e.dedupe_key, length('notify:' || e.user_id::text || ':') + 1)
  AND n.data -> 'email' ->> 'status' IS DISTINCT FROM 'failed'
  AND NOT EXISTS (
    SELECT 1 FROM jobs j
    WHERE j.dedupe_key = 'mail.deliver_email:' || e.id::text
      AND j.status IN ('queued', 'running', 'failed'));

-- name: LockNotice :exec
-- Serialises the dispatch of one notice until the transaction ends, so that a job
-- run twice at the same moment cannot queue its messages twice.
SELECT pg_advisory_xact_lock(hashtextextended(@notice_key::text, 0));

-- name: PublishUserEvent :exec
-- Announces a committed change to the event streams of one person. NOTIFY is
-- transactional: listeners hear it when the transaction commits, and not at all
-- when it rolls back.
SELECT pg_notify(@channel::text, @payload::text);
