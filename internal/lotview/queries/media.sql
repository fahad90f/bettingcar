-- name: ListPublishedAssets :many
-- The published images of a listing. An image is public only with status
-- 'published', which the schema allows only after scanning, re-encoding and a
-- redaction review. The columns selected are the public ones: never original_key,
-- original_filename, the hash or anything about the review.
--
-- Order: the guided slots in the order of the market configuration (slot_order),
-- then everything else by sort_order and age. ListCoverAssets uses the same order,
-- so the cover of a card is the cover of the lot page.
SELECT
  m.id, m.status, m.visibility, m.category, m.slot, m.derivatives, m.placeholder_color,
  m.alt_text, m.caption, m.is_illustrative, m.credit_author, m.credit_license, m.credit_source_url
FROM media_assets m
WHERE m.listing_id = sqlc.arg(listing_id)::uuid
  AND m.status = 'published'
  AND m.visibility = 'public_after_review'
ORDER BY array_position(sqlc.arg(slot_order)::text[], m.slot) NULLS LAST, m.sort_order, m.created_at, m.id;

-- name: ListCoverAssets :many
-- One published image per listing: the photograph of the cover slot, or the drawing
-- of the car's side where the lot is shown in drawings, otherwise the first exterior
-- image in the order of ListPublishedAssets. An asset without
-- renditions cannot be shown, so it is not a candidate.
SELECT DISTINCT ON (m.listing_id)
  m.listing_id,
  m.id, m.status, m.visibility, m.category, m.slot, m.derivatives, m.placeholder_color,
  m.alt_text, m.caption, m.is_illustrative, m.credit_author, m.credit_license, m.credit_source_url
FROM media_assets m
WHERE m.listing_id = ANY(sqlc.arg(listing_ids)::uuid[])
  AND m.status = 'published'
  AND m.visibility = 'public_after_review'
  AND (m.slot = sqlc.arg(cover_slot)::text OR m.category = 'exterior')
  AND m.derivatives <> '[]'::jsonb
ORDER BY m.listing_id,
  (m.slot IS NOT DISTINCT FROM sqlc.arg(cover_slot)::text AND NOT m.is_illustrative) DESC,
  (m.slot IS NOT DISTINCT FROM sqlc.arg(drawing_cover_slot)::text AND m.is_illustrative) DESC,
  array_position(sqlc.arg(slot_order)::text[], m.slot) NULLS LAST, m.sort_order, m.created_at, m.id;

-- name: CountAssetsAwaitingReview :one
-- Processed images of a listing that staff have not published yet.
SELECT count(*)
FROM media_assets m
WHERE m.listing_id = sqlc.arg(listing_id)::uuid
  AND m.visibility = 'public_after_review'
  AND m.status = 'ready';
