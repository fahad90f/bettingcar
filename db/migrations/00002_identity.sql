-- +goose Up
-- Identity: accounts, staff roles, sessions, passkeys, TOTP, single-use tokens,
-- authentication events and bidder approval.

CREATE TABLE users (
  id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  email               citext NOT NULL,
  email_verified_at   timestamptz,
  phone_e164          text CHECK (phone_e164 IS NULL OR phone_e164 ~ '^\+[1-9][0-9]{7,14}$'),
  phone_verified_at   timestamptz,
  password_hash       text,                 -- Argon2id PHC string; NULL for passkey-only accounts
  password_changed_at timestamptz,
  display_name        text NOT NULL CHECK (char_length(display_name) BETWEEN 1 AND 80),
  legal_name          text,
  city                text,
  status              text NOT NULL DEFAULT 'active' CHECK (status IN ('active','suspended','closed')),
  status_reason       text,
  status_changed_at   timestamptz,
  failed_login_count  integer NOT NULL DEFAULT 0,
  locked_until        timestamptz,
  last_login_at       timestamptz,
  is_demo             boolean NOT NULL DEFAULT false,
  created_at          timestamptz NOT NULL DEFAULT now(),
  updated_at          timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT users_email_key UNIQUE (email)
);
CREATE UNIQUE INDEX users_verified_phone_key ON users (phone_e164) WHERE phone_verified_at IS NOT NULL;
CREATE TRIGGER users_set_updated_at BEFORE UPDATE ON users
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Scoped staff roles. A user with any row here is a staff account: it can never bid.
CREATE TABLE staff_roles (
  user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  role       text NOT NULL CHECK (role IN ('support','reviewer','auction_manager','finance','compliance','admin')),
  granted_by uuid REFERENCES users(id),
  granted_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, role)
);

CREATE TABLE sessions (
  id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id             uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash          bytea NOT NULL,       -- SHA-256 of the opaque cookie value; the value itself is never stored
  csrf_secret         bytea NOT NULL,
  auth_method         text NOT NULL CHECK (auth_method IN ('password','passkey','recovery','demo')),
  mfa_method          text CHECK (mfa_method IN ('totp','passkey','recovery_code','demo')),
  mfa_verified_at     timestamptz,
  reauthenticated_at  timestamptz,          -- last fresh verification, for sensitive changes
  ip                  inet,
  user_agent          text,
  created_at          timestamptz NOT NULL DEFAULT now(),
  last_seen_at        timestamptz NOT NULL DEFAULT now(),
  idle_expires_at     timestamptz NOT NULL,
  absolute_expires_at timestamptz NOT NULL,
  revoked_at          timestamptz,
  revoked_reason      text,
  CONSTRAINT sessions_token_hash_key UNIQUE (token_hash)
);
CREATE INDEX sessions_user_idx ON sessions (user_id) WHERE revoked_at IS NULL;

CREATE TABLE webauthn_credentials (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id          uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  credential_id    bytea NOT NULL,
  public_key       bytea NOT NULL,
  attestation_type text NOT NULL DEFAULT 'none',
  aaguid           bytea,
  sign_count       bigint NOT NULL DEFAULT 0,
  transports       text[] NOT NULL DEFAULT '{}',
  backup_eligible  boolean NOT NULL DEFAULT false,
  backup_state     boolean NOT NULL DEFAULT false,
  name             text NOT NULL DEFAULT 'Passkey',
  created_at       timestamptz NOT NULL DEFAULT now(),
  last_used_at     timestamptz,
  CONSTRAINT webauthn_credentials_credential_id_key UNIQUE (credential_id)
);
CREATE INDEX webauthn_credentials_user_idx ON webauthn_credentials (user_id);

-- Server-side state for in-flight WebAuthn ceremonies.
CREATE TABLE webauthn_challenges (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id      uuid REFERENCES users(id) ON DELETE CASCADE,
  purpose      text NOT NULL CHECK (purpose IN ('register','login','reauth')),
  session_data jsonb NOT NULL,
  expires_at   timestamptz NOT NULL,
  created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE totp_factors (
  user_id          uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  secret_encrypted bytea NOT NULL,
  confirmed_at     timestamptz,
  last_used_step   bigint,                  -- replay protection
  created_at       timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE recovery_codes (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  code_hash  bytea NOT NULL,
  used_at    timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX recovery_codes_user_idx ON recovery_codes (user_id);

-- Expiring single-use tokens: email verification, password recovery, phone codes.
CREATE TABLE auth_tokens (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  purpose     text NOT NULL CHECK (purpose IN ('email_verify','password_reset','phone_otp','email_change','mfa_login')),
  token_hash  bytea NOT NULL,
  target      text,                         -- the address or number being verified
  return_path text,                         -- same-site relative path to return to afterwards
  attempts    integer NOT NULL DEFAULT 0,
  expires_at  timestamptz NOT NULL,
  consumed_at timestamptz,
  created_at  timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT auth_tokens_token_hash_key UNIQUE (token_hash)
);
CREATE INDEX auth_tokens_user_purpose_idx ON auth_tokens (user_id, purpose) WHERE consumed_at IS NULL;

CREATE TABLE auth_events (
  id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  occurred_at timestamptz NOT NULL DEFAULT now(),
  user_id     uuid REFERENCES users(id) ON DELETE SET NULL,
  email       citext,
  kind        text NOT NULL,                -- login_succeeded, login_failed, mfa_failed, password_reset_requested ...
  ip          inet,
  user_agent  text,
  detail      jsonb NOT NULL DEFAULT '{}'
);
CREATE INDEX auth_events_user_idx ON auth_events (user_id, occurred_at DESC);
CREATE INDEX auth_events_email_idx ON auth_events (email, occurred_at DESC);

-- Bidder approval. Only users whose profile is 'approved' may bid.
CREATE TABLE bidder_profiles (
  user_id               uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  status                text NOT NULL DEFAULT 'draft'
                        CHECK (status IN ('draft','pending','approved','rejected','suspended')),
  legal_name            text,
  national_id_encrypted bytea,              -- application-level AES-256-GCM
  national_id_hmac      bytea,              -- keyed blind index for duplicate detection
  national_id_last4     text,
  address_line          text,
  city                  text,
  id_document_asset_id  uuid,               -- FK added with media_assets
  submitted_at          timestamptz,
  decided_at            timestamptz,
  decided_by            uuid REFERENCES users(id),
  decision_reason       text,
  bid_limit_minor       bigint CHECK (bid_limit_minor IS NULL OR bid_limit_minor > 0),
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX bidder_profiles_status_idx ON bidder_profiles (status, submitted_at);
CREATE TRIGGER bidder_profiles_set_updated_at BEFORE UPDATE ON bidder_profiles
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- +goose Down
DROP TABLE bidder_profiles;
DROP TABLE auth_events;
DROP TABLE auth_tokens;
DROP TABLE recovery_codes;
DROP TABLE totp_factors;
DROP TABLE webauthn_challenges;
DROP TABLE webauthn_credentials;
DROP TABLE sessions;
DROP TABLE staff_roles;
DROP TABLE users;
