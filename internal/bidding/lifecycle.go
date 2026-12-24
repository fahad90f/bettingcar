package bidding

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fahad90f/bettingcar/internal/bidding/store"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// Starting and closing (docs/ARCHITECTURE.md section 5.3).
//
// Neither decides whether a bid is accepted: that is the clock check of the bid
// transaction, which holds whether or not a worker has run. A lot whose deadline
// has passed takes no more bids from that instant; the public phase is
// "confirming" until a closer commits the outcome.
//
// Both are idempotent and safe to run from any number of workers at once. Each
// auction is handled in its own transaction under its row lock, the clock is read
// again after the lock, and a transaction that fails for any reason leaves the
// auction exactly as it was, to be picked up by the next pass.

const (
	// lifecycleInterval is how often the start and closing loops look for work.
	lifecycleInterval = 500 * time.Millisecond
	// sweepInterval is how often the periodic sweep repeats the same work, in case
	// a loop has stopped.
	sweepInterval = 15 * time.Second
	// lifecycleBatch is how many lots are read at a time. A pass goes on until it
	// has tried every lot that is due, so that lots which cannot be started or
	// closed never keep the ones behind them waiting.
	lifecycleBatch = 100
	// lifecycleLockWait is how long a start or a close waits for a lock before it
	// leaves the lot to the next pass. A bid holds one for milliseconds; a session
	// that has lost its client can hold one until the database ends it, and must
	// not stop every other lot from closing meanwhile.
	lifecycleLockWait = 2 * time.Second

	taskSweep = "bidding.sweep_auctions"

	decidedByClosingWorker = "closing_worker"
	decidedByCancellation  = "staff_cancellation"
	decidedByApproval      = "two_person_approval"
)

// errNoSettlementOpener stops a sale from being closed without its settlement.
var errNoSettlementOpener = errors.New("bidding: no settlement opener is connected; a sold lot cannot be closed without its settlement")

// runEvery calls pass until ctx ends. A failing pass is logged and the next one
// tries again: the work is found from the table every time.
func (m *Module) runEvery(ctx context.Context, name string, pass func(context.Context) (int, error)) error {
	ticker := time.NewTicker(lifecycleInterval)
	defer ticker.Stop()
	for {
		if _, err := pass(ctx); err != nil && ctx.Err() == nil {
			m.deps.Logger.Error("bidding: "+name+" pass failed; it will be tried again", "error", err.Error())
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// sweep is the periodic task behind both loops: it starts what is due to start
// and closes what is due to close. It is what recovers overdue auctions when a
// worker comes up after an outage.
func (m *Module) sweep(ctx context.Context) error {
	_, startErr := m.StartDue(ctx)
	_, closeErr := m.CloseDue(ctx)
	return errors.Join(startErr, closeErr)
}

// StartDue moves every scheduled auction whose start time has come to live and
// returns how many it started. A failure on one auction does not stop the others;
// the failures are returned together.
func (m *Module) StartDue(ctx context.Context) (int, error) {
	started, err := m.eachDue(ctx, m.startAuction, func(after dueAuction) ([]dueAuction, error) {
		rows, err := store.New(m.deps.Pool).ListAuctionsDueToStart(ctx, store.ListAuctionsDueToStartParams{
			AfterTime: after.at, AfterID: after.id, MaxRows: m.batch,
		})
		due := make([]dueAuction, len(rows))
		for i, row := range rows {
			due[i] = dueAuction{at: row.StartsAt, id: row.ID}
		}
		return due, err
	})
	if err != nil {
		return started, fmt.Errorf("bidding: starting auctions: %w", err)
	}
	return started, nil
}

// dueAuction is a lot that is due to start or to close, and since when.
type dueAuction struct {
	at time.Time
	id uuid.UUID
}

// eachDue carries out one pass: it reads the lots that are due, batch by batch,
// and handles each in a transaction of its own. It returns how many it changed. A
// failure on one lot does not stop the others; the failures are returned together.
// A lot somebody else holds locked is left for the next pass.
func (m *Module) eachDue(ctx context.Context, handle func(context.Context, uuid.UUID) (bool, error),
	list func(after dueAuction) ([]dueAuction, error)) (changed int, err error) {
	var (
		last     dueAuction
		failures []error
	)
	for {
		batch, err := list(last)
		if err != nil {
			return changed, errors.Join(append(failures, fmt.Errorf("listing what is due: %w", err))...)
		}
		for _, due := range batch {
			did, err := handle(ctx, due.id)
			switch {
			case lockTimeout(err):
				m.deps.Logger.Warn("bidding: an auction is locked by another transaction; it is left for the next pass", "auction_id", due.id)
			case err != nil:
				failures = append(failures, fmt.Errorf("auction %s: %w", due.id, err))
			case did:
				changed++
			}
			last = due
		}
		if len(batch) < int(m.batch) || ctx.Err() != nil {
			return changed, errors.Join(failures...)
		}
	}
}

// lockTimeout reports whether a statement gave up waiting for a lock.
func lockTimeout(err error) bool {
	const lockNotAvailable = "55P03"
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	return ok && pgErr.Code == lockNotAvailable
}

// startAuction marks one auction live, if it still is scheduled and its window
// is open by the database clock.
func (m *Module) startAuction(ctx context.Context, auctionID uuid.UUID) (started bool, err error) {
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := q.LimitLockWait(ctx, lifecycleLockWait.Milliseconds()); err != nil {
			return err
		}
		row, err := q.LockAuctionForClose(ctx, auctionID)
		if err != nil {
			return err
		}
		now, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}
		// A bid may have started it, or its deadline may already have gone, in
		// which case the closer takes it from here.
		if row.Status != statusScheduled || now.Before(row.StartsAt) || !now.Before(row.EndsAt) {
			return nil
		}
		if err := q.StartAuction(ctx, auctionID); err != nil {
			return err
		}
		state, err := m.stateIn(ctx, tx, auctionID)
		if err != nil {
			return err
		}
		if err := m.recordEvent(ctx, tx, auctionID, row.Version+1, eventStarted, state); err != nil {
			return err
		}
		started = true
		return audit.Record(ctx, tx, audit.Entry{
			ActorKind:  audit.ActorSystem,
			Action:     audit.ActionAuctionStarted,
			TargetType: audit.TargetAuction,
			TargetID:   auctionID.String(),
			Metadata:   map[string]any{"lot_number": row.LotNumber, "auction_version": row.Version + 1},
		})
	})
	return started, err
}

// CloseDue closes every auction whose deadline has passed and returns how many it
// closed. It is the closing worker's whole job and may run anywhere, any number
// of times: an auction another worker closed, or one a late bid extended, is
// simply left alone.
func (m *Module) CloseDue(ctx context.Context) (int, error) {
	closed, err := m.eachDue(ctx, m.CloseAuction, func(after dueAuction) ([]dueAuction, error) {
		rows, err := store.New(m.deps.Pool).ListAuctionsDueToClose(ctx, store.ListAuctionsDueToCloseParams{
			AfterTime: after.at, AfterID: after.id, MaxRows: m.batch,
		})
		due := make([]dueAuction, len(rows))
		for i, row := range rows {
			due[i] = dueAuction{at: row.EndsAt, id: row.ID}
		}
		return due, err
	})
	if err != nil {
		return closed, fmt.Errorf("bidding: closing auctions: %w", err)
	}
	return closed, nil
}

// CloseAuction closes one auction if, and only if, its deadline has passed by
// the database clock read under the row lock. It reports whether this call closed
// it.
//
// The outcome is derived from the ledger, never chosen: the highest accepted bid
// wins when it meets the reserve or there is none; otherwise the lot is unsold and
// nobody is charged. A sold lot opens its settlement inside the same transaction,
// so a sale and its settlement commit together or not at all.
func (m *Module) CloseAuction(ctx context.Context, auctionID uuid.UUID) (closed bool, err error) {
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := q.LimitLockWait(ctx, lifecycleLockWait.Milliseconds()); err != nil {
			return fmt.Errorf("bidding: limiting the wait for auction %s: %w", auctionID, err)
		}
		row, err := q.LockAuctionForClose(ctx, auctionID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("bidding: locking auction %s: %w", auctionID, err)
		}
		if row.Status != statusScheduled && row.Status != statusLive {
			return nil // closed or cancelled while this closer waited for the lock
		}
		now, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}
		if now.Before(row.EndsAt) {
			return nil // a bid extended the deadline while this closer waited
		}
		parties := []uuid.UUID{row.SellerUserID}
		if row.LeaderUserID != nil {
			parties = append(parties, *row.LeaderUserID)
		}
		if err := q.HoldParties(ctx, parties); err != nil {
			return fmt.Errorf("bidding: holding the accounts of the sale: %w", err)
		}

		result := OutcomeOf(row.BidCount, row.CurrentBidMinor, row.ReserveMinor)
		outcome := store.InsertOutcomeParams{
			AuctionID:        auctionID,
			Result:           result,
			FinalAmountMinor: row.CurrentBidMinor,
			DecidedBy:        decidedByClosingWorker,
		}
		if result == resultSold {
			outcome.WinningBidID, outcome.WinnerUserID = row.CurrentBidID, row.LeaderUserID
		}
		if _, err := q.InsertOutcome(ctx, outcome); err != nil {
			return fmt.Errorf("bidding: recording the outcome: %w", err)
		}
		if err := q.CloseAuction(ctx, store.CloseAuctionParams{ID: auctionID, ClosedAt: &now}); err != nil {
			return fmt.Errorf("bidding: closing the auction: %w", err)
		}
		if err := q.CompleteListing(ctx, row.ListingID); err != nil {
			return fmt.Errorf("bidding: completing the listing: %w", err)
		}
		if result == resultSold {
			if m.settlements == nil {
				return errNoSettlementOpener
			}
			if err := m.settlements.OpenForSoldAuction(ctx, tx, auctionID, now); err != nil {
				return fmt.Errorf("bidding: opening the settlement: %w", err)
			}
		}

		version := row.Version + 1
		state, err := m.stateIn(ctx, tx, auctionID)
		if err != nil {
			return err
		}
		if err := m.recordEvent(ctx, tx, auctionID, version, eventClosed, state); err != nil {
			return err
		}
		if err := m.notifyClosed(ctx, tx, row, result, version); err != nil {
			return err
		}
		closed = true
		return audit.Record(ctx, tx, audit.Entry{
			ActorKind:  audit.ActorSystem,
			Action:     audit.ActionAuctionClosed,
			TargetType: audit.TargetAuction,
			TargetID:   auctionID.String(),
			Metadata: map[string]any{
				"lot_number":      row.LotNumber,
				"result":          result,
				"bid_count":       row.BidCount,
				"auction_version": version,
			},
		})
	})
	return closed, err
}

// notifyClosed tells everyone who has a stake in a closed lot: the winner, the
// other bidders and the seller. What it says about a reserve is only whether it
// was met, in the public terms; the value appears nowhere.
func (m *Module) notifyClosed(ctx context.Context, tx pgx.Tx, row store.LockAuctionForCloseRow, result string, version int64) error {
	q := store.New(tx)
	lot, err := m.lotNaming(ctx, q, row.ID)
	if err != nil {
		return err
	}
	bidders, err := q.ListAuctionBidders(ctx, row.ID)
	if err != nil {
		return fmt.Errorf("bidding: listing the bidders: %w", err)
	}
	key := row.ID.String() + ":closed"
	// The two parties of a sale are told by the settlement that has just been opened
	// for it, with the total and the deadline. The notices below carry the same key,
	// so each party hears once.
	saleKey := row.ID.String()
	base := func() map[string]any {
		return map[string]any{
			"auction_id": row.ID,
			"lot_number": lot.LotNumber,
			"lot_title":  lot.Title,
			"currency":   row.Currency,
		}
	}

	for _, bidder := range bidders {
		won := result == resultSold && row.LeaderUserID != nil && bidder.UserID == *row.LeaderUserID
		standing := standingClosedUnsold
		switch {
		case won:
			standing = standingWon
		case result == resultSold:
			standing = standingLost
		}
		if err := m.notifyStanding(ctx, q, bidder.UserID, row.ID, lot.LotNumber, standing, version); err != nil {
			return err
		}
		data := base()
		notice := notify.Notice{UserID: bidder.UserID, Type: notify.AuctionLost, DedupeKey: key, Link: lot.path(), Data: data}
		if won {
			notice.Type, notice.DedupeKey = notify.AuctionWon, saleKey
			data["amount_minor"] = *row.CurrentBidMinor
		} else if row.CurrentBidMinor != nil {
			data["final_amount_minor"] = *row.CurrentBidMinor
			data["result"] = result
			if row.ReserveMinor != nil {
				data["reserve_status"] = reserveWording(result)
			}
		}
		if err := notify.Enqueue(ctx, tx, notice); err != nil {
			return fmt.Errorf("bidding: %w", err)
		}
	}

	data := base()
	notice := notify.Notice{UserID: row.SellerUserID, Type: notify.AuctionUnsoldSeller, DedupeKey: key, Link: lot.path(), Data: data}
	if result == resultSold {
		notice.Type, notice.DedupeKey = notify.AuctionSoldSeller, saleKey
		data["amount_minor"] = *row.CurrentBidMinor
	} else {
		data["result"] = result
		if row.CurrentBidMinor != nil {
			data["highest_bid_minor"] = *row.CurrentBidMinor
		}
	}
	if row.ReserveMinor != nil {
		data["reserve_status"] = reserveWording(result)
	}
	if err := notify.Enqueue(ctx, tx, notice); err != nil {
		return fmt.Errorf("bidding: %w", err)
	}
	return nil
}

// reserveWording is all a notification ever says about a reserve: the public
// status, in the public words.
func reserveWording(result string) string {
	if result == resultSold {
		return "reserve_met"
	}
	return "reserve_not_met"
}

// cancellation describes one cancellation to carry out.
type cancellation struct {
	reason     string
	approvalID *uuid.UUID
	decidedBy  string
}

// cancelPublished cancels a published auction under its row lock, which the
// caller holds: the outcome, the auction, the listing, the event and the notices,
// in that order. No settlement is opened and nobody is charged. Whether the
// cancellation is allowed at all (a lot that has opened needs two people) was the
// caller's to establish, and the database checks it again.
func (m *Module) cancelPublished(ctx context.Context, tx pgx.Tx, row store.LockAuctionForCloseRow, now time.Time, c cancellation) error {
	q := store.New(tx)
	// The highest offer is recorded with the outcome. It is not a sale price.
	_, err := q.InsertOutcome(ctx, store.InsertOutcomeParams{
		AuctionID:        row.ID,
		Result:           resultCancelled,
		FinalAmountMinor: row.CurrentBidMinor,
		DecidedBy:        c.decidedBy,
	})
	if err != nil {
		return fmt.Errorf("bidding: recording the cancellation: %w", err)
	}
	err = q.CancelPublishedAuction(ctx, store.CancelPublishedAuctionParams{
		ID: row.ID, CancelledAt: &now, CancelReason: &c.reason, CancelApprovalID: c.approvalID,
	})
	if err != nil {
		return fmt.Errorf("bidding: cancelling the auction: %w", err)
	}
	if err := q.CancelListing(ctx, store.CancelListingParams{ID: row.ListingID, ClosedReason: &c.reason}); err != nil {
		return fmt.Errorf("bidding: ending the listing: %w", err)
	}
	version := row.Version + 1
	state, err := m.stateIn(ctx, tx, row.ID)
	if err != nil {
		return err
	}
	if err := m.recordEvent(ctx, tx, row.ID, version, eventCancelled, state); err != nil {
		return err
	}

	lot, err := m.lotNaming(ctx, q, row.ID)
	if err != nil {
		return err
	}
	bidders, err := q.ListAuctionBidders(ctx, row.ID)
	if err != nil {
		return fmt.Errorf("bidding: listing the bidders: %w", err)
	}
	watchers, err := q.ListAuctionWatchers(ctx, row.ID)
	if err != nil {
		return fmt.Errorf("bidding: listing the watchers: %w", err)
	}
	recipients := []uuid.UUID{row.SellerUserID}
	for _, bidder := range bidders {
		recipients = append(recipients, bidder.UserID)
		if err := m.notifyStanding(ctx, q, bidder.UserID, row.ID, lot.LotNumber, standingCancelled, version); err != nil {
			return err
		}
	}
	recipients = append(recipients, watchers...)
	return m.notifyCancelled(ctx, tx, recipients, row.ID, lot, c.reason)
}

// notifyCancelled sends the cancellation notice, once to each recipient.
func (m *Module) notifyCancelled(ctx context.Context, tx pgx.Tx, recipients []uuid.UUID, auctionID uuid.UUID, lot lotNaming, reason string) error {
	told := make(map[uuid.UUID]bool, len(recipients))
	for _, userID := range recipients {
		if told[userID] {
			continue
		}
		told[userID] = true
		err := notify.Enqueue(ctx, tx, notify.Notice{
			UserID:    userID,
			Type:      notify.AuctionCancelled,
			DedupeKey: auctionID.String() + ":cancelled",
			Link:      lot.noticePath(),
			Data: map[string]any{
				"auction_id": auctionID,
				"lot_number": lot.LotNumber,
				"lot_title":  lot.Title,
				"reason":     reason,
			},
		})
		if err != nil {
			return fmt.Errorf("bidding: %w", err)
		}
	}
	return nil
}

// noticePath is the lot page, or nothing for a lot that was never public.
func (l lotNaming) noticePath() string {
	if l.unpublished {
		return ""
	}
	return l.path()
}

func versionKey(auctionID uuid.UUID, version int64) string {
	return auctionID.String() + ":" + strconv.FormatInt(version, 10)
}
