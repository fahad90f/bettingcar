-- name: GetSaleForOpening :one
-- What the closing transaction recorded about a lot, and what the statement and the
-- two documents need from the auction and its listing.
SELECT a.id AS auction_id, a.listing_id, a.seller_user_id, a.currency, a.fee_schedule_id,
       a.terms_version_id, a.is_demo,
       o.result, o.winning_bid_id, o.winner_user_id, o.final_amount_minor,
       l.vin_last6, l.seller_terms_version_id
FROM auctions a
JOIN auction_outcomes o ON o.auction_id = a.id
JOIN listings l ON l.id = a.listing_id
WHERE a.id = $1;

-- name: InsertSettlement :one
-- Opens the one settlement of an auction. A second call for the same auction
-- inserts nothing and returns no row.
INSERT INTO settlements (
  id, auction_id, listing_id, buyer_user_id, seller_user_id, winning_bid_id, fee_schedule_id, currency,
  hammer_minor, buyer_fee_minor, buyer_tax_minor, buyer_total_minor,
  seller_commission_minor, seller_fixed_fees_minor, seller_tax_minor, seller_net_minor,
  payment_due_at, created_at, updated_at)
VALUES (
  @id, @auction_id, @listing_id, @buyer_user_id, @seller_user_id, @winning_bid_id, @fee_schedule_id, @currency,
  @hammer_minor, @buyer_fee_minor, @buyer_tax_minor, @buyer_total_minor,
  @seller_commission_minor, @seller_fixed_fees_minor, @seller_tax_minor, @seller_net_minor,
  @payment_due_at, @created_at, @created_at)
ON CONFLICT (auction_id) DO NOTHING
RETURNING id;

-- name: InsertSettlementLine :exec
INSERT INTO settlement_lines (settlement_id, party, code, label, direction, amount_minor, detail, sort_order)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: ListSettlementLines :many
SELECT party, code, label, direction, amount_minor, detail, sort_order
FROM settlement_lines
WHERE settlement_id = $1
ORDER BY party, sort_order;

-- name: NextInvoiceNumber :one
SELECT nextval('invoice_number_seq')::bigint;

-- name: InsertInvoice :exec
INSERT INTO invoices (id, settlement_id, kind, number, issued_at, snapshot)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: ListInvoiceRefs :many
SELECT id, kind, number, issued_at
FROM invoices
WHERE settlement_id = $1
ORDER BY kind;

-- name: GetInvoiceForParty :one
-- The buyer reads the buyer invoice and the seller the seller statement. Anyone
-- else, the other party included, finds nothing.
SELECT i.snapshot
FROM invoices i
JOIN settlements s ON s.id = i.settlement_id
WHERE i.id = @id
  AND ((i.kind = 'buyer_invoice' AND s.buyer_user_id = @user_id)
    OR (i.kind = 'seller_statement' AND s.seller_user_id = @user_id));

-- name: GetSettlementByID :one
SELECT * FROM settlements WHERE id = $1;

-- name: LockSettlement :one
SELECT * FROM settlements WHERE id = $1 FOR UPDATE;

-- name: GetSettlementForParty :one
-- Ownership is part of the query: a settlement the caller is no party to does not
-- exist for them.
SELECT * FROM settlements
WHERE id = @id AND (buyer_user_id = @user_id OR seller_user_id = @user_id);

-- name: LockSettlementForParty :one
SELECT * FROM settlements
WHERE id = @id AND (buyer_user_id = @user_id OR seller_user_id = @user_id)
FOR UPDATE;

-- name: ListSettlementsForBuyer :many
SELECT * FROM settlements
WHERE buyer_user_id = $1
ORDER BY created_at DESC, id
LIMIT $2 OFFSET $3;

-- name: CountSettlementsForBuyer :one
SELECT count(*) FROM settlements WHERE buyer_user_id = $1;

-- name: ListSettlementsForSeller :many
SELECT * FROM settlements
WHERE seller_user_id = $1
ORDER BY created_at DESC, id
LIMIT $2 OFFSET $3;

-- name: CountSettlementsForSeller :one
SELECT count(*) FROM settlements WHERE seller_user_id = $1;

-- name: GetParty :one
-- An account as one side of a sale: the names it goes by and where it is.
SELECT u.id, u.display_name, u.email, u.phone_e164, u.legal_name, u.city,
       bp.legal_name AS bidder_legal_name, bp.city AS bidder_city,
       sp.legal_name AS seller_legal_name, sp.business_name AS seller_business_name,
       sp.city AS seller_city, sp.seller_type
FROM users u
LEFT JOIN bidder_profiles bp ON bp.user_id = u.id
LEFT JOIN seller_profiles sp ON sp.user_id = u.id
WHERE u.id = $1;

-- name: GetListingPickupAddress :one
SELECT pickup_address_private FROM listings WHERE id = $1;

-- name: GetActivePayoutDestination :one
SELECT id, bank_name, account_title, iban_last4, status
FROM payout_destinations
WHERE seller_user_id = $1 AND status = 'active';

-- name: GetPayoutDestination :one
SELECT id, bank_name, account_title, iban_last4, status
FROM payout_destinations
WHERE id = $1;

-- name: GetStaffRef :one
SELECT id, display_name FROM users WHERE id = $1;

-- name: ListUserRefs :many
SELECT id, display_name, email FROM users WHERE id = ANY(@ids::uuid[]);

-- name: SetSettlementPaymentPending :exec
-- An order is open with the provider. Nothing has been paid.
UPDATE settlements SET status = 'payment_pending'
WHERE id = $1 AND status = 'awaiting_payment';

-- name: SetSettlementHoldReturn :exec
-- While a settlement is on hold, payment events move the status it will return to.
UPDATE settlements SET status_before_hold = $2 WHERE id = $1;

-- name: SetSettlementStatus :exec
UPDATE settlements SET status = $2 WHERE id = $1;

-- name: MarkSettlementPaid :exec
UPDATE settlements
SET paid_at = @paid_at,
    status = CASE WHEN status IN ('awaiting_payment', 'payment_pending') THEN 'paid' ELSE status END,
    status_before_hold = CASE WHEN status IN ('default_review', 'disputed') THEN 'paid' ELSE status_before_hold END
WHERE id = @id;

-- name: MarkSettlementRefunded :exec
-- The whole payment went back to the buyer, so there are no proceeds to pay out.
UPDATE settlements
SET status = 'refunded', status_before_hold = NULL,
    payout_status = CASE WHEN payout_status = 'released' THEN payout_status ELSE 'not_due' END
WHERE id = $1;

-- name: PutSettlementOnHold :exec
-- A hold remembers where the settlement was, once: a second hold on top of the
-- first keeps the original status to return to.
UPDATE settlements
SET status_before_hold = CASE WHEN status IN ('disputed', 'default_review') THEN status_before_hold ELSE status END,
    status = @hold
WHERE id = @id;

-- name: ReleaseSettlementHold :exec
UPDATE settlements
SET status = @status, status_before_hold = @status_before_hold
WHERE id = @id;

-- name: CancelSettlement :exec
-- A sale that was undone owes the seller nothing.
UPDATE settlements
SET status = 'cancelled', status_before_hold = NULL, cancel_reason = @cancel_reason,
    payout_status = CASE WHEN payout_status = 'released' THEN payout_status ELSE 'not_due' END
WHERE id = @id;

-- name: SetSettlementPaymentDue :exec
UPDATE settlements SET payment_due_at = $2 WHERE id = $1;

-- name: RecordHandoverConfirmation :exec
-- The settlement keeps when each party confirmed the handover as a whole.
UPDATE settlements
SET buyer_confirmed_at = coalesce(buyer_confirmed_at, sqlc.narg('buyer_confirmed_at')),
    seller_confirmed_at = coalesce(seller_confirmed_at, sqlc.narg('seller_confirmed_at'))
WHERE id = @id;

-- name: CompleteSettlement :exec
-- Both parties confirmed. Proceeds above zero become due unless staff are holding
-- them.
UPDATE settlements
SET status = 'completed', completed_at = @completed_at,
    payout_status = CASE WHEN payout_status = 'not_due' AND seller_net_minor > 0 THEN 'due' ELSE payout_status END
WHERE id = @id;

-- name: AwaitRefundsInFlight :exec
-- Waits until no refund of the settlement is being carried out by the provider, and
-- keeps a new one from starting until this transaction ends. Taken before the
-- settlement row, which a refund locks while it holds its own side of this lock.
SELECT pg_advisory_xact_lock(hashtextextended('alder/settlement/refund/' || (@settlement_id::uuid)::text, 0));

-- name: HoldReleaseDuringRefund :exec
-- The refund's side: held by the session, not a transaction, because the provider
-- is asked while no transaction is open. Refunds do not exclude each other; the
-- provider decides between them.
SELECT pg_advisory_lock_shared(hashtextextended('alder/settlement/refund/' || (@settlement_id::uuid)::text, 0));

-- name: HoldSettlementPayout :exec
UPDATE settlements SET payout_status = 'held' WHERE id = $1;

-- name: ReleaseSettlementPayout :exec
UPDATE settlements
SET payout_status = 'released', payout_destination_id = @destination_id, payout_reference = @reference,
    payout_released_at = @released_at, payout_released_by = @released_by
WHERE id = @id;

-- name: ListOverdueSettlementIDs :many
-- Unpaid settlements whose deadline has passed, by the database clock.
SELECT id FROM settlements
WHERE status IN ('awaiting_payment', 'payment_pending') AND payment_due_at <= clock_timestamp()
ORDER BY payment_due_at
LIMIT $1;

-- name: ListSettlementsDueWithin :many
-- Unpaid settlements whose deadline is ahead of now and no further away than the
-- given number of seconds.
SELECT id, auction_id, buyer_user_id, currency, buyer_total_minor, payment_due_at
FROM settlements
WHERE status IN ('awaiting_payment', 'payment_pending')
  AND payment_due_at > clock_timestamp()
  AND payment_due_at <= clock_timestamp() + make_interval(secs => @within_seconds::double precision)
ORDER BY payment_due_at
LIMIT @max_rows;
