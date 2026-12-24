-- name: GetListing :one
-- A listing's workflow state. Confidential columns are selected only by the queries
-- that need them.
SELECT id, seller_user_id, status, revision, version, make, model, trim, model_year,
       submitted_at, frozen_at, updated_at
FROM listings
WHERE id = $1;

-- name: GetSellerListing :one
-- A listing as its owner reads it. Ownership is part of the lookup, so another
-- account's listing is not found, whatever id is asked for.
SELECT * FROM listings WHERE id = $1 AND seller_user_id = $2;

-- name: LockSellerListing :one
-- The owner's listing, locked for the rest of the transaction. Every operation that
-- changes a listing takes this lock first: it is what makes the version check, the
-- renumbering of findings and the status transitions safe against each other.
SELECT * FROM listings WHERE id = $1 AND seller_user_id = $2 FOR UPDATE;

-- name: GetListingForStaff :one
SELECT * FROM listings WHERE id = $1;

-- name: LockListingForStaff :one
SELECT * FROM listings WHERE id = $1 FOR UPDATE;

-- name: LockSellerScope :exec
-- Serialises the operations of one account that are limited by a count (drafts,
-- team members), which a row lock cannot do because the rows do not exist yet.
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(scope)::text, 0));

-- name: CountDraftListings :one
SELECT count(*) FROM listings WHERE seller_user_id = $1 AND status = 'draft';

-- name: InsertDraftListing :one
-- A demo account's listings are demo listings.
INSERT INTO listings (seller_user_id, is_demo)
SELECT u.id, u.is_demo FROM users u WHERE u.id = $1
RETURNING *;

-- name: UpdateListingDetails :one
-- The autosave. Every editable column is written from the merged draft; the
-- workflow columns are not touched.
UPDATE listings SET
  version = version + 1,
  draft_step = $2,
  vin_encrypted = $3,
  vin_hmac = $4,
  vin_last6 = $5,
  registration_no_encrypted = $6,
  registration_no_hmac = $7,
  registration_region = $8,
  registration_year = $9,
  registration_status = $10,
  make = $11,
  model = $12,
  trim = $13,
  model_year = $14,
  body_type = $15,
  fuel_type = $16,
  transmission = $17,
  drivetrain = $18,
  engine_cc = $19,
  exterior_color = $20,
  interior_color = $21,
  seats = $22,
  assembly = $23,
  mileage_km = $24,
  authority_to_sell = $25,
  owners_count = $26,
  ownership_notes = $27,
  accident_history = $28,
  lien_status = $29,
  service_history_summary = $30,
  seller_description = $31,
  known_faults_summary = $32,
  pickup_city = $33,
  pickup_address_private = $34,
  viewing_available = $35,
  viewing_notes = $36,
  reserve_choice = $37,
  reserve_minor = $38,
  proposed_opening_minor = $39,
  proposed_start_at = $40,
  proposed_duration_days = $41,
  estimate_sale_minor = $42
WHERE id = $1
RETURNING *;

-- name: BumpListingVersion :one
-- A change to the listing's evidence counts as a change to the listing: the one
-- optimistic version covers both.
UPDATE listings SET version = version + 1 WHERE id = $1 RETURNING *;

-- name: MarkListingSubmitted :one
UPDATE listings SET
  status = 'submitted',
  revision = revision + 1,
  version = version + 1,
  submitted_at = now(),
  seller_terms_version_id = $2,
  seller_terms_accepted_at = now()
WHERE id = $1
RETURNING *;

-- name: MarkListingWithdrawn :one
UPDATE listings SET status = 'withdrawn', closed_reason = $2, version = version + 1
WHERE id = $1
RETURNING *;

-- name: MarkListingApproved :exec
UPDATE listings SET status = 'approved', approved_at = now(), approved_by = $2 WHERE id = $1;

-- name: MarkListingChangesRequested :exec
UPDATE listings SET status = 'changes_requested' WHERE id = $1;

-- name: MarkListingRejected :exec
UPDATE listings SET status = 'rejected', closed_reason = $2 WHERE id = $1;

-- name: DeleteDraftListing :execrows
DELETE FROM listings WHERE id = $1 AND status = 'draft';

-- name: FindActiveListingOfVehicle :one
-- Another listing of the same vehicle that is under review, approved or in auction.
-- The unique index listings_active_vehicle_key is what finally decides; this lookup
-- lets the common case be refused before anything is written.
SELECT id FROM listings
WHERE vin_hmac = sqlc.arg(vin_hmac)::bytea
  AND id <> sqlc.arg(listing_id)::uuid
  AND status IN ('submitted', 'changes_requested', 'approved', 'in_auction')
LIMIT 1;

-- name: InsertRelistedDraft :one
-- A new draft for the vehicle of an ended listing. It copies what describes the
-- vehicle and leaves out what belonged to that submission: the reserve, the schedule
-- proposal, the terms acceptance and the workflow state. The chassis and registration
-- numbers are written afterwards, because their ciphertexts are bound to the new id.
INSERT INTO listings (
  seller_user_id, draft_step,
  vin_hmac, vin_last6, registration_no_hmac,
  registration_region, registration_year, registration_status,
  make, model, trim, model_year, body_type, fuel_type, transmission, drivetrain, engine_cc,
  exterior_color, interior_color, seats, assembly, mileage_km,
  authority_to_sell, owners_count, ownership_notes, accident_history, lien_status,
  service_history_summary, seller_description, known_faults_summary,
  pickup_city, pickup_address_private, viewing_available, viewing_notes,
  relisted_from_listing_id, is_demo)
SELECT
  o.seller_user_id, NULL,
  o.vin_hmac, o.vin_last6, o.registration_no_hmac,
  o.registration_region, o.registration_year, o.registration_status,
  o.make, o.model, o.trim, o.model_year, o.body_type, o.fuel_type, o.transmission, o.drivetrain, o.engine_cc,
  o.exterior_color, o.interior_color, o.seats, o.assembly, o.mileage_km,
  o.authority_to_sell, o.owners_count, o.ownership_notes, o.accident_history, o.lien_status,
  o.service_history_summary, o.seller_description, o.known_faults_summary,
  o.pickup_city, o.pickup_address_private, o.viewing_available, o.viewing_notes,
  o.id, o.is_demo
FROM listings o
WHERE o.id = $1
RETURNING *;

-- name: SetListingIdentifiers :exec
UPDATE listings SET vin_encrypted = $2, registration_no_encrypted = $3 WHERE id = $1;

-- name: ListSellerListings :many
SELECT * FROM listings
WHERE seller_user_id = sqlc.arg(seller_user_id)
  AND (cardinality(sqlc.arg(statuses)::text[]) = 0 OR status = ANY(sqlc.arg(statuses)::text[]))
ORDER BY updated_at DESC, id
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountSellerListings :one
SELECT count(*) FROM listings
WHERE seller_user_id = sqlc.arg(seller_user_id)
  AND (cardinality(sqlc.arg(statuses)::text[]) = 0 OR status = ANY(sqlc.arg(statuses)::text[]));

-- name: ListAuctionsOfListings :many
-- The auction of each listing, draft or published. Only staff are shown a draft.
SELECT a.listing_id, a.id AS auction_id, a.lot_number, a.slug, a.status, a.fee_schedule_id,
       (a.status <> 'draft' AND a.published_at IS NOT NULL)::boolean AS published,
       o.result
FROM auctions a
LEFT JOIN auction_outcomes o ON o.auction_id = a.id
WHERE a.listing_id = ANY(sqlc.arg(listing_ids)::uuid[]);

-- name: ListSettlementsOfListings :many
SELECT s.listing_id, s.id AS settlement_id, s.status
FROM settlements s
WHERE s.listing_id = ANY(sqlc.arg(listing_ids)::uuid[]);

-- name: CountSellerLotActivity :many
-- What is waiting for the seller on each published lot: published questions without
-- a standing answer, and viewing requests nobody has answered.
SELECT a.id AS auction_id,
       (SELECT count(*) FROM lot_questions q
        WHERE q.auction_id = a.id AND q.status = 'published'
          AND (q.answer_status IS NULL OR q.answer_status = 'rejected')) AS pending_questions,
       (SELECT count(*) FROM viewing_requests v
        WHERE v.auction_id = a.id AND v.status = 'requested') AS open_viewing_requests
FROM auctions a
WHERE a.id = ANY(sqlc.arg(auction_ids)::uuid[]);

-- name: RecordTermsAcceptance :exec
-- Acceptances are append-only and unique per account and version: accepting the same
-- version again keeps the first record.
INSERT INTO terms_acceptances (user_id, terms_version_id, ip, user_agent)
VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id, terms_version_id) DO NOTHING;

-- name: GetTermsVersionLabel :one
SELECT version FROM terms_versions WHERE id = $1;
