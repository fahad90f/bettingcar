-- name: ListMailbox :many
-- Messages the capture drivers kept, and those still waiting for one of them. A
-- text message has no subject: the column is empty for it.
SELECT m.id, m.channel, m.recipient, m.template, m.subject, m.body_text, m.created_at, count(*) OVER () AS total
FROM (
  SELECT e.id, 'email'::text AS channel, e.to_address::text AS recipient, e.template, e.subject::text AS subject,
         e.body_text, e.created_at
  FROM email_messages e
  WHERE e.status = 'captured' OR (e.status = 'queued' AND sqlc.arg(email_captured)::boolean)
  UNION ALL
  SELECT s.id, 'sms'::text, s.to_phone, s.template, ''::text, s.body, s.created_at
  FROM sms_messages s
  WHERE s.status = 'captured' OR (s.status = 'queued' AND sqlc.arg(sms_captured)::boolean)
) m
WHERE (sqlc.arg(channel)::text = '' OR m.channel = sqlc.arg(channel)::text)
  AND (sqlc.arg(recipient)::text = '' OR lower(m.recipient) = lower(sqlc.arg(recipient)::text))
ORDER BY m.created_at DESC, m.id
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: GetMailboxEmail :one
SELECT e.id, e.to_address::text AS recipient, e.template, e.subject, e.body_text, e.body_html, e.created_at
FROM email_messages e
WHERE e.id = sqlc.arg(id) AND (e.status = 'captured' OR (e.status = 'queued' AND sqlc.arg(email_captured)::boolean));

-- name: GetMailboxSMS :one
SELECT s.id, s.to_phone AS recipient, s.template, s.body, s.created_at
FROM sms_messages s
WHERE s.id = sqlc.arg(id) AND (s.status = 'captured' OR (s.status = 'queued' AND sqlc.arg(sms_captured)::boolean));

-- name: ListDemoAccounts :many
SELECT u.id, u.email, u.display_name, u.city, b.status AS bidder_status, s.status AS seller_status, s.seller_type,
       staff.roles AS staff_roles,
       COALESCE((SELECT seller.display_name FROM seller_team_members m JOIN users seller ON seller.id = m.seller_user_id
                 WHERE m.member_user_id = u.id ORDER BY m.added_at LIMIT 1), '')::text AS acts_for
FROM users u
LEFT JOIN bidder_profiles b ON b.user_id = u.id
LEFT JOIN seller_profiles s ON s.user_id = u.id,
     LATERAL (SELECT COALESCE(array_agg(r.role ORDER BY r.role), '{}')::text[] AS roles
              FROM staff_roles r WHERE r.user_id = u.id) staff
WHERE u.is_demo AND u.status = 'active'
ORDER BY u.created_at, u.email;

-- name: GetDemoAccount :one
SELECT u.id, u.email, u.display_name, staff.roles AS staff_roles
FROM users u,
     LATERAL (SELECT COALESCE(array_agg(r.role ORDER BY r.role), '{}')::text[] AS roles
              FROM staff_roles r WHERE r.user_id = u.id) staff
WHERE u.email = sqlc.arg(email)::citext AND u.is_demo AND u.status = 'active';
