-- +goose Up
-- Reconciliation findings. A payment order whose record at the payment provider
-- disagrees with ours is listed here until a later reconciliation finds the two
-- equal. Nothing in this table moves money or marks anything paid: it is the queue
-- finance staff work from, and each open row has a settlement_exception case.

CREATE TABLE payment_discrepancies (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  order_id        uuid NOT NULL REFERENCES payment_orders(id),
  kind            text NOT NULL CHECK (kind IN (
                    'status_mismatch','amount_mismatch','currency_mismatch','not_found_at_provider','no_answer')),
  detail          text NOT NULL,
  provider_status text,                     -- the provider's own word for the payment, when it answered
  source          text NOT NULL CHECK (source IN ('reconciliation','provider_event')),
  case_id         uuid REFERENCES cases(id),
  detected_at     timestamptz NOT NULL DEFAULT now(),
  last_seen_at    timestamptz NOT NULL DEFAULT now(),
  cleared_at      timestamptz               -- set when a reconciliation found the records equal
);
-- One open finding per order: a later finding replaces what the open one says.
CREATE UNIQUE INDEX payment_discrepancies_one_open ON payment_discrepancies (order_id) WHERE cleared_at IS NULL;
CREATE INDEX payment_discrepancies_open_idx ON payment_discrepancies (detected_at) WHERE cleared_at IS NULL;

SELECT alder_apply_app_grants();

-- +goose Down
DROP TABLE payment_discrepancies;

SELECT alder_apply_app_grants();
