-- Questions about a lot and their answers. Nothing is public until staff publish
-- it, and the person who asked appears to the public and to the seller under an
-- alias only: the queries for those two audiences select no account column.

-- name: GetLotForParticipant :one
-- A published lot as someone who wants to ask about it or view it needs it judged:
-- whether bidding is still ahead or open, whether viewings are offered, and whether
-- the caller is the seller or on the seller's team. The seller's id itself is
-- compared here and never returned.
SELECT pa.auction_id, pa.lot_number, pa.slug, pa.listing_id, pa.phase, pl.viewing_available,
       (a.seller_user_id = sqlc.arg(caller_id)::uuid
        OR EXISTS (SELECT 1 FROM seller_team_members t
                   WHERE t.seller_user_id = a.seller_user_id AND t.member_user_id = sqlc.arg(caller_id)::uuid))::boolean AS caller_sells
FROM public_auctions pa
JOIN auctions a ON a.id = pa.auction_id
JOIN public_listings pl ON pl.listing_id = pa.listing_id
WHERE pa.auction_id = sqlc.arg(auction_id);

-- name: InsertQuestion :one
INSERT INTO lot_questions (auction_id, asker_user_id, body)
VALUES (sqlc.arg(auction_id), sqlc.arg(asker_user_id), sqlc.arg(body))
RETURNING id, auction_id, body, status, created_at;

-- name: ListPublishedQuestions :many
-- The public list: published questions, each with its answer once that is
-- published too. The answer comes from a join that only a published answer
-- satisfies, so the text of a pending or rejected answer is never read here.
-- asker_alias_no is the asker's alias in this auction when they have bid on it;
-- asker_is_bidder says whether they are an approved bidder.
SELECT q.id, q.body, q.created_at,
       ab.alias_no AS asker_alias_no,
       COALESCE(bp.status = 'approved', false)::boolean AS asker_is_bidder,
       pub.answer_body, pub.answered_by_role, pub.answered_at
FROM lot_questions q
LEFT JOIN lot_questions pub ON pub.id = q.id AND pub.answer_status = 'published'
LEFT JOIN auction_bidders ab ON ab.auction_id = q.auction_id AND ab.user_id = q.asker_user_id
LEFT JOIN bidder_profiles bp ON bp.user_id = q.asker_user_id
WHERE q.auction_id = sqlc.arg(auction_id) AND q.status = 'published'
ORDER BY q.created_at DESC, q.id DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountPublishedQuestions :one
SELECT count(*) FROM lot_questions q WHERE q.auction_id = sqlc.arg(auction_id) AND q.status = 'published';

-- name: GetListingForSeller :one
-- A listing the caller may act for: their own, or one of a seller whose team they
-- are on. Anyone else gets no row. auction_id is NULL until the listing's auction
-- is published.
SELECT l.id AS listing_id, pa.auction_id, pa.phase
FROM listings l
LEFT JOIN public_auctions pa ON pa.listing_id = l.id
WHERE l.id = sqlc.arg(listing_id)
  AND (l.seller_user_id = sqlc.arg(caller_id)::uuid
       OR EXISTS (SELECT 1 FROM seller_team_members t
                  WHERE t.seller_user_id = l.seller_user_id AND t.member_user_id = sqlc.arg(caller_id)::uuid));

-- name: ListSellerQuestions :many
-- The seller's view of a lot's questions: published questions only, each with the
-- answer given whatever its moderation status. The asker stays an alias.
SELECT q.id, q.auction_id, q.body, q.created_at,
       ab.alias_no AS asker_alias_no,
       COALESCE(bp.status = 'approved', false)::boolean AS asker_is_bidder,
       q.answer_body, q.answer_status, q.answered_by_role, q.answered_at
FROM lot_questions q
LEFT JOIN auction_bidders ab ON ab.auction_id = q.auction_id AND ab.user_id = q.asker_user_id
LEFT JOIN bidder_profiles bp ON bp.user_id = q.asker_user_id
WHERE q.auction_id = sqlc.arg(auction_id) AND q.status = 'published'
  AND (NOT sqlc.arg(unanswered)::boolean OR q.answer_status IS NULL OR q.answer_status = 'rejected')
ORDER BY q.created_at DESC, q.id DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountSellerQuestions :one
SELECT count(*)
FROM lot_questions q
WHERE q.auction_id = sqlc.arg(auction_id) AND q.status = 'published'
  AND (NOT sqlc.arg(unanswered)::boolean OR q.answer_status IS NULL OR q.answer_status = 'rejected');

-- name: GetSellerQuestion :one
-- One published question as its lot's seller sees it.
SELECT q.id, q.auction_id, q.body, q.created_at,
       ab.alias_no AS asker_alias_no,
       COALESCE(bp.status = 'approved', false)::boolean AS asker_is_bidder,
       q.answer_body, q.answer_status, q.answered_by_role, q.answered_at
FROM lot_questions q
LEFT JOIN auction_bidders ab ON ab.auction_id = q.auction_id AND ab.user_id = q.asker_user_id
LEFT JOIN bidder_profiles bp ON bp.user_id = q.asker_user_id
WHERE q.id = sqlc.arg(question_id) AND q.status = 'published';

-- name: LockQuestionForSeller :one
-- Locks a published question on a lot the caller sells, or is on the team of, so
-- that two answers cannot both be stored. Anyone else gets no row.
SELECT q.id, q.auction_id, q.answer_status
FROM lot_questions q
JOIN auctions a ON a.id = q.auction_id
WHERE q.id = sqlc.arg(question_id)
  AND q.status = 'published'
  AND (a.seller_user_id = sqlc.arg(caller_id)::uuid
       OR EXISTS (SELECT 1 FROM seller_team_members t
                  WHERE t.seller_user_id = a.seller_user_id AND t.member_user_id = sqlc.arg(caller_id)::uuid))
FOR UPDATE OF q;

-- name: GetAuctionPhase :one
SELECT pa.phase FROM public_auctions pa WHERE pa.auction_id = $1;

-- name: SetQuestionAnswer :exec
-- Stores an answer for moderation, replacing one that was rejected.
UPDATE lot_questions
SET answer_body = sqlc.arg(body), answer_status = 'pending', answered_by_user_id = sqlc.arg(answered_by),
    answered_by_role = 'seller', answered_at = clock_timestamp()
WHERE id = sqlc.arg(question_id);

-- name: ListAdminQuestions :many
-- The moderators' list, with the accounts behind each text. The filter 'pending' is
-- the queue: every question whose own text or whose answer awaits a decision,
-- oldest waiting first. Any other filter, or none, selects by the status of the
-- question's own text, newest first.
SELECT q.id, q.auction_id, q.body, q.status, q.created_at,
       q.moderated_by, q.moderated_at, q.moderation_reason,
       q.answer_body, q.answer_status, q.answered_by_user_id, q.answered_by_role, q.answered_at,
       q.asker_user_id, asker.display_name AS asker_name, asker.email AS asker_email,
       answerer.display_name AS answerer_name, answerer.email AS answerer_email,
       moderator.display_name AS moderator_name,
       pa.status AS auction_status
FROM lot_questions q
JOIN public_auctions pa ON pa.auction_id = q.auction_id
JOIN users asker ON asker.id = q.asker_user_id
LEFT JOIN users answerer ON answerer.id = q.answered_by_user_id
LEFT JOIN users moderator ON moderator.id = q.moderated_by
WHERE (sqlc.narg(auction_id)::uuid IS NULL OR q.auction_id = sqlc.narg(auction_id)::uuid)
  AND (sqlc.narg(status)::text IS NULL
       OR (sqlc.narg(status)::text = 'pending' AND (q.status = 'pending' OR q.answer_status = 'pending'))
       OR (sqlc.narg(status)::text <> 'pending' AND q.status = sqlc.narg(status)::text))
ORDER BY
  CASE WHEN sqlc.narg(status)::text = 'pending'
       THEN CASE WHEN q.status = 'pending' THEN q.created_at ELSE q.answered_at END
  END ASC NULLS LAST,
  q.created_at DESC, q.id DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountAdminQuestions :one
SELECT count(*)
FROM lot_questions q
JOIN public_auctions pa ON pa.auction_id = q.auction_id
WHERE (sqlc.narg(auction_id)::uuid IS NULL OR q.auction_id = sqlc.narg(auction_id)::uuid)
  AND (sqlc.narg(status)::text IS NULL
       OR (sqlc.narg(status)::text = 'pending' AND (q.status = 'pending' OR q.answer_status = 'pending'))
       OR (sqlc.narg(status)::text <> 'pending' AND q.status = sqlc.narg(status)::text));

-- name: GetAdminQuestion :one
SELECT q.id, q.auction_id, q.body, q.status, q.created_at,
       q.moderated_by, q.moderated_at, q.moderation_reason,
       q.answer_body, q.answer_status, q.answered_by_user_id, q.answered_by_role, q.answered_at,
       q.asker_user_id, asker.display_name AS asker_name, asker.email AS asker_email,
       answerer.display_name AS answerer_name, answerer.email AS answerer_email,
       moderator.display_name AS moderator_name,
       pa.status AS auction_status
FROM lot_questions q
JOIN public_auctions pa ON pa.auction_id = q.auction_id
JOIN users asker ON asker.id = q.asker_user_id
LEFT JOIN users answerer ON answerer.id = q.answered_by_user_id
LEFT JOIN users moderator ON moderator.id = q.moderated_by
WHERE q.id = sqlc.arg(question_id);

-- name: LockQuestionForModeration :one
-- The question under decision, locked so that two moderators cannot both decide
-- it. seller_user_id is who is asked to answer once the question is published.
-- is_party says that the moderator asked it or is on the seller's side.
SELECT q.id, q.auction_id, q.status, q.answer_status, q.asker_user_id, a.seller_user_id, a.listing_id,
       (sqlc.arg(moderator)::uuid IN (q.asker_user_id, a.seller_user_id)
        OR EXISTS (SELECT 1 FROM seller_team_members t
                   WHERE t.seller_user_id = a.seller_user_id AND t.member_user_id = sqlc.arg(moderator)::uuid))::boolean AS is_party
FROM lot_questions q
JOIN auctions a ON a.id = q.auction_id
WHERE q.id = sqlc.arg(question_id)
FOR UPDATE OF q;

-- name: DecideQuestion :exec
UPDATE lot_questions
SET status = sqlc.arg(status), moderated_by = sqlc.arg(moderated_by), moderated_at = clock_timestamp(),
    moderation_reason = sqlc.arg(reason)
WHERE id = sqlc.arg(question_id);

-- name: DecideQuestionAnswer :exec
UPDATE lot_questions SET answer_status = sqlc.arg(answer_status) WHERE id = sqlc.arg(question_id);
