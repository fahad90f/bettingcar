-- name: GetListing :one
-- A listing's workflow state. Confidential columns are selected only by the queries
-- that need them.
SELECT id, seller_user_id, status, revision, version, make, model, trim, model_year,
       submitted_at, frozen_at, updated_at
FROM listings
WHERE id = $1;
