-- The bid transaction (docs/ARCHITECTURE.md section 5.2), in the order it runs.

-- name: LockIdempotencyKey :exec
-- Two requests that carry the same key for the same account must not be decided at
-- the same time, whichever auctions they name. The lock is held until the
-- transaction ends, so the second request finds the first one's stored outcome.
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(user_id)::uuid::text || ':' || sqlc.arg(idempotency_key)::text, 0));

-- name: GetBidCommand :one
-- The stored outcome of a confirmed bid action, by the account's own key.
SELECT id, auction_id, request_hash, quote_id, amount_minor, status, rejection_code, http_status,
       response::text AS response, bid_id, decided_at, auction_version
FROM bid_commands
WHERE user_id = $1 AND idempotency_key = $2;

-- name: LockAuction :one
-- Take the auction row lock. Everything decided afterwards, including the time, is
-- read under it. The reserve is deliberately not selected: no bid decision needs it.
SELECT id, lot_number, slug, listing_id, status, seller_user_id, currency, opening_minor, increment_minor, bid_unit_minor,
       starts_at, ends_at, extension_window_seconds, extension_seconds, extension_count,
       current_bid_minor, current_bid_id, leader_user_id, bid_count, version,
       fee_schedule_id, terms_version_id, published_at
FROM auctions
WHERE id = $1
FOR UPDATE;

-- name: HoldBidder :one
-- Hold the bidder's account and approval as they are until the bid is decided. A
-- suspension that is being committed is waited for; one that comes later waits for
-- the bid.
WITH account AS MATERIALIZED (
  SELECT id FROM users WHERE id = sqlc.arg(user_id) FOR SHARE
), approval AS MATERIALIZED (
  SELECT user_id FROM bidder_profiles WHERE user_id = sqlc.arg(user_id) FOR SHARE
)
SELECT ((SELECT count(*) FROM account) + (SELECT count(*) FROM approval))::bigint AS held;

-- name: GetAuction :one
-- The same columns without the lock, for a quote and for the caller's standing: both
-- describe a moment and decide nothing.
SELECT id, lot_number, slug, listing_id, status, seller_user_id, currency, opening_minor, increment_minor, bid_unit_minor,
       starts_at, ends_at, extension_window_seconds, extension_seconds, extension_count,
       current_bid_minor, current_bid_id, leader_user_id, bid_count, version,
       fee_schedule_id, terms_version_id, published_at
FROM auctions
WHERE id = $1;

-- name: GetBidderFacts :one
-- What decides whether an account may bid on a lot, read at decision time.
SELECT u.status,
       (u.email_verified_at IS NOT NULL)::boolean AS email_verified,
       (u.phone_verified_at IS NOT NULL)::boolean AS phone_verified,
       u.created_at,
       bp.status AS bidder_status,
       bp.bid_limit_minor,
       EXISTS (SELECT 1 FROM staff_roles s WHERE s.user_id = u.id)::boolean AS is_staff,
       EXISTS (SELECT 1 FROM seller_team_members t
               WHERE t.seller_user_id = sqlc.arg(seller_user_id) AND t.member_user_id = u.id)::boolean AS on_seller_team,
       ta.accepted_at AS terms_accepted_at
FROM users u
LEFT JOIN bidder_profiles bp ON bp.user_id = u.id
LEFT JOIN terms_acceptances ta ON ta.user_id = u.id AND ta.terms_version_id = sqlc.narg(terms_version_id)
WHERE u.id = sqlc.arg(user_id);

-- name: GetBidQuote :one
SELECT id, auction_id, user_id, amount_minor, currency, buyer_fee_minor, buyer_tax_minor, total_minor, breakdown,
       fee_schedule_id, terms_version_id, auction_version, min_required_minor, issued_at, expires_at, consumed_at
FROM bid_quotes
WHERE id = $1;

-- name: InsertBidQuote :one
INSERT INTO bid_quotes (auction_id, user_id, amount_minor, currency, buyer_fee_minor, buyer_tax_minor, total_minor,
                        breakdown, fee_schedule_id, terms_version_id, auction_version, min_required_minor,
                        issued_at, expires_at)
VALUES (sqlc.arg(auction_id), sqlc.arg(user_id), sqlc.arg(amount_minor), sqlc.arg(currency), sqlc.arg(buyer_fee_minor),
        sqlc.arg(buyer_tax_minor), sqlc.arg(total_minor), sqlc.arg(breakdown), sqlc.arg(fee_schedule_id),
        sqlc.arg(terms_version_id), sqlc.arg(auction_version), sqlc.arg(min_required_minor),
        sqlc.arg(issued_at), sqlc.arg(expires_at))
RETURNING id;

-- name: RecordTermsAcceptance :exec
-- Who accepted which version, when and from where. Acceptances are append-only, so
-- a version accepted once stays accepted.
INSERT INTO terms_acceptances (user_id, terms_version_id, accepted_at, ip, user_agent)
VALUES (sqlc.arg(user_id), sqlc.arg(terms_version_id), sqlc.arg(accepted_at), sqlc.narg(ip), sqlc.narg(user_agent))
ON CONFLICT (user_id, terms_version_id) DO NOTHING;

-- name: RegisterBidder :one
-- The bidder's alias in this auction, given at their first accepted bid. It runs
-- under the auction row lock, which is what makes the numbering gap-free.
WITH registered AS (
  INSERT INTO auction_bidders (auction_id, user_id, alias_no)
  SELECT sqlc.arg(auction_id)::uuid, sqlc.arg(user_id)::uuid, coalesce(max(ab.alias_no), 0) + 1
  FROM auction_bidders ab
  WHERE ab.auction_id = sqlc.arg(auction_id)::uuid
  ON CONFLICT (auction_id, user_id) DO NOTHING
  RETURNING alias_no
)
SELECT alias_no FROM registered
UNION ALL
SELECT ab.alias_no FROM auction_bidders ab
WHERE ab.auction_id = sqlc.arg(auction_id)::uuid AND ab.user_id = sqlc.arg(user_id)::uuid
LIMIT 1;

-- name: InsertBid :one
INSERT INTO bids (auction_id, bidder_user_id, alias_no, seq, amount_minor, currency, accepted_at,
                  ends_at_before, ends_at_after, terms_version_id, quote_id, ip_hash, user_agent_hash)
VALUES (sqlc.arg(auction_id), sqlc.arg(bidder_user_id), sqlc.arg(alias_no), sqlc.arg(seq), sqlc.arg(amount_minor),
        sqlc.arg(currency), sqlc.arg(accepted_at), sqlc.arg(ends_at_before), sqlc.arg(ends_at_after),
        sqlc.arg(terms_version_id), sqlc.arg(quote_id), sqlc.narg(ip_hash), sqlc.narg(user_agent_hash))
RETURNING id;

-- name: ApplyBid :exec
-- The auction row follows the bid just appended: leader, price, count, version and
-- deadline move together, and the trigger checks each against that bid.
UPDATE auctions
SET current_bid_minor = sqlc.arg(current_bid_minor),
    current_bid_id    = sqlc.arg(current_bid_id),
    leader_user_id    = sqlc.arg(leader_user_id),
    bid_count         = sqlc.arg(bid_count),
    version           = sqlc.arg(version),
    status            = 'live',
    ends_at           = sqlc.arg(ends_at),
    extension_count   = sqlc.arg(extension_count)
WHERE id = sqlc.arg(id);

-- name: ConsumeBidQuote :exec
UPDATE bid_quotes SET consumed_at = sqlc.arg(consumed_at) WHERE id = sqlc.arg(id) AND consumed_at IS NULL;

-- name: InsertBidCommand :one
-- The outcome of one confirmed action. The body comes back as the database stores
-- it, and that text is what the first answer and every replay send.
INSERT INTO bid_commands (user_id, idempotency_key, auction_id, request_hash, quote_id, amount_minor, status,
                          rejection_code, http_status, response, bid_id, decided_at, auction_version)
VALUES (sqlc.arg(user_id), sqlc.arg(idempotency_key), sqlc.arg(auction_id), sqlc.arg(request_hash), sqlc.narg(quote_id),
        sqlc.arg(amount_minor), sqlc.arg(status), sqlc.narg(rejection_code), sqlc.arg(http_status),
        sqlc.arg(response), sqlc.narg(bid_id), sqlc.arg(decided_at), sqlc.arg(auction_version))
RETURNING response::text AS response;

-- name: InsertAuctionEvent :exec
-- One row per auction version: the durable log the event streams replay from.
INSERT INTO auction_events (auction_id, version, type, payload)
VALUES ($1, $2, $3, $4);

-- name: NotifyAuctionEvent :exec
-- Delivered to listeners when the transaction commits, never before.
SELECT pg_notify('auction_events', sqlc.arg(payload)::text);

-- name: NotifyUserEvent :exec
SELECT pg_notify('user_events', sqlc.arg(payload)::text);

-- name: GetMyStanding :one
-- The caller's own part in one auction. Zero stands for "none" in alias_no and
-- highest_minor.
SELECT
  coalesce((SELECT ab.alias_no FROM auction_bidders ab
            WHERE ab.auction_id = sqlc.arg(auction_id) AND ab.user_id = sqlc.arg(user_id)), 0)::integer AS alias_no,
  (SELECT count(*) FROM bids b
   WHERE b.auction_id = sqlc.arg(auction_id) AND b.bidder_user_id = sqlc.arg(user_id))::bigint AS bid_count,
  coalesce((SELECT max(b.amount_minor) FROM bids b
            WHERE b.auction_id = sqlc.arg(auction_id) AND b.bidder_user_id = sqlc.arg(user_id)), 0)::bigint AS highest_minor,
  EXISTS (SELECT 1 FROM watchlist w
          WHERE w.auction_id = sqlc.arg(auction_id) AND w.user_id = sqlc.arg(user_id))::boolean AS watching;

-- name: ListAuctionEventsAfter :many
-- Committed changes after a version, oldest first: what a reconnecting stream missed.
SELECT version, type, payload::text AS payload
FROM auction_events
WHERE auction_id = sqlc.arg(auction_id) AND version > sqlc.arg(after_version)
ORDER BY version
LIMIT sqlc.arg(max_rows);

-- name: GetAuctionEvent :one
SELECT version, type, payload::text AS payload
FROM auction_events
WHERE auction_id = $1 AND version = $2;

-- name: ListAuctionVersions :many
-- The fallback poll: the current version of each auction somebody is following.
SELECT id, version FROM auctions WHERE id = ANY(sqlc.arg(auction_ids)::uuid[]);
