-- name: ListFindings :many
-- The Condition index of the given listings, in order.
SELECT * FROM condition_findings
WHERE listing_id = ANY(sqlc.arg(listing_ids)::uuid[])
ORDER BY listing_id, seq;

-- name: DeleteFindingsBySource :exec
DELETE FROM condition_findings WHERE listing_id = $1 AND source = $2;

-- name: ParkFindingsBySource :exec
-- Moves findings out of the way before the index is renumbered. The unique
-- constraint on (listing_id, seq) is checked row by row, so positions cannot be
-- swapped in one statement.
UPDATE condition_findings SET seq = seq + 100000 WHERE listing_id = $1 AND source = $2;

-- name: NumberFindingsBySource :exec
-- Numbers the findings of one source after sqlc.arg(after), keeping their order.
UPDATE condition_findings f
SET seq = r.position
FROM (
  SELECT c.id, (sqlc.arg(after)::integer + row_number() OVER (ORDER BY c.seq))::integer AS position
  FROM condition_findings c
  WHERE c.listing_id = sqlc.arg(listing_id)::uuid AND c.source = sqlc.arg(source)::text
) r
WHERE f.id = r.id;

-- name: CountFindingsBySource :one
SELECT count(*) FROM condition_findings WHERE listing_id = $1 AND source = $2;

-- name: InsertFinding :exec
INSERT INTO condition_findings (listing_id, seq, area, finding, severity, description, source,
                                closeup_asset_id, context_asset_id, marker_x, marker_y)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11);

-- name: ListServiceRecords :many
-- Newest first; records without a date come last.
SELECT * FROM service_records
WHERE listing_id = ANY(sqlc.arg(listing_ids)::uuid[])
ORDER BY listing_id, serviced_on DESC NULLS LAST, odometer_km DESC NULLS LAST, created_at DESC, id;

-- name: DeleteSellerServiceRecords :exec
DELETE FROM service_records WHERE listing_id = $1 AND source = 'seller_statement';

-- name: InsertServiceRecord :exec
INSERT INTO service_records (listing_id, serviced_on, odometer_km, provider, summary, source, evidence_asset_id)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: ListDisclosures :many
SELECT * FROM disclosures
WHERE listing_id = ANY(sqlc.arg(listing_ids)::uuid[])
ORDER BY listing_id, occurred_on DESC NULLS LAST, created_at, kind, description, id;

-- name: DeleteSellerDisclosures :exec
DELETE FROM disclosures WHERE listing_id = $1 AND source = 'seller_statement';

-- name: InsertDisclosure :exec
INSERT INTO disclosures (listing_id, kind, occurred_on, description, source)
VALUES ($1, $2, $3, $4, $5);

-- name: ListInspections :many
-- The order of the public page: an independent inspection before a report the
-- seller supplied, then the most recent. The first row is the one buyers see.
SELECT * FROM inspections
WHERE listing_id = $1
ORDER BY (source = 'independent') DESC, inspected_on DESC, created_at DESC, id DESC;

-- name: InsertInspection :one
INSERT INTO inspections (listing_id, source, inspector_org, inspector_name, inspected_on,
                         summary, overall_grade, checklist, report_asset_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: HasIndependentInspection :one
SELECT EXISTS (SELECT 1 FROM inspections WHERE listing_id = $1 AND source = 'independent');

-- name: ListVerifications :many
SELECT v.listing_id, v.code, v.note, v.verified_by, u.display_name AS verified_by_display_name, v.verified_at
FROM listing_verifications v
JOIN users u ON u.id = v.verified_by
WHERE v.listing_id = $1
ORDER BY v.verified_at, v.code;

-- name: UpsertVerification :exec
-- A label the listing already carries keeps its verifier and its time: only the note
-- is replaced.
INSERT INTO listing_verifications (listing_id, code, verified_by, note)
VALUES ($1, $2, $3, $4)
ON CONFLICT (listing_id, code) DO UPDATE SET note = EXCLUDED.note;

-- name: DeleteVerificationsExcept :many
DELETE FROM listing_verifications
WHERE listing_id = sqlc.arg(listing_id)::uuid AND NOT (code = ANY(sqlc.arg(keep)::text[]))
RETURNING code;

-- name: ListReviews :many
-- The review history of the given listings, newest first.
SELECT r.id, r.listing_id, r.revision, r.reviewer_id, u.display_name AS reviewer_display_name,
       r.decision, r.reason, r.items, r.created_at
FROM listing_reviews r
JOIN users u ON u.id = r.reviewer_id
WHERE r.listing_id = ANY(sqlc.arg(listing_ids)::uuid[])
ORDER BY r.listing_id, r.created_at DESC, r.id;

-- name: InsertReview :exec
INSERT INTO listing_reviews (listing_id, revision, reviewer_id, decision, reason, items)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: CopySellerFindings :exec
-- The seller's own statements of an ended listing, for its relisting. Findings from
-- an inspection are evidence about that submission and are not carried over. Asset
-- references are remapped afterwards, once the uploads have been copied.
INSERT INTO condition_findings (listing_id, seq, area, finding, severity, description, source,
                                closeup_asset_id, context_asset_id, marker_x, marker_y)
SELECT sqlc.arg(to_listing_id)::uuid, (row_number() OVER (ORDER BY c.seq))::integer, c.area, c.finding, c.severity,
       c.description, c.source, c.closeup_asset_id, c.context_asset_id, c.marker_x, c.marker_y
FROM condition_findings c
WHERE c.listing_id = sqlc.arg(from_listing_id)::uuid AND c.source = 'seller_statement';

-- name: CopySellerServiceRecords :exec
INSERT INTO service_records (listing_id, serviced_on, odometer_km, provider, summary, source, evidence_asset_id)
SELECT sqlc.arg(to_listing_id)::uuid, s.serviced_on, s.odometer_km, s.provider, s.summary, 'seller_statement', s.evidence_asset_id
FROM service_records s
WHERE s.listing_id = sqlc.arg(from_listing_id)::uuid;

-- name: CopySellerDisclosures :exec
INSERT INTO disclosures (listing_id, kind, occurred_on, description, source)
SELECT sqlc.arg(to_listing_id)::uuid, d.kind, d.occurred_on, d.description, d.source
FROM disclosures d
WHERE d.listing_id = sqlc.arg(from_listing_id)::uuid AND d.source = 'seller_statement';

-- name: RemapFindingAssets :exec
-- Points the copied findings at the copies of their photographs. A photograph that
-- was not copied (it was removed or refused) leaves the finding without one:
-- array_position finds nothing and the subscript yields NULL.
UPDATE condition_findings f SET
  closeup_asset_id = (sqlc.arg(new_ids)::uuid[])[array_position(sqlc.arg(old_ids)::uuid[], f.closeup_asset_id)],
  context_asset_id = (sqlc.arg(new_ids)::uuid[])[array_position(sqlc.arg(old_ids)::uuid[], f.context_asset_id)]
WHERE f.listing_id = sqlc.arg(listing_id)::uuid;

-- name: ClearOrphanMarkers :exec
-- A marker is a point on the context photograph; without one it means nothing.
UPDATE condition_findings SET marker_x = NULL, marker_y = NULL
WHERE listing_id = $1 AND context_asset_id IS NULL;

-- name: RemapServiceEvidence :exec
UPDATE service_records s SET
  evidence_asset_id = (sqlc.arg(new_ids)::uuid[])[array_position(sqlc.arg(old_ids)::uuid[], s.evidence_asset_id)]
WHERE s.listing_id = sqlc.arg(listing_id)::uuid;
