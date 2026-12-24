package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/media/store"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/storage"
)

// Job kinds of this domain. Payloads carry ids only: never a storage key, a file
// name or anything read from a file.
const (
	// JobProcess scans a received file and, for an image meant for the public,
	// makes its renditions. Payload: {"asset_id": "..."}.
	JobProcess = "media.process"
	// JobPublishListing publishes the reviewed images of an approved listing.
	// The vehicles domain enqueues it, in the transaction that approves the
	// listing. Payload: PublishListingJob.
	JobPublishListing = "media.publish_listing"
	// JobCleanup deletes the public renditions of an asset that is no longer
	// published. Payload: {"asset_id": "..."}.
	JobCleanup = "media.cleanup"
)

// PublishListingJob is the payload of JobPublishListing.
type PublishListingJob struct {
	ListingID uuid.UUID `json:"listing_id"`
}

// maxRenditionBytes bounds one stored rendition when it is read back.
const maxRenditionBytes = 16 * mebibyte

// processAsset takes an asset as far through the pipeline as it can go now:
// from quarantine through the scan, and for an image meant for the public
// through rendering. It is safe to run any number of times and at any moment:
// each step applies only to the state it expects.
func (m *Module) processAsset(ctx context.Context, id uuid.UUID) error {
	return m.withAssetLock(ctx, id, func(ctx context.Context) error {
		row, err := m.loadForWork(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // the reservation was withdrawn
		}
		if err != nil {
			return err
		}
		if row.MediaAsset.Status == StatusQuarantined {
			if err := m.scan(ctx, row.MediaAsset); err != nil {
				return err
			}
			if row, err = m.loadForWork(ctx, id); err != nil {
				return err
			}
		}
		if row.MediaAsset.Status != StatusProcessing {
			return nil
		}
		if err := m.finish(ctx, row.MediaAsset); err != nil {
			return err
		}
		// An image re-rendered after its listing was approved goes straight
		// back out; for any other this publishes nothing.
		if row, err = m.loadForWork(ctx, id); err != nil {
			return err
		}
		_, err = m.publish(ctx, row, false)
		return err
	})
}

// loadForWork reads an asset for a step of the pipeline, under the asset lock.
// An asset that stopped being published keeps naming its old public renditions
// until they are gone; they go first, here, and the row is read again, because
// each step recognises a row that changed under it by its updated_at.
func (m *Module) loadForWork(ctx context.Context, id uuid.UUID) (store.GetAssetRow, error) {
	q := store.New(m.deps.Pool)
	row, err := q.GetAsset(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return row, err
		}
		return row, fmt.Errorf("media: reading asset %s: %w", id, err)
	}
	purged, err := m.purgePublic(ctx, row)
	if err != nil || !purged {
		return row, err
	}
	if row, err = q.GetAsset(ctx, id); err != nil {
		return row, fmt.Errorf("media: reading asset %s: %w", id, err)
	}
	return row, nil
}

// scan runs the malware scan of a quarantined file and acts on the result: an
// infected file is deleted and the asset rejected; a file that passed moves out
// of quarantine and the asset to processing. When the scanner cannot be asked the
// asset stays in quarantine with scan_status "error" and the error is returned,
// so the job is tried again. Nothing but a scanner's verdict releases a file.
func (m *Module) scan(ctx context.Context, asset store.MediaAsset) error {
	q := store.New(m.deps.Pool)
	if asset.OriginalKey == nil {
		return m.rejectInPipeline(ctx, asset.ID, reasonMissing, "file_missing")
	}
	quarantined := *asset.OriginalKey

	file, info, err := m.openObject(ctx, storage.Private, quarantined)
	if errors.Is(err, storage.ErrNotFound) {
		return m.rejectInPipeline(ctx, asset.ID, reasonMissing, "file_missing")
	}
	if err != nil {
		return fmt.Errorf("media: opening the file of asset %s: %w", asset.ID, err)
	}
	result, scanErr := m.scanner.Scan(ctx, file)
	_ = file.Close()
	engine := m.scanner.Engine()
	if scanErr != nil {
		// Recorded with a context of its own: the scan may have failed because
		// this one ran out.
		recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lockTimeout)
		defer cancel()
		if err := q.MarkScanError(recordCtx, store.MarkScanErrorParams{ID: asset.ID, ScanEngine: &engine}); err != nil {
			m.deps.Logger.Error("media: a failed scan could not be recorded", "asset_id", asset.ID.String(), "error", err.Error())
		}
		return fmt.Errorf("media: asset %s was not scanned: %w", asset.ID, scanErr)
	}

	if result.Status == ScanInfected {
		// The file goes before the row says so: purged_at must never claim a
		// deletion that did not happen.
		if err := m.deleteObject(ctx, storage.Private, quarantined); err != nil {
			return fmt.Errorf("media: deleting the infected file of asset %s: %w", asset.ID, err)
		}
		reason := reasonInfected
		return pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
			changed, err := store.New(tx).MarkInfected(ctx, store.MarkInfectedParams{ID: asset.ID, RejectReason: &reason, ScanEngine: &engine})
			if err != nil || changed == 0 {
				return err
			}
			return audit.Record(ctx, tx, audit.Entry{
				ActorKind:  audit.ActorSystem,
				Action:     audit.ActionMediaRejected,
				TargetType: audit.TargetMediaAsset,
				TargetID:   asset.ID.String(),
				Metadata:   map[string]any{"cause": "malware", "engine": engine, "signature": result.Signature, "purpose": asset.Purpose},
			})
		})
	}
	if result.Status != ScanClean && result.Status != ScanSkippedLocal {
		return fmt.Errorf("media: the %s scanner answered with the unknown status %q", engine, result.Status)
	}

	// Out of quarantine: copied under its lasting key, recorded, then removed
	// from where it arrived. A crash in between leaves a copy, never a gap.
	lasting := originalKey(quarantined)
	source, _, err := m.openObject(ctx, storage.Private, quarantined)
	if err != nil {
		return fmt.Errorf("media: reopening the file of asset %s: %w", asset.ID, err)
	}
	err = m.putObject(ctx, storage.Private, lasting, source, info.Size, deref(asset.DetectedContentType))
	_ = source.Close()
	if err != nil {
		return fmt.Errorf("media: moving the file of asset %s out of quarantine: %w", asset.ID, err)
	}
	changed, err := q.MarkScanned(ctx, store.MarkScannedParams{
		ID: asset.ID, ScanStatus: result.Status, ScanEngine: &engine, OriginalKey: &lasting,
	})
	if err != nil || changed == 0 {
		// The asset was withdrawn or refused meanwhile, or its listing froze.
		m.discard(ctx, storage.Private, lasting)
		if pg.IsRestrictViolation(err) {
			return jobs.Permanent(fmt.Errorf("media: asset %s belongs to a frozen listing and cannot leave quarantine: %w", asset.ID, err))
		}
		return err
	}
	m.discard(ctx, storage.Private, quarantined)
	return nil
}

// finish completes the processing of a scanned asset. A private document is
// usable as it is. An image meant for the public is rendered first, with the
// redaction boxes of a completed review burned in.
func (m *Module) finish(ctx context.Context, asset store.MediaAsset) error {
	q := store.New(m.deps.Pool)
	ready := store.MarkReadyParams{ID: asset.ID, SeenAt: asset.UpdatedAt, Width: asset.Width, Height: asset.Height}
	if asset.Visibility == visibilityPublic {
		rendered, err := m.renderAndStore(ctx, asset)
		switch {
		case errors.Is(err, errTooManyPixels):
			return m.rejectInPipeline(ctx, asset.ID, reasonTooLarge, "too_many_pixels")
		case errors.Is(err, errUndecodable), errors.Is(err, storage.ErrNotFound):
			return m.rejectInPipeline(ctx, asset.ID, reasonUndecodable, "undecodable")
		case err != nil:
			return err
		}
		width, height := int32(rendered.width), int32(rendered.height)
		ready.MetadataStripped = true
		ready.Width, ready.Height = &width, &height
		ready.PlaceholderColor = nonEmpty(rendered.placeholder)
	}
	// A row that changed while this worked (new boxes, a rejection) is left as
	// it is; the change queued a job of its own.
	if _, err := q.MarkReady(ctx, ready); err != nil {
		if pg.IsRestrictViolation(err) {
			return jobs.Permanent(fmt.Errorf("media: asset %s belongs to a frozen listing and cannot change: %w", asset.ID, err))
		}
		return fmt.Errorf("media: marking asset %s ready: %w", asset.ID, err)
	}
	return nil
}

// renderAndStore makes the renditions of an image from its original and stores
// them in private storage, replacing those of an earlier rendering. Boxes are
// burned in exactly when the redaction review says "redacted".
func (m *Module) renderAndStore(ctx context.Context, asset store.MediaAsset) (rendering, error) {
	rule := purposes[asset.Purpose]
	if asset.OriginalKey == nil || asset.DetectedContentType == nil {
		return rendering{}, fmt.Errorf("%w: asset %s has no stored original", errUndecodable, asset.ID)
	}
	var boxes []Box
	if asset.RedactionStatus == RedactionRedacted {
		boxes = decodeBoxes(asset.RedactionBoxes)
	}

	// Decoding is the one step whose memory depends on the file. It waits for a
	// place rather than run beside every other job of the worker.
	select {
	case m.renders <- struct{}{}:
		defer func() { <-m.renders }()
	case <-ctx.Done():
		return rendering{}, ctx.Err()
	}
	data, err := m.readObject(ctx, storage.Private, *asset.OriginalKey, rule.maxBytes)
	if err != nil {
		return rendering{}, fmt.Errorf("media: reading the original of asset %s: %w", asset.ID, err)
	}
	rendered, err := renderImage(data, *asset.DetectedContentType, boxes)
	if err != nil {
		return rendering{}, err
	}
	for _, r := range rendered.renditions {
		key := renditionKey(asset.ID, r.width)
		if err := m.putObject(ctx, storage.Private, key, bytes.NewReader(r.data), int64(len(r.data)), TypeJPEG); err != nil {
			return rendering{}, fmt.Errorf("media: storing a rendition of asset %s: %w", asset.ID, err)
		}
	}
	return rendered, nil
}

// rejectInPipeline refuses an asset the pipeline cannot use, with a reason
// written for its uploader, and records why in the audit log.
func (m *Module) rejectInPipeline(ctx context.Context, id uuid.UUID, reason, cause string) error {
	return pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		changed, err := store.New(tx).RejectDuringProcessing(ctx, store.RejectDuringProcessingParams{ID: id, RejectReason: &reason})
		if pg.IsRestrictViolation(err) {
			return jobs.Permanent(fmt.Errorf("media: asset %s belongs to a frozen listing and cannot change: %w", id, err))
		}
		if err != nil || changed == 0 {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			ActorKind:  audit.ActorSystem,
			Action:     audit.ActionMediaRejected,
			TargetType: audit.TargetMediaAsset,
			TargetID:   id.String(),
			Metadata:   map[string]any{"cause": cause},
		})
	})
}

// PublishListing publishes every image of an approved listing that is ready for
// it: processed, scanned, re-encoded without metadata and with a completed
// redaction review. It returns how many it published. Images that are not ready,
// and a listing that is not approved, are left alone, so it is safe to call at
// any time and any number of times.
//
// It is the handler of JobPublishListing, which the vehicles domain enqueues when
// it approves a listing, and it is exported so that a listing review can run the
// same step directly, in a test or right after its transaction has committed. It
// copies files, so it must not be called with a transaction open.
func (m *Module) PublishListing(ctx context.Context, listingID uuid.UUID) (published int, err error) {
	ids, err := store.New(m.deps.Pool).ListPublishableAssets(ctx, &listingID)
	if err != nil {
		return 0, fmt.Errorf("media: listing the publishable images of listing %s: %w", listingID, err)
	}
	var failures []error
	for _, id := range ids {
		err := m.withAssetLock(ctx, id, func(ctx context.Context) error {
			row, err := m.loadForWork(ctx, id)
			if err != nil {
				return err
			}
			done, err := m.publish(ctx, row, false)
			if done {
				published++
			}
			return err
		})
		if err != nil {
			// One image that fails must not hold the others back.
			failures = append(failures, err)
		}
	}
	return published, errors.Join(failures...)
}

// publishable reports whether the row meets what the schema demands of a
// published asset. MarkPublished repeats every condition in the database.
func publishable(asset store.MediaAsset) bool {
	return asset.Visibility == visibilityPublic &&
		asset.Status == StatusReady &&
		asset.MetadataStripped &&
		asset.ListingID != nil && asset.Width != nil && asset.Height != nil &&
		(asset.ScanStatus == ScanClean || asset.ScanStatus == ScanSkippedLocal) &&
		(asset.RedactionStatus == RedactionNotRequired || asset.RedactionStatus == RedactionRedacted)
}

// publish copies the renditions of one image to the public bucket and marks it
// published. It reports whether it did. The caller holds the asset lock and read
// the row with loadForWork, so the asset names no public renditions of old.
//
// Unless trusted, the image's listing must be approved and not yet frozen.
func (m *Module) publish(ctx context.Context, row store.GetAssetRow, trusted bool) (bool, error) {
	asset := row.MediaAsset
	if !publishable(asset) {
		return false, nil
	}
	if !trusted && (deref(row.ListingStatus) != "approved" || row.ListingFrozenAt != nil) {
		return false, nil
	}

	// A published object is cached for a year and never rewritten, so each
	// publication has names of its own.
	revision := randomHex(6)
	plan := planRenditions(int(*asset.Width), int(*asset.Height))
	derivatives := make([]derivative, 0, len(plan))
	written := make([]string, 0, len(plan))
	undo := func() {
		for _, key := range written {
			m.discard(ctx, storage.Public, key)
		}
	}
	rerendered := false
	for i := len(plan) - 1; i >= 0; i-- { // widest first, as the column lists them
		target := plan[i]
		data, err := m.readObject(ctx, storage.Private, renditionKey(asset.ID, target.width), maxRenditionBytes)
		if errors.Is(err, storage.ErrNotFound) && !rerendered {
			// The stored renditions are not the ones the plan names (the set
			// of widths changed since they were made). Make them again.
			rerendered = true
			if _, err := m.renderAndStore(ctx, asset); err != nil {
				undo()
				return false, fmt.Errorf("media: rendering asset %s again for publication: %w", asset.ID, err)
			}
			data, err = m.readObject(ctx, storage.Private, renditionKey(asset.ID, target.width), maxRenditionBytes)
		}
		if err != nil {
			undo()
			return false, fmt.Errorf("media: reading a rendition of asset %s: %w", asset.ID, err)
		}
		key := publicKey(*asset.ListingID, asset.ID, target.width, revision)
		if err := m.putObject(ctx, storage.Public, key, bytes.NewReader(data), int64(len(data)), TypeJPEG); err != nil {
			undo()
			return false, fmt.Errorf("media: publishing a rendition of asset %s: %w", asset.ID, err)
		}
		written = append(written, key)
		derivatives = append(derivatives, derivative{
			Width: target.width, Height: target.height, Key: key, Bytes: int64(len(data)), Format: "jpeg",
		})
	}
	encoded, err := json.Marshal(derivatives)
	if err != nil {
		undo()
		return false, fmt.Errorf("media: encoding the renditions of asset %s: %w", asset.ID, err)
	}

	var changed int64
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		changed, err = store.New(tx).MarkPublished(ctx, store.MarkPublishedParams{
			ID: asset.ID, Derivatives: encoded, SeenAt: asset.UpdatedAt, Trusted: trusted,
		})
		if err != nil || changed == 0 {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			ActorKind:  audit.ActorSystem,
			Action:     audit.ActionMediaPublished,
			TargetType: audit.TargetMediaAsset,
			TargetID:   asset.ID.String(),
			Metadata: map[string]any{
				"listing_id":       asset.ListingID.String(),
				"renditions":       len(derivatives),
				"redaction_status": asset.RedactionStatus,
				"trusted_import":   trusted,
			},
		})
	})
	if err != nil || changed == 0 {
		// Not published after all: the asset changed while its files were
		// copied, or its listing froze. What was copied must not stay public.
		undo()
		if pg.IsRestrictViolation(err) {
			return false, jobs.Permanent(fmt.Errorf("media: asset %s belongs to a frozen listing and cannot be published: %w", asset.ID, err))
		}
		if err != nil {
			return false, fmt.Errorf("media: marking asset %s published: %w", asset.ID, err)
		}
		return false, nil
	}
	return true, nil
}

// purgePublic deletes the public renditions an asset still names although it is
// no longer published, then clears the names. It reports whether it changed the
// row. The caller holds the asset lock.
//
// On a frozen listing the schema lets nothing but the take-down columns change,
// so the names stay as dead references; the files are gone all the same.
func (m *Module) purgePublic(ctx context.Context, row store.GetAssetRow) (changed bool, err error) {
	asset := row.MediaAsset
	stale := decodeDerivatives(asset.Derivatives)
	if asset.Status == StatusPublished || len(stale) == 0 {
		return false, nil
	}
	for _, d := range stale {
		if err := m.deleteObject(ctx, storage.Public, d.Key); err != nil {
			return false, fmt.Errorf("media: deleting a public rendition of asset %s: %w", asset.ID, err)
		}
	}
	if asset.Visibility == visibilityPublic && row.ListingFrozenAt != nil {
		return false, nil
	}
	cleared, err := store.New(m.deps.Pool).ClearDerivatives(ctx, store.ClearDerivativesParams{ID: asset.ID, Derivatives: asset.Derivatives})
	if pg.IsRestrictViolation(err) {
		return false, nil // the listing froze meanwhile
	}
	if err != nil {
		return false, fmt.Errorf("media: clearing the renditions of asset %s: %w", asset.ID, err)
	}
	return cleared > 0, nil
}

// cleanupAsset is the handler of JobCleanup.
func (m *Module) cleanupAsset(ctx context.Context, id uuid.UUID) error {
	return m.withAssetLock(ctx, id, func(ctx context.Context) error {
		// Reading the asset for work is what deletes them.
		_, err := m.loadForWork(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
}
