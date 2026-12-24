-- Starting, closing and cancelling (docs/ARCHITECTURE.md section 5.3). Every one of
-- these runs under the auction row lock and re-reads the database clock.

-- name: LimitLockWait :exec
-- How long the rest of this transaction waits for any one lock, in milliseconds.
SELECT set_config('lock_timeout', sqlc.arg(milliseconds)::bigint::text, true);

-- name: ListAuctionsDueToStart :many
-- One batch, in order, after the last one of the batch before.
SELECT id, starts_at FROM auctions
WHERE status = 'scheduled' AND starts_at <= clock_timestamp() AND ends_at > clock_timestamp()
  AND (starts_at, id) > (sqlc.arg(after_time)::timestamptz, sqlc.arg(after_id)::uuid)
ORDER BY starts_at, id
LIMIT sqlc.arg(max_rows);

-- name: ListAuctionsDueToClose :many
-- Every auction whose deadline has passed and which has no outcome yet, however long
-- ago: this is also how overdue lots are recovered after a restart. One batch, in
-- order, after the last one of the batch before.
SELECT id, ends_at FROM auctions
WHERE status IN ('scheduled', 'live') AND ends_at <= clock_timestamp()
  AND (ends_at, id) > (sqlc.arg(after_time)::timestamptz, sqlc.arg(after_id)::uuid)
ORDER BY ends_at, id
LIMIT sqlc.arg(max_rows);

-- name: LockAuctionForClose :one
-- The closing and cancelling transactions read the reserve: whether the highest bid
-- bought the car depends on it.
SELECT id, lot_number, slug, listing_id, status, seller_user_id, currency, reserve_minor,
       starts_at, ends_at, current_bid_minor, current_bid_id, leader_user_id, bid_count, version, published_at
FROM auctions
WHERE id = $1
FOR UPDATE;

-- name: HoldParties :exec
-- The accounts a closing transaction will refer to, in the order everybody locks
-- more than one account in. The foreign keys of the outcome and the settlement
-- would take the same locks in an order of their own.
SELECT id FROM users WHERE id = ANY(sqlc.arg(user_ids)::uuid[]) ORDER BY id FOR KEY SHARE;

-- name: StartAuction :exec
UPDATE auctions SET status = 'live', version = version + 1 WHERE id = $1 AND status = 'scheduled';

-- name: InsertOutcome :one
-- Exactly one per auction (the primary key). The trigger refuses any result that
-- does not follow from the bid ledger.
INSERT INTO auction_outcomes (auction_id, result, winning_bid_id, winner_user_id, final_amount_minor, decided_by)
VALUES (sqlc.arg(auction_id), sqlc.arg(result), sqlc.narg(winning_bid_id), sqlc.narg(winner_user_id),
        sqlc.narg(final_amount_minor), sqlc.arg(decided_by))
RETURNING decided_at;

-- name: CloseAuction :exec
UPDATE auctions SET status = 'closed', closed_at = sqlc.arg(closed_at), version = version + 1
WHERE id = sqlc.arg(id);

-- name: CompleteListing :exec
-- One of the three lifecycle columns of listings this domain writes.
UPDATE listings SET status = 'completed' WHERE id = $1 AND status = 'in_auction';

-- name: CancelPublishedAuction :exec
UPDATE auctions
SET status = 'cancelled', cancelled_at = sqlc.arg(cancelled_at), cancel_reason = sqlc.arg(cancel_reason),
    cancel_approval_id = sqlc.narg(cancel_approval_id), version = version + 1
WHERE id = sqlc.arg(id);

-- name: CancelDraftAuction :exec
-- A draft was never public, so its version does not move.
UPDATE auctions
SET status = 'cancelled', cancelled_at = sqlc.arg(cancelled_at), cancel_reason = sqlc.arg(cancel_reason)
WHERE id = sqlc.arg(id) AND status = 'draft';

-- name: CancelListing :exec
UPDATE listings SET status = 'cancelled', closed_reason = sqlc.arg(closed_reason)
WHERE id = sqlc.arg(id) AND status IN ('approved', 'in_auction');

-- name: ListAuctionBidders :many
SELECT user_id, alias_no FROM auction_bidders WHERE auction_id = $1 ORDER BY alias_no;

-- name: ListAuctionWatchers :many
SELECT user_id FROM watchlist WHERE auction_id = $1;

-- name: GetLotNaming :one
-- What names a lot in a notification. It reads the listing directly because a draft
-- is not in the public views.
SELECT a.lot_number, a.slug, l.model_year, l.make, l.model, l.trim
FROM auctions a
JOIN listings l ON l.id = a.listing_id
WHERE a.id = $1;

-- name: GetListingForDraft :one
-- Locked so that two managers cannot draft the same listing at once and so that the
-- listing cannot change while it is being frozen.
SELECT l.id, l.seller_user_id, l.status, l.reserve_minor, l.frozen_at, l.model_year, l.make, l.model, l.trim, l.is_demo,
       EXISTS (SELECT 1 FROM auctions a WHERE a.listing_id = l.id)::boolean AS has_auction
FROM listings l
WHERE l.id = $1
FOR UPDATE OF l;

-- name: NextLotNumber :one
SELECT nextval('lot_number_seq')::integer AS lot_number;

-- name: InsertDraftAuction :one
INSERT INTO auctions (lot_number, slug, listing_id, seller_user_id, currency, opening_minor, increment_minor,
                      bid_unit_minor, reserve_minor, starts_at, scheduled_ends_at, ends_at,
                      extension_window_seconds, extension_seconds, is_demo, created_by)
VALUES (sqlc.arg(lot_number), sqlc.arg(slug), sqlc.arg(listing_id), sqlc.arg(seller_user_id), sqlc.arg(currency),
        sqlc.arg(opening_minor), sqlc.arg(increment_minor), sqlc.arg(bid_unit_minor), sqlc.narg(reserve_minor),
        sqlc.arg(starts_at), sqlc.arg(ends_at), sqlc.arg(ends_at),
        sqlc.arg(extension_window_seconds), sqlc.arg(extension_seconds), sqlc.arg(is_demo), sqlc.arg(created_by))
RETURNING id;

-- name: LockAuctionDraft :one
-- The terms of an auction as staff edit them, under the row lock.
SELECT id, listing_id, seller_user_id, status, currency, opening_minor, increment_minor, bid_unit_minor, reserve_minor,
       starts_at, scheduled_ends_at, ends_at, published_at, version, lot_number
FROM auctions
WHERE id = $1
FOR UPDATE;

-- name: UpdateDraftAuction :exec
UPDATE auctions
SET opening_minor = sqlc.arg(opening_minor), increment_minor = sqlc.arg(increment_minor),
    reserve_minor = sqlc.narg(reserve_minor), starts_at = sqlc.arg(starts_at),
    scheduled_ends_at = sqlc.arg(ends_at), ends_at = sqlc.arg(ends_at)
WHERE id = sqlc.arg(id) AND status = 'draft';

-- name: FreezeListing :execrows
-- Publication freezes the listing: from here on its material details cannot change.
UPDATE listings SET status = 'in_auction', frozen_at = sqlc.arg(frozen_at)
WHERE id = sqlc.arg(id) AND status = 'approved' AND frozen_at IS NULL;

-- name: PublishAuction :exec
UPDATE auctions
SET status = 'scheduled', published_at = sqlc.arg(published_at), published_by = sqlc.arg(published_by),
    fee_schedule_id = sqlc.arg(fee_schedule_id), terms_version_id = sqlc.arg(terms_version_id),
    version = version + 1
WHERE id = sqlc.arg(id) AND status = 'draft';

-- name: SetFeaturedRank :execrows
UPDATE auctions SET featured_rank = sqlc.narg(featured_rank) WHERE id = sqlc.arg(id);

-- name: GetPublicationFacts :one
SELECT l.status AS listing_status, l.frozen_at, l.reserve_minor AS listing_reserve_minor, sp.status AS seller_status
FROM listings l
LEFT JOIN seller_profiles sp ON sp.user_id = l.seller_user_id
WHERE l.id = $1;

-- name: ListListingPhotos :many
-- The listing's photographs that were really uploaded and not taken out again.
SELECT id, slot, status, redaction_status
FROM media_assets
WHERE listing_id = $1 AND purpose = 'listing_photo' AND status NOT IN ('pending_upload', 'rejected', 'removed')
ORDER BY sort_order, created_at, id;

-- name: GetPendingCancellation :one
SELECT id FROM dual_approvals
WHERE action = 'cancel_live_auction' AND target_id = $1 AND status = 'pending' AND expires_at > clock_timestamp();
