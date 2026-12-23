-- name: GetMediaAsset :one
-- One asset with the fields that decide who may see it and what state it is in.
SELECT id, owner_user_id, listing_id, settlement_id, purpose, visibility, status,
       scan_status, redaction_status, created_at
FROM media_assets
WHERE id = $1;
