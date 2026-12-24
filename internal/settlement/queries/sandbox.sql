-- The local payment sandbox keeps its own record of every payment in the schema
-- sandbox_psp, as an external provider would in its own systems. Nothing outside the
-- sandbox driver reads or writes these tables.

-- name: SandboxInsertPayment :exec
INSERT INTO sandbox_psp.payments (ref, merchant_order, amount_minor, currency, description, return_url)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (merchant_order) DO NOTHING;

-- name: SandboxGetPayment :one
SELECT * FROM sandbox_psp.payments WHERE ref = $1;

-- name: SandboxGetPaymentByMerchantOrder :one
SELECT * FROM sandbox_psp.payments WHERE merchant_order = $1;

-- name: SandboxLockPayment :one
SELECT * FROM sandbox_psp.payments WHERE ref = $1 FOR UPDATE;

-- name: SandboxSetPaymentState :one
UPDATE sandbox_psp.payments
SET status = @status, refunded_minor = @refunded_minor, settle_after = sqlc.narg('settle_after'),
    updated_at = @updated_at
WHERE ref = @ref
RETURNING *;

-- name: SandboxInsertEvent :execrows
INSERT INTO sandbox_psp.events (id, payment_ref, type, payload, created_at, deliver_after)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (id) DO NOTHING;

-- name: SandboxGetEvent :one
SELECT * FROM sandbox_psp.events WHERE id = $1;

-- name: SandboxGetEventBody :one
-- The event exactly as it is sent: the stored document as text.
SELECT payload::text FROM sandbox_psp.events WHERE id = $1;

-- name: SandboxMarkEventDelivered :exec
UPDATE sandbox_psp.events
SET deliveries = deliveries + 1, delivered_at = coalesce(delivered_at, now()), last_error = NULL
WHERE id = $1;

-- name: SandboxMarkEventFailed :exec
UPDATE sandbox_psp.events
SET deliveries = deliveries + 1, last_error = $2
WHERE id = $1;
