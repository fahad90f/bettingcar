-- Suspicious-bidding checks and the flags they raise. A flag is a prompt for a person
-- to look. Nothing here rejects a bid or changes an auction.

-- name: GetBidForAnalysis :one
SELECT b.id, b.auction_id, b.bidder_user_id, b.seq, b.accepted_at, b.ip_hash, b.user_agent_hash,
       a.seller_user_id, a.lot_number
FROM bids b
JOIN auctions a ON a.id = b.auction_id
WHERE b.id = $1;

-- name: ListBiddersSharingAddress :many
-- Other bidders on the lot whose bids came from the same network address, compared
-- through its keyed hash.
SELECT o.bidder_user_id, count(*)::bigint AS bids, min(o.accepted_at)::timestamptz AS first_at
FROM bids o
WHERE o.auction_id = sqlc.arg(auction_id)
  AND o.bidder_user_id <> sqlc.arg(bidder_user_id)
  AND o.ip_hash = sqlc.arg(ip_hash)
GROUP BY o.bidder_user_id
ORDER BY o.bidder_user_id;

-- name: ListBiddersSharingDevice :many
SELECT o.bidder_user_id, count(*)::bigint AS bids, min(o.accepted_at)::timestamptz AS first_at
FROM bids o
WHERE o.auction_id = sqlc.arg(auction_id)
  AND o.bidder_user_id <> sqlc.arg(bidder_user_id)
  AND o.user_agent_hash = sqlc.arg(user_agent_hash)
GROUP BY o.bidder_user_id
ORDER BY o.bidder_user_id;

-- name: CountAccountsWithDevice :one
-- How many accounts have recently bid with this device description. A description
-- many accounts share is a popular browser, not a shared device.
SELECT count(DISTINCT bidder_user_id)
FROM bids
WHERE user_agent_hash = sqlc.arg(user_agent_hash) AND accepted_at > sqlc.arg(since);

-- name: CountBidsFromOrigin :one
SELECT count(*)
FROM bids
WHERE auction_id = sqlc.arg(auction_id) AND bidder_user_id = sqlc.arg(bidder_user_id)
  AND (ip_hash = sqlc.narg(ip_hash) OR user_agent_hash = sqlc.narg(user_agent_hash));

-- name: ListSellerSideAccounts :many
-- The seller and the accounts on the seller's team.
SELECT sqlc.arg(seller_user_id)::uuid AS user_id
UNION
SELECT t.member_user_id FROM seller_team_members t WHERE t.seller_user_id = sqlc.arg(seller_user_id)::uuid;

-- name: ListSessionOrigins :many
-- Where the given accounts have recently signed in from. The addresses stay on the
-- server: they are hashed and compared, never stored in a flag.
SELECT DISTINCT s.user_id, host(s.ip)::text AS address, coalesce(s.user_agent, '')::text AS user_agent
FROM sessions s
WHERE s.user_id = ANY(sqlc.arg(user_ids)::uuid[])
  AND s.created_at > sqlc.arg(since)
  AND s.ip IS NOT NULL
ORDER BY s.user_id
LIMIT sqlc.arg(max_rows);

-- name: ListRecentBidders :many
-- The most recent bids of a lot, newest first.
SELECT bidder_user_id, accepted_at FROM bids WHERE auction_id = $1 ORDER BY seq DESC LIMIT $2;

-- name: ListNewAccountBids :many
-- Bids on the lot in a short window from accounts created recently.
SELECT b.bidder_user_id, count(*)::bigint AS bids
FROM bids b
JOIN users u ON u.id = b.bidder_user_id
WHERE b.auction_id = sqlc.arg(auction_id)
  AND b.accepted_at > sqlc.arg(window_start)
  AND b.accepted_at <= sqlc.arg(window_end)
  AND u.created_at > sqlc.arg(created_after)
GROUP BY b.bidder_user_id
ORDER BY b.bidder_user_id;

-- name: ListIdentityMatches :many
-- Accounts connected to the lot (its other bidders and its seller) that registered
-- the same national identity number as this bidder, compared by blind index.
SELECT other.user_id
FROM bidder_profiles me
JOIN bidder_profiles other ON other.national_id_hmac = me.national_id_hmac AND other.user_id <> me.user_id
WHERE me.user_id = sqlc.arg(bidder_user_id) AND me.national_id_hmac IS NOT NULL
  AND other.user_id IN (SELECT ab.user_id FROM auction_bidders ab WHERE ab.auction_id = sqlc.arg(auction_id))
UNION
SELECT sp.user_id
FROM bidder_profiles me
JOIN seller_profiles sp ON sp.national_id_hmac = me.national_id_hmac AND sp.user_id <> me.user_id
WHERE me.user_id = sqlc.arg(bidder_user_id) AND me.national_id_hmac IS NOT NULL
  AND sp.user_id = sqlc.arg(seller_user_id);

-- name: ListPayoutMatches :many
-- Accounts connected to the lot that are paid into the same bank account as this
-- bidder, compared by blind index.
SELECT DISTINCT other.seller_user_id AS user_id
FROM payout_destinations mine
JOIN payout_destinations other ON other.iban_hmac = mine.iban_hmac AND other.seller_user_id <> mine.seller_user_id
WHERE mine.seller_user_id = sqlc.arg(bidder_user_id)
  AND (other.seller_user_id = sqlc.arg(seller_user_id)
       OR other.seller_user_id IN (SELECT ab.user_id FROM auction_bidders ab WHERE ab.auction_id = sqlc.arg(auction_id)));

-- name: InsertBiddingFlag :one
-- The dedupe key makes a rule raise one flag per lot and set of accounts, however
-- many bids repeat the pattern. No row comes back when the flag already exists.
INSERT INTO bidding_flags (auction_id, rule_code, subject_user_ids, evidence, dedupe_key)
VALUES (sqlc.arg(auction_id), sqlc.arg(rule_code), sqlc.arg(subject_user_ids), sqlc.arg(evidence), sqlc.arg(dedupe_key))
ON CONFLICT (dedupe_key) DO NOTHING
RETURNING id;

-- name: AttachFlagToCase :exec
UPDATE bidding_flags SET case_id = sqlc.arg(case_id) WHERE id = sqlc.arg(id);

-- name: MarkCaseFlagsReviewed :execrows
UPDATE bidding_flags SET status = 'reviewed' WHERE case_id = $1 AND status = 'open';

-- name: ListCaseFlagSubjects :many
-- The accounts under review in a case: everyone its flags name.
SELECT DISTINCT unnest(f.subject_user_ids)::uuid AS user_id
FROM bidding_flags f
WHERE f.case_id = $1;

-- name: ListBiddingFlags :many
SELECT f.id, f.auction_id, f.rule_code, f.subject_user_ids, f.evidence, f.status, f.case_id, f.created_at
FROM bidding_flags f
WHERE (sqlc.narg(status)::text IS NULL OR f.status = sqlc.narg(status)::text)
  AND (sqlc.narg(auction_id)::uuid IS NULL OR f.auction_id = sqlc.narg(auction_id)::uuid)
ORDER BY f.created_at DESC, f.id
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountBiddingFlags :one
SELECT count(*)
FROM bidding_flags f
WHERE (sqlc.narg(status)::text IS NULL OR f.status = sqlc.narg(status)::text)
  AND (sqlc.narg(auction_id)::uuid IS NULL OR f.auction_id = sqlc.narg(auction_id)::uuid);

-- name: GetBiddingFlag :one
SELECT f.id, f.auction_id, f.rule_code, f.subject_user_ids, f.evidence, f.status, f.case_id, f.created_at
FROM bidding_flags f
WHERE f.id = $1;

-- name: ListFlagSubjectAliases :many
-- The alias each of the given accounts has in one auction, if it has bid there.
SELECT ab.user_id, ab.alias_no
FROM auction_bidders ab
WHERE ab.auction_id = sqlc.arg(auction_id) AND ab.user_id = ANY(sqlc.arg(user_ids)::uuid[]);

-- name: ListUserContacts :many
-- Where a warning is sent.
SELECT id, email::text AS email, display_name FROM users WHERE id = ANY(sqlc.arg(user_ids)::uuid[]);
