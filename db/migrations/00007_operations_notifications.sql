-- +goose Up
-- Operations: review cases, two-person approvals, reports, support, and the
-- notification records delivered in-app, by email and by SMS.

CREATE SEQUENCE case_number_seq START WITH 1001;

CREATE TABLE cases (
  id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  case_number       integer NOT NULL DEFAULT nextval('case_number_seq'),
  type              text NOT NULL CHECK (type IN (
                      'report','suspicious_bidding','dispute','settlement_exception','default_review','support_request')),
  status            text NOT NULL DEFAULT 'open'
                    CHECK (status IN ('open','in_review','awaiting_approval','resolved','dismissed')),
  priority          text NOT NULL DEFAULT 'normal' CHECK (priority IN ('low','normal','high','urgent')),
  title             text NOT NULL,
  summary           text,
  details           jsonb NOT NULL DEFAULT '{}',
  subject_user_id   uuid REFERENCES users(id),
  auction_id        uuid REFERENCES auctions(id),
  listing_id        uuid REFERENCES listings(id),
  settlement_id     uuid REFERENCES settlements(id),
  opened_by_user_id uuid REFERENCES users(id),
  opened_by_kind    text NOT NULL DEFAULT 'user' CHECK (opened_by_kind IN ('user','staff','system')),
  assigned_to       uuid REFERENCES users(id),
  resolution_code   text,
  resolution_reason text,
  resolved_by       uuid REFERENCES users(id),
  resolved_at       timestamptz,
  dedupe_key        text,
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT cases_case_number_key UNIQUE (case_number),
  CONSTRAINT cases_dedupe_key UNIQUE (dedupe_key),
  CONSTRAINT cases_resolved CHECK (
    (status IN ('resolved','dismissed'))
    = (resolved_at IS NOT NULL AND resolved_by IS NOT NULL AND resolution_reason IS NOT NULL))
);
CREATE INDEX cases_queue_idx ON cases (type, status, created_at);
CREATE INDEX cases_settlement_idx ON cases (settlement_id) WHERE settlement_id IS NOT NULL;
CREATE INDEX cases_auction_idx ON cases (auction_id) WHERE auction_id IS NOT NULL;
CREATE TRIGGER cases_set_updated_at BEFORE UPDATE ON cases
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE case_events (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  case_id       uuid NOT NULL REFERENCES cases(id),
  actor_user_id uuid REFERENCES users(id),
  actor_kind    text NOT NULL DEFAULT 'staff' CHECK (actor_kind IN ('user','staff','system')),
  kind          text NOT NULL CHECK (kind IN ('opened','note','message','status_change','assignment','decision','evidence')),
  body          text,
  visible_to_parties boolean NOT NULL DEFAULT false,
  metadata      jsonb NOT NULL DEFAULT '{}',
  created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX case_events_case_idx ON case_events (case_id, created_at);
CREATE TRIGGER case_events_append_only BEFORE UPDATE OR DELETE ON case_events
  FOR EACH ROW EXECUTE FUNCTION forbid_mutation();

ALTER TABLE bidding_flags
  ADD CONSTRAINT bidding_flags_case_fk FOREIGN KEY (case_id) REFERENCES cases(id);

-- Two-person control for exceptional actions: one authorised staff member requests,
-- a different one approves. The database refuses the same person in both seats.
CREATE TABLE dual_approvals (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  action          text NOT NULL CHECK (action IN ('cancel_live_auction','change_payout_destination')),
  target_type     text NOT NULL CHECK (target_type IN ('auction','payout_destination')),
  target_id       uuid NOT NULL,
  payload         jsonb NOT NULL DEFAULT '{}',
  reason          text NOT NULL CHECK (char_length(reason) >= 10),
  requested_by    uuid NOT NULL REFERENCES users(id),
  requested_at    timestamptz NOT NULL DEFAULT now(),
  status          text NOT NULL DEFAULT 'pending'
                  CHECK (status IN ('pending','approved','rejected','withdrawn','expired')),
  decided_by      uuid REFERENCES users(id),
  decided_at      timestamptz,
  decision_reason text,
  executed_at     timestamptz,
  expires_at      timestamptz NOT NULL,
  CONSTRAINT dual_approvals_distinct_people CHECK (decided_by IS NULL OR decided_by <> requested_by),
  CONSTRAINT dual_approvals_decided CHECK (
    (status IN ('approved','rejected')) = (decided_by IS NOT NULL AND decided_at IS NOT NULL))
);
CREATE UNIQUE INDEX dual_approvals_one_pending ON dual_approvals (action, target_id) WHERE status = 'pending';
CREATE INDEX dual_approvals_queue_idx ON dual_approvals (status, requested_at);

-- +goose StatementBegin
CREATE FUNCTION dual_approvals_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'DELETE' THEN
    RAISE EXCEPTION 'approval records cannot be deleted' USING ERRCODE = 'restrict_violation';
  END IF;
  IF TG_OP = 'INSERT' THEN
    IF NEW.status <> 'pending' OR NEW.decided_by IS NOT NULL THEN
      RAISE EXCEPTION 'approvals are created pending' USING ERRCODE = 'check_violation';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM staff_roles s WHERE s.user_id = NEW.requested_by) THEN
      RAISE EXCEPTION 'only staff can request an approval' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
  END IF;
  IF OLD.status <> 'pending' THEN
    -- Decided records are final; only the execution timestamp may be recorded once.
    IF (to_jsonb(NEW) - 'executed_at') IS DISTINCT FROM (to_jsonb(OLD) - 'executed_at')
       OR OLD.executed_at IS NOT NULL OR OLD.status <> 'approved' THEN
      RAISE EXCEPTION 'approval % is already decided', OLD.id USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
  END IF;
  IF (NEW.action, NEW.target_type, NEW.target_id, NEW.payload, NEW.reason, NEW.requested_by, NEW.requested_at)
     IS DISTINCT FROM
     (OLD.action, OLD.target_type, OLD.target_id, OLD.payload, OLD.reason, OLD.requested_by, OLD.requested_at) THEN
    RAISE EXCEPTION 'approval % request cannot be altered', OLD.id USING ERRCODE = 'restrict_violation';
  END IF;
  IF NEW.status = 'approved' THEN
    IF NOT EXISTS (SELECT 1 FROM staff_roles s WHERE s.user_id = NEW.decided_by) THEN
      RAISE EXCEPTION 'only staff can approve' USING ERRCODE = 'check_violation';
    END IF;
    IF clock_timestamp() >= OLD.expires_at THEN
      RAISE EXCEPTION 'approval % has expired', OLD.id USING ERRCODE = 'check_violation';
    END IF;
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER dual_approvals_guard BEFORE INSERT OR UPDATE OR DELETE ON dual_approvals
  FOR EACH ROW EXECUTE FUNCTION dual_approvals_guard();

ALTER TABLE auctions
  ADD CONSTRAINT auctions_cancel_approval_fk FOREIGN KEY (cancel_approval_id) REFERENCES dual_approvals(id);
ALTER TABLE payout_destinations
  ADD CONSTRAINT payout_destinations_approval_fk FOREIGN KEY (approval_id) REFERENCES dual_approvals(id);

-- A payout destination only becomes active through an approved two-person approval.
-- +goose StatementBegin
CREATE FUNCTION payout_destinations_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'DELETE' THEN
    RAISE EXCEPTION 'payout destinations cannot be deleted' USING ERRCODE = 'restrict_violation';
  END IF;
  IF TG_OP = 'INSERT' AND NEW.status NOT IN ('pending_approval') THEN
    RAISE EXCEPTION 'payout destinations are created pending approval' USING ERRCODE = 'check_violation';
  END IF;
  IF TG_OP = 'UPDATE' THEN
    IF (NEW.seller_user_id, NEW.method, NEW.bank_name, NEW.account_title, NEW.iban_encrypted, NEW.iban_hmac, NEW.iban_last4)
       IS DISTINCT FROM
       (OLD.seller_user_id, OLD.method, OLD.bank_name, OLD.account_title, OLD.iban_encrypted, OLD.iban_hmac, OLD.iban_last4) THEN
      RAISE EXCEPTION 'payout destination % details are immutable; request a new destination', OLD.id USING ERRCODE = 'restrict_violation';
    END IF;
    IF NEW.status = 'active' AND OLD.status <> 'active' THEN
      IF NOT EXISTS (SELECT 1 FROM dual_approvals d
                     WHERE d.id = NEW.approval_id AND d.action = 'change_payout_destination'
                       AND d.target_id = NEW.id AND d.status = 'approved'
                       AND d.decided_by IS NOT NULL AND d.decided_by <> d.requested_by) THEN
        RAISE EXCEPTION 'payout destination % needs an approved two-person approval', OLD.id USING ERRCODE = 'check_violation';
      END IF;
    END IF;
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER payout_destinations_guard BEFORE INSERT OR UPDATE OR DELETE ON payout_destinations
  FOR EACH ROW EXECUTE FUNCTION payout_destinations_guard();

CREATE TABLE listing_reports (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  auction_id       uuid NOT NULL REFERENCES auctions(id),
  reporter_user_id uuid REFERENCES users(id),
  reporter_email   citext,
  reason_code      text NOT NULL CHECK (reason_code IN (
                     'inaccurate_description','misleading_photos','suspected_fraud','ownership_concern','other')),
  details          text NOT NULL CHECK (char_length(details) BETWEEN 10 AND 2000),
  case_id          uuid REFERENCES cases(id),
  created_at       timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE support_requests (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id    uuid REFERENCES users(id),
  name       text NOT NULL,
  email      citext NOT NULL,
  topic      text NOT NULL CHECK (topic IN ('buying','selling','payments','account','dispute','privacy','other')),
  message    text NOT NULL CHECK (char_length(message) BETWEEN 10 AND 4000),
  case_id    uuid REFERENCES cases(id),
  created_at timestamptz NOT NULL DEFAULT now()
);

-- ---------------------------------------------------------------------------
-- Notifications
-- ---------------------------------------------------------------------------
CREATE TABLE notifications (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  type       text NOT NULL,                 -- outbid, closing_soon, auction_won, payment_due ...
  title      text NOT NULL,
  body       text NOT NULL,
  link_path  text,
  data       jsonb NOT NULL DEFAULT '{}',
  dedupe_key text NOT NULL,
  read_at    timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT notifications_dedupe_key UNIQUE (user_id, dedupe_key)
);
CREATE INDEX notifications_user_idx ON notifications (user_id, created_at DESC);
CREATE INDEX notifications_unread_idx ON notifications (user_id) WHERE read_at IS NULL;

CREATE TABLE notification_preferences (
  user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  type    text NOT NULL,
  in_app  boolean NOT NULL DEFAULT true,
  email   boolean NOT NULL DEFAULT true,
  PRIMARY KEY (user_id, type)
);

-- Outbound email. status = 'captured' means the local capture driver stored it for the
-- local mailbox; it was not delivered anywhere.
CREATE TABLE email_messages (
  id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id             uuid REFERENCES users(id) ON DELETE SET NULL,
  to_address          citext NOT NULL,
  template            text NOT NULL,
  subject             text NOT NULL,
  body_text           text NOT NULL,
  body_html           text,
  status              text NOT NULL DEFAULT 'queued'
                      CHECK (status IN ('queued','sent','captured','failed','suppressed')),
  driver              text,
  provider_message_id text,
  error               text,
  attempts            integer NOT NULL DEFAULT 0,
  dedupe_key          text,
  created_at          timestamptz NOT NULL DEFAULT now(),
  sent_at             timestamptz,
  CONSTRAINT email_messages_dedupe_key UNIQUE (dedupe_key)
);
CREATE INDEX email_messages_recent_idx ON email_messages (created_at DESC);
CREATE INDEX email_messages_queue_idx ON email_messages (created_at) WHERE status = 'queued';

CREATE TABLE sms_messages (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id    uuid REFERENCES users(id) ON DELETE SET NULL,
  to_phone   text NOT NULL,
  template   text NOT NULL,
  body       text NOT NULL,
  status     text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','sent','captured','failed','unavailable')),
  driver     text,
  error      text,
  created_at timestamptz NOT NULL DEFAULT now(),
  sent_at    timestamptz
);
CREATE INDEX sms_messages_recent_idx ON sms_messages (created_at DESC);

-- +goose Down
DROP TABLE sms_messages;
DROP TABLE email_messages;
DROP TABLE notification_preferences;
DROP TABLE notifications;
DROP TABLE support_requests;
DROP TABLE listing_reports;
DROP TRIGGER payout_destinations_guard ON payout_destinations;
DROP FUNCTION payout_destinations_guard();
ALTER TABLE payout_destinations DROP CONSTRAINT payout_destinations_approval_fk;
ALTER TABLE auctions DROP CONSTRAINT auctions_cancel_approval_fk;
DROP TABLE dual_approvals;
DROP FUNCTION dual_approvals_guard();
ALTER TABLE bidding_flags DROP CONSTRAINT bidding_flags_case_fk;
DROP TABLE case_events;
DROP TABLE cases;
DROP SEQUENCE case_number_seq;
