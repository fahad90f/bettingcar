-- name: InsertHandoverStep :exec
INSERT INTO handover_steps (settlement_id, code, responsible, sort_order, due_at)
VALUES ($1, $2, $3, $4, $5);

-- name: ListHandoverSteps :many
SELECT * FROM handover_steps
WHERE settlement_id = $1
ORDER BY sort_order;

-- name: ListHandoverStepsForSettlements :many
SELECT * FROM handover_steps
WHERE settlement_id = ANY(@settlement_ids::uuid[])
ORDER BY settlement_id, sort_order;

-- name: LockHandoverSteps :many
SELECT * FROM handover_steps
WHERE settlement_id = $1
ORDER BY sort_order
FOR UPDATE;

-- name: CompletePaymentStep :exec
UPDATE handover_steps
SET completed_at = @completed_at
WHERE settlement_id = @settlement_id AND code = 'payment' AND completed_at IS NULL;

-- name: SetHandoverStepDue :exec
UPDATE handover_steps
SET due_at = @due_at
WHERE settlement_id = @settlement_id AND code = ANY(@codes::text[]);

-- name: ConfirmHandoverStep :exec
-- Records one party's confirmation. A step is complete when everyone responsible
-- for it has confirmed; the caller says whether this confirmation completes it.
UPDATE handover_steps
SET buyer_confirmed_at = coalesce(buyer_confirmed_at, sqlc.narg('buyer_confirmed_at')),
    seller_confirmed_at = coalesce(seller_confirmed_at, sqlc.narg('seller_confirmed_at')),
    note = coalesce(sqlc.narg('note'), note),
    evidence_asset_id = coalesce(sqlc.narg('evidence_asset_id'), evidence_asset_id),
    completed_at = coalesce(completed_at, sqlc.narg('completed_at')),
    completed_by = coalesce(completed_by, sqlc.narg('completed_by'))
WHERE settlement_id = @settlement_id AND code = @code;

-- name: MirrorPickupOnStep :exec
-- The pickup_arranged step follows the arrangement: it carries the two acceptances
-- and is complete exactly while both stand.
UPDATE handover_steps
SET buyer_confirmed_at = sqlc.narg('buyer_accepted_at'),
    seller_confirmed_at = sqlc.narg('seller_accepted_at'),
    completed_at = sqlc.narg('completed_at'),
    completed_by = sqlc.narg('completed_by')
WHERE settlement_id = @settlement_id AND code = 'pickup_arranged';

-- name: CompleteStaffStep :exec
UPDATE handover_steps
SET completed_at = @completed_at, completed_by = @completed_by, note = coalesce(sqlc.narg('note'), note)
WHERE settlement_id = @settlement_id AND code = @code AND completed_at IS NULL;

-- name: SyncHandoverStepStatuses :exec
-- A step's status is a function of the facts recorded on it and on its settlement.
-- This recomputes it after any of those facts changed, so the column never has to be
-- maintained by hand in each transition:
--   waived stays waived; a completed step is done; every other step is blocked while
--   the settlement is on hold; the payment step is in progress while an order is
--   open; after payment the first incomplete step, and any step one party has
--   already confirmed, is in progress; everything else is pending.
UPDATE handover_steps h
SET status = c.status
FROM (
  SELECT hs.id,
         CASE
           WHEN hs.status = 'waived' THEN 'waived'
           WHEN hs.completed_at IS NOT NULL THEN 'done'
           WHEN s.status IN ('disputed', 'default_review') THEN 'blocked'
           WHEN s.status IN ('cancelled', 'refunded') THEN 'pending'
           WHEN hs.code = 'payment' THEN CASE WHEN s.status = 'payment_pending' THEN 'in_progress' ELSE 'pending' END
           WHEN s.paid_at IS NULL THEN 'pending'
           WHEN hs.buyer_confirmed_at IS NOT NULL OR hs.seller_confirmed_at IS NOT NULL THEN 'in_progress'
           WHEN NOT EXISTS (
             SELECT 1 FROM handover_steps p
             WHERE p.settlement_id = hs.settlement_id AND p.sort_order < hs.sort_order
               AND p.completed_at IS NULL AND p.status <> 'waived') THEN 'in_progress'
           ELSE 'pending'
         END AS status
  FROM handover_steps hs
  JOIN settlements s ON s.id = hs.settlement_id
  WHERE hs.settlement_id = $1
) c
WHERE h.id = c.id AND h.status IS DISTINCT FROM c.status;

-- name: GetHandoverArrangement :one
SELECT * FROM handover_arrangements WHERE settlement_id = $1;

-- name: EnsureHandoverArrangement :exec
INSERT INTO handover_arrangements (settlement_id) VALUES ($1)
ON CONFLICT (settlement_id) DO NOTHING;

-- name: LockHandoverArrangement :one
SELECT * FROM handover_arrangements WHERE settlement_id = $1 FOR UPDATE;

-- name: ProposePickup :exec
-- New values are the proposer's offer: their acceptance is recorded and the other
-- party's is cleared, because nobody has accepted terms they have not seen.
UPDATE handover_arrangements
SET pickup_at = @pickup_at, pickup_location = @pickup_location, contact_note = sqlc.narg('contact_note'),
    proposed_by = @proposed_by, proposed_at = @at,
    buyer_accepted_at = CASE WHEN @proposer_is_buyer::boolean THEN @at::timestamptz END,
    seller_accepted_at = CASE WHEN @proposer_is_buyer::boolean THEN NULL ELSE @at::timestamptz END
WHERE settlement_id = @settlement_id;

-- name: AcceptPickup :exec
UPDATE handover_arrangements
SET buyer_accepted_at = CASE WHEN @accepter_is_buyer::boolean THEN coalesce(buyer_accepted_at, @at::timestamptz) ELSE buyer_accepted_at END,
    seller_accepted_at = CASE WHEN @accepter_is_buyer::boolean THEN seller_accepted_at ELSE coalesce(seller_accepted_at, @at::timestamptz) END
WHERE settlement_id = @settlement_id;

-- name: ListSettlementUploads :many
-- The caller's own files for a settlement, newest first.
SELECT id, purpose, visibility, listing_id, settlement_id, category, slot, status, reject_reason, removed_reason,
       scan_status, redaction_status, original_filename, detected_content_type, byte_size, width, height,
       alt_text, caption, sort_order, created_at, updated_at, published_at
FROM media_assets
WHERE settlement_id = @settlement_id AND owner_user_id = @owner_user_id
ORDER BY created_at DESC, id;

-- name: ListSettlementEvidence :many
-- Every file either party uploaded for a settlement, for staff.
SELECT id, purpose, status, scan_status, created_at
FROM media_assets
WHERE settlement_id = $1 AND status <> 'pending_upload'
ORDER BY created_at, id;

-- name: CountUsableSettlementAssets :one
-- How many of the named assets the caller uploaded for this settlement with one of
-- the given purposes and may attach: the file has arrived, passed its checks and
-- was not withdrawn.
SELECT count(*) FROM media_assets
WHERE id = ANY(@ids::uuid[])
  AND owner_user_id = @owner_user_id
  AND settlement_id = @settlement_id
  AND purpose = ANY(@purposes::text[])
  AND status = 'ready';
