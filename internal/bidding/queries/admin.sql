-- Staff views of auctions. These read the tables themselves, reserve included: the
-- handlers decide, per permission, what of it leaves the server.

-- name: SearchAdminAuctionIDs :many
-- Newest lot first. lot_number matches a query that names a lot ("24", "024",
-- "Lot 24"); search matches make, model and trim.
SELECT a.id
FROM auctions a
JOIN listings l ON l.id = a.listing_id
WHERE (sqlc.narg(status)::text IS NULL OR a.status = sqlc.narg(status)::text)
  AND (sqlc.narg(search)::text IS NULL
       OR a.lot_number = sqlc.narg(lot_number)::integer
       OR lower(coalesce(l.make, '') || ' ' || coalesce(l.model, '') || ' ' || coalesce(l.trim, ''))
          LIKE sqlc.narg(search)::text ESCAPE '\')
ORDER BY a.lot_number DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountAdminAuctions :one
SELECT count(*)
FROM auctions a
JOIN listings l ON l.id = a.listing_id
WHERE (sqlc.narg(status)::text IS NULL OR a.status = sqlc.narg(status)::text)
  AND (sqlc.narg(search)::text IS NULL
       OR a.lot_number = sqlc.narg(lot_number)::integer
       OR lower(coalesce(l.make, '') || ' ' || coalesce(l.model, '') || ' ' || coalesce(l.trim, ''))
          LIKE sqlc.narg(search)::text ESCAPE '\');

-- name: ListAdminAuctionRows :many
SELECT a.id, a.lot_number, a.slug, a.listing_id, a.seller_user_id, a.status, a.currency,
       a.opening_minor, a.increment_minor, a.bid_unit_minor, a.reserve_minor,
       a.starts_at, a.ends_at, a.scheduled_ends_at,
       a.extension_window_seconds, a.extension_seconds, a.extension_count,
       a.fee_schedule_id, a.terms_version_id, a.published_at, a.published_by,
       a.current_bid_minor, a.bid_count, a.version,
       a.closed_at, a.cancelled_at, a.cancel_reason, a.cancel_approval_id,
       a.featured_rank, a.is_demo, a.created_by, a.created_at, a.updated_at,
       l.model_year, l.make, l.model, l.trim,
       u.display_name AS seller_display_name, u.email::text AS seller_email,
       o.result, o.final_amount_minor, o.winning_bid_id, o.winner_user_id,
       o.decided_at AS outcome_decided_at, o.decided_by AS outcome_decided_by,
       wb.alias_no AS winner_alias_no,
       s.id AS settlement_id,
       pc.id AS pending_approval_id,
       (SELECT count(*) FROM bidding_flags f WHERE f.auction_id = a.id AND f.status = 'open')::bigint AS open_flags,
       clock_timestamp()::timestamptz AS server_time
FROM auctions a
JOIN listings l ON l.id = a.listing_id
JOIN users u ON u.id = a.seller_user_id
LEFT JOIN auction_outcomes o ON o.auction_id = a.id
LEFT JOIN bids wb ON wb.id = o.winning_bid_id
LEFT JOIN settlements s ON s.auction_id = a.id
LEFT JOIN dual_approvals pc ON pc.action = 'cancel_live_auction' AND pc.target_id = a.id
                           AND pc.status = 'pending' AND pc.expires_at > clock_timestamp()
WHERE a.id = ANY(sqlc.arg(auction_ids)::uuid[]);

-- name: ListAdminBids :many
-- The whole ledger of one auction, oldest first.
SELECT id, seq, alias_no, amount_minor, accepted_at, extended, ends_at_before, ends_at_after
FROM bids
WHERE auction_id = $1
ORDER BY seq;

-- name: ListAdminBidders :many
-- The only place an alias is connected to an account.
SELECT ab.alias_no, ab.user_id, u.display_name, u.email::text AS email,
       count(b.id)::bigint AS bid_count,
       coalesce(max(b.amount_minor), 0)::bigint AS highest_minor
FROM auction_bidders ab
JOIN users u ON u.id = ab.user_id
LEFT JOIN bids b ON b.auction_id = ab.auction_id AND b.bidder_user_id = ab.user_id
WHERE ab.auction_id = $1
GROUP BY ab.alias_no, ab.user_id, u.display_name, u.email
ORDER BY ab.alias_no;

-- name: ListAdminAuctionEvents :many
SELECT version, type, occurred_at FROM auction_events WHERE auction_id = $1 ORDER BY version;

-- name: ListUserRefs :many
SELECT id, display_name, email::text AS email FROM users WHERE id = ANY(sqlc.arg(user_ids)::uuid[]);

-- name: ListAuctionRefs :many
SELECT a.id, a.lot_number, a.slug, a.status, l.model_year, l.make, l.model, l.trim
FROM auctions a
JOIN listings l ON l.id = a.listing_id
WHERE a.id = ANY(sqlc.arg(auction_ids)::uuid[]);

-- name: ListCaseRefs :many
SELECT id, case_number, type, status FROM cases WHERE id = ANY(sqlc.arg(case_ids)::uuid[]);

-- name: GetStaffRoles :many
SELECT role FROM staff_roles WHERE user_id = $1 ORDER BY role;

-- name: HasStakeInAuction :one
-- Whether any of these members of staff sells the lot, acts for its seller or has
-- bid on it.
SELECT EXISTS (
  SELECT 1 FROM auctions a
  WHERE a.id = sqlc.arg(auction_id)
    AND (a.seller_user_id = ANY(sqlc.arg(staff)::uuid[])
         OR EXISTS (SELECT 1 FROM seller_team_members t
                    WHERE t.seller_user_id = a.seller_user_id AND t.member_user_id = ANY(sqlc.arg(staff)::uuid[]))
         OR EXISTS (SELECT 1 FROM bids b
                    WHERE b.auction_id = a.id AND b.bidder_user_id = ANY(sqlc.arg(staff)::uuid[]))));
