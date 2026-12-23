package auctions

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/auctions/store"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// JobAuctionPublished is the job the bidding domain enqueues when it publishes an
// auction (docs/ARCHITECTURE.md, section 10). Its payload is AuctionPublishedJob.
const JobAuctionPublished = "auction.published"

// AuctionPublishedJob is the payload of JobAuctionPublished.
type AuctionPublishedJob struct {
	AuctionID uuid.UUID `json:"auction_id"`
}

// This domain's own jobs: one per watched lot, enqueued by the periodic task.
const (
	jobClosingSoon  = "auctions.closing_soon"
	jobStartingSoon = "auctions.starting_soon"
)

const (
	// closingSoonWindow is how long before its deadline the watchers of a lot are
	// reminded of it.
	closingSoonWindow = time.Hour
	// startingSoonWindow is how long before bidding opens they are told.
	startingSoonWindow = 15 * time.Minute
	// alertBatchSize is how many saved searches are tested per statement batch.
	alertBatchSize = 200
)

// alertPhases are the phases a lot can be in when its publication is announced:
// not yet started or, when the job ran late, already open.
var alertPhases = []string{string(lotview.PhaseUpcoming), string(lotview.PhaseLive)}

// reminderPayload is the payload of the two reminder jobs.
type reminderPayload struct {
	AuctionID uuid.UUID `json:"auction_id"`
}

// matchSavedSearches handles JobAuctionPublished: it tests every saved search that
// asks for alerts against the new lot and enqueues one saved_search_match notice
// for each that matches.
//
// A search matches when the lot satisfies its filters, as GET /v1/auctions would
// decide it for the live or the upcoming view; the same statement decides both. A
// search saved on the results view asks about lots that have ended and never
// matches a new one. The seller's own searches are skipped: they know about their
// lot.
//
// The work is one transaction and every notice carries the search and the lot in
// its dedupe key, so a job that runs twice tells nobody twice.
func (m *Module) matchSavedSearches(ctx context.Context, job jobs.Job) error {
	var payload AuctionPublishedJob
	if err := job.Decode(&payload); err != nil {
		return err
	}
	if payload.AuctionID == uuid.Nil {
		return jobs.Permanent(errors.New("auctions: the auction.published job names no auction"))
	}
	return pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		lot, err := q.GetLotForAlerts(ctx, payload.AuctionID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			// Not public (any more): there is nothing to announce.
			return nil
		case err != nil:
			return fmt.Errorf("auctions: reading auction %s: %w", payload.AuctionID, err)
		}
		if lot.Phase != string(lotview.PhaseUpcoming) && lot.Phase != string(lotview.PhaseLive) {
			return nil
		}
		ref, err := m.lots.Ref(ctx, tx, lot.AuctionID)
		if err != nil {
			return err
		}

		after := uuid.Nil
		for {
			searches, err := q.ListAlertingSavedSearches(ctx, store.ListAlertingSavedSearchesParams{AfterID: after, BatchSize: alertBatchSize})
			if err != nil {
				return fmt.Errorf("auctions: reading saved searches: %w", err)
			}
			for _, search := range searches {
				after = search.ID
				if search.UserID == lot.SellerUserID {
					continue
				}
				f, err := decodeFilters(search.Params)
				if err != nil {
					// One unreadable row must not keep every other owner uninformed.
					m.deps.Logger.ErrorContext(ctx, "auctions: a saved search is skipped: its stored filters cannot be read",
						"saved_search_id", search.ID, "error", err.Error())
					continue
				}
				if f.View == viewResults {
					continue
				}
				matched, err := matchesLot(ctx, tx, f, lot.AuctionID)
				if err != nil {
					return err
				}
				if !matched {
					continue
				}
				if err := notify.Enqueue(ctx, tx, notify.Notice{
					UserID:    search.UserID,
					Type:      notify.SavedSearchMatch,
					DedupeKey: search.ID.String() + ":" + lot.AuctionID.String(),
					Link:      lotview.CanonicalPath(ref.LotNumber, ref.Slug),
					Data: map[string]any{
						"saved_search_id": search.ID.String(),
						"search_name":     search.Name,
						"auction_id":      lot.AuctionID.String(),
						"lot_title":       ref.Title,
						"match_count":     1,
						// How the owner chose to hear about this search. The
						// account-wide preferences still apply on top.
						"notify_in_app": search.NotifyInApp,
						"notify_email":  search.NotifyEmail,
					},
				}); err != nil {
					return err
				}
				if err := q.MarkSavedSearchNotified(ctx, search.ID); err != nil {
					return fmt.Errorf("auctions: marking saved search %s as notified: %w", search.ID, err)
				}
			}
			if len(searches) < alertBatchSize {
				return nil
			}
		}
	})
}

// matchesLot reports whether one published lot satisfies a set of saved filters,
// in whichever of the two open views it is.
func matchesLot(ctx context.Context, q pg.DBTX, f filters, auctionID uuid.UUID) (bool, error) {
	params := f.searchParams()
	params.Phases = alertPhases
	params.Results = []string{}
	params.OnlyAuctionID = &auctionID
	params.Sort = sortNewest
	params.PageLimit, params.PageOffset = 1, 0
	ids, _, err := search(ctx, q, params)
	return len(ids) == 1, err
}

// scheduleWatchlistReminders is the periodic task. It finds the watched lots whose
// deadline, or whose start, is near and enqueues one job per lot. The job's dedupe
// key is the memory that the lot has been dealt with: the task can run every
// minute, on any worker, after any downtime, and each lot is still announced once.
func (m *Module) scheduleWatchlistReminders(ctx context.Context) error {
	q := m.queries()
	closing, err := q.ListWatchedLotsEndingWithin(ctx, int32(closingSoonWindow.Seconds()))
	if err != nil {
		return fmt.Errorf("auctions: finding watched lots that end soon: %w", err)
	}
	for _, id := range closing {
		if _, err := jobs.Enqueue(ctx, m.deps.Pool, jobClosingSoon, reminderPayload{AuctionID: id},
			jobs.DedupeKey(jobClosingSoon+":"+id.String())); err != nil {
			return fmt.Errorf("auctions: scheduling the closing reminder of auction %s: %w", id, err)
		}
	}
	starting, err := q.ListWatchedLotsStartingWithin(ctx, int32(startingSoonWindow.Seconds()))
	if err != nil {
		return fmt.Errorf("auctions: finding watched lots that start soon: %w", err)
	}
	for _, id := range starting {
		if _, err := jobs.Enqueue(ctx, m.deps.Pool, jobStartingSoon, reminderPayload{AuctionID: id},
			jobs.DedupeKey(jobStartingSoon+":"+id.String())); err != nil {
			return fmt.Errorf("auctions: scheduling the start reminder of auction %s: %w", id, err)
		}
	}
	return nil
}

// notifyClosingSoon handles jobClosingSoon: it tells the watchers of a lot that
// its deadline is near. A lot that has meanwhile closed or been cancelled is left
// alone.
func (m *Module) notifyClosingSoon(ctx context.Context, job jobs.Job) error {
	return m.remindWatchers(ctx, job, lotview.PhaseLive, func(lot store.GetLotForAlertsRow, ref lotview.LotRef) notify.Notice {
		data := map[string]any{
			"auction_id": lot.AuctionID.String(),
			"ends_at":    lot.EndsAt.UTC().Format(time.RFC3339),
			"lot_number": ref.LotNumber,
			"lot_title":  ref.Title,
		}
		if lot.CurrentBidMinor != nil {
			data["current_bid_minor"], data["currency"] = *lot.CurrentBidMinor, lot.Currency
		}
		// One reminder per lot, whoever sends it and however often the deadline
		// is extended afterwards.
		return notify.Notice{Type: notify.ClosingSoon, DedupeKey: lot.AuctionID.String(), Data: data}
	})
}

// notifyStartingSoon handles jobStartingSoon: it tells the watchers of a lot that
// bidding is about to open.
func (m *Module) notifyStartingSoon(ctx context.Context, job jobs.Job) error {
	return m.remindWatchers(ctx, job, lotview.PhaseUpcoming, func(lot store.GetLotForAlertsRow, ref lotview.LotRef) notify.Notice {
		return notify.Notice{
			Type:      notify.WatchlistStarting,
			DedupeKey: lot.AuctionID.String(),
			Data: map[string]any{
				"auction_id": lot.AuctionID.String(),
				"starts_at":  lot.StartsAt.UTC().Format(time.RFC3339),
				"lot_number": ref.LotNumber,
				"lot_title":  ref.Title,
			},
		}
	})
}

// remindWatchers enqueues one notice per watcher of a lot, provided the lot is
// still in the phase the reminder is about.
func (m *Module) remindWatchers(ctx context.Context, job jobs.Job, phase lotview.AuctionPhase,
	build func(store.GetLotForAlertsRow, lotview.LotRef) notify.Notice) error {
	var payload reminderPayload
	if err := job.Decode(&payload); err != nil {
		return err
	}
	return pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		lot, err := q.GetLotForAlerts(ctx, payload.AuctionID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return nil
		case err != nil:
			return fmt.Errorf("auctions: reading auction %s: %w", payload.AuctionID, err)
		}
		if lot.Phase != string(phase) {
			return nil
		}
		ref, err := m.lots.Ref(ctx, tx, lot.AuctionID)
		if err != nil {
			return err
		}
		watchers, err := q.ListWatchers(ctx, lot.AuctionID)
		if err != nil {
			return fmt.Errorf("auctions: reading the watchers of auction %s: %w", lot.AuctionID, err)
		}
		notice := build(lot, ref)
		notice.Link = lotview.CanonicalPath(ref.LotNumber, ref.Slug)
		for _, userID := range watchers {
			notice.UserID = userID
			if err := notify.Enqueue(ctx, tx, notice); err != nil {
				return err
			}
		}
		return nil
	})
}
