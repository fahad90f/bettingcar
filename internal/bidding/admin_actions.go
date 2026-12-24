package bidding

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/bidding/store"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// What staff can do to an auction: draft it, change the draft, publish it, cancel
// it, and choose where it is featured. Nothing here touches a bid, a deadline of
// a published lot, or a winner; the database would refuse it if it did.

const (
	// JobAuctionPublished is the job enqueued when a lot becomes public. The
	// auctions domain handles it (saved-search alerts); its payload is
	// {"auction_id": "..."} (docs/ARCHITECTURE.md section 10).
	JobAuctionPublished = "auction.published"

	// Audit actions of this domain beyond the platform's list, in its style.
	actionAuctionUpdated  = "auction.updated"
	actionAuctionFeatured = "auction.featured_changed"

	listingApproved = "approved"
)

// auctionPublishedJob is the payload of JobAuctionPublished.
type auctionPublishedJob struct {
	AuctionID uuid.UUID `json:"auction_id"`
}

// draftInput is the contract's AdminAuctionDraftInput. Every property is required:
// the manager confirms each figure the lot is scheduled under, and nothing is
// filled in for them.
type draftInput struct {
	ListingID  string           `json:"listing_id"`
	OpeningBid string           `json:"opening_bid"`
	Increment  string           `json:"increment"`
	Reserve    optional[string] `json:"reserve"`
	StartsAt   string           `json:"starts_at"`
	EndsAt     string           `json:"ends_at"`
	Reason     string           `json:"reason"`
}

// draftPatch is the contract's AdminAuctionDraftPatch. Only the reserve may be
// null, which means none; null for anything else is read as a value left blank and
// refused, not as a property left out.
type draftPatch struct {
	OpeningBid optional[string] `json:"opening_bid"`
	Increment  optional[string] `json:"increment"`
	Reserve    optional[string] `json:"reserve"`
	StartsAt   optional[string] `json:"starts_at"`
	EndsAt     optional[string] `json:"ends_at"`
	Reason     string           `json:"reason"`
}

// reasonInput is the contract's AdminReasonInput.
type reasonInput struct {
	Reason string `json:"reason"`
}

// featuredInput is the contract's AdminAuctionFeaturedInput.
type featuredInput struct {
	Rank   optional[int32] `json:"rank"`
	Reason string          `json:"reason"`
}

// terms is the terms of a draft as staff set them.
type terms struct {
	openingMinor   int64
	incrementMinor int64
	reserveMinor   *int64
	startsAt       time.Time
	endsAt         time.Time
}

// check applies the rules every draft must satisfy, which are also constraints of
// the auctions table: positive amounts in whole bid units, a reserve that is not
// below the opening bid, and an end after the start.
func (t terms) check(problems *fieldErrors, bidUnitMinor int64, currency string) {
	unit := money.Display(bidUnitMinor, currency)
	if t.openingMinor > 0 && !money.IsMultipleOf(t.openingMinor, bidUnitMinor) {
		problems.add("opening_bid", "not_multiple_of_bid_unit", "The opening bid must be a whole multiple of "+unit+".")
	}
	if t.incrementMinor > 0 && !money.IsMultipleOf(t.incrementMinor, bidUnitMinor) {
		problems.add("increment", "not_multiple_of_bid_unit", "The increment must be a whole multiple of "+unit+".")
	}
	if t.reserveMinor != nil && t.openingMinor > 0 && *t.reserveMinor < t.openingMinor {
		problems.add("reserve", "below_opening_bid", "The reserve cannot be below the opening bid.")
	}
	if !t.startsAt.IsZero() && !t.endsAt.IsZero() && !t.endsAt.After(t.startsAt) {
		problems.add("ends_at", "not_after_start", "The end must be after the start.")
	}
}

func staffEntry(p authn.Principal, from origin) audit.Entry {
	return audit.Entry{
		ActorUserID: &p.UserID,
		ActorKind:   audit.ActorStaff,
		ActorRoles:  p.Roles,
		RequestID:   from.requestID,
		IP:          from.ip,
	}
}

// createAdminAuction handles POST /v1/admin/auctions: a draft for an approved
// listing that has no auction yet.
func (m *Module) createAdminAuction(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	var in draftInput
	if err := httpx.DecodeJSON(w, r, &in, maxBodyBytes); err != nil {
		return err
	}
	currency := m.deps.Market.Market.Currency
	bidUnit := m.deps.Market.Bidding.BidUnitMinor

	var problems fieldErrors
	listingID := problems.uuidField("listing_id", in.ListingID)
	draft := terms{
		openingMinor:   problems.amount("opening_bid", in.OpeningBid, currency),
		incrementMinor: problems.amount("increment", in.Increment, currency),
		startsAt:       problems.timestamp("starts_at", in.StartsAt),
		endsAt:         problems.timestamp("ends_at", in.EndsAt),
	}
	switch {
	case !in.Reserve.Set:
		problems.add("reserve", "required", "Send the reserve recorded on the listing, or null for a lot without one.")
	case !in.Reserve.Null:
		reserve := problems.amount("reserve", in.Reserve.Value, currency)
		draft.reserveMinor = &reserve
	}
	reason := problems.reason(in.Reason)
	draft.check(&problems, bidUnit, currency)
	if err := problems.err(); err != nil {
		return err
	}

	ctx := r.Context()
	from := originOf(r)
	var auctionID uuid.UUID
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		listing, err := q.GetListingForDraft(ctx, listingID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && listing.Status != listingApproved && !listing.HasAuction) {
			return apperr.Unprocessable(codeListingNotApproved, "An auction can be drafted only for an approved listing.")
		}
		if err != nil {
			return fmt.Errorf("bidding: reading listing %s: %w", listingID, err)
		}
		if listing.HasAuction {
			return apperr.Conflict(codeAuctionExists, "This listing already has an auction.")
		}
		if !sameAmount(draft.reserveMinor, listing.ReserveMinor) {
			return apperr.Unprocessable(codeReserveMismatch,
				"The reserve is not the one the seller recorded on the listing. A seller who wants another reserve changes the listing.")
		}
		lotNumber, err := q.NextLotNumber(ctx)
		if err != nil {
			return fmt.Errorf("bidding: taking a lot number: %w", err)
		}
		year := 0
		if listing.ModelYear != nil {
			year = int(*listing.ModelYear)
		}
		auctionID, err = q.InsertDraftAuction(ctx, store.InsertDraftAuctionParams{
			LotNumber:              lotNumber,
			Slug:                   lotview.Slug(int(lotNumber), year, deref(listing.Make), deref(listing.Model), deref(listing.Trim)),
			ListingID:              listing.ID,
			SellerUserID:           listing.SellerUserID,
			Currency:               currency,
			OpeningMinor:           draft.openingMinor,
			IncrementMinor:         draft.incrementMinor,
			BidUnitMinor:           int32(bidUnit),
			ReserveMinor:           draft.reserveMinor,
			StartsAt:               draft.startsAt,
			EndsAt:                 draft.endsAt,
			ExtensionWindowSeconds: int32(m.deps.Market.Bidding.ExtensionWindowSeconds),
			ExtensionSeconds:       int32(m.deps.Market.Bidding.ExtensionSeconds),
			IsDemo:                 listing.IsDemo,
			CreatedBy:              &p.UserID,
		})
		if pg.IsUniqueViolation(err, "auctions_listing_key") {
			return apperr.Conflict(codeAuctionExists, "This listing already has an auction.")
		}
		if err != nil {
			return fmt.Errorf("bidding: creating the draft: %w", err)
		}
		entry := staffEntry(p, from)
		entry.Action, entry.TargetType, entry.TargetID, entry.Reason = audit.ActionAuctionCreated, audit.TargetAuction, auctionID.String(), reason
		entry.Metadata = map[string]any{
			"listing_id":      listing.ID.String(),
			"lot_number":      lotNumber,
			"opening_minor":   draft.openingMinor,
			"increment_minor": draft.incrementMinor,
			"has_reserve":     draft.reserveMinor != nil,
			"starts_at":       draft.startsAt.Format(time.RFC3339),
			"ends_at":         draft.endsAt.Format(time.RFC3339),
		}
		return audit.Record(ctx, tx, entry)
	})
	if err != nil {
		return err
	}
	return m.respondWithAuction(w, r, p, auctionID, http.StatusCreated)
}

// respondWithAuction answers a staff action with the auction as it now is.
func (m *Module) respondWithAuction(w http.ResponseWriter, r *http.Request, p authn.Principal, auctionID uuid.UUID, status int) error {
	auction, _, err := m.adminAuction(r.Context(), m.deps.Pool, p, auctionID)
	if err != nil {
		return err
	}
	return writeNoStore(w, status, auction)
}

// updateAdminAuction handles PATCH /v1/admin/auctions/{auction_id}. Only a draft
// can change: publication freezes the terms, here and in the database.
func (m *Module) updateAdminAuction(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	auctionID, err := httpx.PathUUID(r, "auction_id")
	if err != nil {
		return err
	}
	var in draftPatch
	if err := httpx.DecodeJSON(w, r, &in, maxBodyBytes); err != nil {
		return err
	}
	if !in.OpeningBid.Set && !in.Increment.Set && !in.Reserve.Set && !in.StartsAt.Set && !in.EndsAt.Set {
		return apperr.Validation(apperr.Field("", "nothing_to_change", "Send at least one property to change, with the reason."))
	}

	ctx := r.Context()
	from := originOf(r)
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.LockAuctionDraft(ctx, auctionID)
		if err != nil {
			return notFoundOr(err, "auction")
		}
		if row.Status != statusDraft {
			return apperr.Conflict(codeAuctionNotDraft, "Only a draft can change. This auction's terms are frozen.")
		}

		var problems fieldErrors
		next := terms{
			openingMinor:   row.OpeningMinor,
			incrementMinor: row.IncrementMinor,
			reserveMinor:   row.ReserveMinor,
			startsAt:       row.StartsAt,
			endsAt:         row.ScheduledEndsAt,
		}
		changed := []string{}
		if in.OpeningBid.Set {
			next.openingMinor = problems.amount("opening_bid", in.OpeningBid.Value, row.Currency)
			changed = append(changed, "opening_bid")
		}
		if in.Increment.Set {
			next.incrementMinor = problems.amount("increment", in.Increment.Value, row.Currency)
			changed = append(changed, "increment")
		}
		if in.Reserve.Set {
			next.reserveMinor = nil
			if !in.Reserve.Null {
				reserve := problems.amount("reserve", in.Reserve.Value, row.Currency)
				next.reserveMinor = &reserve
			}
			changed = append(changed, "reserve")
		}
		if in.StartsAt.Set {
			next.startsAt = problems.timestamp("starts_at", in.StartsAt.Value)
			changed = append(changed, "starts_at")
		}
		if in.EndsAt.Set {
			next.endsAt = problems.timestamp("ends_at", in.EndsAt.Value)
			changed = append(changed, "ends_at")
		}
		reason := problems.reason(in.Reason)
		next.check(&problems, int64(row.BidUnitMinor), row.Currency)
		if err := problems.err(); err != nil {
			return err
		}

		facts, err := q.GetPublicationFacts(ctx, row.ListingID)
		if err != nil {
			return fmt.Errorf("bidding: reading the listing: %w", err)
		}
		if !sameAmount(next.reserveMinor, facts.ListingReserveMinor) {
			return apperr.Unprocessable(codeReserveMismatch,
				"The reserve is not the one the seller recorded on the listing. A seller who wants another reserve changes the listing.")
		}
		err = q.UpdateDraftAuction(ctx, store.UpdateDraftAuctionParams{
			ID:             auctionID,
			OpeningMinor:   next.openingMinor,
			IncrementMinor: next.incrementMinor,
			ReserveMinor:   next.reserveMinor,
			StartsAt:       next.startsAt,
			EndsAt:         next.endsAt,
		})
		if err != nil {
			return fmt.Errorf("bidding: changing the draft: %w", err)
		}
		entry := staffEntry(p, from)
		entry.Action, entry.TargetType, entry.TargetID, entry.Reason = actionAuctionUpdated, audit.TargetAuction, auctionID.String(), reason
		entry.Metadata = map[string]any{"changed": changed}
		return audit.Record(ctx, tx, entry)
	})
	if err != nil {
		return err
	}
	return m.respondWithAuction(w, r, p, auctionID, http.StatusOK)
}

// publishAdminAuction handles POST /v1/admin/auctions/{auction_id}/publish. In
// one transaction the listing is frozen and marked as in auction, the auction is
// bound to the fee schedule and buyer terms current at this moment and becomes
// scheduled, its first public event is written and the lot is announced. Bidding
// then opens by itself at starts_at.
func (m *Module) publishAdminAuction(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	auctionID, err := httpx.PathUUID(r, "auction_id")
	if err != nil {
		return err
	}
	var in reasonInput
	if err := httpx.DecodeJSON(w, r, &in, maxBodyBytes); err != nil {
		return err
	}
	var problems fieldErrors
	reason := problems.reason(in.Reason)
	if err := problems.err(); err != nil {
		return err
	}

	ctx := r.Context()
	from := originOf(r)
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.LockAuctionDraft(ctx, auctionID)
		if err != nil {
			return notFoundOr(err, "auction")
		}
		if row.Status != statusDraft {
			return apperr.Conflict(codeAuctionNotDraft, "This auction was already published or cancelled.")
		}
		// The listing is locked too, so that it cannot be withdrawn or edited
		// between the checks and the freeze.
		if _, err := q.GetListingForDraft(ctx, row.ListingID); err != nil {
			return fmt.Errorf("bidding: locking the listing: %w", err)
		}
		now, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}
		checks, err := m.publishBlockers(ctx, tx, draftTerms{
			listingID: row.ListingID, currency: row.Currency, reserveMinor: row.ReserveMinor, startsAt: row.StartsAt,
		}, now)
		if err != nil {
			return err
		}
		if len(checks.list) > 0 {
			return blockedProblem(checks.list)
		}

		frozen, err := q.FreezeListing(ctx, store.FreezeListingParams{ID: row.ListingID, FrozenAt: &now})
		if err != nil {
			return fmt.Errorf("bidding: freezing the listing: %w", err)
		}
		if frozen != 1 {
			return blockedProblem([]adminBlocker{{Code: "listing_not_approved", Message: "The listing is no longer approved."}})
		}
		err = q.PublishAuction(ctx, store.PublishAuctionParams{
			ID:             auctionID,
			PublishedAt:    &now,
			PublishedBy:    &p.UserID,
			FeeScheduleID:  &checks.schedule,
			TermsVersionID: &checks.terms,
		})
		if err != nil {
			return fmt.Errorf("bidding: publishing the auction: %w", err)
		}
		version := row.Version + 1
		state, err := m.stateIn(ctx, tx, auctionID)
		if err != nil {
			return err
		}
		if err := m.recordEvent(ctx, tx, auctionID, version, eventPublished, state); err != nil {
			return err
		}
		if _, err := jobs.Enqueue(ctx, tx, JobAuctionPublished, auctionPublishedJob{AuctionID: auctionID},
			jobs.DedupeKey(JobAuctionPublished+":"+auctionID.String())); err != nil {
			return fmt.Errorf("bidding: %w", err)
		}

		lot, err := m.lotNaming(ctx, q, auctionID)
		if err != nil {
			return err
		}
		err = notify.Enqueue(ctx, tx, notify.Notice{
			UserID:    row.SellerUserID,
			Type:      notify.ListingScheduled,
			DedupeKey: auctionID.String() + ":published",
			Link:      lot.path(),
			Data: map[string]any{
				"listing_id": row.ListingID,
				"auction_id": auctionID,
				"starts_at":  row.StartsAt.UTC().Format(time.RFC3339Nano),
				"ends_at":    row.ScheduledEndsAt.UTC().Format(time.RFC3339Nano),
				"lot_number": lot.LotNumber,
				"lot_title":  lot.Title,
			},
		})
		if err != nil {
			return fmt.Errorf("bidding: %w", err)
		}
		entry := staffEntry(p, from)
		entry.Action, entry.TargetType, entry.TargetID, entry.Reason = audit.ActionAuctionPublished, audit.TargetAuction, auctionID.String(), reason
		entry.Metadata = map[string]any{
			"lot_number":       row.LotNumber,
			"listing_id":       row.ListingID.String(),
			"fee_schedule_id":  checks.schedule.String(),
			"terms_version_id": checks.terms.String(),
		}
		return audit.Record(ctx, tx, entry)
	})
	if err != nil {
		return err
	}
	return m.respondWithAuction(w, r, p, auctionID, http.StatusOK)
}

// blockedProblem is the contract's AdminBlockedProblem: every blocker at once.
func blockedProblem(blockers []adminBlocker) error {
	detail := "This auction cannot be published yet. One thing needs attention first."
	if len(blockers) != 1 {
		detail = fmt.Sprintf("This auction cannot be published yet. %d things need attention first.", len(blockers))
	}
	return apperr.Unprocessable(codePublicationBlocked, detail).WithExtra(extraBlockers, blockers)
}

// errCancelAgain makes cancelAdminAuction look at the auction once more: its
// bidding opened between the first look and the row lock.
var errCancelAgain = errors.New("bidding: the auction opened while its cancellation was being decided")

var errNotCancellable = apperr.Conflict(codeAuctionNotCancellable,
	"This auction can no longer be cancelled: it has ended, or its deadline has passed and the result is being confirmed.")

// cancelAdminAuction handles POST /v1/admin/auctions/{auction_id}/cancel.
//
// A draft, or a published lot whose bidding has not opened, is cancelled at once
// by one member of staff with auctions.manage. A lot that has opened is not
// cancelled here at all: the call files a request that a different member of
// staff has to approve, and the database refuses the cancellation without that
// approval whatever this code does.
func (m *Module) cancelAdminAuction(w http.ResponseWriter, r *http.Request) error {
	p, err := staffWithAny(r, authz.ManageAuctions, authz.RequestLiveCancellation)
	if err != nil {
		return err
	}
	auctionID, err := httpx.PathUUID(r, "auction_id")
	if err != nil {
		return err
	}
	var in reasonInput
	if err := httpx.DecodeJSON(w, r, &in, maxBodyBytes); err != nil {
		return err
	}
	var problems fieldErrors
	reason := problems.reason(in.Reason)
	if err := problems.err(); err != nil {
		return err
	}

	ctx := r.Context()
	var request *dualcontrol.Approval
	for attempt := 0; ; attempt++ {
		request, err = m.cancelOnce(r, p, auctionID, reason)
		if errors.Is(err, errCancelAgain) && attempt == 0 {
			continue
		}
		break
	}
	if err != nil {
		return err
	}
	if request == nil {
		return m.respondWithAuction(w, r, p, auctionID, http.StatusOK)
	}
	view, err := m.approvalView(ctx, m.deps.Pool, *request)
	if err != nil {
		return err
	}
	return writeNoStore(w, http.StatusAccepted, view)
}

// cancelOnce cancels the auction, or files the request to cancel it, in one
// transaction. It returns the request when it filed one.
func (m *Module) cancelOnce(r *http.Request, p authn.Principal, auctionID uuid.UUID, reason string) (*dualcontrol.Approval, error) {
	ctx := r.Context()
	from := originOf(r)
	var request *dualcontrol.Approval
	err := pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		// A first look without the lock. A request for a second approval never
		// holds the auction row, so it cannot stand in the way of the approval
		// it is asking for, or of a bid.
		peek, err := q.GetAuction(ctx, auctionID)
		if err != nil {
			return notFoundOr(err, "auction")
		}
		now, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}
		if opened(peek.Status, peek.StartsAt, now) {
			if !now.Before(peek.EndsAt) {
				return errNotCancellable
			}
			if !p.Can(authz.RequestLiveCancellation) {
				return errForbidden
			}
			if err := refuseStake(ctx, q, auctionID, p.UserID); err != nil {
				return err
			}
			approval, err := m.deps.Approvals.Request(ctx, tx, dualcontrol.RequestInput{
				Action:      dualcontrol.ActionCancelLiveAuction,
				TargetType:  dualcontrol.TargetAuction,
				TargetID:    auctionID,
				Reason:      reason,
				RequestedBy: p.UserID,
			})
			switch {
			case errors.Is(err, dualcontrol.ErrAlreadyPending):
				return apperr.Conflict(codeApprovalAlreadyPending, "A request to cancel this lot is already waiting for its second approval.")
			case errors.Is(err, dualcontrol.ErrInvalidRequest):
				return apperr.Validation(apperr.Field("reason", "invalid", "Give the reason for cancelling this lot in at least 10 characters."))
			case err != nil:
				return fmt.Errorf("bidding: requesting the cancellation: %w", err)
			}
			request = &approval
			entry := staffEntry(p, from)
			entry.Action, entry.TargetType, entry.TargetID, entry.Reason = audit.ActionApprovalRequested, audit.TargetApproval, approval.ID.String(), reason
			entry.Metadata = map[string]any{"action": string(approval.Action), "auction_id": auctionID.String()}
			return audit.Record(ctx, tx, entry)
		}
		if peek.Status == statusClosed || peek.Status == statusCancelled {
			return errNotCancellable
		}

		// Bidding has not opened: one member of staff may cancel, under the lock
		// and by the clock read after it.
		if !p.Can(authz.ManageAuctions) {
			return errForbidden
		}
		row, err := q.LockAuctionForClose(ctx, auctionID)
		if err != nil {
			return notFoundOr(err, "auction")
		}
		if now, err = pg.ClockNow(ctx, tx); err != nil {
			return err
		}
		entry := staffEntry(p, from)
		entry.Action, entry.TargetType, entry.TargetID, entry.Reason = audit.ActionAuctionCancelled, audit.TargetAuction, auctionID.String(), reason
		entry.Metadata = map[string]any{"lot_number": row.LotNumber, "status_before": row.Status}
		switch {
		case row.Status == statusDraft:
			if err := m.cancelDraft(ctx, tx, row, now, reason); err != nil {
				return err
			}
		case opened(row.Status, row.StartsAt, now):
			return errCancelAgain
		case row.Status == statusScheduled:
			err := m.cancelPublished(ctx, tx, row, now, cancellation{reason: reason, decidedBy: decidedByCancellation})
			if pg.IsCheckViolation(err) {
				// The start time came between the clock read and the update, and
				// the database refused a cancellation by one person.
				return errCancelAgain
			}
			if err != nil {
				return err
			}
		default:
			return errNotCancellable
		}
		return audit.Record(ctx, tx, entry)
	})
	return request, err
}

// opened reports whether bidding on a published lot has opened: it is live, or
// its start time has come. From then on cancelling it takes two people.
func opened(status string, startsAt, now time.Time) bool {
	return status == statusLive || (status == statusScheduled && !now.Before(startsAt))
}

// cancelDraft cancels an auction that was never public. It has no outcome, no
// event and no bidders; the listing ends with it and its seller is told.
func (m *Module) cancelDraft(ctx context.Context, tx pgx.Tx, row store.LockAuctionForCloseRow, now time.Time, reason string) error {
	q := store.New(tx)
	if err := q.CancelDraftAuction(ctx, store.CancelDraftAuctionParams{ID: row.ID, CancelledAt: &now, CancelReason: &reason}); err != nil {
		return fmt.Errorf("bidding: cancelling the draft: %w", err)
	}
	if err := q.CancelListing(ctx, store.CancelListingParams{ID: row.ListingID, ClosedReason: &reason}); err != nil {
		return fmt.Errorf("bidding: ending the listing: %w", err)
	}
	lot, err := m.lotNaming(ctx, q, row.ID)
	if err != nil {
		return err
	}
	lot.unpublished = true
	return m.notifyCancelled(ctx, tx, []uuid.UUID{row.SellerUserID}, row.ID, lot, reason)
}

// refuseStake keeps the people a lot concerns out of both seats of its live
// cancellation.
func refuseStake(ctx context.Context, q *store.Queries, auctionID uuid.UUID, staff ...uuid.UUID) error {
	stake, err := q.HasStakeInAuction(ctx, store.HasStakeInAuctionParams{AuctionID: auctionID, Staff: staff})
	if err != nil {
		return fmt.Errorf("bidding: checking who auction %s concerns: %w", auctionID, err)
	}
	if stake {
		return errOwnLot
	}
	return nil
}

// executeLiveCancellation is the executor of dualcontrol.ActionCancelLiveAuction.
// It runs inside the approving transaction, after a second member of staff has
// approved the request. It cancels the lot if it is still open; a lot that closed
// or was cancelled in the meantime is left as it is and the approval fails.
func (m *Module) executeLiveCancellation(ctx context.Context, tx pgx.Tx, approval dualcontrol.Approval) error {
	q := store.New(tx)
	row, err := q.LockAuctionForClose(ctx, approval.TargetID)
	if err != nil {
		return notFoundOr(err, "auction")
	}
	now, err := pg.ClockNow(ctx, tx)
	if err != nil {
		return err
	}
	if (row.Status != statusScheduled && row.Status != statusLive) || !now.Before(row.EndsAt) {
		return errNotCancellable
	}
	if approval.DecidedBy == nil {
		return errors.New("bidding: an approved cancellation names nobody who approved it")
	}
	if err := refuseStake(ctx, q, row.ID, approval.RequestedBy, *approval.DecidedBy); err != nil {
		return err
	}
	err = m.cancelPublished(ctx, tx, row, now, cancellation{
		reason: approval.Reason, approvalID: &approval.ID, decidedBy: decidedByApproval,
	})
	if pg.IsCheckViolation(err) {
		// The deadline came between the clock read and the outcome, and the
		// database refused to cancel a lot that has a result.
		return errNotCancellable.Wrap(err)
	}
	if err != nil {
		return err
	}
	roles, err := q.GetStaffRoles(ctx, *approval.DecidedBy)
	if err != nil {
		return fmt.Errorf("bidding: reading the approver's roles: %w", err)
	}
	return audit.Record(ctx, tx, audit.Entry{
		ActorUserID: approval.DecidedBy,
		ActorKind:   audit.ActorStaff,
		ActorRoles:  roles,
		Action:      audit.ActionAuctionCancelled,
		TargetType:  audit.TargetAuction,
		TargetID:    row.ID.String(),
		Reason:      approval.Reason,
		Metadata: map[string]any{
			"lot_number":    row.LotNumber,
			"status_before": row.Status,
			"bid_count":     row.BidCount,
			"approval_id":   approval.ID.String(),
			"requested_by":  approval.RequestedBy.String(),
		},
	})
}

// setAdminAuctionFeatured handles PUT /v1/admin/auctions/{auction_id}/featured.
// The rank is presentation only: it is the one property of a published auction
// staff can change, and it has no effect on bidding.
func (m *Module) setAdminAuctionFeatured(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	auctionID, err := httpx.PathUUID(r, "auction_id")
	if err != nil {
		return err
	}
	var in featuredInput
	if err := httpx.DecodeJSON(w, r, &in, maxBodyBytes); err != nil {
		return err
	}
	var problems fieldErrors
	var rank *int32
	switch {
	case !in.Rank.Set:
		problems.add("rank", "required", "Send a rank from 1 to 999, or null to stop featuring the lot.")
	case !in.Rank.Null && (in.Rank.Value < 1 || in.Rank.Value > 999):
		problems.add("rank", "out_of_range", "The rank must be between 1 and 999.")
	case !in.Rank.Null:
		rank = &in.Rank.Value
	}
	reason := problems.reason(in.Reason)
	if err := problems.err(); err != nil {
		return err
	}

	ctx := r.Context()
	from := originOf(r)
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		changed, err := store.New(tx).SetFeaturedRank(ctx, store.SetFeaturedRankParams{ID: auctionID, FeaturedRank: rank})
		if err != nil {
			return fmt.Errorf("bidding: setting the featured rank: %w", err)
		}
		if changed == 0 {
			return apperr.NotFound("auction")
		}
		entry := staffEntry(p, from)
		entry.Action, entry.TargetType, entry.TargetID, entry.Reason = actionAuctionFeatured, audit.TargetAuction, auctionID.String(), reason
		entry.Metadata = map[string]any{"featured": rank != nil}
		if rank != nil {
			entry.Metadata["rank"] = *rank
		}
		return audit.Record(ctx, tx, entry)
	})
	if err != nil {
		return err
	}
	rows, err := adminRows(ctx, m.deps.Pool, []uuid.UUID{auctionID})
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return apperr.NotFound("auction")
	}
	return writeNoStore(w, http.StatusOK, summaryOf(rows[0], p))
}
