-- What a listing's own life changes in its uploads (relisting.go).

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
-- One upload copied for a relisting. The copy refers to the same stored original,
-- which has been scanned; its renditions are made again under its own id and it
-- awaits review again, so nothing is public until staff have looked at it for the
-- new listing. It names none of the old listing's public renditions: they belong to
-- the page of that auction, and the pipeline deletes what an unpublished asset
-- still names.
INSERT INTO media_assets (
  owner_user_id, listing_id, purpose, visibility, category, slot, status,
  original_key, original_filename, declared_content_type, detected_content_type, byte_size, sha256,
  width, height, scan_status, scan_engine, scanned_at, metadata_stripped,
  redaction_status, redaction_boxes, derivatives, placeholder_color,
  alt_text, caption, sort_order, is_illustrative, credit_author, credit_license, credit_source_url)
SELECT
  m.owner_user_id, sqlc.arg(to_listing_id)::uuid, m.purpose, m.visibility, m.category, m.slot, 'processing',
  m.original_key, m.original_filename, m.declared_content_type, m.detected_content_type, m.byte_size, m.sha256,
  m.width, m.height, m.scan_status, m.scan_engine, m.scanned_at, false,
  'not_reviewed', m.redaction_boxes, '[]', m.placeholder_color,
  m.alt_text, m.caption, m.sort_order, m.is_illustrative, m.credit_author, m.credit_license, m.credit_source_url
FROM media_assets m
WHERE m.id = sqlc.arg(asset_id)::uuid
RETURNING id;

-- name: CountAssetsSharingOriginal :one
-- Other uploads that still need the stored file: a relisting refers to the file of
-- the upload it was copied from.
SELECT count(*)
FROM media_assets m
WHERE m.original_key = sqlc.arg(original_key)::text
  AND m.id <> sqlc.arg(asset_id)::uuid
  AND m.purged_at IS NULL;
