-- The caller's own bids and the counts of the account home. Everything is counted
-- from the bid ledger and the auctions it belongs to, for the caller alone.

-- name: ListMyBidAuctions :many
-- One row per auction the caller has an accepted bid in. Open auctions come first,
-- soonest deadline first; then ended ones, most recently ended first.
WITH mine AS (
  SELECT b.auction_id,
         max(b.amount_minor)::bigint AS highest_minor,
         count(*)::bigint AS bid_count,
         max(b.accepted_at)::timestamptz AS last_bid_at,
         min(b.alias_no)::integer AS alias_no
  FROM bids b
  WHERE b.bidder_user_id = sqlc.arg(user_id)
  GROUP BY b.auction_id
)
SELECT m.auction_id, m.highest_minor, m.bid_count, m.last_bid_at, m.alias_no,
       a.status, a.currency,
       (a.leader_user_id IS NOT DISTINCT FROM sqlc.arg(user_id))::boolean AS leading,
       o.result,
       (o.winner_user_id IS NOT DISTINCT FROM sqlc.arg(user_id))::boolean AS won,
       s.id AS settlement_id
FROM mine m
JOIN auctions a ON a.id = m.auction_id
LEFT JOIN auction_outcomes o ON o.auction_id = a.id
LEFT JOIN settlements s ON s.auction_id = a.id AND s.buyer_user_id = sqlc.arg(user_id)
WHERE (sqlc.narg(active)::boolean IS NULL OR (a.status IN ('scheduled', 'live')) = sqlc.narg(active)::boolean)
ORDER BY (a.status IN ('scheduled', 'live')) DESC,
         CASE WHEN a.status IN ('scheduled', 'live') THEN a.ends_at END ASC,
         coalesce(a.closed_at, a.cancelled_at) DESC,
         a.id
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountMyBidAuctions :one
SELECT count(DISTINCT b.auction_id)
FROM bids b
JOIN auctions a ON a.id = b.auction_id
WHERE b.bidder_user_id = sqlc.arg(user_id)
  AND (sqlc.narg(active)::boolean IS NULL OR (a.status IN ('scheduled', 'live')) = sqlc.narg(active)::boolean);

-- name: GetAccountOverview :one
-- leading and outbid partition the open auctions the caller has bid on, so their sum
-- is the length of the active list.
SELECT
  (SELECT count(*) FROM auctions a
   WHERE a.status IN ('scheduled', 'live') AND a.leader_user_id = sqlc.arg(user_id))::bigint AS leading,
  (SELECT count(DISTINCT b.auction_id) FROM bids b
   JOIN auctions a ON a.id = b.auction_id
   WHERE b.bidder_user_id = sqlc.arg(user_id) AND a.status IN ('scheduled', 'live')
     AND a.leader_user_id IS DISTINCT FROM sqlc.arg(user_id))::bigint AS outbid,
  (SELECT count(*) FROM settlements s
   WHERE s.buyer_user_id = sqlc.arg(user_id) AND s.status IN ('awaiting_payment', 'payment_pending'))::bigint AS wins_awaiting_payment,
  (SELECT count(*) FROM watchlist w
   JOIN public_auctions pa ON pa.auction_id = w.auction_id
   WHERE w.user_id = sqlc.arg(user_id))::bigint AS watchlist,
  (SELECT count(*) FROM notifications n
   WHERE n.user_id = sqlc.arg(user_id) AND n.read_at IS NULL)::bigint AS unread_notifications,
  clock_timestamp()::timestamptz AS server_time;
