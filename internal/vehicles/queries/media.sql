-- Reads of the media domain's table, and the two writes a listing's own life needs
-- (see media.go for why those are here).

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

-- name: DetachListingAssets :exec
-- Withdraws the uploads of a draft that is being deleted. The rows are kept, marked
-- removed, so that the stored files can be purged on the retention schedule.
UPDATE media_assets
SET status = 'removed', removed_reason = sqlc.arg(reason)::text, listing_id = NULL
WHERE listing_id = sqlc.arg(listing_id)::uuid;

-- name: ListCopyableAssets :many
-- The usable uploads of an ended listing: processed, not withdrawn, and of a kind
-- that describes the vehicle. An inspection report belongs to the inspection it
-- came with, which a relisting does not carry over.
SELECT m.id
FROM media_assets m
WHERE m.listing_id = sqlc.arg(from_listing_id)::uuid
  AND m.status IN ('ready', 'published')
  AND m.purpose IN ('listing_photo', 'listing_document_public', 'ownership_document', 'authority_document', 'service_evidence')
  AND m.purged_at IS NULL
ORDER BY m.created_at, m.id;

-- name: CopyAssetToListing :one
-- One upload copied for a relisting. The copy refers to the same stored original
-- and renditions; it is processed already and awaits review again, so nothing is
-- public until staff have looked at it for the new listing.
INSERT INTO media_assets (
  owner_user_id, listing_id, purpose, visibility, category, slot, status,
  original_key, original_filename, declared_content_type, detected_content_type, byte_size, sha256,
  width, height, scan_status, scan_engine, scanned_at, metadata_stripped,
  redaction_status, redaction_boxes, derivatives, placeholder_color,
  alt_text, caption, sort_order, is_illustrative, credit_author, credit_license, credit_source_url)
SELECT
  m.owner_user_id, sqlc.arg(to_listing_id)::uuid, m.purpose, m.visibility, m.category, m.slot, 'ready',
  m.original_key, m.original_filename, m.declared_content_type, m.detected_content_type, m.byte_size, m.sha256,
  m.width, m.height, m.scan_status, m.scan_engine, m.scanned_at, m.metadata_stripped,
  'not_reviewed', m.redaction_boxes, m.derivatives, m.placeholder_color,
  m.alt_text, m.caption, m.sort_order, m.is_illustrative, m.credit_author, m.credit_license, m.credit_source_url
FROM media_assets m
WHERE m.id = sqlc.arg(asset_id)::uuid
RETURNING id;
