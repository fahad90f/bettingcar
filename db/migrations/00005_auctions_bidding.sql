-- +goose Up
-- Auctions and bidding. PostgreSQL owns the outcome: the rules that decide who leads,
-- when bidding is open and who wins are enforced here as well as in the application,
-- so no code path (or operator) can rewrite bid history, insert a house bid or choose
-- a different winner.

CREATE SEQUENCE lot_number_seq START WITH 1;

CREATE TABLE auctions (
  id                       uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  lot_number               integer NOT NULL DEFAULT nextval('lot_number_seq'),
  slug                     text NOT NULL,
  listing_id               uuid NOT NULL REFERENCES listings(id),
  seller_user_id           uuid NOT NULL REFERENCES users(id),
  status                   text NOT NULL DEFAULT 'draft'
                           CHECK (status IN ('draft','scheduled','live','closed','cancelled')),
  -- Terms frozen at publication
  currency                 char(3) NOT NULL,
  opening_minor            bigint NOT NULL CHECK (opening_minor > 0),
  increment_minor          bigint NOT NULL CHECK (increment_minor > 0),
  bid_unit_minor           integer NOT NULL DEFAULT 1 CHECK (bid_unit_minor > 0),
  reserve_minor            bigint,                 -- confidential; never selected by public queries
  starts_at                timestamptz NOT NULL,
  scheduled_ends_at        timestamptz NOT NULL,   -- the published end, before any extension
  extension_window_seconds integer NOT NULL DEFAULT 120 CHECK (extension_window_seconds > 0),
  extension_seconds        integer NOT NULL DEFAULT 120 CHECK (extension_seconds > 0),
  fee_schedule_id          uuid REFERENCES fee_schedules(id),
  terms_version_id         uuid REFERENCES terms_versions(id),
  published_at             timestamptz,
  published_by             uuid REFERENCES users(id),
  -- Live state: changes only inside the bid and closing transactions
  ends_at                  timestamptz NOT NULL,   -- the current deadline
  extension_count          integer NOT NULL DEFAULT 0,
  current_bid_minor        bigint,
  current_bid_id           uuid,
  leader_user_id           uuid REFERENCES users(id),
  bid_count                integer NOT NULL DEFAULT 0,
  version                  bigint NOT NULL DEFAULT 1, -- increases with every committed public change
  closed_at                timestamptz,
  cancelled_at             timestamptz,
  cancel_reason            text,
  cancel_approval_id       uuid,                   -- FK to dual_approvals added in 00007
  -- Presentation
  featured_rank            integer,
  is_demo                  boolean NOT NULL DEFAULT false,
  created_by               uuid REFERENCES users(id),
  created_at               timestamptz NOT NULL DEFAULT now(),
  updated_at               timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT auctions_lot_number_key UNIQUE (lot_number),
  CONSTRAINT auctions_slug_key UNIQUE (slug),
  CONSTRAINT auctions_listing_key UNIQUE (listing_id),
  CONSTRAINT auctions_times CHECK (scheduled_ends_at > starts_at AND ends_at >= scheduled_ends_at),
  CONSTRAINT auctions_reserve CHECK (reserve_minor IS NULL OR reserve_minor >= opening_minor),
  CONSTRAINT auctions_units CHECK (opening_minor % bid_unit_minor = 0 AND increment_minor % bid_unit_minor = 0),
  CONSTRAINT auctions_leader_consistent CHECK (
    (bid_count = 0) = (current_bid_minor IS NULL)
    AND (bid_count = 0) = (current_bid_id IS NULL)
    AND (bid_count = 0) = (leader_user_id IS NULL)),
  CONSTRAINT auctions_published CHECK (
    status IN ('draft','cancelled')
    OR (published_at IS NOT NULL AND fee_schedule_id IS NOT NULL AND terms_version_id IS NOT NULL)),
  CONSTRAINT auctions_closed CHECK ((status = 'closed') = (closed_at IS NOT NULL)),
  CONSTRAINT auctions_cancelled CHECK ((status = 'cancelled') = (cancelled_at IS NOT NULL))
);
CREATE INDEX auctions_closing_idx  ON auctions (ends_at) WHERE status IN ('scheduled','live');
CREATE INDEX auctions_starting_idx ON auctions (starts_at) WHERE status = 'scheduled';
CREATE INDEX auctions_closed_idx   ON auctions (closed_at DESC) WHERE status = 'closed';
CREATE INDEX auctions_seller_idx   ON auctions (seller_user_id, created_at DESC);
CREATE TRIGGER auctions_set_updated_at BEFORE UPDATE ON auctions
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Stable per-auction bidder aliases ("Bidder 3"). The public history shows these only.
CREATE TABLE auction_bidders (
  auction_id uuid NOT NULL REFERENCES auctions(id),
  user_id    uuid NOT NULL REFERENCES users(id),
  alias_no   integer NOT NULL CHECK (alias_no > 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (auction_id, user_id),
  CONSTRAINT auction_bidders_alias_key UNIQUE (auction_id, alias_no)
);
CREATE TRIGGER auction_bidders_append_only BEFORE UPDATE OR DELETE ON auction_bidders
  FOR EACH ROW EXECUTE FUNCTION forbid_mutation();

-- Server-issued review quotes: the exact amount, fees and total a buyer confirmed,
-- bound to the user, the lot, the fee schedule, the terms and the auction version.
CREATE TABLE bid_quotes (
  id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  auction_id         uuid NOT NULL REFERENCES auctions(id),
  user_id            uuid NOT NULL REFERENCES users(id),
  amount_minor       bigint NOT NULL CHECK (amount_minor > 0),
  currency           char(3) NOT NULL,
  buyer_fee_minor    bigint NOT NULL CHECK (buyer_fee_minor >= 0),
  buyer_tax_minor    bigint NOT NULL DEFAULT 0 CHECK (buyer_tax_minor >= 0),
  total_minor        bigint NOT NULL,
  breakdown          jsonb NOT NULL,
  fee_schedule_id    uuid NOT NULL REFERENCES fee_schedules(id),
  terms_version_id   uuid NOT NULL REFERENCES terms_versions(id),
  auction_version    bigint NOT NULL,
  min_required_minor bigint NOT NULL,
  issued_at          timestamptz NOT NULL DEFAULT now(),
  expires_at         timestamptz NOT NULL,
  consumed_at        timestamptz,
  CONSTRAINT bid_quotes_total CHECK (total_minor = amount_minor + buyer_fee_minor + buyer_tax_minor)
);
CREATE INDEX bid_quotes_user_auction_idx ON bid_quotes (user_id, auction_id, issued_at DESC);

-- The bid ledger. Append-only.
CREATE TABLE bids (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  auction_id       uuid NOT NULL REFERENCES auctions(id),
  bidder_user_id   uuid NOT NULL REFERENCES users(id),
  alias_no         integer NOT NULL,
  seq              integer NOT NULL CHECK (seq > 0),
  amount_minor     bigint NOT NULL CHECK (amount_minor > 0),
  currency         char(3) NOT NULL,
  accepted_at      timestamptz NOT NULL,   -- database clock_timestamp() sampled after the row lock
  ends_at_before   timestamptz NOT NULL,
  ends_at_after    timestamptz NOT NULL,
  extended         boolean GENERATED ALWAYS AS (ends_at_after > ends_at_before) STORED,
  terms_version_id uuid NOT NULL REFERENCES terms_versions(id),
  quote_id         uuid REFERENCES bid_quotes(id),
  ip_hash          bytea,                  -- keyed hash, for abuse review only
  user_agent_hash  bytea,
  created_at       timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT bids_auction_seq_key UNIQUE (auction_id, seq),
  CONSTRAINT bids_auction_amount_key UNIQUE (auction_id, amount_minor),
  CONSTRAINT bids_deadline_only_later CHECK (ends_at_after >= ends_at_before)
);
CREATE INDEX bids_bidder_idx ON bids (bidder_user_id, accepted_at DESC);
ALTER TABLE auctions
  ADD CONSTRAINT auctions_current_bid_fk FOREIGN KEY (current_bid_id) REFERENCES bids(id);

-- Every rule that makes a bid valid is re-checked here, under the auction row lock.
-- +goose StatementBegin
CREATE FUNCTION bids_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  a auctions%ROWTYPE;
BEGIN
  SELECT * INTO a FROM auctions WHERE id = NEW.auction_id FOR UPDATE;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'auction % does not exist', NEW.auction_id USING ERRCODE = 'foreign_key_violation';
  END IF;
  IF a.status NOT IN ('scheduled','live') THEN
    RAISE EXCEPTION 'auction % is not open for bidding (status %)', a.id, a.status USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.accepted_at < a.starts_at OR NEW.accepted_at >= a.ends_at THEN
    RAISE EXCEPTION 'bid decision time % is outside the bidding window', NEW.accepted_at USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.accepted_at > clock_timestamp() THEN
    RAISE EXCEPTION 'bid decision time cannot be in the future' USING ERRCODE = 'check_violation';
  END IF;
  IF NOT alder_seed_mode() AND clock_timestamp() - NEW.accepted_at > interval '10 seconds' THEN
    RAISE EXCEPTION 'bid decision time must be the current database time' USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.currency <> a.currency THEN
    RAISE EXCEPTION 'bid currency % does not match the auction currency %', NEW.currency, a.currency USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.ends_at_before <> a.ends_at THEN
    RAISE EXCEPTION 'bid was decided against a stale deadline' USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.bidder_user_id = a.seller_user_id THEN
    RAISE EXCEPTION 'sellers cannot bid on their own lots' USING ERRCODE = 'check_violation';
  END IF;
  IF EXISTS (SELECT 1 FROM seller_team_members t
             WHERE t.seller_user_id = a.seller_user_id AND t.member_user_id = NEW.bidder_user_id) THEN
    RAISE EXCEPTION 'accounts associated with the seller cannot bid on this lot' USING ERRCODE = 'check_violation';
  END IF;
  IF EXISTS (SELECT 1 FROM staff_roles s WHERE s.user_id = NEW.bidder_user_id) THEN
    RAISE EXCEPTION 'staff accounts cannot bid' USING ERRCODE = 'check_violation';
  END IF;
  IF NOT EXISTS (SELECT 1 FROM users u JOIN bidder_profiles p ON p.user_id = u.id
                 WHERE u.id = NEW.bidder_user_id AND u.status = 'active' AND p.status = 'approved') THEN
    RAISE EXCEPTION 'bidder is not an approved, active account' USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.terms_version_id IS DISTINCT FROM a.terms_version_id
     OR NOT EXISTS (SELECT 1 FROM terms_acceptances ta
                    WHERE ta.user_id = NEW.bidder_user_id AND ta.terms_version_id = a.terms_version_id) THEN
    RAISE EXCEPTION 'bidder has not accepted the terms published for this auction' USING ERRCODE = 'check_violation';
  END IF;
  IF a.leader_user_id = NEW.bidder_user_id THEN
    RAISE EXCEPTION 'the current leader cannot outbid themselves' USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.seq <> a.bid_count + 1 THEN
    RAISE EXCEPTION 'bid sequence % is not next (expected %)', NEW.seq, a.bid_count + 1 USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.amount_minor % a.bid_unit_minor <> 0 THEN
    RAISE EXCEPTION 'bid amount is not a multiple of the bidding unit' USING ERRCODE = 'check_violation';
  END IF;
  IF a.bid_count = 0 AND NEW.amount_minor < a.opening_minor THEN
    RAISE EXCEPTION 'first bid must meet the opening price' USING ERRCODE = 'check_violation';
  END IF;
  IF a.bid_count > 0 AND NEW.amount_minor < a.current_bid_minor + a.increment_minor THEN
    RAISE EXCEPTION 'bid must meet the current bid plus the minimum increment' USING ERRCODE = 'check_violation';
  END IF;
  IF NOT EXISTS (SELECT 1 FROM auction_bidders ab
                 WHERE ab.auction_id = NEW.auction_id AND ab.user_id = NEW.bidder_user_id AND ab.alias_no = NEW.alias_no) THEN
    RAISE EXCEPTION 'bidder alias is not registered for this auction' USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER bids_guard BEFORE INSERT ON bids
  FOR EACH ROW EXECUTE FUNCTION bids_guard();
CREATE TRIGGER bids_append_only BEFORE UPDATE OR DELETE ON bids
  FOR EACH ROW EXECUTE FUNCTION forbid_mutation();
CREATE TRIGGER bids_no_truncate BEFORE TRUNCATE ON bids
  FOR EACH STATEMENT EXECUTE FUNCTION forbid_mutation();

-- One row per confirmed bid action, keyed by the client's idempotency key. A retry
-- with the same key and payload returns the stored outcome, whatever has happened since.
CREATE TABLE bid_commands (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id         uuid NOT NULL REFERENCES users(id),
  idempotency_key text NOT NULL CHECK (char_length(idempotency_key) BETWEEN 16 AND 128),
  auction_id      uuid NOT NULL REFERENCES auctions(id),
  request_hash    bytea NOT NULL,
  quote_id        uuid,
  amount_minor    bigint NOT NULL,
  status          text NOT NULL CHECK (status IN ('accepted','rejected')),
  rejection_code  text,
  http_status     integer NOT NULL,
  response        jsonb NOT NULL,          -- the response body originally returned
  bid_id          uuid REFERENCES bids(id),
  decided_at      timestamptz NOT NULL,
  auction_version bigint NOT NULL,         -- auction version after the decision
  created_at      timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT bid_commands_user_key UNIQUE (user_id, idempotency_key),
  CONSTRAINT bid_commands_bid_key UNIQUE (bid_id),
  CONSTRAINT bid_commands_outcome CHECK (
    (status = 'accepted') = (bid_id IS NOT NULL)
    AND (status = 'rejected') = (rejection_code IS NOT NULL))
);
CREATE INDEX bid_commands_auction_idx ON bid_commands (auction_id, decided_at DESC);
CREATE TRIGGER bid_commands_append_only BEFORE UPDATE OR DELETE ON bid_commands
  FOR EACH ROW EXECUTE FUNCTION forbid_mutation();

-- Durable, ordered log of committed public changes: the broadcast outbox. Written in
-- the same transaction as the change; one row per auction version.
CREATE TABLE auction_events (
  auction_id  uuid NOT NULL REFERENCES auctions(id),
  version     bigint NOT NULL,
  type        text NOT NULL CHECK (type IN ('published','started','bid_accepted','closed','cancelled')),
  payload     jsonb NOT NULL,              -- public fields only
  occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY (auction_id, version)
);
CREATE TRIGGER auction_events_append_only BEFORE UPDATE OR DELETE ON auction_events
  FOR EACH ROW EXECUTE FUNCTION forbid_mutation();

-- Exactly one outcome per auction. A sale names the highest bid as the winner; nothing else can.
CREATE TABLE auction_outcomes (
  auction_id         uuid PRIMARY KEY REFERENCES auctions(id),
  result             text NOT NULL CHECK (result IN ('sold','unsold_no_bids','unsold_reserve_not_met','cancelled')),
  winning_bid_id     uuid REFERENCES bids(id),
  winner_user_id     uuid REFERENCES users(id),
  final_amount_minor bigint,               -- sale price when sold; otherwise the highest offer, if any
  decided_at         timestamptz NOT NULL DEFAULT clock_timestamp(),
  decided_by         text NOT NULL DEFAULT 'closing_worker',
  CONSTRAINT auction_outcomes_winning_bid_key UNIQUE (winning_bid_id),
  CONSTRAINT auction_outcomes_winner CHECK (
    (result = 'sold') = (winning_bid_id IS NOT NULL)
    AND (result = 'sold') = (winner_user_id IS NOT NULL))
);

-- +goose StatementBegin
CREATE FUNCTION auction_outcomes_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  a auctions%ROWTYPE;
  expected text;
BEGIN
  SELECT * INTO a FROM auctions WHERE id = NEW.auction_id FOR UPDATE;
  IF a.status NOT IN ('scheduled','live') THEN
    RAISE EXCEPTION 'auction % cannot receive an outcome in status %', a.id, a.status USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.result = 'cancelled' THEN
    IF NEW.winning_bid_id IS NOT NULL OR NEW.winner_user_id IS NOT NULL THEN
      RAISE EXCEPTION 'a cancelled auction has no winner' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
  END IF;
  IF clock_timestamp() < a.ends_at THEN
    RAISE EXCEPTION 'auction % cannot close before its deadline %', a.id, a.ends_at USING ERRCODE = 'check_violation';
  END IF;
  expected := CASE
    WHEN a.bid_count = 0 THEN 'unsold_no_bids'
    WHEN a.reserve_minor IS NOT NULL AND a.current_bid_minor < a.reserve_minor THEN 'unsold_reserve_not_met'
    ELSE 'sold' END;
  IF NEW.result <> expected THEN
    RAISE EXCEPTION 'outcome % does not follow from the bid ledger (expected %)', NEW.result, expected USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.final_amount_minor IS DISTINCT FROM a.current_bid_minor THEN
    RAISE EXCEPTION 'final amount must equal the highest accepted bid' USING ERRCODE = 'check_violation';
  END IF;
  IF expected = 'sold'
     AND (NEW.winning_bid_id IS DISTINCT FROM a.current_bid_id OR NEW.winner_user_id IS DISTINCT FROM a.leader_user_id) THEN
    RAISE EXCEPTION 'the winner must be the highest accepted bid' USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER auction_outcomes_guard BEFORE INSERT ON auction_outcomes
  FOR EACH ROW EXECUTE FUNCTION auction_outcomes_guard();
CREATE TRIGGER auction_outcomes_append_only BEFORE UPDATE OR DELETE ON auction_outcomes
  FOR EACH ROW EXECUTE FUNCTION forbid_mutation();

-- Auction row guard: frozen terms, legal status transitions, and a leader/price that
-- can only move by appending exactly one bid.
-- +goose StatementBegin
CREATE FUNCTION auctions_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  presentation_cols text[] := ARRAY['featured_rank','updated_at'];
BEGIN
  IF TG_OP = 'INSERT' THEN
    IF NEW.status <> 'draft' OR NEW.bid_count <> 0 OR NEW.version <> 1 OR NEW.published_at IS NOT NULL THEN
      RAISE EXCEPTION 'auctions are created as drafts' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
  END IF;
  IF TG_OP = 'DELETE' THEN
    IF OLD.status <> 'draft' THEN
      RAISE EXCEPTION 'auction % has been published and cannot be deleted', OLD.id USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN OLD;
  END IF;

  IF OLD.status IN ('closed','cancelled') THEN
    IF (to_jsonb(NEW) - presentation_cols) IS DISTINCT FROM (to_jsonb(OLD) - presentation_cols) THEN
      RAISE EXCEPTION 'auction % is % and can no longer change', OLD.id, OLD.status USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
  END IF;

  IF NEW.status <> OLD.status AND NOT (
       (OLD.status = 'draft'     AND NEW.status IN ('scheduled','cancelled'))
    OR (OLD.status = 'scheduled' AND NEW.status IN ('live','closed','cancelled'))
    OR (OLD.status = 'live'      AND NEW.status IN ('closed','cancelled'))) THEN
    RAISE EXCEPTION 'auction %: illegal status transition % -> %', OLD.id, OLD.status, NEW.status USING ERRCODE = 'check_violation';
  END IF;

  IF OLD.status = 'draft' AND NEW.status = 'scheduled' THEN
    IF NOT EXISTS (SELECT 1 FROM listings l WHERE l.id = NEW.listing_id AND l.frozen_at IS NOT NULL) THEN
      RAISE EXCEPTION 'auction % cannot be published before its listing is frozen', OLD.id USING ERRCODE = 'check_violation';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM fee_schedules f WHERE f.id = NEW.fee_schedule_id AND f.status = 'published' AND f.currency = NEW.currency)
       OR NOT EXISTS (SELECT 1 FROM terms_versions t WHERE t.id = NEW.terms_version_id AND t.status <> 'draft' AND t.kind = 'buyer_terms') THEN
      RAISE EXCEPTION 'auction % needs a published fee schedule in its currency and published buyer terms', OLD.id USING ERRCODE = 'check_violation';
    END IF;
  END IF;

  IF OLD.published_at IS NOT NULL THEN
    IF (NEW.lot_number, NEW.slug, NEW.listing_id, NEW.seller_user_id, NEW.currency, NEW.opening_minor,
        NEW.increment_minor, NEW.bid_unit_minor, NEW.reserve_minor, NEW.starts_at, NEW.scheduled_ends_at,
        NEW.extension_window_seconds, NEW.extension_seconds, NEW.fee_schedule_id, NEW.terms_version_id,
        NEW.published_at, NEW.published_by, NEW.is_demo)
       IS DISTINCT FROM
       (OLD.lot_number, OLD.slug, OLD.listing_id, OLD.seller_user_id, OLD.currency, OLD.opening_minor,
        OLD.increment_minor, OLD.bid_unit_minor, OLD.reserve_minor, OLD.starts_at, OLD.scheduled_ends_at,
        OLD.extension_window_seconds, OLD.extension_seconds, OLD.fee_schedule_id, OLD.terms_version_id,
        OLD.published_at, OLD.published_by, OLD.is_demo) THEN
      RAISE EXCEPTION 'auction % is published: its terms are frozen', OLD.id USING ERRCODE = 'restrict_violation';
    END IF;
    IF NEW.ends_at < OLD.ends_at THEN
      RAISE EXCEPTION 'auction % deadline can only move later', OLD.id USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.version < OLD.version OR NEW.extension_count < OLD.extension_count THEN
      RAISE EXCEPTION 'auction % version and extension count never decrease', OLD.id USING ERRCODE = 'check_violation';
    END IF;
  END IF;

  IF NEW.bid_count = OLD.bid_count THEN
    IF (NEW.current_bid_minor, NEW.current_bid_id, NEW.leader_user_id)
       IS DISTINCT FROM (OLD.current_bid_minor, OLD.current_bid_id, OLD.leader_user_id) THEN
      RAISE EXCEPTION 'auction % leader and price change only with a new bid', OLD.id USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.ends_at <> OLD.ends_at AND OLD.published_at IS NOT NULL THEN
      RAISE EXCEPTION 'auction % deadline moves only with an accepted bid', OLD.id USING ERRCODE = 'check_violation';
    END IF;
  ELSIF NEW.bid_count = OLD.bid_count + 1 THEN
    IF NOT EXISTS (SELECT 1 FROM bids b
                   WHERE b.id = NEW.current_bid_id AND b.auction_id = NEW.id AND b.seq = NEW.bid_count
                     AND b.amount_minor = NEW.current_bid_minor AND b.bidder_user_id = NEW.leader_user_id
                     AND b.ends_at_after = NEW.ends_at) THEN
      RAISE EXCEPTION 'auction % leader must be the bid just appended', OLD.id USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.version <= OLD.version THEN
      RAISE EXCEPTION 'auction % version must increase with a bid', OLD.id USING ERRCODE = 'check_violation';
    END IF;
  ELSE
    RAISE EXCEPTION 'auction % bid count can only increase by one', OLD.id USING ERRCODE = 'check_violation';
  END IF;

  IF NEW.status = 'closed' AND OLD.status <> 'closed' THEN
    IF NOT EXISTS (SELECT 1 FROM auction_outcomes o WHERE o.auction_id = NEW.id AND o.result <> 'cancelled') THEN
      RAISE EXCEPTION 'auction % cannot close without an outcome', OLD.id USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.version <= OLD.version THEN
      RAISE EXCEPTION 'auction % version must increase on close', OLD.id USING ERRCODE = 'check_violation';
    END IF;
  END IF;

  IF NEW.status = 'cancelled' AND OLD.status IN ('scheduled','live') THEN
    IF NEW.cancel_reason IS NULL OR char_length(NEW.cancel_reason) < 3 THEN
      RAISE EXCEPTION 'auction % cancellation needs a reason', OLD.id USING ERRCODE = 'check_violation';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM auction_outcomes o WHERE o.auction_id = NEW.id AND o.result = 'cancelled') THEN
      RAISE EXCEPTION 'auction % cannot be cancelled without a cancellation outcome', OLD.id USING ERRCODE = 'check_violation';
    END IF;
    -- A lot that has opened for bidding needs two distinct authorised staff members.
    IF (OLD.status = 'live' OR clock_timestamp() >= OLD.starts_at)
       AND NOT EXISTS (SELECT 1 FROM dual_approvals d
                       WHERE d.id = NEW.cancel_approval_id AND d.action = 'cancel_live_auction'
                         AND d.target_id = NEW.id AND d.status = 'approved'
                         AND d.decided_by IS NOT NULL AND d.decided_by <> d.requested_by) THEN
      RAISE EXCEPTION 'cancelling live auction % requires an approved two-person approval', OLD.id USING ERRCODE = 'check_violation';
    END IF;
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER auctions_guard BEFORE INSERT OR UPDATE OR DELETE ON auctions
  FOR EACH ROW EXECUTE FUNCTION auctions_guard();

-- ---------------------------------------------------------------------------
-- Buyer tools and public interaction
-- ---------------------------------------------------------------------------
CREATE TABLE watchlist (
  user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  auction_id uuid NOT NULL REFERENCES auctions(id),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, auction_id)
);
CREATE INDEX watchlist_auction_idx ON watchlist (auction_id);

CREATE TABLE saved_searches (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id          uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name             text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
  params           jsonb NOT NULL,          -- the catalogue query parameters
  notify_in_app    boolean NOT NULL DEFAULT true,
  notify_email     boolean NOT NULL DEFAULT false,
  last_notified_at timestamptz,
  created_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX saved_searches_user_idx ON saved_searches (user_id, created_at DESC);

-- Public questions. Nothing is shown until staff publish it.
CREATE TABLE lot_questions (
  id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  auction_id          uuid NOT NULL REFERENCES auctions(id),
  asker_user_id       uuid NOT NULL REFERENCES users(id),
  body                text NOT NULL CHECK (char_length(body) BETWEEN 5 AND 1000),
  status              text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','published','rejected')),
  moderated_by        uuid REFERENCES users(id),
  moderated_at        timestamptz,
  moderation_reason   text,
  answer_body         text CHECK (answer_body IS NULL OR char_length(answer_body) BETWEEN 1 AND 2000),
  answer_status       text CHECK (answer_status IN ('pending','published','rejected')),
  answered_by_user_id uuid REFERENCES users(id),
  answered_by_role    text CHECK (answered_by_role IN ('seller','staff')),
  answered_at         timestamptz,
  created_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX lot_questions_auction_idx ON lot_questions (auction_id, created_at);
CREATE INDEX lot_questions_moderation_idx ON lot_questions (created_at)
  WHERE status = 'pending' OR answer_status = 'pending';

CREATE TABLE viewing_requests (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  auction_id       uuid NOT NULL REFERENCES auctions(id),
  user_id          uuid NOT NULL REFERENCES users(id),
  preferred_window text NOT NULL CHECK (char_length(preferred_window) BETWEEN 3 AND 200),
  message          text CHECK (message IS NULL OR char_length(message) <= 1000),
  status           text NOT NULL DEFAULT 'requested' CHECK (status IN ('requested','confirmed','declined','cancelled')),
  response_note    text,
  responded_at     timestamptz,
  created_at       timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX viewing_requests_open_key ON viewing_requests (auction_id, user_id)
  WHERE status IN ('requested','confirmed');

-- Patterns of possibly coordinated bidding, raised for human review. Never automatic action.
CREATE TABLE bidding_flags (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  auction_id       uuid NOT NULL REFERENCES auctions(id),
  rule_code        text NOT NULL,
  subject_user_ids uuid[] NOT NULL,
  evidence         jsonb NOT NULL DEFAULT '{}',
  dedupe_key       text NOT NULL,
  status           text NOT NULL DEFAULT 'open' CHECK (status IN ('open','reviewed')),
  case_id          uuid,                    -- FK to cases added in 00007
  created_at       timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT bidding_flags_dedupe_key UNIQUE (dedupe_key)
);

-- ---------------------------------------------------------------------------
-- Public read models. Public endpoints read ONLY these views, so the reserve value,
-- bidder identities, full chassis numbers and private notes cannot leak by accident.
-- ---------------------------------------------------------------------------
CREATE VIEW public_auctions AS
SELECT
  a.id AS auction_id,
  a.lot_number,
  a.slug,
  a.listing_id,
  a.status,
  CASE
    WHEN a.status = 'cancelled' THEN 'cancelled'
    WHEN a.status = 'closed' THEN 'closed'
    WHEN now() < a.starts_at THEN 'upcoming'
    WHEN now() < a.ends_at THEN 'live'
    ELSE 'confirming'
  END AS phase,
  a.currency,
  a.opening_minor,
  a.increment_minor,
  a.bid_unit_minor,
  a.current_bid_minor,
  a.bid_count,
  CASE WHEN a.bid_count = 0 THEN a.opening_minor ELSE a.current_bid_minor + a.increment_minor END AS min_next_bid_minor,
  CASE
    WHEN a.reserve_minor IS NULL THEN 'no_reserve'
    WHEN a.current_bid_minor IS NOT NULL AND a.current_bid_minor >= a.reserve_minor THEN 'reserve_met'
    ELSE 'reserve_not_met'
  END AS reserve_status,
  a.starts_at,
  a.ends_at,
  a.scheduled_ends_at,
  a.extension_window_seconds,
  a.extension_seconds,
  a.extension_count,
  a.version,
  a.published_at,
  a.closed_at,
  a.cancelled_at,
  ab.alias_no AS leader_alias_no,
  o.result,
  o.final_amount_minor,
  a.fee_schedule_id,
  a.terms_version_id,
  a.featured_rank,
  a.is_demo
FROM auctions a
LEFT JOIN auction_bidders ab ON ab.auction_id = a.id AND ab.user_id = a.leader_user_id
LEFT JOIN auction_outcomes o ON o.auction_id = a.id
WHERE a.status <> 'draft' AND a.published_at IS NOT NULL;

CREATE VIEW public_bids AS
SELECT b.auction_id, b.seq, b.alias_no, b.amount_minor, b.currency, b.accepted_at, b.extended, b.ends_at_after
FROM bids b;

CREATE VIEW public_listings AS
SELECT
  l.id AS listing_id,
  l.make, l.model, l.trim, l.model_year,
  l.body_type, l.fuel_type, l.transmission, l.drivetrain, l.engine_cc,
  l.exterior_color, l.interior_color, l.seats, l.assembly, l.mileage_km,
  l.registration_region, l.registration_year, l.registration_status,
  l.vin_last6,
  l.authority_to_sell, l.owners_count, l.ownership_notes,
  l.accident_history, l.lien_status,
  l.service_history_summary, l.seller_description, l.known_faults_summary,
  l.pickup_city, l.viewing_available, l.viewing_notes,
  l.reserve_choice IS NOT DISTINCT FROM 'no_reserve' AS declared_no_reserve,
  sp.seller_type,
  l.is_demo
FROM listings l
LEFT JOIN seller_profiles sp ON sp.user_id = l.seller_user_id
WHERE l.frozen_at IS NOT NULL;

-- +goose Down
DROP VIEW public_listings;
DROP VIEW public_bids;
DROP VIEW public_auctions;
DROP TABLE bidding_flags;
DROP TABLE viewing_requests;
DROP TABLE lot_questions;
DROP TABLE saved_searches;
DROP TABLE watchlist;
DROP TRIGGER auctions_guard ON auctions;
DROP FUNCTION auctions_guard();
DROP TABLE auction_outcomes;
DROP FUNCTION auction_outcomes_guard();
DROP TABLE auction_events;
DROP TABLE bid_commands;
ALTER TABLE auctions DROP CONSTRAINT auctions_current_bid_fk;
DROP TABLE bids;
DROP FUNCTION bids_guard();
DROP TABLE bid_quotes;
DROP TABLE auction_bidders;
DROP TABLE auctions;
DROP SEQUENCE lot_number_seq;
