-- Reads of the media domain's table. The two writes a listing's own life needs are
-- the media domain's (see ListingMedia in media.go).

-- name: ListListingAssets :many
-- Every upload of the given listings in gallery order, with the people a staff view
-- names. Callers decide which statuses to show.
SELECT sqlc.embed(m),
       o.display_name AS owner_display_name,
       o.email AS owner_email,
       r.display_name AS reviewer_display_name
FROM media_assets m
JOIN users o ON o.id = m.owner_user_id
LEFT JOIN users r ON r.id = m.redaction_reviewed_by
WHERE m.listing_id = ANY(sqlc.arg(listing_ids)::uuid[])
ORDER BY m.listing_id,
         array_position(sqlc.arg(slot_order)::text[], m.slot) NULLS LAST,
         array_position(ARRAY['exterior','interior','mechanical','documents','faults'], m.category) NULLS LAST,
         m.sort_order, m.created_at, m.id;

-- name: GetOwnedAsset :one
-- An upload of the caller's own. Another account's upload is not found.
SELECT id, owner_user_id, listing_id, purpose, visibility, status, scan_status, detected_content_type, created_at
FROM media_assets
WHERE id = $1 AND owner_user_id = $2;

-- name: GetAssetRef :one
SELECT id, owner_user_id, listing_id, purpose, visibility, status, scan_status, detected_content_type, created_at
FROM media_assets
WHERE id = $1;
