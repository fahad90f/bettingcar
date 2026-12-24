-- name: GetUser :one
-- The account record behind a user id.
SELECT id, email, email_verified_at, phone_e164, phone_verified_at, display_name,
       status, last_login_at, created_at
FROM users
WHERE id = $1;

-- name: CreateUser :one
INSERT INTO users (email, password_hash, password_changed_at, display_name)
VALUES ($1, $2, now(), $3)
RETURNING id, email, display_name;

-- name: GetCredentials :one
-- What a sign-in needs to judge a password, for the account with this address.
SELECT u.id, u.email, u.display_name, u.password_hash, u.status, u.status_reason, u.is_demo,
       EXISTS (SELECT 1 FROM totp_factors t WHERE t.user_id = u.id AND t.confirmed_at IS NOT NULL) AS totp_enabled,
       EXISTS (SELECT 1 FROM webauthn_credentials c WHERE c.user_id = u.id) AS has_passkey,
       EXISTS (SELECT 1 FROM staff_roles r WHERE r.user_id = u.id) AS is_staff
FROM users u
WHERE u.email = sqlc.arg(email)::citext;

-- name: GetCredentialsByID :one
-- The same for a known account, locked so that concurrent changes of its
-- credentials and factors happen one after another.
SELECT u.id, u.email, u.display_name, u.password_hash, u.status, u.status_reason, u.is_demo,
       EXISTS (SELECT 1 FROM totp_factors t WHERE t.user_id = u.id AND t.confirmed_at IS NOT NULL) AS totp_enabled,
       EXISTS (SELECT 1 FROM webauthn_credentials c WHERE c.user_id = u.id) AS has_passkey,
       EXISTS (SELECT 1 FROM staff_roles r WHERE r.user_id = u.id) AS is_staff
FROM users u
WHERE u.id = $1
FOR UPDATE OF u;

-- name: RecentLoginFailures :one
-- The most recent failed sign-ins for an address since its last success, at most
-- max_failures of them, and how long the oldest still counts. It reads
-- auth_events by address, so an address without an account is throttled exactly
-- like one with. With a network, only failures from that network count.
SELECT count(*) AS failures,
       COALESCE(EXTRACT(EPOCH FROM (min(f.occurred_at) + sqlc.arg(lookback)::interval - clock_timestamp())), 0)::float8 AS remaining_seconds
FROM (
  SELECT e.occurred_at
  FROM auth_events e
  WHERE e.email = sqlc.arg(email)::citext
    AND e.kind = 'login_failed'
    AND (sqlc.narg(network)::cidr IS NULL OR e.ip <<= sqlc.narg(network)::cidr)
    AND e.occurred_at > clock_timestamp() - sqlc.arg(lookback)::interval
    AND e.occurred_at > COALESCE((SELECT max(s.occurred_at) FROM auth_events s
                                  WHERE s.email = sqlc.arg(email)::citext
                                    AND s.kind IN ('login_succeeded', 'password_reset_completed')), '-infinity')
  ORDER BY e.occurred_at DESC
  LIMIT sqlc.arg(max_failures)
) f;

-- name: HasSignedInFrom :one
-- Whether the account behind an address has been signed in to from a network lately.
SELECT EXISTS (
  SELECT 1 FROM auth_events e
  WHERE e.email = sqlc.arg(email)::citext
    AND e.kind = 'login_succeeded'
    AND e.ip <<= sqlc.arg(network)::cidr
    AND e.occurred_at > clock_timestamp() - sqlc.arg(lookback)::interval);

-- name: RecordAuthEvent :exec
INSERT INTO auth_events (occurred_at, user_id, email, kind, ip, user_agent, detail)
VALUES (clock_timestamp(), sqlc.narg(user_id), sqlc.narg(email)::citext, sqlc.arg(kind), sqlc.narg(ip), sqlc.narg(user_agent), sqlc.arg(detail));

-- name: NoteFailedLogin :exec
-- Mirrors the throttle on the account for the staff view; the decision itself is
-- made from auth_events.
UPDATE users
SET failed_login_count = failed_login_count + 1,
    locked_until = CASE WHEN failed_login_count + 1 >= sqlc.arg(threshold)::int
                        THEN clock_timestamp() + sqlc.arg(lock_for)::interval ELSE locked_until END
WHERE id = sqlc.arg(id);

-- name: NoteSuccessfulLogin :exec
UPDATE users SET failed_login_count = 0, locked_until = NULL, last_login_at = clock_timestamp() WHERE id = $1;

-- name: ClearLoginFailures :exec
UPDATE users SET failed_login_count = 0, locked_until = NULL WHERE id = $1;

-- name: SetPassword :exec
UPDATE users SET password_hash = $2, password_changed_at = clock_timestamp() WHERE id = $1;

-- name: GetAccount :one
SELECT u.id, u.email, u.email_verified_at, u.phone_e164, u.phone_verified_at,
       (u.password_hash IS NOT NULL)::boolean AS has_password, u.password_changed_at,
       u.display_name, u.legal_name, u.city, u.status, u.created_at,
       EXISTS (SELECT 1 FROM totp_factors t WHERE t.user_id = u.id AND t.confirmed_at IS NOT NULL) AS totp_enabled,
       (SELECT count(*) FROM webauthn_credentials c WHERE c.user_id = u.id) AS passkey_count,
       (SELECT count(*) FROM recovery_codes r WHERE r.user_id = u.id AND r.used_at IS NULL) AS recovery_codes_remaining,
       (SELECT t.target FROM auth_tokens t
        WHERE t.user_id = u.id AND t.purpose = 'email_change' AND t.consumed_at IS NULL AND t.expires_at > now()
        ORDER BY t.created_at DESC LIMIT 1) AS pending_email
FROM users u
WHERE u.id = $1;

-- name: UpdateAccount :exec
UPDATE users
SET display_name = CASE WHEN sqlc.arg(set_display_name)::boolean THEN sqlc.arg(display_name)::text ELSE display_name END,
    legal_name   = CASE WHEN sqlc.arg(set_legal_name)::boolean THEN sqlc.narg(legal_name)::text ELSE legal_name END,
    city         = CASE WHEN sqlc.arg(set_city)::boolean THEN sqlc.narg(city)::text ELSE city END
WHERE id = sqlc.arg(id);

-- name: GetSessionExtras :one
-- What the session endpoint adds to the principal.
SELECT b.status AS bidder_status, s.status AS seller_status,
       (SELECT count(*) FROM notifications n WHERE n.user_id = u.id AND n.read_at IS NULL) AS unread_notifications,
       EXISTS (SELECT 1 FROM totp_factors t WHERE t.user_id = u.id AND t.confirmed_at IS NOT NULL) AS totp_enabled,
       EXISTS (SELECT 1 FROM webauthn_credentials c WHERE c.user_id = u.id) AS has_passkey
FROM users u
LEFT JOIN bidder_profiles b ON b.user_id = u.id
LEFT JOIN seller_profiles s ON s.user_id = u.id
WHERE u.id = $1;

-- name: MarkEmailVerified :execrows
UPDATE users SET email_verified_at = COALESCE(email_verified_at, clock_timestamp())
WHERE id = sqlc.arg(id) AND email = sqlc.arg(email)::citext AND status = 'active';

-- name: ChangeEmail :execrows
UPDATE users SET email = sqlc.arg(email)::citext, email_verified_at = clock_timestamp()
WHERE id = sqlc.arg(id) AND status = 'active';

-- name: EmailTaken :one
SELECT EXISTS (SELECT 1 FROM users WHERE email = sqlc.arg(email)::citext AND id <> sqlc.arg(except_id));

-- name: SetUnverifiedPhone :exec
-- A number that is not verified yet replaces only a number that is not verified
-- either: a verified one stays in force until the new one is proved.
UPDATE users SET phone_e164 = sqlc.arg(phone)
WHERE id = sqlc.arg(id) AND phone_verified_at IS NULL;

-- name: SetVerifiedPhone :exec
UPDATE users SET phone_e164 = sqlc.arg(phone), phone_verified_at = clock_timestamp() WHERE id = sqlc.arg(id);

-- name: SetPasswordHashOnly :exec
-- Replaces the hash of an unchanged password with one made at the current cost.
UPDATE users SET password_hash = $2 WHERE id = $1;
