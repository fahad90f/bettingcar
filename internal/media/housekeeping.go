package media

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/media/store"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/storage"
)

// TaskHousekeeping is the periodic task of this domain.
const TaskHousekeeping = "media.housekeeping"

const (
	housekeepingEvery = 10 * time.Minute

	// reservationGrace is how long past its expiry a reservation is kept, so
	// that a slow upload that began in time still finds its row.
	reservationGrace = 30 * time.Minute

	// refusedRetention is how long the file of a refused or withdrawn upload is
	// kept: "Upload rejected or replaced: 30 days" in
	// docs/policies/data-retention.md, section 4, "Original uploads".
	refusedRetention = 30 * 24 * time.Hour

	// stuckAfter is how long an asset may sit in quarantine or processing before
	// its job is queued again. A job gives up after about twenty minutes of
	// retries, which a scanner outage can outlast.
	stuckAfter = 30 * time.Minute
	// staleAfter is how long public renditions of an asset that is no longer
	// published may linger before their deletion is queued again.
	staleAfter = 10 * time.Minute

	sweepBatch = 200

	// Audit entries of the sweep: one per run and category, with a count and
	// nothing of what was removed.
	actionRetentionPurged = "media.retention_purged"
	targetRetention       = "media_retention"
	categoryReservations  = "expired_reservations"
	categoryRefused       = "refused_upload_files"
)

// housekeep is the periodic sweep. Its four parts are independent: one that
// fails does not stop the others, and all of them are safe to repeat.
func (m *Module) housekeep(ctx context.Context) error {
	_, err := m.sweep(ctx)
	return err
}

// SweepResult says what one run of the sweep did.
type SweepResult struct {
	// ReservationsDeleted counts reservations that never received a file.
	ReservationsDeleted int
	// FilesPurged counts refused and withdrawn uploads whose stored file was
	// deleted at the end of its retention period.
	FilesPurged int
	// Requeued counts assets whose processing was queued again.
	Requeued int
	// CleanupsQueued counts assets whose public renditions are to be deleted.
	CleanupsQueued int
}

func (m *Module) sweep(ctx context.Context) (SweepResult, error) {
	var result SweepResult
	var failures []error
	run := func(part func(context.Context, *SweepResult) error) {
		if err := part(ctx, &result); err != nil {
			failures = append(failures, err)
		}
	}
	run(m.dropExpiredReservations)
	run(m.purgeRefusedFiles)
	run(m.requeueStuck)
	run(m.requeueCleanups)
	return result, errors.Join(failures...)
}

// dropExpiredReservations deletes the reservations nobody sent a file for.
func (m *Module) dropExpiredReservations(ctx context.Context, result *SweepResult) error {
	return pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		ids, err := store.New(tx).DeleteExpiredReservations(ctx, (reservationTTL + reservationGrace).Seconds())
		if err != nil {
			return fmt.Errorf("media: deleting expired reservations: %w", err)
		}
		result.ReservationsDeleted = len(ids)
		return recordPurge(ctx, tx, categoryReservations, len(ids), reservationTTL+reservationGrace)
	})
}

// purgeRefusedFiles deletes from storage the files of uploads that were refused
// or withdrawn more than the retention period ago, and tombstones their rows as
// far as the schema lets it.
func (m *Module) purgeRefusedFiles(ctx context.Context, result *SweepResult) error {
	ids, err := store.New(m.deps.Pool).ListPurgeableOriginals(ctx, store.ListPurgeableOriginalsParams{
		OlderThanSeconds: refusedRetention.Seconds(), Batch: sweepBatch,
	})
	if err != nil {
		return fmt.Errorf("media: listing files past their retention: %w", err)
	}
	var failures []error
	for _, id := range ids {
		purged, err := m.purgeFile(ctx, id)
		if err != nil {
			failures = append(failures, err)
		}
		if purged {
			result.FilesPurged++
		}
	}
	if err := recordPurge(ctx, m.deps.Pool, categoryRefused, result.FilesPurged, refusedRetention); err != nil {
		failures = append(failures, err)
	}
	return errors.Join(failures...)
}

// purgeFile deletes the stored file of one refused or withdrawn upload, and the
// renditions made from it. The file goes first and the row is marked afterwards,
// so purged_at never claims a deletion that did not happen.
func (m *Module) purgeFile(ctx context.Context, id uuid.UUID) (purged bool, err error) {
	err = m.withAssetLock(ctx, id, func(ctx context.Context) error {
		q := store.New(m.deps.Pool)
		row, err := q.GetAsset(ctx, id)
		if err != nil {
			return fmt.Errorf("media: reading asset %s: %w", id, err)
		}
		asset := row.MediaAsset
		refused := asset.Status == StatusRejected || asset.Status == StatusRemoved
		if !refused || asset.OriginalKey == nil || asset.PurgedAt != nil || asset.PublishedAt != nil {
			return nil
		}
		// A relisted vehicle's uploads refer to the files of the listing they were
		// copied from. The last upload to go takes the file with it.
		sharing, err := q.CountAssetsSharingOriginal(ctx, store.CountAssetsSharingOriginalParams{OriginalKey: *asset.OriginalKey, AssetID: id})
		if err != nil {
			return fmt.Errorf("media: looking for other uses of the file of asset %s: %w", id, err)
		}
		if sharing == 0 {
			if err := m.deleteObject(ctx, storage.Private, *asset.OriginalKey); err != nil {
				return fmt.Errorf("media: deleting the file of asset %s: %w", id, err)
			}
		}
		if asset.Visibility == visibilityPublic {
			widths := append([]int{}, renditionWidths...)
			if asset.Width != nil {
				widths = append(widths, int(*asset.Width))
			}
			for _, width := range widths {
				if err := m.deleteObject(ctx, storage.Private, renditionKey(id, width)); err != nil {
					return fmt.Errorf("media: deleting a rendition of asset %s: %w", id, err)
				}
			}
		}
		var changed int64
		if asset.Visibility == visibilityPublic && row.ListingFrozenAt != nil {
			// Publication froze the row: purged_at is all that may be set. The
			// key and the file name stay as dead references.
			changed, err = q.MarkPurgedOnFrozenListing(ctx, id)
		} else {
			changed, err = q.MarkPurged(ctx, id)
		}
		if err != nil {
			return fmt.Errorf("media: recording the purge of asset %s: %w", id, err)
		}
		purged = changed > 0
		return nil
	})
	return purged, err
}

// recordPurge writes the audit entry of one category of one run: how many were
// removed and under which period, and nothing that identifies what they were.
// A run that removed nothing leaves no entry.
func recordPurge(ctx context.Context, db audit.DB, category string, count int, olderThan time.Duration) error {
	if count == 0 {
		return nil
	}
	return audit.Record(ctx, db, audit.Entry{
		ActorKind:  audit.ActorSystem,
		Action:     actionRetentionPurged,
		TargetType: targetRetention,
		TargetID:   category,
		Metadata:   map[string]any{"count": count, "older_than_hours": int(olderThan.Hours()), "task": TaskHousekeeping},
	})
}

// requeueStuck queues the processing of assets that have waited too long: at
// most once an hour each, however often the sweep runs.
func (m *Module) requeueStuck(ctx context.Context, result *SweepResult) error {
	ids, err := store.New(m.deps.Pool).ListStuckAssets(ctx, store.ListStuckAssetsParams{
		OlderThanSeconds: stuckAfter.Seconds(), Batch: sweepBatch,
	})
	if err != nil {
		return fmt.Errorf("media: listing assets stuck in the pipeline: %w", err)
	}
	queued, err := m.enqueueHourly(ctx, JobProcess, ids)
	result.Requeued = queued
	return err
}

// requeueCleanups queues the deletion of public renditions that an asset no
// longer published still names, in case the job queued with the change was lost.
func (m *Module) requeueCleanups(ctx context.Context, result *SweepResult) error {
	ids, err := store.New(m.deps.Pool).ListAssetsWithStaleRenditions(ctx, store.ListAssetsWithStaleRenditionsParams{
		OlderThanSeconds: staleAfter.Seconds(), Batch: sweepBatch,
	})
	if err != nil {
		return fmt.Errorf("media: listing assets with stale public renditions: %w", err)
	}
	queued, err := m.enqueueHourly(ctx, JobCleanup, ids)
	result.CleanupsQueued = queued
	return err
}

// enqueueHourly enqueues one job per asset, deduplicated per hour of the
// database clock.
func (m *Module) enqueueHourly(ctx context.Context, kind string, ids []uuid.UUID) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	now, err := pg.ClockNow(ctx, m.deps.Pool)
	if err != nil {
		return 0, err
	}
	hour := now.UTC().Format("2006010215")
	for i, id := range ids {
		key := kind + ":sweep:" + id.String() + ":" + hour
		if _, err := jobs.Enqueue(ctx, m.deps.Pool, kind, assetJob{AssetID: id}, jobs.DedupeKey(key)); err != nil {
			return i, err
		}
	}
	return len(ids), nil
}
