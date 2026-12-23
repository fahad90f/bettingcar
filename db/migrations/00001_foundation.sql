-- +goose Up
-- Foundation: extensions, shared trigger functions, system settings, the append-only
-- audit log and the durable job queue (the outbox for side effects such as email).

CREATE EXTENSION IF NOT EXISTS citext;
CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- +goose StatementBegin
CREATE FUNCTION set_updated_at() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.updated_at := now();
  RETURN NEW;
END
$$;
-- +goose StatementEnd

-- Attached to tables that are append-only records (bids, audit, events, outcomes ...).
-- It fires for every role, including the table owner.
-- +goose StatementBegin
CREATE FUNCTION forbid_mutation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION '% is append-only: % is not permitted', TG_TABLE_NAME, TG_OP
    USING ERRCODE = 'restrict_violation';
END
$$;
-- +goose StatementEnd

-- True only while the local demo seed replays historical data. The application never
-- sets this outside `alder seed`, which itself refuses to run unless APP_ENV=local.
-- +goose StatementBegin
CREATE FUNCTION alder_seed_mode() RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT coalesce(current_setting('alder.seed_mode', true), '') = 'on'
$$;
-- +goose StatementEnd

CREATE TABLE system_settings (
  key        text PRIMARY KEY,
  value      jsonb NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now()
);
COMMENT ON TABLE system_settings IS
  'Small operational markers, e.g. environment_kind = "demo". Production refuses to start against a database marked demo.';

-- ---------------------------------------------------------------------------
-- Audit log: privileged actions, bid decisions and financial transitions.
-- ---------------------------------------------------------------------------
CREATE TABLE audit_log (
  id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  occurred_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
  actor_user_id uuid,                       -- NULL for system actors (workers, webhooks)
  actor_kind    text NOT NULL CHECK (actor_kind IN ('user','staff','system','provider')),
  actor_roles   text[] NOT NULL DEFAULT '{}',
  action        text NOT NULL,              -- e.g. bid.accepted, auction.published, document.accessed
  target_type   text NOT NULL,
  target_id     text NOT NULL,
  reason        text,                       -- required by the application for staff decisions
  metadata      jsonb NOT NULL DEFAULT '{}',-- redacted: never reserve values, documents, secrets
  request_id    text,
  ip            inet
);
CREATE INDEX audit_log_target_idx ON audit_log (target_type, target_id, occurred_at DESC);
CREATE INDEX audit_log_actor_idx  ON audit_log (actor_user_id, occurred_at DESC);
CREATE INDEX audit_log_action_idx ON audit_log (action, occurred_at DESC);

CREATE TRIGGER audit_log_append_only
  BEFORE UPDATE OR DELETE ON audit_log
  FOR EACH ROW EXECUTE FUNCTION forbid_mutation();
CREATE TRIGGER audit_log_no_truncate
  BEFORE TRUNCATE ON audit_log
  FOR EACH STATEMENT EXECUTE FUNCTION forbid_mutation();

-- ---------------------------------------------------------------------------
-- Jobs: durable outbox for asynchronous side effects. Rows are inserted in the
-- same transaction as the state change that causes them and executed after
-- commit by workers using FOR UPDATE SKIP LOCKED.
-- ---------------------------------------------------------------------------
CREATE TABLE jobs (
  id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  kind         text NOT NULL,
  payload      jsonb NOT NULL DEFAULT '{}',
  status       text NOT NULL DEFAULT 'queued'
               CHECK (status IN ('queued','running','done','failed','dead')),
  run_at       timestamptz NOT NULL DEFAULT now(),
  attempts     integer NOT NULL DEFAULT 0,
  max_attempts integer NOT NULL DEFAULT 8 CHECK (max_attempts > 0),
  locked_at    timestamptz,
  locked_by    text,
  last_error   text,
  dedupe_key   text,
  created_at   timestamptz NOT NULL DEFAULT now(),
  finished_at  timestamptz,
  CONSTRAINT jobs_dedupe_key UNIQUE (dedupe_key)
);
CREATE INDEX jobs_ready_idx ON jobs (run_at, id) WHERE status IN ('queued','failed');
CREATE INDEX jobs_running_idx ON jobs (locked_at) WHERE status = 'running';

-- +goose Down
DROP TABLE jobs;
DROP TABLE audit_log;
DROP TABLE system_settings;
DROP FUNCTION alder_seed_mode();
DROP FUNCTION forbid_mutation();
DROP FUNCTION set_updated_at();
