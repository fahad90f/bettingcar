-- Viewing requests, reports, the watchlist and saved searches. Every row here
-- belongs to one account, and every query that reads or changes one names that
-- account in its WHERE clause.

-- name: InsertViewingRequest :one
-- One open request per person and lot: the partial unique index refuses a second
-- one, and the statement then returns no row.
INSERT INTO viewing_requests (auction_id, user_id, preferred_window, message)
VALUES (sqlc.arg(auction_id), sqlc.arg(user_id), sqlc.arg(preferred_window), sqlc.narg(message))
ON CONFLICT (auction_id, user_id) WHERE status IN ('requested', 'confirmed') DO NOTHING
RETURNING id, auction_id, preferred_window, message, status, response_note, responded_at, created_at;

-- name: ListMyViewingRequests :many
SELECT v.id, v.auction_id, v.preferred_window, v.message, v.status, v.response_note, v.responded_at, v.created_at
FROM viewing_requests v
WHERE v.user_id = sqlc.arg(user_id)
ORDER BY v.created_at DESC, v.id DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountMyViewingRequests :one
SELECT count(*) FROM viewing_requests v WHERE v.user_id = sqlc.arg(user_id);

-- name: ListLotViewingRequests :many
-- The seller's view of the requests for a lot. The person asking is an alias: no
-- account column is selected.
SELECT v.id, v.auction_id, v.preferred_window, v.message, v.status, v.response_note, v.responded_at, v.created_at,
       ab.alias_no AS requester_alias_no,
       COALESCE(bp.status = 'approved', false)::boolean AS requester_is_bidder
FROM viewing_requests v
LEFT JOIN auction_bidders ab ON ab.auction_id = v.auction_id AND ab.user_id = v.user_id
LEFT JOIN bidder_profiles bp ON bp.user_id = v.user_id
WHERE v.auction_id = sqlc.arg(auction_id)
ORDER BY v.created_at DESC, v.id DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountLotViewingRequests :one
SELECT count(*) FROM viewing_requests v WHERE v.auction_id = sqlc.arg(auction_id);

-- name: GetSellerViewingRequest :one
SELECT v.id, v.auction_id, v.preferred_window, v.message, v.status, v.response_note, v.responded_at, v.created_at,
       ab.alias_no AS requester_alias_no,
       COALESCE(bp.status = 'approved', false)::boolean AS requester_is_bidder
FROM viewing_requests v
LEFT JOIN auction_bidders ab ON ab.auction_id = v.auction_id AND ab.user_id = v.user_id
LEFT JOIN bidder_profiles bp ON bp.user_id = v.user_id
WHERE v.id = sqlc.arg(request_id);

-- name: LockViewingRequestForSeller :one
-- Locks a viewing request for a lot the caller sells, or is on the team of. Anyone
-- else gets no row. user_id is who is told about the answer.
SELECT v.id, v.auction_id, v.user_id, v.status
FROM viewing_requests v
JOIN auctions a ON a.id = v.auction_id
WHERE v.id = sqlc.arg(request_id)
  AND (a.seller_user_id = sqlc.arg(caller_id)::uuid
       OR EXISTS (SELECT 1 FROM seller_team_members t
                  WHERE t.seller_user_id = a.seller_user_id AND t.member_user_id = sqlc.arg(caller_id)::uuid))
FOR UPDATE OF v;

-- name: AnswerViewingRequest :exec
-- A reply without a note keeps the note already given.
UPDATE viewing_requests
SET status = sqlc.arg(status), response_note = COALESCE(sqlc.narg(response_note), response_note),
    responded_at = clock_timestamp()
WHERE id = sqlc.arg(request_id);

-- name: GetLotSeller :one
-- Who is told about a question or a viewing request for a lot. Internal: the id
-- goes into a notification's recipient and nowhere else.
SELECT a.seller_user_id, a.listing_id FROM auctions a WHERE a.id = $1;

-- name: InsertListingReport :one
INSERT INTO listing_reports (auction_id, reporter_user_id, reporter_email, reason_code, details, case_id)
VALUES (sqlc.arg(auction_id), sqlc.narg(reporter_user_id), sqlc.narg(reporter_email), sqlc.arg(reason_code),
        sqlc.arg(details), sqlc.arg(case_id))
RETURNING id, created_at;

-- name: AddToWatchlist :exec
INSERT INTO watchlist (user_id, auction_id)
VALUES (sqlc.arg(user_id), sqlc.arg(auction_id))
ON CONFLICT (user_id, auction_id) DO NOTHING;

-- name: RemoveFromWatchlist :exec
DELETE FROM watchlist WHERE user_id = sqlc.arg(user_id) AND auction_id = sqlc.arg(auction_id);

-- name: ListWatchlist :many
-- The caller's watched lots, most recently added first. A lot stays on the list
-- after it closes or is cancelled.
SELECT w.auction_id
FROM watchlist w
JOIN public_auctions pa ON pa.auction_id = w.auction_id
WHERE w.user_id = sqlc.arg(user_id)
ORDER BY w.created_at DESC, pa.lot_number DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountWatchlist :one
SELECT count(*)
FROM watchlist w
JOIN public_auctions pa ON pa.auction_id = w.auction_id
WHERE w.user_id = sqlc.arg(user_id);

-- name: ListSavedSearches :many
SELECT s.id, s.name, s.params, s.notify_in_app, s.notify_email, s.last_notified_at, s.created_at
FROM saved_searches s
WHERE s.user_id = sqlc.arg(user_id)
ORDER BY s.created_at DESC, s.id DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountSavedSearches :one
SELECT count(*) FROM saved_searches s WHERE s.user_id = sqlc.arg(user_id);

-- name: LockSavedSearchesOf :exec
-- Serialises the changes one account makes to its saved searches, so that two
-- requests cannot both take the last free place under the limit.
SELECT pg_advisory_xact_lock(hashtextextended('saved_searches:' || sqlc.arg(user_id)::uuid::text, 0));

-- name: InsertSavedSearch :one
INSERT INTO saved_searches (user_id, name, params, notify_in_app, notify_email)
VALUES (sqlc.arg(user_id), sqlc.arg(name), sqlc.arg(params), sqlc.arg(notify_in_app), sqlc.arg(notify_email))
RETURNING id, name, params, notify_in_app, notify_email, last_notified_at, created_at;

-- name: GetSavedSearchForUpdate :one
SELECT s.id, s.name, s.params, s.notify_in_app, s.notify_email, s.last_notified_at, s.created_at
FROM saved_searches s
WHERE s.id = sqlc.arg(id) AND s.user_id = sqlc.arg(user_id)
FOR UPDATE;

-- name: UpdateSavedSearch :one
UPDATE saved_searches
SET name = sqlc.arg(name), params = sqlc.arg(params), notify_in_app = sqlc.arg(notify_in_app),
    notify_email = sqlc.arg(notify_email)
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id)
RETURNING id, name, params, notify_in_app, notify_email, last_notified_at, created_at;

-- name: DeleteSavedSearch :execrows
DELETE FROM saved_searches WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);
