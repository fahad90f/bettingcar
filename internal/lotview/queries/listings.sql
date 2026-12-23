-- name: GetPublicListing :one
-- The vehicle of a published lot, from the view that leaves out everything private.
-- This query and GetListingForPreview return the same columns in the same order on
-- purpose: the Go code converts one generated row type into the other, so the
-- preview cannot select a column the public view does not expose and still compile.
SELECT
  pl.listing_id,
  pl.make, pl.model, pl.trim, pl.model_year,
  pl.body_type, pl.fuel_type, pl.transmission, pl.drivetrain, pl.engine_cc,
  pl.exterior_color, pl.interior_color, pl.seats, pl.assembly, pl.mileage_km,
  pl.registration_region, pl.registration_year, pl.registration_status,
  pl.vin_last6,
  pl.authority_to_sell, pl.owners_count, pl.ownership_notes,
  pl.accident_history, pl.lien_status,
  pl.service_history_summary, pl.seller_description, pl.known_faults_summary,
  pl.pickup_city, pl.viewing_available, pl.viewing_notes,
  pl.seller_type,
  pl.is_demo
FROM public_listings pl
WHERE pl.listing_id = $1;

-- name: GetListingForPreview :one
-- The columns of public_listings for a listing that is not frozen yet, which the
-- view does not show. Never add a column here that public_listings does not have.
SELECT
  l.id AS listing_id,
  l.make, l.model, l.trim, l.model_year,
  l.body_type, l.fuel_type, l.transmission, l.drivetrain, l.engine_cc,
  l.exterior_color, l.interior_color, l.seats, l.assembly, l.mileage_km,
  l.registration_region, l.registration_year, l.registration_status,
  l.vin_last6,
  l.authority_to_sell, l.owners_count, l.ownership_notes,
  l.accident_history, l.lien_status,
  l.service_history_summary, l.seller_description, l.known_faults_summary,
  l.pickup_city, l.viewing_available, l.viewing_notes,
  sp.seller_type,
  l.is_demo
FROM listings l
LEFT JOIN seller_profiles sp ON sp.user_id = l.seller_user_id
WHERE l.id = $1;

-- name: ListFindings :many
-- The Condition index. The asset ids are resolved against the listing's published
-- images only, so they never leave this package as ids.
SELECT f.seq, f.area, f.finding, f.severity, f.description, f.source,
       f.closeup_asset_id, f.context_asset_id, f.marker_x, f.marker_y
FROM condition_findings f
WHERE f.listing_id = $1
ORDER BY f.seq;

-- name: GetLatestInspection :one
-- An independent inspection before a report the seller supplied, then the most
-- recent. inspector_name and the report file are deliberately not selected.
SELECT i.source, i.inspector_org, i.inspected_on, i.summary, i.overall_grade, i.checklist
FROM inspections i
WHERE i.listing_id = $1
ORDER BY (i.source = 'independent') DESC, i.inspected_on DESC, i.created_at DESC, i.id DESC
LIMIT 1;

-- name: ListDisclosures :many
-- Newest first; what has no date comes last, in the order it was recorded. Rows
-- written by one statement share created_at, so the tie is broken by what the row
-- says and not by its random id: the list reads the same on every request.
SELECT d.kind, d.occurred_on, d.description, d.source
FROM disclosures d
WHERE d.listing_id = $1
ORDER BY d.occurred_on DESC NULLS LAST, d.created_at, d.kind, d.description, d.id;

-- name: ListServiceRecords :many
-- Newest first; records without a date come last. The evidence file is private.
SELECT s.serviced_on, s.odometer_km, s.provider, s.summary, s.source
FROM service_records s
WHERE s.listing_id = $1
ORDER BY s.serviced_on DESC NULLS LAST, s.odometer_km DESC NULLS LAST, s.created_at DESC, s.id;

-- name: ListVerifications :many
-- Which checks were completed and when. Who did them, and their notes, are private.
SELECT v.code, v.verified_at
FROM listing_verifications v
WHERE v.listing_id = $1;
