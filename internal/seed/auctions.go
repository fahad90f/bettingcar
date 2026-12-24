package seed

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/bidding"
	"github.com/fahad90f/bettingcar/internal/bidding/store"
	"github.com/fahad90f/bettingcar/internal/fees"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// auction is one lot while the seed runs.
type auction struct {
	id      uuid.UUID
	spec    lotSpec
	listing *listing
	slug    string

	startsAt     time.Time
	scheduledEnd time.Time
	// state is the auction row as the bidding engine sees it, moved on with every
	// bid written.
	state bidding.Auction
	// lastBid is the highest bid's row, and closedAt when the lot was closed.
	lastBid  uuid.UUID
	closedAt time.Time
}

func (a *auction) title() string { return a.listing.title() }
func (a *auction) path() string  { return lotview.CanonicalPath(a.spec.Lot, a.slug) }

// lotData is what every notice about a lot carries.
func (a *auction) lotData(more map[string]any) map[string]any {
	data := map[string]any{
		"auction_id": a.id.String(), "lot_number": a.spec.Lot, "lot_title": a.title(), "currency": a.state.Currency,
	}
	for key, value := range more {
		data[key] = value
	}
	return data
}

// participants are who bids on a lot, by account key. The inventory names them for
// lot 24, which ayesha has to be able to bid on without having done so before.
var participants = map[int][]string{
	15: {"hina", "bilal", "zainab", "ayesha"},
	16: {"zainab", "usman", "indus_agent", "omar"},
	18: {"bilal", "ayesha", "omar", "zainab"},
	19: {"usman", "hina", "bilal"},
	21: {"hina", "ayesha", "usman"},
	23: {"ayesha", "bilal", "hina", "indus_agent"},
	29: {"zainab", "bilal", "usman", "indus_agent", "hina"},
	31: {"bilal", "ayesha", "omar", "zainab"},
	33: {"hina", "ayesha", "usman", "bilal", "omar"},
	36: {"usman", "ayesha", "hina", "bilal"},
	37: {"omar", "usman"},
	38: {"bilal", "indus_agent", "zainab"},
}

const (
	// lotOfTwoBidders has a history in which two accounts trade every bid, which is
	// what the suspicious-bidding check looks for.
	lotOfTwoBidders = 37

	// publishedBefore is how long before its bidding opens a lot is published.
	publishedBefore = 2 * day
	// quoteTime is how long a bidder looks at the quote before confirming it.
	quoteTime = 21 * time.Second
	// closingDelay is how long after the deadline the closing worker commits.
	closingDelay = 340 * time.Millisecond

	createReason  = "The listing is approved. Terms as agreed with the seller."
	publishReason = "The draft was checked against the listing: opening bid, reserve, times and photographs are in order."
	featureReason = "Complete evidence and an independent inspection: shown first on the home page."
)

// lateBids are the leads of the bids that extend a deadline (bidPlan.leads). Lot
// 18 is the published closing example: a bid 15 seconds before the deadline moves it
// by 1 minute 45, and another 15 seconds before the new one moves it again.
var lateBids = map[int][]time.Duration{
	18: {15 * time.Second, 15 * time.Second},
	23: {41 * time.Second},
}

// times of a lot. All but the lot that closes within a minute run from and to a
// whole minute, as lots do.
func (s *seeder) lotTimes(lot lotSpec) (startsAt, scheduledEnd time.Time) {
	startsAt = s.now.Add(time.Duration(lot.Timing.Starts))
	scheduledEnd = s.now.Add(time.Duration(lot.Timing.ScheduledEnd))
	if !closesNow(lot) {
		startsAt, scheduledEnd = nextMinute(startsAt), nextMinute(scheduledEnd)
	}
	return startsAt, scheduledEnd
}

func nextMinute(t time.Time) time.Time {
	if whole := t.Truncate(time.Minute); whole.Before(t) {
		return whole.Add(time.Minute)
	}
	return t
}

// closesNow reports a live lot whose published deadline is only moments away. It is
// written after the others, so that it is still open when the seed is done.
func closesNow(lot lotSpec) bool {
	return lot.State == stateLive && time.Duration(lot.Timing.ScheduledEnd) < 10*time.Minute
}

// publishedAt is when a lot was announced. An upcoming one was announced within the
// last day.
func (s *seeder) publishedAt(lot lotSpec) time.Time {
	startsAt, _ := s.lotTimes(lot)
	published := startsAt.Add(-publishedBefore)
	if latest := s.ago(time.Duration(4+lot.Lot%16) * time.Hour); published.After(latest) {
		return latest
	}
	return published
}

// seedAuctions writes every lot except those about to close.
func (s *seeder) seedAuctions(ctx context.Context) error {
	if err := s.acceptBuyerTerms(ctx); err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	for _, lot := range s.inventory.Lots {
		if closesNow(lot) {
			continue
		}
		if err := s.writeLot(ctx, lot); err != nil {
			return err
		}
	}
	return nil
}

// seedClosingLots writes the lots about to close, at a present of their own: the
// last bid is accepted at the moment it is written. What is left of the seed after
// this takes a second or two.
func (s *seeder) seedClosingLots(ctx context.Context) error {
	for _, lot := range s.inventory.Lots {
		if !closesNow(lot) {
			continue
		}
		if err := s.setClock(ctx); err != nil {
			return err
		}
		if err := s.writeLot(ctx, lot); err != nil {
			return err
		}
	}
	// The next lot staff draft follows the last seeded one.
	if _, err := s.deps.Pool.Exec(ctx, `SELECT setval('lot_number_seq', (SELECT max(lot_number) FROM auctions))`); err != nil {
		return fmt.Errorf("seed: moving the lot number sequence on: %w", err)
	}
	return nil
}

// writeLot writes one lot from its draft to the state the inventory gives it, in one
// transaction.
func (s *seeder) writeLot(ctx context.Context, lot lotSpec) error {
	a, bids, err := s.planLot(lot)
	if err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	err = pg.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		// The one rule relaxed: a bid may have been decided in the past.
		if _, err := tx.Exec(ctx, `SET LOCAL alder.seed_mode = 'on'`); err != nil {
			return err
		}
		if err := s.publishLot(ctx, tx, a); err != nil {
			return fmt.Errorf("publishing: %w", err)
		}
		if lot.State == stateUpcoming {
			return nil
		}
		if err := s.startLot(ctx, tx, a); err != nil {
			return fmt.Errorf("starting: %w", err)
		}
		if err := s.placeBids(ctx, tx, a, bids); err != nil {
			return err
		}
		if lot.closed() {
			return s.closeLot(ctx, tx, a)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("seed: lot %d: %w", lot.Lot, err)
	}
	s.auctions[lot.Lot] = a
	if lot.Settlement == "" {
		return nil
	}
	if err := s.settle(ctx, a); err != nil {
		return fmt.Errorf("seed: the settlement of lot %d: %w", lot.Lot, err)
	}
	return nil
}

// planLot sets the times of a lot and makes up its bid history.
func (s *seeder) planLot(lot lotSpec) (*auction, []plannedBid, error) {
	a := &auction{spec: lot, listing: s.listings[lotKey(lot.Lot)]}
	a.startsAt, a.scheduledEnd = s.lotTimes(lot)
	if lot.History.Bids == 0 {
		return a, nil, nil
	}
	rules := s.deps.Market.Bidding
	plan := bidPlan{
		lot: lot.Lot, count: lot.History.Bids,
		openingMinor: s.minor(lot.Terms.Opening), incrementMinor: s.minor(lot.Terms.Increment), finalMinor: s.minor(lot.highest()),
		bidders: participants[lot.Lot], last: lot.lastBidder(), alternating: lot.Lot == lotOfTwoBidders,
		startsAt: a.startsAt, scheduledEnd: a.scheduledEnd,
		window:     time.Duration(rules.ExtensionWindowSeconds) * time.Second,
		extension:  time.Duration(rules.ExtensionSeconds) * time.Second,
		extensions: lot.History.Extensions, leads: lateBids[lot.Lot],
	}
	if len(lot.History.Bidders) > 0 {
		plan.bidders = lot.History.Bidders
	}
	switch {
	case lot.closed():
		// The last bid that does not extend comes well before the deadline.
		plan.until = a.scheduledEnd.Add(-time.Duration(9+lot.Lot%23) * time.Minute)
	case closesNow(lot):
		// The late bid is placed at this very moment.
		plan.leads = []time.Duration{a.scheduledEnd.Sub(s.now)}
		plan.until = s.now.Add(-4 * time.Minute)
	default:
		plan.until = s.now.Add(-time.Duration(6+lot.Lot%29) * time.Minute)
	}
	bids, err := plan.plan()
	return a, bids, err
}

// publishLot drafts and publishes the auction: the listing is frozen, the terms are
// bound and the first event is written.
func (s *seeder) publishLot(ctx context.Context, tx pgx.Tx, a *auction) error {
	q, manager, lot := store.New(tx), s.accounts["auctions"], a.spec
	v, rules := a.listing.vehicle, s.deps.Market.Bidding
	publishedAt := s.publishedAt(lot)
	draftedAt := publishedAt.Add(-3 * time.Hour)
	a.slug = lotview.Slug(lot.Lot, v.Year, v.Make, v.Model, v.Trim)

	var err error
	a.id, err = q.InsertDraftAuction(ctx, store.InsertDraftAuctionParams{
		LotNumber: int32(lot.Lot), Slug: a.slug, ListingID: a.listing.id, SellerUserID: a.listing.seller.id,
		Currency: s.currency, OpeningMinor: a.listing.openingMinor, IncrementMinor: s.minor(lot.Terms.Increment),
		BidUnitMinor: int32(rules.BidUnitMinor), ReserveMinor: orNil(a.listing.reserveMinor),
		StartsAt: a.startsAt, EndsAt: a.scheduledEnd,
		ExtensionWindowSeconds: int32(rules.ExtensionWindowSeconds), ExtensionSeconds: int32(rules.ExtensionSeconds),
		IsDemo: true, CreatedBy: &manager.id,
	})
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE auctions SET created_at = $2 WHERE id = $1`, a.id, draftedAt); err != nil {
		return err
	}
	frozen, err := q.FreezeListing(ctx, store.FreezeListingParams{ID: a.listing.id, FrozenAt: &publishedAt})
	if err != nil {
		return err
	}
	if frozen != 1 {
		return errors.New("the listing is not approved")
	}
	err = q.PublishAuction(ctx, store.PublishAuctionParams{
		ID: a.id, PublishedAt: &publishedAt, PublishedBy: &manager.id,
		FeeScheduleID: &s.schedule.ID, TermsVersionID: &s.buyerTerms.ID,
	})
	if err != nil {
		return err
	}
	a.state = bidding.Auction{
		ID: a.id, Status: "scheduled", SellerUserID: a.listing.seller.id, Currency: s.currency,
		OpeningMinor: a.listing.openingMinor, IncrementMinor: s.minor(lot.Terms.Increment), BidUnitMinor: rules.BidUnitMinor,
		StartsAt: a.startsAt, EndsAt: a.scheduledEnd,
		ExtensionWindow: time.Duration(rules.ExtensionWindowSeconds) * time.Second,
		Extension:       time.Duration(rules.ExtensionSeconds) * time.Second,
		Version:         2, FeeScheduleID: &s.schedule.ID, TermsVersionID: &s.buyerTerms.ID,
	}
	if _, err := s.recordEvent(ctx, tx, a, "published", publishedAt); err != nil {
		return err
	}

	id := a.id.String()
	s.audit(draftedAt, byStaff(manager, audit.ActionAuctionCreated, audit.TargetAuction, id, createReason, map[string]any{
		"listing_id": a.listing.id.String(), "lot_number": lot.Lot, "opening_minor": a.state.OpeningMinor,
		"increment_minor": a.state.IncrementMinor, "has_reserve": a.listing.reserveMinor > 0,
		"starts_at": a.startsAt.Format(time.RFC3339), "ends_at": a.scheduledEnd.Format(time.RFC3339),
	}))
	s.audit(publishedAt, byStaff(manager, audit.ActionAuctionPublished, audit.TargetAuction, id, publishReason, map[string]any{
		"lot_number": lot.Lot, "listing_id": a.listing.id.String(),
		"fee_schedule_id": s.schedule.ID.String(), "terms_version_id": s.buyerTerms.ID.String(),
	}))
	s.notice(publishedAt, notify.Notice{
		UserID: a.listing.seller.id, Type: notify.ListingScheduled, DedupeKey: id + ":published", Link: a.path(),
		Data: a.lotData(map[string]any{
			"listing_id": a.listing.id.String(), "starts_at": a.startsAt.Format(time.RFC3339Nano),
			"ends_at": a.scheduledEnd.Format(time.RFC3339Nano),
		}),
	})
	if lot.Featured {
		if _, err := q.SetFeaturedRank(ctx, store.SetFeaturedRankParams{ID: a.id, FeaturedRank: ptr(int32(1))}); err != nil {
			return err
		}
		s.audit(publishedAt.Add(5*time.Minute), byStaff(manager, "auction.featured_changed", audit.TargetAuction, id, featureReason,
			map[string]any{"featured": true, "rank": 1}))
	}
	return nil
}

func (s *seeder) startLot(ctx context.Context, tx pgx.Tx, a *auction) error {
	if err := store.New(tx).StartAuction(ctx, a.id); err != nil {
		return err
	}
	a.state.Status = "live"
	a.state.Version++
	at := a.startsAt.Add(210 * time.Millisecond)
	if _, err := s.recordEvent(ctx, tx, a, "started", at); err != nil {
		return err
	}
	s.audit(at, bySystem(audit.ActionAuctionStarted, audit.TargetAuction, a.id.String(),
		map[string]any{"lot_number": a.spec.Lot, "auction_version": a.state.Version}))
	return nil
}

// recordEvent writes the event row of the auction's present version: the public
// state as it was at that moment. The public views judge the phase by the present,
// so the phase and the clock of the state are set back to the moment.
func (s *seeder) recordEvent(ctx context.Context, tx pgx.Tx, a *auction, kind string, at time.Time) (lotview.AuctionState, error) {
	state, err := s.lots.State(ctx, tx, a.id)
	if err != nil {
		return state, err
	}
	if state.Version != a.state.Version {
		return state, fmt.Errorf("the auction is at version %d, not %d", state.Version, a.state.Version)
	}
	state.ServerTime = at
	if state.Status == lotview.StatusScheduled || state.Status == lotview.StatusLive {
		switch {
		case at.Before(state.StartsAt):
			state.Phase = lotview.PhaseUpcoming
		case at.Before(state.EndsAt):
			state.Phase = lotview.PhaseLive
		default:
			state.Phase = lotview.PhaseConfirming
		}
	}
	payload, err := json.Marshal(state)
	if err != nil {
		return state, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO auction_events (auction_id, version, type, payload, occurred_at) VALUES ($1, $2, $3, $4, $5)`,
		a.id, a.state.Version, kind, payload, at)
	return state, err
}

// acceptBuyerTerms records the acceptance each bidder gave with their first quote,
// on whichever lot that was.
func (s *seeder) acceptBuyerTerms(ctx context.Context) error {
	first := map[string]time.Time{}
	for _, lot := range s.inventory.Lots {
		_, bids, err := s.planLot(lot)
		if err != nil {
			return err
		}
		for _, bid := range bids {
			if at, seen := first[bid.bidder]; !seen || bid.at.Before(at) {
				first[bid.bidder] = bid.at
			}
		}
	}
	q := store.New(s.deps.Pool)
	for bidder, at := range first {
		who, ok := s.accounts[bidder]
		if !ok {
			return fmt.Errorf("%q is named as a bidder and has no account", bidder)
		}
		err := q.RecordTermsAcceptance(ctx, store.RecordTermsAcceptanceParams{
			UserID: who.id, TermsVersionID: s.buyerTerms.ID, AcceptedAt: at.Add(-quoteTime),
		})
		if err != nil {
			return fmt.Errorf("recording the acceptance of the buyer terms: %w", err)
		}
	}
	return nil
}

// placeBids writes a history bid by bid, each decided by the bidding engine's own
// rules at the time it is said to have been placed.
func (s *seeder) placeBids(ctx context.Context, tx pgx.Tx, a *auction, bids []plannedBid) error {
	leaders := make([]*account, 0, len(bids))
	for i, bid := range bids {
		who := s.accounts[bid.bidder]
		if err := s.placeBid(ctx, tx, a, who, bid); err != nil {
			return fmt.Errorf("bid %d of %s: %w", i+1, bid.bidder, err)
		}
		leaders = append(leaders, who)
		s.bids++
	}
	// Everyone who was outbid and has not bid again was told. (The product tells
	// them every time; the inboxes of the demo keep the last of each lot.)
	for i := range bids[:max(len(bids)-1, 0)] {
		if slices.Contains(leaders[i+1:], leaders[i]) {
			continue
		}
		next := bids[i+1]
		notice := notify.Notice{
			UserID: leaders[i].id, Type: notify.Outbid, Link: a.path(),
			// The version the outbidding bid made: publication is 2, the start 3.
			DedupeKey: fmt.Sprintf("%s:%d", a.id, 3+i+2),
			Data: a.lotData(map[string]any{
				"current_bid_minor": next.amountMinor, "ends_at": a.scheduledEnd.Format(time.RFC3339Nano),
			}),
		}
		s.notice(next.at, notice)
	}
	return nil
}

func (s *seeder) placeBid(ctx context.Context, tx pgx.Tx, a *auction, who *account, bid plannedBid) error {
	q := store.New(tx)
	quotedAt := bid.at.Add(-quoteTime)
	price, err := fees.Buyer(s.schedule, bid.amountMinor)
	if err != nil {
		return err
	}
	breakdown, err := json.Marshal(price)
	if err != nil {
		return err
	}
	quote := bidding.Quote{
		UserID: who.id, AuctionID: a.id, AmountMinor: bid.amountMinor, Currency: s.currency,
		BuyerFeeMinor: price.FeeMinor, BuyerTaxMinor: price.TaxMinor, TotalMinor: price.TotalMinor,
		FeeScheduleID: s.schedule.ID, TermsVersionID: s.buyerTerms.ID, AuctionVersion: a.state.Version,
		ExpiresAt: quotedAt.Add(s.deps.Market.Bidding.QuoteTTL()),
	}
	quote.ID, err = q.InsertBidQuote(ctx, store.InsertBidQuoteParams{
		AuctionID: a.id, UserID: who.id, AmountMinor: bid.amountMinor, Currency: s.currency,
		BuyerFeeMinor: price.FeeMinor, BuyerTaxMinor: price.TaxMinor, TotalMinor: price.TotalMinor, Breakdown: breakdown,
		FeeScheduleID: s.schedule.ID, TermsVersionID: s.buyerTerms.ID, AuctionVersion: a.state.Version,
		MinRequiredMinor: a.state.MinNextBid(), IssuedAt: quotedAt, ExpiresAt: quote.ExpiresAt,
	})
	if err != nil {
		return fmt.Errorf("storing the quote: %w", err)
	}
	command := bidding.Command{UserID: who.id, AuctionID: a.id, QuoteID: quote.ID, AmountMinor: bid.amountMinor}
	decision := bidding.Decide(bidding.Input{
		Auction: a.state,
		Bidder: bidding.Bidder{
			UserID: who.id, EmailVerified: who.phone != "", PhoneVerified: who.phone != "", ApprovalStatus: who.bidder,
			IsStaff: len(who.roles) > 0, OnSellerTeam: who.sellsFor == a.listing.seller.key, TermsAccepted: true,
			BidLimitMinor: orNil(who.limitMinor),
		},
		Quote: &quote, Command: command, Schedule: s.schedule, At: bid.at,
	})
	if !decision.Accepted() {
		return fmt.Errorf("the bidding engine refuses it: %s %v", decision.Rejection, decision.Blockers)
	}
	accepted := decision.Accept

	alias, err := q.RegisterBidder(ctx, store.RegisterBidderParams{AuctionID: a.id, UserID: who.id})
	if err != nil {
		return fmt.Errorf("registering the alias: %w", err)
	}
	a.lastBid, err = q.InsertBid(ctx, store.InsertBidParams{
		AuctionID: a.id, BidderUserID: who.id, AliasNo: alias, Seq: accepted.Seq, AmountMinor: bid.amountMinor,
		Currency: s.currency, AcceptedAt: accepted.AcceptedAt, EndsAtBefore: accepted.EndsAtBefore,
		EndsAtAfter: accepted.EndsAtAfter, TermsVersionID: s.buyerTerms.ID, QuoteID: &quote.ID,
	})
	if err != nil {
		return fmt.Errorf("appending the bid: %w", err)
	}
	if err := q.ApplyBid(ctx, store.ApplyBidParams{
		ID: a.id, CurrentBidMinor: &accepted.CurrentBidMinor, CurrentBidID: &a.lastBid, LeaderUserID: &who.id,
		BidCount: accepted.BidCount, Version: accepted.Version, EndsAt: accepted.EndsAtAfter, ExtensionCount: accepted.ExtensionCount,
	}); err != nil {
		return fmt.Errorf("moving the auction on: %w", err)
	}
	if err := q.ConsumeBidQuote(ctx, store.ConsumeBidQuoteParams{ID: quote.ID, ConsumedAt: &accepted.AcceptedAt}); err != nil {
		return fmt.Errorf("consuming the quote: %w", err)
	}
	a.state.CurrentBidMinor, a.state.LeaderUserID = &accepted.CurrentBidMinor, &who.id
	a.state.BidCount, a.state.Version = accepted.BidCount, accepted.Version
	a.state.EndsAt, a.state.ExtensionCount = accepted.EndsAtAfter, accepted.ExtensionCount

	state, err := s.recordEvent(ctx, tx, a, "bid_accepted", accepted.AcceptedAt)
	if err != nil {
		return fmt.Errorf("recording the event: %w", err)
	}
	// The answer the bidder got, stored so that a repeated request gets it again.
	response, err := json.Marshal(map[string]any{
		"status": "accepted",
		"bid": lotview.PublicBid{
			Seq: int(accepted.Seq), Alias: lotview.Alias(int(alias)), Amount: money.FromMinor(bid.amountMinor, s.currency),
			AcceptedAt: accepted.AcceptedAt, Extended: accepted.Extended,
		},
		"state": state, "extended": accepted.Extended, "previous_ends_at": accepted.EndsAtBefore,
	})
	if err != nil {
		return err
	}
	_, err = q.InsertBidCommand(ctx, store.InsertBidCommandParams{
		UserID: who.id, IdempotencyKey: uuid.NewString(), AuctionID: a.id, RequestHash: commandHash(command), QuoteID: &quote.ID,
		AmountMinor: bid.amountMinor, Status: "accepted", HttpStatus: http.StatusCreated, Response: response,
		BidID: &a.lastBid, DecidedAt: accepted.AcceptedAt, AuctionVersion: accepted.Version,
	})
	if err != nil {
		return fmt.Errorf("storing the command: %w", err)
	}
	s.audit(accepted.AcceptedAt, byUser(who, audit.ActionBidAccepted, audit.TargetBid, a.lastBid.String(), map[string]any{
		"auction_id": a.id.String(), "seq": accepted.Seq, "amount_minor": bid.amountMinor, "currency": s.currency,
		"extended": accepted.Extended, "auction_version": accepted.Version,
	}))
	return nil
}

// commandHash identifies what was confirmed, as the bidding domain hashes it.
func commandHash(command bidding.Command) []byte {
	h := sha256.New()
	h.Write([]byte("alder bid command v1\x00"))
	h.Write(command.AuctionID[:])
	h.Write(command.QuoteID[:])
	h.Write(binary.BigEndian.AppendUint64(nil, uint64(command.AmountMinor)))
	return h.Sum(nil)
}

// closeLot records the outcome that follows from the ledger, a moment after the
// deadline, and opens the settlement of a sale in the same transaction.
func (s *seeder) closeLot(ctx context.Context, tx pgx.Tx, a *auction) error {
	q, lot := store.New(tx), a.spec
	a.closedAt = a.state.EndsAt.Add(closingDelay)
	result := bidding.OutcomeOf(a.state.BidCount, a.state.CurrentBidMinor, orNil(a.listing.reserveMinor))
	if result != lot.State {
		return fmt.Errorf("it closes as %s; the inventory says %s", result, lot.State)
	}
	sold := result == stateSold
	var winningBid, winner *uuid.UUID
	if sold {
		winningBid, winner = &a.lastBid, a.state.LeaderUserID
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO auction_outcomes (auction_id, result, winning_bid_id, winner_user_id, final_amount_minor, decided_at, decided_by)
		VALUES ($1, $2, $3, $4, $5, $6, 'closing_worker')`,
		a.id, result, winningBid, winner, a.state.CurrentBidMinor, a.closedAt)
	if err != nil {
		return fmt.Errorf("recording the outcome: %w", err)
	}
	if err := q.CloseAuction(ctx, store.CloseAuctionParams{ID: a.id, ClosedAt: &a.closedAt}); err != nil {
		return fmt.Errorf("closing: %w", err)
	}
	if err := q.CompleteListing(ctx, a.listing.id); err != nil {
		return fmt.Errorf("completing the listing: %w", err)
	}
	if sold {
		if err := s.settlement.OpenForSoldAuction(ctx, tx, a.id, a.closedAt); err != nil {
			return err
		}
	}
	a.state.Status = "closed"
	a.state.Version++
	if _, err := s.recordEvent(ctx, tx, a, "closed", a.closedAt); err != nil {
		return err
	}
	s.audit(a.closedAt, bySystem(audit.ActionAuctionClosed, audit.TargetAuction, a.id.String(), map[string]any{
		"lot_number": lot.Lot, "result": result, "bid_count": a.state.BidCount, "auction_version": a.state.Version,
	}))
	s.noticesOfClosing(a, result)
	return nil
}

// noticesOfClosing tells the seller of an unsold lot and everyone who bid without
// winning. The two parties of a sale are told by the settlement domain.
func (s *seeder) noticesOfClosing(a *auction, result string) {
	key := a.id.String() + ":closed"
	reserve := func(data map[string]any) map[string]any {
		if a.listing.reserveMinor > 0 {
			data["reserve_status"] = "reserve_not_met"
			if result == stateSold {
				data["reserve_status"] = "reserve_met"
			}
		}
		return data
	}
	for _, bidder := range participants[a.spec.Lot] {
		who := s.accounts[bidder]
		if a.spec.History.Bids == 0 || (result == stateSold && who.id == *a.state.LeaderUserID) {
			continue
		}
		s.notice(a.closedAt, notify.Notice{UserID: who.id, Type: notify.AuctionLost, DedupeKey: key, Link: a.path(),
			Data: a.lotData(reserve(map[string]any{"final_amount_minor": *a.state.CurrentBidMinor, "result": result}))})
	}
	if result == stateSold {
		s.noticeQueued(a.closedAt, *a.state.LeaderUserID, notify.AuctionWon, a.id.String())
		s.noticeQueued(a.closedAt, a.listing.seller.id, notify.AuctionSoldSeller, a.id.String())
		return
	}
	data := map[string]any{"result": result}
	if a.state.CurrentBidMinor != nil {
		data["highest_bid_minor"] = *a.state.CurrentBidMinor
	}
	s.notice(a.closedAt, notify.Notice{UserID: a.listing.seller.id, Type: notify.AuctionUnsoldSeller, DedupeKey: key, Link: a.path(),
		Data: a.lotData(reserve(data))})
}
