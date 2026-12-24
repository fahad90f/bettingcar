-- Queries of the media domain. media_assets is the only table written here; listings,
-- settlements, the two profile tables and the evidence tables are read to decide who
-- may do what.
--
-- A caller's right to an asset is part of the WHERE clause of the query that reads
-- it, so that an asset somebody may not see is simply not found.

-- name: GetAsset :one
-- One asset with what its listing says about it. For the worker, which acts for
-- nobody: handlers use the caller-scoped queries below.
SELECT sqlc.embed(m),
       l.status    AS listing_status,
       l.frozen_at AS listing_frozen_at
FROM media_assets m
LEFT JOIN listings l ON l.id = m.listing_id
WHERE m.id = sqlc.arg(id);

-- name: GetAssetForCaller :one
-- The asset as an account may see it: the uploader, and for a file of a listing the
-- seller and the seller's team. A file that staff attached to a listing (an
-- independent inspection report) is the uploader's alone.
SELECT sqlc.embed(m),
       l.status    AS listing_status,
       l.frozen_at AS listing_frozen_at,
       (m.owner_user_id = sqlc.arg(caller)::uuid)::boolean AS is_uploader,
       (l.id IS NOT NULL AND (
          l.seller_user_id = sqlc.arg(caller)::uuid
          OR EXISTS (SELECT 1 FROM seller_team_members t
                     WHERE t.seller_user_id = l.seller_user_id AND t.member_user_id = sqlc.arg(caller)::uuid)
       ))::boolean AS on_seller_side
FROM media_assets m
LEFT JOIN listings l ON l.id = m.listing_id
WHERE m.id = sqlc.arg(id)
  AND (
    m.owner_user_id = sqlc.arg(caller)::uuid
    OR (
      l.id IS NOT NULL
      AND (l.seller_user_id = sqlc.arg(caller)::uuid
           OR EXISTS (SELECT 1 FROM seller_team_members t
                      WHERE t.seller_user_id = l.seller_user_id AND t.member_user_id = sqlc.arg(caller)::uuid))
      AND NOT EXISTS (SELECT 1 FROM staff_roles sr WHERE sr.user_id = m.owner_user_id)
    )
  );

-- name: LockAssetForCaller :one
-- GetAssetForCaller with the row locked, for a change by its owner.
SELECT sqlc.embed(m),
       l.status    AS listing_status,
       l.frozen_at AS listing_frozen_at,
       (m.owner_user_id = sqlc.arg(caller)::uuid)::boolean AS is_uploader,
       (l.id IS NOT NULL AND (
          l.seller_user_id = sqlc.arg(caller)::uuid
          OR EXISTS (SELECT 1 FROM seller_team_members t
                     WHERE t.seller_user_id = l.seller_user_id AND t.member_user_id = sqlc.arg(caller)::uuid)
       ))::boolean AS on_seller_side
FROM media_assets m
LEFT JOIN listings l ON l.id = m.listing_id
WHERE m.id = sqlc.arg(id)
  AND (
    m.owner_user_id = sqlc.arg(caller)::uuid
    OR (
      l.id IS NOT NULL
      AND (l.seller_user_id = sqlc.arg(caller)::uuid
           OR EXISTS (SELECT 1 FROM seller_team_members t
                      WHERE t.seller_user_id = l.seller_user_id AND t.member_user_id = sqlc.arg(caller)::uuid))
      AND NOT EXISTS (SELECT 1 FROM staff_roles sr WHERE sr.user_id = m.owner_user_id)
    )
  )
FOR UPDATE OF m;

-- name: GetAssetForAccess :one
-- The asset whose original an account may open: its own upload, or the handover
-- and transfer evidence of a settlement it is the other party to. Nothing else.
SELECT sqlc.embed(m),
       (m.owner_user_id = sqlc.arg(caller)::uuid)::boolean AS is_uploader
FROM media_assets m
LEFT JOIN settlements s ON s.id = m.settlement_id
WHERE m.id = sqlc.arg(id)
  AND (
    m.owner_user_id = sqlc.arg(caller)::uuid
    OR (
      m.purpose IN ('handover_evidence', 'transfer_evidence')
      AND s.id IS NOT NULL
      AND sqlc.arg(caller)::uuid IN (s.buyer_user_id, s.seller_user_id)
    )
  );

-- name: GetAssetForStaff :one
-- The asset with the names staff are shown beside it.
SELECT sqlc.embed(m),
       u.display_name AS owner_display_name,
       u.email::text  AS owner_email,
       r.display_name AS reviewer_display_name,
       l.status       AS listing_status,
       l.frozen_at    AS listing_frozen_at
FROM media_assets m
JOIN users u ON u.id = m.owner_user_id
LEFT JOIN users r ON r.id = m.redaction_reviewed_by
LEFT JOIN listings l ON l.id = m.listing_id
WHERE m.id = sqlc.arg(id);

-- name: LockAsset :one
-- The asset, locked, with what its listing says about it: for a staff decision.
-- is_own says that the member of staff is on the seller's side of the listing or,
-- for a file without one, that it is a file of their own account.
SELECT sqlc.embed(m),
       l.status    AS listing_status,
       l.frozen_at AS listing_frozen_at,
       (CASE WHEN l.id IS NULL THEN m.owner_user_id = sqlc.arg(staff)::uuid
             ELSE l.seller_user_id = sqlc.arg(staff)::uuid
                  OR EXISTS (SELECT 1 FROM seller_team_members t
                             WHERE t.seller_user_id = l.seller_user_id AND t.member_user_id = sqlc.arg(staff)::uuid)
        END)::boolean AS is_own
FROM media_assets m
LEFT JOIN listings l ON l.id = m.listing_id
WHERE m.id = sqlc.arg(id)
FOR UPDATE OF m;

-- name: GetListingForUpload :one
-- The listing a caller wants to attach a file to. It is found for its seller and
-- the seller's team, and for a reviewer adding an inspection report.
SELECT l.id, l.seller_user_id, l.status, l.frozen_at,
       (l.seller_user_id = sqlc.arg(caller)::uuid
        OR EXISTS (SELECT 1 FROM seller_team_members t
                   WHERE t.seller_user_id = l.seller_user_id AND t.member_user_id = sqlc.arg(caller)::uuid))::boolean AS on_seller_side
FROM listings l
WHERE l.id = sqlc.arg(id)
  AND (
    l.seller_user_id = sqlc.arg(caller)::uuid
    OR EXISTS (SELECT 1 FROM seller_team_members t
               WHERE t.seller_user_id = l.seller_user_id AND t.member_user_id = sqlc.arg(caller)::uuid)
    OR sqlc.arg(as_reviewer)::boolean
  );

-- name: GetSettlementForUpload :one
-- The settlement a caller wants to attach evidence to: found for its two parties.
SELECT s.id, s.status
FROM settlements s
WHERE s.id = sqlc.arg(id)
  AND sqlc.arg(caller)::uuid IN (s.buyer_user_id, s.seller_user_id);

-- name: LockUploadTarget :exec
-- Serialises the reservations for one target, so that two of them cannot both
-- count the same free place.
SELECT pg_advisory_xact_lock(hashtextextended('media.upload-target:' || sqlc.arg(target)::text, 0));

-- name: CountActiveAssets :one
-- How many files a target holds: all of them, and those of one purpose. Refused and
-- withdrawn files and reservations that have run out do not count. A listing is
-- counted as a whole; a settlement and an account's own documents per account.
SELECT count(*)::bigint AS total,
       (count(*) FILTER (WHERE m.purpose = sqlc.arg(purpose)::text))::bigint AS of_purpose
FROM media_assets m
WHERE m.status NOT IN ('rejected', 'removed')
  AND NOT (m.status = 'pending_upload'
           AND m.created_at < clock_timestamp() - make_interval(secs => sqlc.arg(ticket_ttl_seconds)::float8))
  AND CASE
        WHEN sqlc.narg(listing_id)::uuid IS NOT NULL THEN m.listing_id = sqlc.narg(listing_id)::uuid
        WHEN sqlc.narg(settlement_id)::uuid IS NOT NULL THEN m.settlement_id = sqlc.narg(settlement_id)::uuid
                                                              AND m.owner_user_id = sqlc.arg(owner)::uuid
        ELSE m.listing_id IS NULL AND m.settlement_id IS NULL AND m.owner_user_id = sqlc.arg(owner)::uuid
      END;

-- name: InsertReservation :one
-- A reserved upload. Within its listing and category it goes to the end.
INSERT INTO media_assets (
  owner_user_id, listing_id, settlement_id, purpose, visibility, category, slot,
  original_filename, declared_content_type, sort_order)
VALUES (
  sqlc.arg(owner), sqlc.narg(listing_id), sqlc.narg(settlement_id), sqlc.arg(purpose), sqlc.arg(visibility),
  sqlc.narg(category), sqlc.narg(slot), sqlc.narg(original_filename), sqlc.narg(declared_content_type),
  -- LEAST skips NULL, so the empty case is settled before it.
  (SELECT LEAST(COALESCE(max(x.sort_order) + 1, 0), 999)
   FROM media_assets x
   WHERE x.listing_id = sqlc.narg(listing_id)::uuid
     AND x.category IS NOT DISTINCT FROM sqlc.narg(category)::text
     AND x.status NOT IN ('rejected', 'removed')))
RETURNING id, created_at;

-- name: MarkReceived :one
-- The file of a reservation has arrived in quarantine. Only a reservation that is
-- still waiting, and still the caller's, takes one.
UPDATE media_assets
SET status                = 'quarantined',
    original_key          = sqlc.arg(original_key),
    original_filename     = sqlc.narg(original_filename),
    declared_content_type = sqlc.arg(declared_content_type),
    detected_content_type = sqlc.arg(detected_content_type),
    byte_size             = sqlc.arg(byte_size),
    sha256                = sqlc.arg(sha256),
    width                 = sqlc.narg(width),
    height                = sqlc.narg(height),
    scan_status           = 'pending'
WHERE id = sqlc.arg(id)
  AND owner_user_id = sqlc.arg(owner)
  AND status = 'pending_upload'
RETURNING id;

-- name: MarkScanError :exec
-- The scanner could not be reached or did not answer. The file stays in quarantine.
UPDATE media_assets
SET scan_status = 'error', scan_engine = sqlc.arg(scan_engine), scanned_at = clock_timestamp()
WHERE id = sqlc.arg(id) AND status = 'quarantined';

-- name: MarkScanned :execrows
-- The scan passed: the file leaves quarantine under its lasting key.
UPDATE media_assets
SET status       = 'processing',
    scan_status  = sqlc.arg(scan_status),
    scan_engine  = sqlc.arg(scan_engine),
    scanned_at   = clock_timestamp(),
    original_key = sqlc.arg(original_key)
WHERE id = sqlc.arg(id) AND status = 'quarantined';

-- name: MarkInfected :execrows
-- The scanner found malware. The file has been deleted, so nothing points at it.
UPDATE media_assets
SET status        = 'rejected',
    reject_reason = sqlc.arg(reject_reason),
    scan_status   = 'infected',
    scan_engine   = sqlc.arg(scan_engine),
    scanned_at    = clock_timestamp(),
    original_key  = NULL,
    sha256        = NULL,
    purged_at     = clock_timestamp()
WHERE id = sqlc.arg(id) AND status = 'quarantined';

-- name: RejectDuringProcessing :execrows
-- The file cannot be used: it does not decode, or it is not what it claimed to be.
UPDATE media_assets
SET status = 'rejected', reject_reason = sqlc.arg(reject_reason)
WHERE id = sqlc.arg(id) AND status IN ('quarantined', 'processing');

-- name: MarkReady :execrows
-- Processing is over. seen_at is the row's updated_at when the work began: a row
-- that changed meanwhile (new redaction boxes, a rejection) is left to the job that
-- the change queued.
UPDATE media_assets
SET status            = 'ready',
    metadata_stripped = sqlc.arg(metadata_stripped),
    width             = sqlc.narg(width),
    height            = sqlc.narg(height),
    placeholder_color = sqlc.narg(placeholder_color)
WHERE id = sqlc.arg(id) AND status = 'processing' AND updated_at = sqlc.arg(seen_at);

-- name: ListPublishableAssets :many
-- The images of an approved listing that may go public now: processed, scanned,
-- stripped of metadata and with a completed redaction review.
SELECT m.id
FROM media_assets m
JOIN listings l ON l.id = m.listing_id
WHERE m.listing_id = sqlc.arg(listing_id)
  AND l.status = 'approved' AND l.frozen_at IS NULL
  AND m.visibility = 'public_after_review'
  AND m.status = 'ready'
  AND m.scan_status IN ('clean', 'skipped_local')
  AND m.metadata_stripped
  AND m.redaction_status IN ('not_required', 'redacted')
ORDER BY m.sort_order, m.created_at, m.id;

-- name: MarkPublished :execrows
-- Publication. Every condition is repeated here, beside the CHECK of the table, so
-- that an asset which changed while its renditions were copied is not published.
-- trusted lifts the one condition a demo import does not meet: an approved listing.
UPDATE media_assets m
SET status = 'published', derivatives = sqlc.arg(derivatives), published_at = clock_timestamp()
WHERE m.id = sqlc.arg(id)
  AND m.status = 'ready'
  AND m.updated_at = sqlc.arg(seen_at)
  AND m.visibility = 'public_after_review'
  AND m.scan_status IN ('clean', 'skipped_local')
  AND m.metadata_stripped
  AND m.redaction_status IN ('not_required', 'redacted')
  AND (sqlc.arg(trusted)::boolean
       OR EXISTS (SELECT 1 FROM listings l
                  WHERE l.id = m.listing_id AND l.status = 'approved' AND l.frozen_at IS NULL));

-- name: ClearDerivatives :execrows
-- The public renditions named in derivatives have been deleted. A frozen listing
-- does not let the column change; the caller leaves it then.
UPDATE media_assets
SET derivatives = '[]'
WHERE id = sqlc.arg(id) AND status <> 'published' AND derivatives = sqlc.arg(derivatives)::jsonb;

-- name: UpdateAssetDetails :exec
-- The four properties an owner may change.
UPDATE media_assets
SET alt_text = sqlc.narg(alt_text), caption = sqlc.narg(caption),
    sort_order = sqlc.arg(sort_order), category = sqlc.narg(category)
WHERE id = sqlc.arg(id);

-- name: DeleteReservation :execrows
-- A reservation that never received a file is deleted outright.
DELETE FROM media_assets WHERE id = sqlc.arg(id) AND status = 'pending_upload';

-- name: RemoveAsset :exec
-- Withdrawn by its owner or taken down by staff. Only these columns may change on
-- a frozen listing.
UPDATE media_assets
SET status = 'removed', removed_reason = sqlc.arg(removed_reason)
WHERE id = sqlc.arg(id);

-- name: RejectAsset :exec
-- Refused by staff, in words meant for the owner.
UPDATE media_assets
SET status = 'rejected', reject_reason = sqlc.arg(reject_reason)
WHERE id = sqlc.arg(id);

-- name: AssetInUse :one
-- Whether withdrawing the asset would pull evidence from under a decision: the
-- identity document of a profile that is under review or approved, or the evidence
-- of a handover step that is complete.
SELECT (
  EXISTS (SELECT 1 FROM bidder_profiles b
          WHERE b.id_document_asset_id = sqlc.arg(id) AND b.status IN ('pending', 'approved'))
  OR EXISTS (SELECT 1 FROM seller_profiles s
             WHERE s.id_document_asset_id = sqlc.arg(id) AND s.status IN ('pending', 'verified'))
  OR EXISTS (SELECT 1 FROM handover_steps h
             WHERE h.evidence_asset_id = sqlc.arg(id) AND h.status = 'done')
)::boolean AS in_use;

-- name: SetRedaction :exec
-- The redaction review of a photograph, and the status that follows from it.
UPDATE media_assets
SET redaction_status      = sqlc.arg(redaction_status),
    redaction_boxes       = sqlc.arg(redaction_boxes),
    redaction_reviewed_by = sqlc.narg(reviewed_by),
    redaction_reviewed_at = clock_timestamp(),
    status                = sqlc.arg(status)
WHERE id = sqlc.arg(id);

-- name: ProposeRedaction :exec
-- The regions the owner asks to have hidden. Whatever a reviewer had decided about
-- the photograph is open again: "required" with regions, "not_reviewed" without.
UPDATE media_assets
SET redaction_status      = sqlc.arg(redaction_status),
    redaction_boxes       = sqlc.arg(redaction_boxes),
    redaction_reviewed_by = NULL,
    redaction_reviewed_at = NULL
WHERE id = sqlc.arg(id);

-- name: SetTrustedDetails :exec
-- What a trusted import knows about its image and an upload cannot say: the
-- attribution its licence requires and whether it is illustrative.
UPDATE media_assets
SET alt_text = sqlc.narg(alt_text), caption = sqlc.narg(caption), sort_order = sqlc.arg(sort_order),
    is_illustrative = sqlc.arg(is_illustrative),
    credit_author = sqlc.narg(credit_author), credit_license = sqlc.narg(credit_license),
    credit_source_url = sqlc.narg(credit_source_url)
WHERE id = sqlc.arg(id);

-- name: DeleteExpiredReservations :many
-- Reservations nobody sent a file for. One that something already points at is
-- left alone: the reference would stop the delete, and with it the whole sweep.
DELETE FROM media_assets m
WHERE m.status = 'pending_upload'
  AND m.created_at < clock_timestamp() - make_interval(secs => sqlc.arg(older_than_seconds)::float8)
  AND NOT EXISTS (SELECT 1 FROM bidder_profiles b WHERE b.id_document_asset_id = m.id)
  AND NOT EXISTS (SELECT 1 FROM seller_profiles s WHERE s.id_document_asset_id = m.id)
  AND NOT EXISTS (SELECT 1 FROM condition_findings f WHERE f.closeup_asset_id = m.id OR f.context_asset_id = m.id)
  AND NOT EXISTS (SELECT 1 FROM service_records r WHERE r.evidence_asset_id = m.id)
  AND NOT EXISTS (SELECT 1 FROM inspections i WHERE i.report_asset_id = m.id)
  AND NOT EXISTS (SELECT 1 FROM handover_steps h WHERE h.evidence_asset_id = m.id)
RETURNING m.id;

-- name: ListPurgeableOriginals :many
-- Refused and withdrawn uploads whose file is still stored after the retention
-- period. An image that was once published follows the schedule of its auction,
-- and the evidence of a settlement that is disputed or under review is on hold.
SELECT m.id
FROM media_assets m
LEFT JOIN settlements s ON s.id = m.settlement_id
WHERE m.status IN ('rejected', 'removed')
  AND m.original_key IS NOT NULL
  AND m.purged_at IS NULL
  AND m.published_at IS NULL
  AND m.updated_at < clock_timestamp() - make_interval(secs => sqlc.arg(older_than_seconds)::float8)
  AND (s.id IS NULL OR s.status NOT IN ('disputed', 'default_review'))
ORDER BY m.updated_at
LIMIT sqlc.arg(batch);

-- name: MarkPurged :execrows
-- The stored file is gone. The row stays, because media rows cannot be deleted.
UPDATE media_assets
SET purged_at = clock_timestamp(), original_key = NULL, original_filename = NULL, sha256 = NULL
WHERE id = sqlc.arg(id) AND status IN ('rejected', 'removed') AND purged_at IS NULL;

-- name: MarkPurgedOnFrozenListing :execrows
-- The same for a public asset of a frozen listing, where purged_at is the only one
-- of these columns the schema lets change.
UPDATE media_assets
SET purged_at = clock_timestamp()
WHERE id = sqlc.arg(id) AND status IN ('rejected', 'removed') AND purged_at IS NULL;

-- name: ListStuckAssets :many
-- Files that arrived and whose processing has not finished after a while: the
-- scanner was away for longer than a job retries, or a worker was lost.
SELECT m.id
FROM media_assets m
WHERE m.status IN ('quarantined', 'processing')
  AND m.updated_at < clock_timestamp() - make_interval(secs => sqlc.arg(older_than_seconds)::float8)
ORDER BY m.updated_at
LIMIT sqlc.arg(batch);

-- name: ListAssetsWithStaleRenditions :many
-- Assets that are no longer published and still name public renditions. On a frozen
-- listing the names cannot be cleared, so those are revisited for a week only.
SELECT m.id
FROM media_assets m
WHERE m.status <> 'published'
  AND m.derivatives <> '[]'::jsonb
  AND m.updated_at < clock_timestamp() - make_interval(secs => sqlc.arg(older_than_seconds)::float8)
  AND m.updated_at > clock_timestamp() - interval '7 days'
ORDER BY m.updated_at
LIMIT sqlc.arg(batch);

-- name: ListAssetsByID :many
-- Several assets at once, for the read models of other domains (the media of a
-- listing, the evidence of a settlement). There is no caller here: the domain that
-- asks has already established in its own query that its caller may see them.
SELECT sqlc.embed(m),
       l.status    AS listing_status,
       l.frozen_at AS listing_frozen_at
FROM media_assets m
LEFT JOIN listings l ON l.id = m.listing_id
WHERE m.id = ANY(sqlc.arg(ids)::uuid[]);

-- name: ListAssetsForStaffByID :many
-- The same for a staff read model, with the names staff are shown.
SELECT sqlc.embed(m),
       u.display_name AS owner_display_name,
       u.email::text  AS owner_email,
       r.display_name AS reviewer_display_name,
       l.status       AS listing_status,
       l.frozen_at    AS listing_frozen_at
FROM media_assets m
JOIN users u ON u.id = m.owner_user_id
LEFT JOIN users r ON r.id = m.redaction_reviewed_by
LEFT JOIN listings l ON l.id = m.listing_id
WHERE m.id = ANY(sqlc.arg(ids)::uuid[]);
