-- name: InsertPaymentOrder :one
INSERT INTO payment_orders (id, settlement_id, provider, amount_minor, currency, created_by)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetPaymentOrder :one
SELECT * FROM payment_orders WHERE id = $1;

-- name: LockPaymentOrder :one
SELECT * FROM payment_orders WHERE id = $1 FOR UPDATE;

-- name: GetUnsettledPaymentOrder :one
-- The order a buyer can still pay: at most one exists per settlement.
SELECT * FROM payment_orders
WHERE settlement_id = $1 AND status IN ('created', 'pending');

-- name: GetLatestPaymentOrder :one
SELECT * FROM payment_orders
WHERE settlement_id = $1
ORDER BY created_at DESC, id
LIMIT 1;

-- name: GetRefundablePaymentOrder :one
-- The payment that was received and not yet returned in full.
SELECT * FROM payment_orders
WHERE settlement_id = $1 AND status IN ('succeeded', 'partially_refunded');

-- name: ListPaymentOrders :many
SELECT * FROM payment_orders
WHERE settlement_id = $1
ORDER BY created_at DESC, id;

-- name: ListLatestPaymentOrders :many
-- The newest order of each of the given settlements.
SELECT DISTINCT ON (settlement_id) *
FROM payment_orders
WHERE settlement_id = ANY(@settlement_ids::uuid[])
ORDER BY settlement_id, created_at DESC, id;

-- name: SetPaymentOrderCheckout :exec
-- Records what the provider answered when the checkout was created.
UPDATE payment_orders
SET provider_ref = @provider_ref, hosted_url = @hosted_url
WHERE id = @id AND provider_ref IS NULL;

-- name: UpdatePaymentOrderState :exec
UPDATE payment_orders
SET status = @status,
    refunded_minor = @refunded_minor,
    failure_reason = sqlc.narg('failure_reason'),
    last_provider_status = coalesce(sqlc.narg('last_provider_status'), last_provider_status),
    last_provider_event_at = coalesce(sqlc.narg('last_provider_event_at'), last_provider_event_at),
    last_reconciled_at = coalesce(sqlc.narg('last_reconciled_at'), last_reconciled_at)
WHERE id = @id;

-- name: TouchPaymentOrderReconciled :exec
-- A reconciliation looked at the order and changed nothing about its state.
UPDATE payment_orders
SET last_reconciled_at = @reconciled_at,
    last_provider_status = coalesce(sqlc.narg('last_provider_status'), last_provider_status)
WHERE id = @id;

-- name: CancelUnsettledPaymentOrders :exec
-- The sale is off: an order nobody has paid can no longer be paid here.
UPDATE payment_orders
SET status = 'cancelled'
WHERE settlement_id = $1 AND status IN ('created', 'pending');

-- name: GetPaymentEventOutcome :one
SELECT outcome FROM payment_events
WHERE provider = $1 AND provider_event_id = $2;

-- name: InsertPaymentEvent :one
-- Stores an event once. A second delivery of the same event inserts nothing and
-- returns no row.
INSERT INTO payment_events (provider, provider_event_id, event_type, provider_ref, order_id,
                            provider_created_at, amount_minor, currency, outcome, note, payload)
VALUES (@provider, @provider_event_id, @event_type, sqlc.narg('provider_ref'), sqlc.narg('order_id'),
        sqlc.narg('provider_created_at'), sqlc.narg('amount_minor'), sqlc.narg('currency'), @outcome,
        sqlc.narg('note'), @payload)
ON CONFLICT (provider, provider_event_id) DO NOTHING
RETURNING id;

-- name: ListPaymentEventsForSettlement :many
SELECT e.provider, e.provider_event_id, e.event_type, e.provider_ref, e.order_id, e.provider_created_at,
       e.amount_minor, e.currency, e.outcome, e.note, e.received_at
FROM payment_events e
JOIN payment_orders o ON o.id = e.order_id
WHERE o.settlement_id = $1
ORDER BY e.received_at, e.id;

-- name: ListPaymentOrdersToReconcile :many
-- What the scheduled reconciliation looks at, each no more often than its interval:
--   orders still open that have had time to receive their events;
--   orders that ended recently, in case the provider returns a payment later. Recent
--   is measured from the payment and from the last event about it, never from
--   updated_at, which every look at an order moves;
--   orders of a sale cancelled recently, whose buyer may still have finished paying
--   on the provider's page;
--   orders with an open finding.
-- An order the provider never answered for has no reference to ask about.
SELECT o.id FROM payment_orders o
JOIN settlements s ON s.id = o.settlement_id
WHERE o.provider = @provider AND o.provider_ref IS NOT NULL
  AND (
    (o.status IN ('created', 'pending')
       AND o.created_at <= clock_timestamp() - make_interval(secs => @grace_seconds::double precision)
       AND (o.last_reconciled_at IS NULL
            OR o.last_reconciled_at <= clock_timestamp() - make_interval(secs => @open_interval_seconds::double precision)))
    OR
    (o.status IN ('succeeded', 'partially_refunded', 'failed')
       AND (o.created_at >= clock_timestamp() - make_interval(secs => @recent_seconds::double precision)
            OR s.paid_at >= clock_timestamp() - make_interval(secs => @recent_seconds::double precision)
            OR EXISTS (SELECT 1 FROM payment_events e
                       WHERE e.order_id = o.id
                         AND e.received_at >= clock_timestamp() - make_interval(secs => @recent_seconds::double precision)))
       AND o.updated_at <= clock_timestamp() - make_interval(secs => @grace_seconds::double precision)
       AND (o.last_reconciled_at IS NULL
            OR o.last_reconciled_at <= clock_timestamp() - make_interval(secs => @settled_interval_seconds::double precision)))
    OR
    (o.status = 'cancelled'
       AND s.updated_at >= clock_timestamp() - make_interval(secs => @cancelled_seconds::double precision)
       AND (o.last_reconciled_at IS NULL
            OR o.last_reconciled_at <= clock_timestamp() - make_interval(secs => @settled_interval_seconds::double precision)))
    OR
    (EXISTS (SELECT 1 FROM payment_discrepancies d WHERE d.order_id = o.id AND d.cleared_at IS NULL)
       AND (o.last_reconciled_at IS NULL
            OR o.last_reconciled_at <= clock_timestamp() - make_interval(secs => @open_interval_seconds::double precision)))
  )
ORDER BY o.last_reconciled_at NULLS FIRST, o.created_at
LIMIT @max_rows;

-- name: LockOpenPaymentDiscrepancy :one
SELECT * FROM payment_discrepancies
WHERE order_id = $1 AND cleared_at IS NULL
FOR UPDATE;

-- name: InsertPaymentDiscrepancy :one
INSERT INTO payment_discrepancies (id, order_id, kind, detail, provider_status, source)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: UpdatePaymentDiscrepancy :exec
UPDATE payment_discrepancies
SET kind = @kind, detail = @detail, provider_status = sqlc.narg('provider_status'), last_seen_at = now()
WHERE id = @id;

-- name: SetPaymentDiscrepancyCase :exec
UPDATE payment_discrepancies SET case_id = $2 WHERE id = $1;

-- name: ClearPaymentDiscrepancy :execrows
UPDATE payment_discrepancies
SET cleared_at = now()
WHERE order_id = $1 AND cleared_at IS NULL;

-- name: DetachPaymentDiscrepancies :execrows
-- The case about these findings is being closed to try again. A finding that is
-- still there afterwards needs a new one.
UPDATE payment_discrepancies
SET case_id = NULL
WHERE case_id = $1 AND cleared_at IS NULL;

-- name: CountOpenDiscrepanciesForCase :one
SELECT count(*) FROM payment_discrepancies
WHERE case_id = $1 AND cleared_at IS NULL;

-- name: CountOpenPaymentDiscrepancies :one
SELECT count(*) FROM payment_discrepancies WHERE cleared_at IS NULL;

-- name: ListOpenPaymentDiscrepancies :many
-- Longest-standing first.
SELECT d.kind, d.detail, d.provider_status, d.detected_at, sqlc.embed(o), s.auction_id
FROM payment_discrepancies d
JOIN payment_orders o ON o.id = d.order_id
JOIN settlements s ON s.id = o.settlement_id
WHERE d.cleared_at IS NULL
ORDER BY d.detected_at, d.id
LIMIT $1 OFFSET $2;
