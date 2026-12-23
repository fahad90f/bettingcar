-- name: LockAuction :one
-- Step 1 of every bid and closing transaction: take the auction row lock. Everything
-- decided afterwards, including the time, is read under it.
SELECT id, status, seller_user_id, currency, opening_minor, increment_minor, bid_unit_minor,
       starts_at, ends_at, extension_window_seconds, extension_seconds, extension_count,
       current_bid_minor, current_bid_id, leader_user_id, bid_count, version,
       fee_schedule_id, terms_version_id
FROM auctions
WHERE id = $1
FOR UPDATE;
