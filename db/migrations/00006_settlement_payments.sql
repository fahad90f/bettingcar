-- +goose Up
-- Settlement: winning, paying and transferring the car are separate records. The
-- auction outcome creates exactly one settlement; payment state only changes through
-- verified provider events and reconciliation.

CREATE SEQUENCE invoice_number_seq START WITH 1;

CREATE TABLE settlements (
  id                      uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  auction_id              uuid NOT NULL REFERENCES auctions(id),
  listing_id              uuid NOT NULL REFERENCES listings(id),
  buyer_user_id           uuid NOT NULL REFERENCES users(id),
  seller_user_id          uuid NOT NULL REFERENCES users(id),
  winning_bid_id          uuid NOT NULL REFERENCES bids(id),
  fee_schedule_id         uuid NOT NULL REFERENCES fee_schedules(id),
  currency                char(3) NOT NULL,
  hammer_minor            bigint NOT NULL CHECK (hammer_minor > 0),
  buyer_fee_minor         bigint NOT NULL CHECK (buyer_fee_minor >= 0),
  buyer_tax_minor         bigint NOT NULL DEFAULT 0 CHECK (buyer_tax_minor >= 0),
  buyer_total_minor       bigint NOT NULL,
  seller_commission_minor bigint NOT NULL CHECK (seller_commission_minor >= 0),
  seller_fixed_fees_minor bigint NOT NULL DEFAULT 0 CHECK (seller_fixed_fees_minor >= 0),
  seller_tax_minor        bigint NOT NULL DEFAULT 0 CHECK (seller_tax_minor >= 0),
  seller_net_minor        bigint NOT NULL,
  status                  text NOT NULL DEFAULT 'awaiting_payment' CHECK (status IN (
                            'awaiting_payment','payment_pending','paid','in_handover','completed',
                            'default_review','disputed','cancelled','refunded')),
  status_before_hold      text,              -- where to return when a dispute or default review ends
  payment_due_at          timestamptz NOT NULL,
  paid_at                 timestamptz,
  buyer_confirmed_at      timestamptz,
  seller_confirmed_at     timestamptz,
  completed_at            timestamptz,
  payout_status           text NOT NULL DEFAULT 'not_due' CHECK (payout_status IN ('not_due','due','held','released')),
  payout_destination_id   uuid REFERENCES payout_destinations(id),
  payout_reference        text,
  payout_released_at      timestamptz,
  payout_released_by      uuid REFERENCES users(id),
  cancel_reason           text,
  created_at              timestamptz NOT NULL DEFAULT now(),
  updated_at              timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT settlements_auction_key UNIQUE (auction_id),
  CONSTRAINT settlements_winning_bid_key UNIQUE (winning_bid_id),
  CONSTRAINT settlements_buyer_total CHECK (buyer_total_minor = hammer_minor + buyer_fee_minor + buyer_tax_minor),
  CONSTRAINT settlements_seller_net CHECK (
    seller_net_minor = hammer_minor - seller_commission_minor - seller_fixed_fees_minor - seller_tax_minor),
  CONSTRAINT settlements_parties CHECK (buyer_user_id <> seller_user_id)
);
CREATE INDEX settlements_buyer_idx ON settlements (buyer_user_id, created_at DESC);
CREATE INDEX settlements_seller_idx ON settlements (seller_user_id, created_at DESC);
CREATE INDEX settlements_due_idx ON settlements (payment_due_at) WHERE status IN ('awaiting_payment','payment_pending');
CREATE TRIGGER settlements_set_updated_at BEFORE UPDATE ON settlements
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- A settlement can only be opened for the recorded winner, at the recorded price.
-- +goose StatementBegin
CREATE FUNCTION settlements_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  o auction_outcomes%ROWTYPE;
  a auctions%ROWTYPE;
BEGIN
  IF TG_OP = 'DELETE' THEN
    RAISE EXCEPTION 'settlements cannot be deleted' USING ERRCODE = 'restrict_violation';
  END IF;
  IF TG_OP = 'INSERT' THEN
    SELECT * INTO o FROM auction_outcomes WHERE auction_id = NEW.auction_id;
    SELECT * INTO a FROM auctions WHERE id = NEW.auction_id;
    IF o.auction_id IS NULL OR o.result <> 'sold' THEN
      RAISE EXCEPTION 'auction % has no sale to settle', NEW.auction_id USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.buyer_user_id <> o.winner_user_id OR NEW.winning_bid_id <> o.winning_bid_id
       OR NEW.hammer_minor <> o.final_amount_minor THEN
      RAISE EXCEPTION 'settlement must match the recorded winner and price' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.seller_user_id <> a.seller_user_id OR NEW.currency <> a.currency
       OR NEW.fee_schedule_id <> a.fee_schedule_id OR NEW.listing_id <> a.listing_id THEN
      RAISE EXCEPTION 'settlement must use the auction''s seller, currency and frozen fee schedule' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
  END IF;
  IF (NEW.auction_id, NEW.listing_id, NEW.buyer_user_id, NEW.seller_user_id, NEW.winning_bid_id, NEW.fee_schedule_id,
      NEW.currency, NEW.hammer_minor, NEW.buyer_fee_minor, NEW.buyer_tax_minor, NEW.buyer_total_minor,
      NEW.seller_commission_minor, NEW.seller_fixed_fees_minor, NEW.seller_tax_minor, NEW.seller_net_minor)
     IS DISTINCT FROM
     (OLD.auction_id, OLD.listing_id, OLD.buyer_user_id, OLD.seller_user_id, OLD.winning_bid_id, OLD.fee_schedule_id,
      OLD.currency, OLD.hammer_minor, OLD.buyer_fee_minor, OLD.buyer_tax_minor, OLD.buyer_total_minor,
      OLD.seller_commission_minor, OLD.seller_fixed_fees_minor, OLD.seller_tax_minor, OLD.seller_net_minor) THEN
    RAISE EXCEPTION 'settlement % parties and amounts are immutable', OLD.id USING ERRCODE = 'restrict_violation';
  END IF;
  -- Releasing proceeds needs an approved payout destination belonging to the seller.
  IF NEW.payout_status = 'released' AND OLD.payout_status <> 'released' THEN
    IF NOT EXISTS (SELECT 1 FROM payout_destinations p
                   WHERE p.id = NEW.payout_destination_id AND p.seller_user_id = NEW.seller_user_id AND p.status = 'active') THEN
      RAISE EXCEPTION 'payout for settlement % needs the seller''s active payout destination', OLD.id USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.paid_at IS NULL THEN
      RAISE EXCEPTION 'payout for settlement % cannot be released before payment is confirmed', OLD.id USING ERRCODE = 'check_violation';
    END IF;
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER settlements_guard BEFORE INSERT OR UPDATE OR DELETE ON settlements
  FOR EACH ROW EXECUTE FUNCTION settlements_guard();

ALTER TABLE media_assets
  ADD CONSTRAINT media_assets_settlement_fk FOREIGN KEY (settlement_id) REFERENCES settlements(id);
CREATE INDEX media_assets_settlement_idx ON media_assets (settlement_id) WHERE settlement_id IS NOT NULL;

-- The itemised statement, frozen when the settlement is created.
CREATE TABLE settlement_lines (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  settlement_id uuid NOT NULL REFERENCES settlements(id),
  party         text NOT NULL CHECK (party IN ('buyer','seller')),
  code          text NOT NULL,              -- hammer, buyer_fee, tax:<code>, seller_commission, fee:<code>
  label         text NOT NULL,
  direction     text NOT NULL CHECK (direction IN ('add','subtract')),
  amount_minor  bigint NOT NULL CHECK (amount_minor >= 0),
  detail        text,                       -- e.g. "1% of the winning bid"
  sort_order    integer NOT NULL,
  CONSTRAINT settlement_lines_key UNIQUE (settlement_id, party, code)
);
CREATE TRIGGER settlement_lines_append_only BEFORE UPDATE OR DELETE ON settlement_lines
  FOR EACH ROW EXECUTE FUNCTION forbid_mutation();

CREATE TABLE invoices (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  settlement_id uuid NOT NULL REFERENCES settlements(id),
  kind          text NOT NULL CHECK (kind IN ('buyer_invoice','seller_statement')),
  number        text NOT NULL,
  issued_at     timestamptz NOT NULL DEFAULT now(),
  snapshot      jsonb NOT NULL,             -- the document as issued
  CONSTRAINT invoices_number_key UNIQUE (number),
  CONSTRAINT invoices_settlement_kind_key UNIQUE (settlement_id, kind)
);
CREATE TRIGGER invoices_append_only BEFORE UPDATE OR DELETE ON invoices
  FOR EACH ROW EXECUTE FUNCTION forbid_mutation();

-- Orders placed with the payment provider. No card data is ever stored here.
CREATE TABLE payment_orders (
  id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  settlement_id          uuid NOT NULL REFERENCES settlements(id),
  kind                   text NOT NULL DEFAULT 'buyer_payment' CHECK (kind IN ('buyer_payment')),
  provider               text NOT NULL,
  provider_ref           text,
  amount_minor           bigint NOT NULL CHECK (amount_minor > 0),
  currency               char(3) NOT NULL,
  status                 text NOT NULL DEFAULT 'created' CHECK (status IN (
                           'created','pending','succeeded','failed','cancelled','refunded','partially_refunded')),
  refunded_minor         bigint NOT NULL DEFAULT 0,
  hosted_url             text,
  failure_reason         text,
  last_provider_status   text,
  last_provider_event_at timestamptz,       -- provider-side creation time of the newest event applied
  last_reconciled_at     timestamptz,
  created_by             uuid REFERENCES users(id),
  created_at             timestamptz NOT NULL DEFAULT now(),
  updated_at             timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT payment_orders_provider_ref_key UNIQUE (provider, provider_ref),
  CONSTRAINT payment_orders_refund_range CHECK (refunded_minor BETWEEN 0 AND amount_minor)
);
-- One payable order per settlement at a time.
CREATE UNIQUE INDEX payment_orders_one_open ON payment_orders (settlement_id)
  WHERE status IN ('created','pending','succeeded','partially_refunded');
CREATE INDEX payment_orders_reconcile_idx ON payment_orders (last_reconciled_at NULLS FIRST)
  WHERE status IN ('created','pending');
CREATE TRIGGER payment_orders_set_updated_at BEFORE UPDATE ON payment_orders
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Provider events. The unique key makes duplicate deliveries harmless.
CREATE TABLE payment_events (
  id                  bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  provider            text NOT NULL,
  provider_event_id   text NOT NULL,
  event_type          text NOT NULL,
  provider_ref        text,
  order_id            uuid REFERENCES payment_orders(id),
  provider_created_at timestamptz,
  amount_minor        bigint,
  currency            char(3),
  outcome             text NOT NULL CHECK (outcome IN ('applied','stale','mismatch','unknown_order','ignored')),
  note                text,
  payload             jsonb NOT NULL DEFAULT '{}',   -- redacted
  received_at         timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT payment_events_provider_event_key UNIQUE (provider, provider_event_id)
);
CREATE INDEX payment_events_order_idx ON payment_events (order_id, received_at);
CREATE TRIGGER payment_events_append_only BEFORE UPDATE OR DELETE ON payment_events
  FOR EACH ROW EXECUTE FUNCTION forbid_mutation();

-- Optional refundable bidding deposits. Disabled unless the fee schedule enables them.
CREATE TABLE deposit_holds (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id      uuid NOT NULL REFERENCES users(id),
  auction_id   uuid NOT NULL REFERENCES auctions(id),
  amount_minor bigint NOT NULL CHECK (amount_minor > 0),
  currency     char(3) NOT NULL,
  provider     text NOT NULL,
  provider_ref text,
  status       text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','held','released','refunded','forfeited','failed')),
  decided_reason text,
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT deposit_holds_user_auction_key UNIQUE (user_id, auction_id)
);
CREATE TRIGGER deposit_holds_set_updated_at BEFORE UPDATE ON deposit_holds
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- The private handover checklist shared by buyer and seller.
CREATE TABLE handover_steps (
  id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  settlement_id       uuid NOT NULL REFERENCES settlements(id),
  code                text NOT NULL CHECK (code IN (
                        'payment','pickup_arranged','documents_ready','vehicle_collected',
                        'transfer_submitted','transfer_completed','completion_confirmed','payout_released')),
  responsible         text NOT NULL CHECK (responsible IN ('buyer','seller','both','staff','system')),
  sort_order          integer NOT NULL,
  status              text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','in_progress','done','waived','blocked')),
  due_at              timestamptz,
  buyer_confirmed_at  timestamptz,
  seller_confirmed_at timestamptz,
  completed_at        timestamptz,
  completed_by        uuid REFERENCES users(id),
  note                text,
  evidence_asset_id   uuid REFERENCES media_assets(id),
  updated_at          timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT handover_steps_key UNIQUE (settlement_id, code)
);
CREATE TRIGGER handover_steps_set_updated_at BEFORE UPDATE ON handover_steps
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE handover_arrangements (
  settlement_id      uuid PRIMARY KEY REFERENCES settlements(id),
  pickup_at          timestamptz,
  pickup_location    text,                  -- private to the two parties and authorised staff
  contact_note       text,
  proposed_by        uuid REFERENCES users(id),
  proposed_at        timestamptz,
  buyer_accepted_at  timestamptz,
  seller_accepted_at timestamptz,
  updated_at         timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER handover_arrangements_set_updated_at BEFORE UPDATE ON handover_arrangements
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ---------------------------------------------------------------------------
-- Local payment sandbox: stands in for an external provider's own ledger. It lives in
-- its own schema and is only reachable when PAYMENTS_PROVIDER=sandbox outside production.
-- ---------------------------------------------------------------------------
CREATE SCHEMA sandbox_psp;

CREATE TABLE sandbox_psp.payments (
  ref            text PRIMARY KEY,
  merchant_order text NOT NULL,             -- our payment_orders.id
  amount_minor   bigint NOT NULL CHECK (amount_minor > 0),
  currency       char(3) NOT NULL,
  status         text NOT NULL DEFAULT 'requires_action'
                 CHECK (status IN ('requires_action','processing','succeeded','failed','refunded','partially_refunded')),
  refunded_minor bigint NOT NULL DEFAULT 0,
  description    text,
  return_url     text NOT NULL,
  settle_after   timestamptz,               -- for the "delayed" scenario
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT sandbox_payments_merchant_order_key UNIQUE (merchant_order)
);

CREATE TABLE sandbox_psp.events (
  id            text PRIMARY KEY,
  payment_ref   text NOT NULL REFERENCES sandbox_psp.payments(ref),
  type          text NOT NULL,
  payload       jsonb NOT NULL,
  created_at    timestamptz NOT NULL DEFAULT now(),
  deliver_after timestamptz NOT NULL DEFAULT now(),
  deliveries    integer NOT NULL DEFAULT 0,
  delivered_at  timestamptz,
  last_error    text
);
CREATE INDEX sandbox_events_pending_idx ON sandbox_psp.events (deliver_after) WHERE delivered_at IS NULL;

-- +goose Down
DROP SCHEMA sandbox_psp CASCADE;
DROP TABLE handover_arrangements;
DROP TABLE handover_steps;
DROP TABLE deposit_holds;
DROP TABLE payment_events;
DROP TABLE payment_orders;
DROP TABLE invoices;
DROP TABLE settlement_lines;
DROP INDEX media_assets_settlement_idx;
ALTER TABLE media_assets DROP CONSTRAINT media_assets_settlement_fk;
DROP TABLE settlements;
DROP FUNCTION settlements_guard();
DROP SEQUENCE invoice_number_seq;
