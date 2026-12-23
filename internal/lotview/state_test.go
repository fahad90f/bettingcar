package lotview_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

func TestStateOfEveryKindOfAuction(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	all := w.scenes(t)

	for _, s := range publicScenes(all) {
		t.Run(s.Name, func(t *testing.T) {
			before, err := pg.ClockNow(w.ctx, w.Pool)
			if err != nil {
				t.Fatal(err)
			}
			state, err := w.reader.State(w.ctx, w.Pool, s.Auction.ID)
			if err != nil {
				t.Fatalf("State: %v", err)
			}
			after, err := pg.ClockNow(w.ctx, w.Pool)
			if err != nil {
				t.Fatal(err)
			}
			conform(t, "AuctionState", state)
			a := s.Auction

			if state.AuctionID != a.ID || state.LotNumber != a.LotNumber || state.Version != a.Version {
				t.Errorf("identity = %s lot %d v%d, want %s lot %d v%d",
					state.AuctionID, state.LotNumber, state.Version, a.ID, a.LotNumber, a.Version)
			}
			if state.Status != s.Status || state.Phase != s.Phase {
				t.Errorf("status %q, phase %q; want %q, %q", state.Status, state.Phase, s.Status, s.Phase)
			}
			if state.Currency != "PKR" || state.OpeningBid != money.FromMinor(a.OpeningMinor, "PKR") ||
				state.Increment != money.FromMinor(a.IncrementMinor, "PKR") || state.BidUnit != money.FromMinor(a.BidUnitMinor, "PKR") {
				t.Errorf("terms = %s opening %v increment %v unit %v", state.Currency, state.OpeningBid, state.Increment, state.BidUnit)
			}
			if state.ReserveStatus != s.Reserve {
				t.Errorf("reserve_status = %q, want %q", state.ReserveStatus, s.Reserve)
			}
			if !state.StartsAt.Equal(a.StartsAt) || !state.EndsAt.Equal(a.EndsAt) {
				t.Errorf("window = %s to %s, want %s to %s", state.StartsAt, state.EndsAt, a.StartsAt, a.EndsAt)
			}
			for name, at := range map[string]time.Time{"starts_at": state.StartsAt, "ends_at": state.EndsAt,
				"scheduled_ends_at": state.ScheduledEndsAt, "server_time": state.ServerTime} {
				if at.Location() != time.UTC {
					t.Errorf("%s is in %s, want UTC", name, at.Location())
				}
			}
			if state.ServerTime.Before(before) || state.ServerTime.After(after) {
				t.Errorf("server_time = %s, want the database clock between %s and %s", state.ServerTime, before, after)
			}
			wantRule := 120 // the market's
			if s.ExtensionSeconds != 0 {
				wantRule = s.ExtensionSeconds
			}
			if state.ExtensionWindowSeconds != wantRule || state.ExtensionSeconds != wantRule {
				t.Errorf("extension rule = %d/%d seconds, want %d/%d", state.ExtensionWindowSeconds, state.ExtensionSeconds, wantRule, wantRule)
			}

			// Bids: the price, the next minimum, the leader and the last bid.
			if state.BidCount != len(s.Bids) {
				t.Fatalf("bid_count = %d, want %d", state.BidCount, len(s.Bids))
			}
			if len(s.Bids) == 0 {
				if state.CurrentBid != nil || state.LeaderAlias != nil || state.LastBid != nil {
					t.Errorf("before the first bid: current_bid %v, leader_alias %v, last_bid %v; want null", state.CurrentBid, state.LeaderAlias, state.LastBid)
				}
				if state.MinNextBid != state.OpeningBid {
					t.Errorf("min_next_bid = %v, want the opening bid %v", state.MinNextBid, state.OpeningBid)
				}
			} else {
				last := s.Bids[len(s.Bids)-1]
				wantAmount := money.FromMinor(last.AmountMinor, "PKR")
				wantAlias := lotview.Alias(last.AliasNo)
				if state.CurrentBid == nil || *state.CurrentBid != wantAmount {
					t.Errorf("current_bid = %v, want %v", state.CurrentBid, wantAmount)
				}
				if want := money.FromMinor(last.AmountMinor+a.IncrementMinor, "PKR"); state.MinNextBid != want {
					t.Errorf("min_next_bid = %v, want %v", state.MinNextBid, want)
				}
				if state.LeaderAlias == nil || *state.LeaderAlias != wantAlias {
					t.Errorf("leader_alias = %v, want %q", state.LeaderAlias, wantAlias)
				}
				if b := state.LastBid; b == nil || b.Seq != last.Seq || b.Alias != wantAlias || b.Amount != wantAmount ||
					!b.AcceptedAt.Equal(last.AcceptedAt) || b.Extended != last.Extended {
					t.Errorf("last_bid = %+v, want bid %d by %s for %v", b, last.Seq, wantAlias, wantAmount)
				}
			}

			// Extension.
			if state.Extended != s.Extended {
				t.Errorf("extended = %v, want %v", state.Extended, s.Extended)
			}
			if s.Extended {
				// The deadline moved to the extension's length after the bid.
				if state.LastBid != nil && !state.EndsAt.Equal(state.LastBid.AcceptedAt.Add(time.Duration(wantRule)*time.Second)) {
					t.Errorf("ends_at = %s, want %d seconds after the bid of %s", state.EndsAt, wantRule, state.LastBid.AcceptedAt)
				}
				if state.ExtensionCount != 1 || !state.EndsAt.After(state.ScheduledEndsAt) || state.LastBid == nil || !state.LastBid.Extended {
					t.Errorf("an extended auction: count %d, ends %s, scheduled %s, last bid %+v",
						state.ExtensionCount, state.EndsAt, state.ScheduledEndsAt, state.LastBid)
				}
			} else if state.ExtensionCount != 0 || !state.EndsAt.Equal(state.ScheduledEndsAt) {
				t.Errorf("not extended: count %d, ends %s, scheduled %s", state.ExtensionCount, state.EndsAt, state.ScheduledEndsAt)
			}

			// Outcome.
			switch {
			case s.Result == nil:
				if state.Result != nil || state.FinalAmount != nil || state.ClosedAt != nil {
					t.Errorf("before the end: result %v, final_amount %v, closed_at %v; want null", state.Result, state.FinalAmount, state.ClosedAt)
				}
			case state.Result == nil || *state.Result != *s.Result:
				t.Errorf("result = %v, want %q", state.Result, *s.Result)
			default:
				if state.ClosedAt == nil || state.ClosedAt.Before(a.StartsAt.Add(-24*time.Hour)) || state.ClosedAt.After(after) {
					t.Errorf("closed_at = %v, want the moment the auction ended", state.ClosedAt)
				}
				// The final amount is the highest bid whatever the result,
				// and null when nobody bid.
				if len(s.Bids) == 0 {
					if state.FinalAmount != nil {
						t.Errorf("final_amount = %v, want null: nobody bid", state.FinalAmount)
					}
				} else if want := money.FromMinor(s.Bids[len(s.Bids)-1].AmountMinor, "PKR"); state.FinalAmount == nil || *state.FinalAmount != want {
					t.Errorf("final_amount = %v, want the highest bid %v", state.FinalAmount, want)
				}
			}
		})
	}

	t.Run("a draft is not found", func(t *testing.T) {
		_, err := w.reader.State(w.ctx, w.Pool, all[sceneDraft].Auction.ID)
		if !errors.Is(err, lotview.ErrNotFound) {
			t.Errorf("State of a draft: %v, want ErrNotFound", err)
		}
	})
	t.Run("an unknown auction is not found", func(t *testing.T) {
		_, err := w.reader.State(w.ctx, w.Pool, uuid.New())
		if !errors.Is(err, lotview.ErrNotFound) {
			t.Errorf("State of an unknown auction: %v, want ErrNotFound", err)
		}
	})
}

func TestStatesKeepTheOrderOfTheIDsAndShareOneClockReading(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	all := w.scenes(t)
	public := publicScenes(all)

	// Reversed, with a draft, an unknown auction and a repeat in between.
	var asked, want []uuid.UUID
	for i := len(public) - 1; i >= 0; i-- {
		asked = append(asked, public[i].Auction.ID)
		want = append(want, public[i].Auction.ID)
		if i == 4 {
			asked = append(asked, all[sceneDraft].Auction.ID, uuid.New())
		}
	}
	asked, want = append(asked, public[0].Auction.ID), append(want, public[0].Auction.ID)

	states, err := w.reader.States(w.ctx, w.Pool, asked)
	if err != nil {
		t.Fatalf("States: %v", err)
	}
	if len(states) != len(want) {
		t.Fatalf("States returned %d states, want %d: the draft and the unknown id are left out", len(states), len(want))
	}
	for i, state := range states {
		if state.AuctionID != want[i] {
			t.Errorf("state %d is of auction %s, want %s", i, state.AuctionID, want[i])
		}
		if !state.ServerTime.Equal(states[0].ServerTime) {
			t.Errorf("state %d was read at %s and state 0 at %s; one call reads the clock once", i, state.ServerTime, states[0].ServerTime)
		}
		conform(t, "AuctionState", state)
	}

	empty, err := w.reader.States(w.ctx, w.Pool, nil)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Errorf("States(nil) = %v, %v; want an empty list", empty, err)
	}
	if got := string(encode(t, empty)); got != "[]" {
		t.Errorf("an empty list encodes as %s, want []", got)
	}
}

// The acceptance example of the contract: opening PKR 7,900,000, increment
// PKR 25,000, current bid PKR 8,450,000, next minimum PKR 8,475,000.
func TestAcceptanceExampleNextMinimum(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seller := w.VerifiedSeller(t)
	auction := w.PublishedAuction(t, w.Listing(t, seller, testkit.ListingOptions{}),
		testkit.AuctionOptions{Opening: rupees(7_900_000), Increment: rupees(25_000)})

	before, err := w.reader.State(w.ctx, w.Pool, auction.ID)
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if before.MinNextBid.Amount != "7900000.00" || before.CurrentBid != nil {
		t.Errorf("before the first bid: min_next_bid %v, current_bid %v; want the opening bid and null", before.MinNextBid, before.CurrentBid)
	}

	first, second := w.ApprovedBidder(t), w.ApprovedBidder(t)
	w.AcceptTerms(t, first, auction)
	w.AcceptTerms(t, second, auction)
	w.PlaceBidSQL(t, auction, first, rupees(8_425_000))
	w.PlaceBidSQL(t, auction, second, rupees(8_450_000))

	state, err := w.reader.State(w.ctx, w.Pool, auction.ID)
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	conform(t, "AuctionState", state)
	if state.OpeningBid.Amount != "7900000.00" || state.Increment.Amount != "25000.00" {
		t.Errorf("opening %v, increment %v", state.OpeningBid, state.Increment)
	}
	if state.CurrentBid == nil || state.CurrentBid.Amount != "8450000.00" {
		t.Errorf("current_bid = %v, want 8450000.00", state.CurrentBid)
	}
	if state.MinNextBid.Amount != "8475000.00" || state.MinNextBid.Currency != "PKR" {
		t.Errorf("min_next_bid = %v, want 8475000.00 PKR", state.MinNextBid)
	}
	if state.BidCount != 2 || state.LeaderAlias == nil || *state.LeaderAlias != "Bidder 2" {
		t.Errorf("bid_count %d, leader %v; want 2 bids led by Bidder 2", state.BidCount, state.LeaderAlias)
	}
	if state.Version != before.Version+2 {
		t.Errorf("version = %d, want %d: one more for each accepted bid", state.Version, before.Version+2)
	}
}

// A reserve that is set and not reached is published as a status and nothing
// more: neither the state nor anything else built from the lot carries its value.
func TestReserveNotMetNeverShowsItsValue(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seller := w.VerifiedSeller(t)
	listing := w.Listing(t, seller, testkit.ListingOptions{})
	auction := w.PublishedAuction(t, listing, testkit.AuctionOptions{Reserve: hiddenReserve})
	if auction.ReserveMinor == nil || *auction.ReserveMinor != hiddenReserve {
		t.Fatalf("the fixture auction has reserve %v, want %d", auction.ReserveMinor, hiddenReserve)
	}
	bidder, rival := w.ApprovedBidder(t), w.ApprovedBidder(t)
	w.AcceptTerms(t, bidder, auction)
	w.AcceptTerms(t, rival, auction)

	read := func() map[string][]byte {
		t.Helper()
		state, err := w.reader.State(w.ctx, w.Pool, auction.ID)
		if err != nil {
			t.Fatalf("State: %v", err)
		}
		card, err := w.reader.Card(w.ctx, w.Pool, auction.ID, lotview.CardOptions{})
		if err != nil {
			t.Fatalf("Card: %v", err)
		}
		detail, err := w.reader.DetailByLotNumber(w.ctx, w.Pool, auction.LotNumber)
		if err != nil {
			t.Fatalf("DetailByLotNumber: %v", err)
		}
		preview, err := w.reader.PreviewByListing(w.ctx, w.Pool, listing.ID)
		if err != nil {
			t.Fatalf("PreviewByListing: %v", err)
		}
		bids, _, err := w.reader.Bids(w.ctx, w.Pool, auction.ID, 50, 0)
		if err != nil {
			t.Fatalf("Bids: %v", err)
		}
		return map[string][]byte{
			"AuctionState":         conform(t, "AuctionState", state),
			"LotCard":              conform(t, "LotCard", card),
			"LotDetail":            conform(t, "LotDetail", detail),
			"SellerListingPreview": conform(t, "SellerListingPreview", preview),
			"bids":                 encode(t, bids),
		}
	}
	status := func(documents map[string][]byte) lotview.ReserveStatus {
		t.Helper()
		var state lotview.AuctionState
		if err := json.Unmarshal(documents["AuctionState"], &state); err != nil {
			t.Fatal(err)
		}
		return state.ReserveStatus
	}
	noValue := func(stage string, documents map[string][]byte) {
		t.Helper()
		for name, document := range documents {
			for _, form := range []string{hiddenReserveMajor, hiddenReserveMinor} {
				if strings.Contains(withoutUUIDs(document), form) {
					t.Errorf("%s: the %s carries the reserve value (%s):\n%s", stage, name, form, document)
				}
			}
		}
	}

	documents := read()
	if got := status(documents); got != lotview.ReserveNotMet {
		t.Errorf("before the first bid: reserve_status = %q, want reserve_not_met", got)
	}
	noValue("before the first bid", documents)

	w.PlaceBidSQL(t, auction, bidder, rupees(8_000_000))
	documents = read()
	if got := status(documents); got != lotview.ReserveNotMet {
		t.Errorf("below the reserve: reserve_status = %q, want reserve_not_met", got)
	}
	noValue("below the reserve", documents)

	// Just below the reserve, then past it. The amounts on either side of the
	// reserve are public; the reserve itself still is not. (The bid is not
	// exactly one increment below, or the next minimum would happen to equal
	// the reserve and say nothing about whether it leaked.)
	w.PlaceBidSQL(t, auction, rival, hiddenReserve-rupees(30_000))
	documents = read()
	if got := status(documents); got != lotview.ReserveNotMet {
		t.Errorf("just below the reserve: reserve_status = %q, want reserve_not_met", got)
	}
	noValue("just below the reserve", documents)

	w.PlaceBidSQL(t, auction, bidder, hiddenReserve+rupees(25_000))
	documents = read()
	if got := status(documents); got != lotview.ReserveMet {
		t.Errorf("past the reserve: reserve_status = %q, want reserve_met", got)
	}
	noValue("past the reserve", documents)
}

func TestBidHistory(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	all := w.scenes(t)
	live := all[sceneLive]

	page, total, err := w.reader.Bids(w.ctx, w.Pool, live.Auction.ID, 2, 0)
	if err != nil {
		t.Fatalf("Bids: %v", err)
	}
	if total != 3 || len(page) != 2 || page[0].Seq != 3 || page[1].Seq != 2 {
		t.Fatalf("first page = %+v of %d; want bids 3 and 2 of 3, newest first", page, total)
	}
	rest, total, err := w.reader.Bids(w.ctx, w.Pool, live.Auction.ID, 2, 2)
	if err != nil {
		t.Fatalf("Bids: %v", err)
	}
	if total != 3 || len(rest) != 1 || rest[0].Seq != 1 {
		t.Fatalf("second page = %+v of %d; want bid 1 of 3", rest, total)
	}
	for i, bid := range append(page, rest...) {
		conform(t, "PublicBid", bid)
		placed := live.Bids[len(live.Bids)-1-i]
		if bid.Seq != placed.Seq || bid.Alias != lotview.Alias(placed.AliasNo) ||
			bid.Amount != money.FromMinor(placed.AmountMinor, "PKR") || !bid.AcceptedAt.Equal(placed.AcceptedAt) || bid.Extended != placed.Extended {
			t.Errorf("bid %d = %+v, want %+v", placed.Seq, bid, placed)
		}
		if bid.AcceptedAt.Location() != time.UTC {
			t.Errorf("bid %d: accepted_at is in %s, want UTC", bid.Seq, bid.AcceptedAt.Location())
		}
	}
	// One bidder keeps one alias within an auction; the other has another.
	if rest[0].Alias != page[0].Alias || page[1].Alias == page[0].Alias {
		t.Errorf("aliases of bids 1, 2, 3 = %q, %q, %q; bids 1 and 3 are one bidder's", rest[0].Alias, page[1].Alias, page[0].Alias)
	}

	extended, _, err := w.reader.Bids(w.ctx, w.Pool, all[sceneExtended].Auction.ID, 10, 0)
	if err != nil || len(extended) != 1 || !extended[0].Extended {
		t.Errorf("the bid that moved the deadline = %+v, %v; want extended", extended, err)
	}

	// The history of every kind of auction stays readable after it ends, runs
	// from the bid count down to 1 without a gap and names nobody.
	for _, s := range publicScenes(all) {
		bids, total, err := w.reader.Bids(w.ctx, w.Pool, s.Auction.ID, 100, 0)
		if err != nil {
			t.Fatalf("%s: Bids: %v", s.Name, err)
		}
		if total != len(s.Bids) || len(bids) != len(s.Bids) {
			t.Errorf("%s: %d bids of %d, want %d", s.Name, len(bids), total, len(s.Bids))
		}
		for i, bid := range bids {
			conform(t, "PublicBid", bid)
			if bid.Seq != len(bids)-i {
				t.Errorf("%s: bid %d has seq %d, want %d", s.Name, i, bid.Seq, len(bids)-i)
			}
		}
		encoded := string(encode(t, bids))
		for _, bidder := range s.Bidders {
			if strings.Contains(encoded, bidder.ID.String()) || strings.Contains(encoded, bidder.DisplayName) {
				t.Errorf("%s: the bid history names a bidder: %s", s.Name, encoded)
			}
		}
	}

	for name, call := range map[string]struct{ limit, offset int }{
		"a limit of zero":           {0, 0},
		"a negative limit":          {-5, 0},
		"an offset past the end":    {10, 3},
		"an offset far past it":     {10, 1 << 40},
		"a negative offset, no row": {0, -1},
	} {
		bids, total, err := w.reader.Bids(w.ctx, w.Pool, live.Auction.ID, call.limit, call.offset)
		if err != nil || total != 3 || bids == nil || len(bids) != 0 {
			t.Errorf("%s: %v of %d, %v; want an empty page of 3", name, bids, total, err)
		}
	}
	if bids, total, err := w.reader.Bids(w.ctx, w.Pool, live.Auction.ID, 1<<40, -7); err != nil || total != 3 || len(bids) != 3 {
		t.Errorf("a huge limit and a negative offset: %d bids of %d, %v; want all 3", len(bids), total, err)
	}

	none, total, err := w.reader.Bids(w.ctx, w.Pool, all[sceneLiveNoBids].Auction.ID, 10, 0)
	if err != nil || total != 0 || none == nil || len(none) != 0 {
		t.Errorf("an auction without bids: %v of %d, %v; want an empty page of 0", none, total, err)
	}
	for name, id := range map[string]uuid.UUID{"a draft": all[sceneDraft].Auction.ID, "an unknown auction": uuid.New()} {
		if _, _, err := w.reader.Bids(w.ctx, w.Pool, id, 10, 0); !errors.Is(err, lotview.ErrNotFound) {
			t.Errorf("Bids of %s: %v, want ErrNotFound", name, err)
		}
	}
}

// Every method takes the pool or a transaction. Inside a transaction it sees what
// the transaction has done and not yet committed, which the bidding engine relies
// on to describe the state a bid produced.
func TestReaderWorksInsideTheCallersTransaction(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seller := w.VerifiedSeller(t)
	auction := w.PublishedAuction(t, w.Listing(t, seller, testkit.ListingOptions{}), testkit.AuctionOptions{StartsIn: time.Hour, EndsIn: 25 * time.Hour})
	watcher := w.VerifiedUser(t)
	undo := errors.New("roll back")

	err := pg.InTx(w.ctx, w.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(w.ctx, `INSERT INTO watchlist (user_id, auction_id) VALUES ($1, $2)`, watcher.ID, auction.ID); err != nil {
			return err
		}
		// The start worker's change, uncommitted.
		if _, err := tx.Exec(w.ctx, `UPDATE auctions SET featured_rank = 1, version = version + 1 WHERE id = $1`, auction.ID); err != nil {
			return err
		}
		inside, err := w.reader.Card(w.ctx, tx, auction.ID, lotview.CardOptions{WatcherID: &watcher.ID})
		if err != nil {
			return err
		}
		if inside.Watching == nil || !*inside.Watching {
			t.Errorf("inside the transaction: watching = %v, want true", inside.Watching)
		}
		state, err := w.reader.State(w.ctx, tx, auction.ID)
		if err != nil {
			return err
		}
		if state.Version != auction.Version+1 {
			t.Errorf("inside the transaction: version = %d, want %d", state.Version, auction.Version+1)
		}
		if _, err := w.reader.DetailByLotNumber(w.ctx, tx, auction.LotNumber); err != nil {
			return err
		}
		// Outside it nothing has happened yet.
		outside, err := w.reader.State(w.ctx, w.Pool, auction.ID)
		if err != nil {
			return err
		}
		if outside.Version != auction.Version {
			t.Errorf("outside the transaction: version = %d, want %d", outside.Version, auction.Version)
		}
		return undo
	})
	if !errors.Is(err, undo) {
		t.Fatalf("transaction: %v", err)
	}
	after, err := w.reader.Card(w.ctx, w.Pool, auction.ID, lotview.CardOptions{WatcherID: &watcher.ID})
	if err != nil {
		t.Fatalf("Card: %v", err)
	}
	if after.Watching == nil || *after.Watching {
		t.Errorf("after the rollback: watching = %v, want false", after.Watching)
	}
}

// A handler may return a not-found error from this package as it is: it carries
// the sentinel for errors.Is and it is the contract's 404 for package httpx.
func TestNotFoundIsThe404OfTheContract(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, stateErr := w.reader.State(w.ctx, w.Pool, uuid.New())
	_, detailErr := w.reader.DetailByLotNumber(w.ctx, w.Pool, 999_999)
	_, previewErr := w.reader.PreviewByListing(w.ctx, w.Pool, uuid.New())
	for name, err := range map[string]error{"State": stateErr, "DetailByLotNumber": detailErr, "PreviewByListing": previewErr} {
		if !errors.Is(err, lotview.ErrNotFound) {
			t.Errorf("%s: %v, want ErrNotFound", name, err)
		}
		problem, ok := apperr.As(err)
		if !ok || problem.Status != http.StatusNotFound || problem.Code != apperr.CodeNotFound {
			t.Errorf("%s: %v is not a 404 not_found problem", name, err)
		}
	}
}
