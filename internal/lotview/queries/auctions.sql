-- name: ListAuctionStates :many
-- The public state of the given auctions, each with its highest bid. It reads the
-- views public_auctions and public_bids, never the tables behind them: the views are
-- where the reserve value and the bidders' identities are left out. The clock is
-- sampled once, so every row of one call carries the same server_time.
WITH clock AS MATERIALIZED (SELECT clock_timestamp() AS server_time)
SELECT
  pa.auction_id, pa.lot_number, pa.version, pa.status, pa.phase, pa.currency,
  pa.opening_minor, pa.current_bid_minor, pa.bid_count, pa.min_next_bid_minor,
  pa.increment_minor, pa.bid_unit_minor, pa.reserve_status,
  pa.starts_at, pa.ends_at, pa.scheduled_ends_at,
  pa.extension_count, pa.extension_window_seconds, pa.extension_seconds,
  pa.leader_alias_no, pa.result, pa.final_amount_minor, pa.closed_at, pa.cancelled_at,
  lb.seq AS last_bid_seq,
  lb.alias_no AS last_bid_alias_no,
  lb.amount_minor AS last_bid_amount_minor,
  lb.accepted_at AS last_bid_accepted_at,
  COALESCE(lb.extended, false)::boolean AS last_bid_extended,
  clock.server_time::timestamptz AS server_time
FROM public_auctions pa
CROSS JOIN clock
LEFT JOIN public_bids lb ON lb.auction_id = pa.auction_id AND lb.seq = pa.bid_count
WHERE pa.auction_id = ANY(sqlc.arg(auction_ids)::uuid[]);

-- name: ListLotRefs :many
-- What names a lot: its number, its stored slug and the parts of the vehicle name.
SELECT pa.auction_id, pa.lot_number, pa.slug, pl.model_year, pl.make, pl.model, pl.trim
FROM public_auctions pa
JOIN public_listings pl ON pl.listing_id = pa.listing_id
WHERE pa.auction_id = ANY(sqlc.arg(auction_ids)::uuid[]);

-- name: ListLotCards :many
-- One row per public lot with what a catalogue card shows. watcher_id is NULL for a
-- visitor; the watching column then means nothing and the caller reports null.
SELECT
  pa.auction_id, pa.lot_number, pa.slug, pa.listing_id, pa.phase, pa.currency,
  pa.opening_minor, pa.current_bid_minor, pa.bid_count, pa.reserve_status,
  pa.starts_at, pa.ends_at, pa.scheduled_ends_at, pa.closed_at, pa.cancelled_at,
  pa.result, pa.final_amount_minor, pa.is_demo,
  pl.model_year, pl.make, pl.model, pl.trim, pl.pickup_city, pl.mileage_km,
  pl.transmission, pl.fuel_type, pl.body_type,
  (w.user_id IS NOT NULL)::boolean AS watching
FROM public_auctions pa
JOIN public_listings pl ON pl.listing_id = pa.listing_id
LEFT JOIN watchlist w ON w.auction_id = pa.auction_id AND w.user_id = sqlc.narg(watcher_id)::uuid
WHERE pa.auction_id = ANY(sqlc.arg(auction_ids)::uuid[]);

-- name: GetPublicLotByNumber :one
-- The fixed part of a published lot. A draft has no row in public_auctions.
SELECT pa.auction_id, pa.lot_number, pa.slug, pa.listing_id, pa.fee_schedule_id, pa.terms_version_id, pa.is_demo
FROM public_auctions pa
WHERE pa.lot_number = $1;

-- name: GetPublicLotByListing :one
-- The fixed part of the published lot of a listing, which has at most one auction.
SELECT pa.auction_id, pa.lot_number, pa.slug, pa.listing_id, pa.fee_schedule_id, pa.terms_version_id, pa.is_demo
FROM public_auctions pa
WHERE pa.listing_id = $1;

-- name: ListPublicBids :many
-- The bid history, newest first.
SELECT b.seq, b.alias_no, b.amount_minor, b.currency, b.accepted_at, b.extended
FROM public_bids b
WHERE b.auction_id = sqlc.arg(auction_id)
ORDER BY b.seq DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountPublicBids :one
-- The number of bids of a public auction. No row means the auction is not public.
SELECT (SELECT count(*) FROM public_bids b WHERE b.auction_id = pa.auction_id)::bigint AS total
FROM public_auctions pa
WHERE pa.auction_id = $1;

-- name: CountPublishedQuestions :one
-- Questions are public only once staff have published them.
SELECT count(*)
FROM lot_questions q
WHERE q.auction_id = $1 AND q.status = 'published';
