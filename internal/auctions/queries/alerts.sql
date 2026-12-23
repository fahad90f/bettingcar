-- Alerts: saved searches that match a newly published lot, and reminders to the
-- people who watch a lot.

-- name: GetLotForAlerts :one
-- The facts a notice about a lot carries, and the seller, who is not told about
-- their own lot matching their own search.
SELECT pa.auction_id, pa.lot_number, pa.slug, pa.phase, pa.currency, pa.starts_at, pa.ends_at,
       pa.current_bid_minor, a.seller_user_id
FROM public_auctions pa
JOIN auctions a ON a.id = pa.auction_id
WHERE pa.auction_id = $1;

-- name: ListAlertingSavedSearches :many
-- Saved searches that ask to be told about new lots, in batches by id. A search
-- whose owner can no longer sign in is skipped.
SELECT s.id, s.user_id, s.name, s.params, s.notify_in_app, s.notify_email
FROM saved_searches s
JOIN users u ON u.id = s.user_id
WHERE (s.notify_in_app OR s.notify_email)
  AND u.status = 'active'
  AND s.id > sqlc.arg(after_id)
ORDER BY s.id
LIMIT sqlc.arg(batch_size);

-- name: MarkSavedSearchNotified :exec
UPDATE saved_searches SET last_notified_at = clock_timestamp() WHERE id = $1;

-- name: ListWatchedLotsEndingWithin :many
-- Open lots somebody watches whose deadline is at most the given number of seconds
-- away.
SELECT pa.auction_id
FROM public_auctions pa
WHERE pa.phase = 'live'
  AND pa.ends_at <= now() + make_interval(secs => sqlc.arg(seconds)::integer)
  AND EXISTS (SELECT 1 FROM watchlist w WHERE w.auction_id = pa.auction_id)
ORDER BY pa.ends_at, pa.lot_number;

-- name: ListWatchedLotsStartingWithin :many
-- Published lots somebody watches whose bidding opens within the given number of
-- seconds.
SELECT pa.auction_id
FROM public_auctions pa
WHERE pa.phase = 'upcoming'
  AND pa.starts_at <= now() + make_interval(secs => sqlc.arg(seconds)::integer)
  AND EXISTS (SELECT 1 FROM watchlist w WHERE w.auction_id = pa.auction_id)
ORDER BY pa.starts_at, pa.lot_number;

-- name: ListWatchers :many
-- The accounts that watch a lot and can still sign in.
SELECT w.user_id
FROM watchlist w
JOIN users u ON u.id = w.user_id
WHERE w.auction_id = $1 AND u.status = 'active'
ORDER BY w.created_at, w.user_id;
