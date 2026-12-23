-- name: ListAdminListings :many
-- The review queue (status submitted) is oldest submission first; any other
-- selection is by last change, newest first. Without a status, drafts are left out.
SELECT l.id, l.status, l.revision, l.make, l.model, l.trim, l.model_year, l.mileage_km, l.pickup_city,
       l.is_demo, l.submitted_at, l.updated_at,
       u.id AS seller_id, u.display_name AS seller_display_name, u.email AS seller_email,
       coalesce(sp.seller_type, 'individual')::text AS seller_type,
       a.lot_number,
       (SELECT count(*) FROM media_assets m
        WHERE m.listing_id = l.id AND m.visibility = 'public_after_review'
          AND m.status IN ('quarantined', 'processing', 'ready')
          AND m.redaction_status IN ('not_reviewed', 'required')) AS media_awaiting_redaction_review,
       EXISTS (SELECT 1 FROM listings o
               WHERE o.id <> l.id
                 AND ((l.vin_hmac IS NOT NULL AND o.vin_hmac = l.vin_hmac)
                      OR (l.registration_no_hmac IS NOT NULL AND o.registration_no_hmac = l.registration_no_hmac))) AS duplicate_vehicle
FROM listings l
JOIN users u ON u.id = l.seller_user_id
LEFT JOIN seller_profiles sp ON sp.user_id = l.seller_user_id
LEFT JOIN auctions a ON a.listing_id = l.id
WHERE (CASE WHEN sqlc.narg(status)::text IS NULL THEN l.status <> 'draft' ELSE l.status = sqlc.narg(status)::text END)
  AND (sqlc.narg(pattern)::text IS NULL
       OR lower(coalesce(l.make, '') || ' ' || coalesce(l.model, '') || ' ' || coalesce(l.trim, '')) LIKE lower(sqlc.narg(pattern)::text)
       OR u.display_name ILIKE sqlc.narg(pattern)::text
       OR u.email::text ILIKE sqlc.narg(pattern)::text)
ORDER BY
  CASE WHEN sqlc.narg(status)::text = 'submitted' THEN l.submitted_at END ASC NULLS LAST,
  CASE WHEN sqlc.narg(status)::text IS DISTINCT FROM 'submitted' THEN l.updated_at END DESC NULLS LAST,
  l.id
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountAdminListings :one
SELECT count(*)
FROM listings l
JOIN users u ON u.id = l.seller_user_id
WHERE (CASE WHEN sqlc.narg(status)::text IS NULL THEN l.status <> 'draft' ELSE l.status = sqlc.narg(status)::text END)
  AND (sqlc.narg(pattern)::text IS NULL
       OR lower(coalesce(l.make, '') || ' ' || coalesce(l.model, '') || ' ' || coalesce(l.trim, '')) LIKE lower(sqlc.narg(pattern)::text)
       OR u.display_name ILIKE sqlc.narg(pattern)::text
       OR u.email::text ILIKE sqlc.narg(pattern)::text);

-- name: ListDuplicateVehicles :many
-- Other listings with the same chassis or registration number, whatever their
-- status and whoever their seller. The comparison is between keyed hashes.
SELECT o.id AS listing_id, o.status, o.seller_user_id, o.submitted_at,
       u.display_name AS seller_display_name, u.email AS seller_email,
       a.lot_number,
       (l.vin_hmac IS NOT NULL AND o.vin_hmac = l.vin_hmac)::boolean AS same_chassis,
       (l.registration_no_hmac IS NOT NULL AND o.registration_no_hmac = l.registration_no_hmac)::boolean AS same_registration
FROM listings l
JOIN listings o ON o.id <> l.id
  AND ((l.vin_hmac IS NOT NULL AND o.vin_hmac = l.vin_hmac)
       OR (l.registration_no_hmac IS NOT NULL AND o.registration_no_hmac = l.registration_no_hmac))
JOIN users u ON u.id = o.seller_user_id
LEFT JOIN auctions a ON a.listing_id = o.id
WHERE l.id = $1
ORDER BY o.created_at DESC, o.id;
