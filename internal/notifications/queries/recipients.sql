-- name: GetRecipient :one
-- What dispatch needs to know about the person a notice is for.
SELECT id,
       email::text AS email,
       display_name,
       status,
       (email_verified_at IS NOT NULL)::boolean AS email_verified,
       COALESCE(phone_e164, '')::text AS phone,
       (phone_verified_at IS NOT NULL)::boolean AS phone_verified
FROM users
WHERE id = $1;

-- name: GetSavedSearchChannels :one
-- A saved search has its own switches. The owner is part of the statement, so a
-- notice cannot borrow another user's search.
SELECT notify_in_app, notify_email
FROM saved_searches
WHERE id = @id AND user_id = @user_id;

-- name: GetSettlementParty :one
-- Which side of a sale the recipient is on, and the auction the sale came from.
-- The role is empty when the recipient is neither party.
SELECT auction_id,
       (CASE WHEN buyer_user_id = @user_id THEN 'buyer'
             WHEN seller_user_id = @user_id THEN 'seller'
             ELSE '' END)::text AS role
FROM settlements
WHERE id = @settlement_id;
