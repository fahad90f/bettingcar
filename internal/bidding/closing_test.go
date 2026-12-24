package bidding_test

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/bidding"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
	"github.com/fahad90f/bettingcar/internal/settlement"
)

// overdueLot inserts a lot whose deadline passed an hour ago and which nobody has
// closed: what a worker finds when it comes back after an outage.
func overdueLot(t testing.TB, h *testkit.Harness, reserveMinor int64) (testkit.Auction, testkit.User) {
	t.Helper()
	return liveLot(t, h, testkit.AuctionOptions{StartsIn: -3 * time.Hour, EndsIn: -time.Hour, Reserve: reserveMinor})
}

// pastBid appends a bid to an overdue lot at a time inside its window.
func pastBid(t testing.TB, h *testkit.Harness, auction testkit.Auction, minor int64, minutesBeforeEnd int) testkit.User {
	t.Helper()
	bidder := h.ApprovedBidder(t)
	h.AcceptTerms(t, bidder, auction)
	h.PlaceBidSQLAt(t, auction, bidder, minor, auction.EndsAt.Add(-time.Duration(minutesBeforeEnd)*time.Minute))
	return bidder
}

type outcomeRow struct {
	Result     string
	WinningBid *uuid.UUID
	Winner     *uuid.UUID
	Final      *int64
	DecidedAt  time.Time
	DecidedBy  string
}

func readOutcome(t testing.TB, h *testkit.Harness, auction uuid.UUID) outcomeRow {
	t.Helper()
	var o outcomeRow
	err := h.Pool.QueryRow(testCtx, `
		SELECT result, winning_bid_id, winner_user_id, final_amount_minor, decided_at, decided_by
		FROM auction_outcomes WHERE auction_id = $1`, auction).
		Scan(&o.Result, &o.WinningBid, &o.Winner, &o.Final, &o.DecidedAt, &o.DecidedBy)
	if err != nil {
		t.Fatalf("reading the outcome of auction %s: %v", auction, err)
	}
	return o
}

func listingStatus(t testing.TB, h *testkit.Harness, listing uuid.UUID) string {
	t.Helper()
	var status string
	if err := h.Pool.QueryRow(testCtx, `SELECT status FROM listings WHERE id = $1`, listing).Scan(&status); err != nil {
		t.Fatal(err)
	}
	return status
}

// Test 9 of the brief: an unmet reserve gives unsold with no settlement call; no
// bids gives unsold; a met reserve gives sold with exactly one settlement call.
func TestClosingOutcomes(t *testing.T) {
	t.Parallel()
	const reserve = openingMinor + 4*incrementMinor

	tests := []struct {
		name        string
		reserve     int64
		bids        []int64
		want        string
		settlements int
		// sellerNotice and its reserve wording, which never carries the value.
		sellerNotice string
		reserveWord  any
	}{
		{"no bids, no reserve", 0, nil, "unsold_no_bids", 0, "auction_unsold_seller", nil},
		{"no bids, with a reserve", reserve, nil, "unsold_no_bids", 0, "auction_unsold_seller", "reserve_not_met"},
		{"highest bid one unit below the reserve", reserve, []int64{openingMinor, reserve - 100}, "unsold_reserve_not_met", 0, "auction_unsold_seller", "reserve_not_met"},
		{"highest bid exactly at the reserve", reserve, []int64{openingMinor, reserve}, "sold", 1, "auction_sold_seller", "reserve_met"},
		{"highest bid above the reserve", reserve, []int64{openingMinor, reserve + incrementMinor}, "sold", 1, "auction_sold_seller", "reserve_met"},
		{"bids on a lot without a reserve", 0, []int64{openingMinor, openingMinor + incrementMinor, openingMinor + 2*incrementMinor}, "sold", 1, "auction_sold_seller", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := testkit.NewApp(t)
			engine, settlements := newEngine(h)
			auction, seller := overdueLot(t, h, tt.reserve)
			var bidders []testkit.User
			for i, minor := range tt.bids {
				bidders = append(bidders, pastBid(t, h, auction, minor, 30-i))
			}
			before := readLedger(t, h, auction.ID)

			// Until a closer commits, the lot takes no bids and is "confirming".
			state := h.GET(t, auctionPath(auction.ID, "/state")).RequireStatus(t, http.StatusOK)
			if field[string](t, state, "phase") != "confirming" || object(t, state)["result"] != nil {
				t.Fatalf("before the close: %s", state.Body)
			}

			closed, err := engine.CloseDue(testCtx)
			if err != nil || closed != 1 {
				t.Fatalf("CloseDue closed %d auctions, err=%v; want 1", closed, err)
			}

			outcome := readOutcome(t, h, auction.ID)
			if outcome.Result != tt.want || outcome.DecidedBy != "closing_worker" {
				t.Fatalf("outcome = %+v, want %s by the closing worker", outcome, tt.want)
			}
			if got := settlements.callsFor(auction.ID); got != tt.settlements {
				t.Fatalf("the settlement opener was called %d times, want %d", got, tt.settlements)
			}
			if tt.want == "sold" {
				winner := bidders[len(bidders)-1]
				if outcome.Winner == nil || *outcome.Winner != winner.ID || outcome.Final == nil || *outcome.Final != tt.bids[len(tt.bids)-1] || outcome.WinningBid == nil {
					t.Fatalf("the sale does not name the highest bid: %+v", outcome)
				}
				if settlements.seen[0] != "closed/sold" {
					t.Errorf("the settlement opener ran when the transaction held %q, want the closed, sold auction", settlements.seen[0])
				}
			} else if outcome.Winner != nil || outcome.WinningBid != nil {
				t.Fatalf("an unsold lot names a winner: %+v", outcome)
			}
			// Nobody is charged for an unsold lot: there is no settlement at all.
			if n := count(t, h, `SELECT count(*) FROM settlements WHERE auction_id = $1`, auction.ID); n != 0 {
				t.Fatalf("%d settlement rows exist; the double writes none and nothing else may", n)
			}

			after := readLedger(t, h, auction.ID)
			if after.Status != "closed" || after.Version != before.Version+1 || after.Outcomes != 1 || after.Bids != before.Bids ||
				!after.EndsAt.Equal(before.EndsAt) {
				t.Fatalf("after the close: %+v (before: %+v)", after, before)
			}
			if got := listingStatus(t, h, auction.ListingID); got != "completed" {
				t.Errorf("the listing is %q, want completed", got)
			}
			if n := count(t, h, `SELECT count(*) FROM auction_events WHERE auction_id = $1 AND type = 'closed' AND version = $2`, auction.ID, after.Version); n != 1 {
				t.Errorf("%d closed events at version %d, want 1", n, after.Version)
			}
			if n := count(t, h, `SELECT count(*) FROM audit_log WHERE action = 'auction.closed' AND target_id = $1 AND actor_kind = 'system'`, auction.ID.String()); n != 1 {
				t.Errorf("%d audit entries for the close, want 1", n)
			}

			// The public state reports the result, and never the reserve.
			state = h.GET(t, auctionPath(auction.ID, "/state")).RequireStatus(t, http.StatusOK)
			if field[string](t, state, "phase") != "closed" || field[string](t, state, "result") != tt.want {
				t.Fatalf("after the close: %s", state.Body)
			}

			// The seller hears how it ended; the winner and the others hear too.
			sellerNotices := notices(t, h, seller.ID, tt.sellerNotice)
			if len(sellerNotices) != 1 {
				t.Fatalf("the seller has %d %s notices, want 1", len(sellerNotices), tt.sellerNotice)
			}
			data := sellerNotices[0]["data"].(map[string]any)
			if data["reserve_status"] != tt.reserveWord {
				t.Errorf("the seller's notice says %v about the reserve, want %v", data["reserve_status"], tt.reserveWord)
			}
			if tt.want != "sold" && data["result"] != tt.want {
				t.Errorf("the seller's notice gives the result %v, want %s", data["result"], tt.want)
			}
			for i, bidder := range bidders {
				wantType := "auction_lost"
				if tt.want == "sold" && i == len(bidders)-1 {
					wantType = "auction_won"
				}
				if got := notices(t, h, bidder.ID, wantType); len(got) != 1 {
					t.Errorf("bidder %d has %d %s notices, want 1", i+1, len(got), wantType)
				}
			}
			// A second pass finds nothing to do.
			if again, err := engine.CloseDue(testCtx); err != nil || again != 0 {
				t.Fatalf("a second pass closed %d auctions, err=%v", again, err)
			}
			if got := settlements.callsFor(auction.ID); got != tt.settlements {
				t.Fatalf("after a second pass the settlement opener was called %d times, want %d", got, tt.settlements)
			}
		})
	}
}

// Test 7 of the brief: many closers at once produce one outcome, one event and
// one settlement call.
func TestCompetingClosingWorkers(t *testing.T) {
	t.Parallel()
	const workers = 24
	h := testkit.NewApp(t, withPool(workers+16))
	auction, seller := overdueLot(t, h, 0)
	loser := pastBid(t, h, auction, openingMinor, 40)
	winner := pastBid(t, h, auction, openingMinor+incrementMinor, 20)
	before := readLedger(t, h, auction.ID)

	// Each worker is a module of its own, as each worker process would have; they
	// share one settlement double so that its calls can be counted.
	settlements := &settlementDouble{}
	engines := make([]*bidding.Module, workers)
	for i := range engines {
		engines[i] = bidding.New(h.Deps)
		engines[i].SetSettlementOpener(settlements)
	}

	var (
		wg      sync.WaitGroup
		release = make(chan struct{})
		closed  atomic.Int64
		errs    = make([]error, workers)
	)
	for i, engine := range engines {
		wg.Go(func() {
			<-release
			// Half of them sweep for anything due, half go straight for the lot.
			var n int
			var did bool
			if i%2 == 0 {
				n, errs[i] = engine.CloseDue(testCtx)
			} else if did, errs[i] = engine.CloseAuction(testCtx, auction.ID); did {
				n = 1
			}
			closed.Add(int64(n))
		})
	}
	close(release)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("worker %d: %v", i, err)
		}
	}

	if closed.Load() != 1 {
		t.Errorf("%d workers report having closed the auction, want exactly 1", closed.Load())
	}
	after := readLedger(t, h, auction.ID)
	if after.Outcomes != 1 || after.Status != "closed" || after.Version != before.Version+1 {
		t.Fatalf("after %d closers: %+v (before: %+v)", workers, after, before)
	}
	if n := count(t, h, `SELECT count(*) FROM auction_events WHERE auction_id = $1 AND type = 'closed'`, auction.ID); n != 1 {
		t.Errorf("%d closed events, want 1", n)
	}
	if got := settlements.callsFor(auction.ID); got != 1 {
		t.Errorf("the settlement opener was called %d times, want 1", got)
	}
	if n := count(t, h, `SELECT count(*) FROM audit_log WHERE action = 'auction.closed'`); n != 1 {
		t.Errorf("%d audit entries for the close, want 1", n)
	}
	outcome := readOutcome(t, h, auction.ID)
	if outcome.Result != "sold" || outcome.Winner == nil || *outcome.Winner != winner.ID {
		t.Errorf("outcome = %+v, want sold to the highest bidder", outcome)
	}
	for user, noticeType := range map[uuid.UUID]string{winner.ID: "auction_won", loser.ID: "auction_lost", seller.ID: "auction_sold_seller"} {
		if got := notices(t, h, user, noticeType); len(got) != 1 {
			t.Errorf("%d %s notices, want 1", len(got), noticeType)
		}
	}
}

// Test 6 of the brief: a closer and a bid race at the deadline, many times. Every
// run ends with a consistent ledger: either the bid is in and the auction ended
// later, or the auction closed without it. There is exactly one outcome, and never
// a bid after it.
//
// It does not run beside the other tests of the package: it lives by milliseconds,
// and a machine they keep busy would make every bid late. The rounds run ten at a
// time. When all ten went the same way, the next ten leave further from or closer
// to the deadline, because how long a bid takes depends on what else the machine
// is doing.
func TestCloseRacingABid(t *testing.T) {
	const rounds, groups = 10, 10
	h := testkit.NewApp(t, withPool(80))
	engine, settlements := newEngine(h)

	bidWon, closeWon := 0, 0
	step := 2 * time.Millisecond
	for group := 0; group < groups && (group < 3 || bidWon == 0 || closeWon == 0); group++ {
		bids, closes := raceBidsWithCloses(t, h, engine, settlements, rounds, step)
		bidWon, closeWon = bidWon+bids, closeWon+closes
		switch {
		case bids == 0:
			step = min(3*step, 120*time.Millisecond)
		case closes == 0:
			step = max(step/3, 500*time.Microsecond)
		}
	}
	t.Logf("of %d races the bid got in %d times and the close came first %d times", bidWon+closeWon, bidWon, closeWon)
	if bidWon == 0 || closeWon == 0 {
		t.Errorf("the race was one-sided (%d bids in, %d closes first): it has to be won both ways to prove anything", bidWon, closeWon)
	}
}

// raceBidsWithCloses runs one group of races at once, each on a lot of its own, and
// checks what every one of them left behind. The bids leave step apart from each
// other, some after the deadline and most before it.
func raceBidsWithCloses(t *testing.T, h *testkit.Harness, engine *bidding.Module, settlements *settlementDouble,
	rounds int, step time.Duration) (bidWon, closeWon int) {
	t.Helper()
	type race struct {
		auction testkit.Auction
		alice   buyer
		quoteID string
		answer  *testkit.Response
		closing error
	}
	// The slow part first: a seller, a listing and a signed-in bidder per round.
	races := make([]*race, rounds)
	listings := make([]testkit.Listing, rounds)
	for i := range races {
		listings[i] = h.Listing(t, h.VerifiedSeller(t), testkit.ListingOptions{})
		user := h.ApprovedBidder(t)
		races[i] = &race{alice: buyer{User: user, client: h.SignIn(t, user)}}
	}
	// Then the lots, each ending a few seconds from now, one shortly after the
	// other. A one-second window and extension keep a round short: a bid that gets
	// in moves the deadline by a second.
	for i, r := range races {
		r.auction = h.PublishedAuction(t, listings[i], testkit.AuctionOptions{EndsIn: 2500 * time.Millisecond, ExtensionWindowSeconds: 1, ExtensionSeconds: 1})
		h.AcceptTerms(t, r.alice.User, r.auction)
		r.quoteID = r.alice.quote(t, r.auction.ID, openingMinor)
	}

	var wg sync.WaitGroup
	for i, r := range races {
		// With some noise, so that over the rounds a bid lands on both sides of
		// the deadline and many times close to it.
		lead := time.Duration(i-2)*step + rand.N(step)
		wg.Go(func() {
			waitUntil(t, h, r.auction.EndsAt.Add(-lead))
			r.answer = r.alice.confirm(t, r.auction.ID, r.quoteID, openingMinor, newKey())
		})
		wg.Go(func() {
			waitUntil(t, h, r.auction.EndsAt.Add(-lead))
			r.closing = closeWhenDue(h, engine, r.auction.ID)
		})
	}
	wg.Wait()

	for i, r := range races {
		auction, answer := r.auction, r.answer
		if r.closing != nil || answer == nil {
			t.Fatalf("round %d: closing failed with %v (bid answered: %t)", i, r.closing, answer != nil)
		}
		l := readLedger(t, h, auction.ID)
		outcome := readOutcome(t, h, auction.ID)
		if l.Status != "closed" || l.Outcomes != 1 {
			t.Fatalf("round %d: after the race: %+v", i, l)
		}
		var closedAt time.Time
		if err := h.Pool.QueryRow(testCtx, `SELECT closed_at FROM auctions WHERE id = $1`, auction.ID).Scan(&closedAt); err != nil {
			t.Fatal(err)
		}
		if closedAt.Before(l.EndsAt) {
			t.Fatalf("round %d: the auction closed at %s, before its deadline %s", i, closedAt, l.EndsAt)
		}
		// Never a bid after the outcome, and never one at or after the deadline
		// it was decided against.
		if n := count(t, h, `
			SELECT count(*) FROM bids b JOIN auction_outcomes o ON o.auction_id = b.auction_id
			WHERE b.auction_id = $1 AND (b.accepted_at >= o.decided_at OR b.created_at >= o.decided_at OR b.accepted_at >= b.ends_at_before)`,
			auction.ID); n != 0 {
			t.Fatalf("round %d: %d bids were accepted at or after the deadline or the outcome", i, n)
		}

		switch {
		case answer.Status == http.StatusCreated:
			bidWon++
			// The bid is in, so the auction ended later: at the bid's extended
			// deadline, sold to that bid.
			var acceptedAt, endsAfter time.Time
			var bidID uuid.UUID
			err := h.Pool.QueryRow(testCtx, `SELECT id, accepted_at, ends_at_after FROM bids WHERE auction_id = $1`, auction.ID).
				Scan(&bidID, &acceptedAt, &endsAfter)
			if err != nil {
				t.Fatalf("round %d: the accepted bid is not in the ledger: %v", i, err)
			}
			if !acceptedAt.Before(auction.EndsAt) {
				t.Fatalf("round %d: a bid was accepted at %s, not before the deadline %s", i, acceptedAt, auction.EndsAt)
			}
			if !endsAfter.Equal(acceptedAt.Add(time.Second)) || !l.EndsAt.Equal(endsAfter) || !endsAfter.After(auction.EndsAt) {
				t.Fatalf("round %d: the accepted bid at %s left the deadline at %s (auction row %s)", i, acceptedAt, endsAfter, l.EndsAt)
			}
			if l.Bids != 1 || outcome.Result != "sold" || outcome.WinningBid == nil || *outcome.WinningBid != bidID ||
				outcome.Winner == nil || *outcome.Winner != r.alice.ID {
				t.Fatalf("round %d: the bid is in, but the outcome is %+v with %d bids", i, outcome, l.Bids)
			}
			if outcome.DecidedAt.Before(endsAfter) {
				t.Fatalf("round %d: the outcome was decided at %s, before the extended deadline %s", i, outcome.DecidedAt, endsAfter)
			}
			if got := settlements.callsFor(auction.ID); got != 1 {
				t.Fatalf("round %d: the settlement opener was called %d times for a sold lot", i, got)
			}
			if l.Version != auction.Version+2 || l.Events != 2 {
				t.Fatalf("round %d: a bid and a close should be two versions and two events: %+v", i, l)
			}
		case answer.Status == http.StatusConflict && answer.Code() == "auction_closed":
			closeWon++
			// The auction closed without the bid.
			if l.Bids != 0 || outcome.Result != "unsold_no_bids" || outcome.Winner != nil || !l.EndsAt.Equal(auction.EndsAt) {
				t.Fatalf("round %d: the bid was late, but the ledger says %+v with outcome %+v", i, l, outcome)
			}
			if got := settlements.callsFor(auction.ID); got != 0 {
				t.Fatalf("round %d: the settlement opener was called %d times for an unsold lot", i, got)
			}
			if l.Version != auction.Version+1 || l.Events != 1 {
				t.Fatalf("round %d: a close alone should be one version and one event: %+v", i, l)
			}
		default:
			t.Fatalf("round %d: the bid was answered %d %q\nbody: %s", i, answer.Status, answer.Code(), answer.Body)
		}
	}
	return bidWon, closeWon
}

// closeWhenDue is a closing worker with eyes for one lot: it tries to close it
// around its deadline, and when a bid has moved the deadline, around the new one.
func closeWhenDue(h *testkit.Harness, engine *bidding.Module, auction uuid.UUID) error {
	giveUp := time.Now().Add(30 * time.Second)
	for time.Now().Before(giveUp) {
		closed, err := engine.CloseAuction(testCtx, auction)
		if err != nil {
			return err
		}
		if closed {
			return nil
		}
		var remaining time.Duration
		err = h.Pool.QueryRow(testCtx, `SELECT ends_at - clock_timestamp() FROM auctions WHERE id = $1`, auction).Scan(&remaining)
		if err != nil {
			return err
		}
		// Far from the deadline it waits; close to it, it polls hard.
		time.Sleep(max(remaining-2*time.Millisecond, 200*time.Microsecond))
	}
	return errors.New("the auction was never closed")
}

// Test 8 of the brief, first half: an auction that became overdue while no worker
// ran is closed by the first sweep after a worker starts.
func TestWorkerRestartRecoversOverdueAuctions(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	engine, settlements := newEngine(h)

	// Three lots went past their deadlines while nothing was running: one with no
	// bids, one sold, one short of its reserve. A fourth is due to start.
	unsold, _ := overdueLot(t, h, 0)
	sold, _ := overdueLot(t, h, 0)
	winner := pastBid(t, h, sold, openingMinor, 10)
	short, _ := overdueLot(t, h, openingMinor+10*incrementMinor)
	pastBid(t, h, short, openingMinor, 10)
	live, _ := liveLot(t, h, testkit.AuctionOptions{})
	seller := h.VerifiedSeller(t)
	due := h.PublishedAuction(t, h.Listing(t, seller, testkit.ListingOptions{}), testkit.AuctionOptions{StartsIn: 300 * time.Millisecond})
	if due.Status != "scheduled" {
		t.Fatalf("the lot due to start is %q", due.Status)
	}
	waitUntil(t, h, due.StartsAt)

	// A worker starts: the job runner with this module's periodic sweep, which
	// runs as soon as the worker holds the task.
	registry := jobs.NewRegistry()
	engine.RegisterJobs(registry)
	ctx, stop := context.WithCancel(testCtx)
	finished := make(chan error, 1)
	go func() {
		finished <- (&jobs.Runner{Pool: h.Pool, Registry: registry, PollInterval: 20 * time.Millisecond, Logger: h.Deps.Logger}).Run(ctx)
	}()
	defer func() {
		stop()
		if err := <-finished; err != nil {
			t.Errorf("the worker did not stop cleanly: %v", err)
		}
	}()

	deadline := time.Now().Add(15 * time.Second)
	for {
		closed := count(t, h, `SELECT count(*) FROM auctions WHERE status = 'closed'`)
		started := readLedger(t, h, due.ID).Status == "live"
		if closed == 3 && started {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the first sweep closed %d of 3 overdue auctions and started=%t", closed, started)
		}
		time.Sleep(20 * time.Millisecond)
	}

	for auction, want := range map[uuid.UUID]string{unsold.ID: "unsold_no_bids", sold.ID: "sold", short.ID: "unsold_reserve_not_met"} {
		if got := readOutcome(t, h, auction); got.Result != want {
			t.Errorf("outcome = %+v, want %s", got, want)
		}
	}
	if got := readOutcome(t, h, sold.ID); got.Winner == nil || *got.Winner != winner.ID {
		t.Errorf("the recovered sale names %v as its winner", got.Winner)
	}
	if settlements.callsFor(sold.ID) != 1 || settlements.total() != 1 {
		t.Errorf("the settlement opener was called %d times in all, want once, for the sold lot", settlements.total())
	}
	// The lot that is still running was left alone, and the one that was due
	// to start has started, with its event.
	if l := readLedger(t, h, live.ID); l.Status != "live" || l.Outcomes != 0 || l.Version != live.Version {
		t.Errorf("the running lot was touched: %+v", l)
	}
	if l := readLedger(t, h, due.ID); l.Status != "live" || l.Version != due.Version+1 {
		t.Errorf("the lot due to start: %+v", l)
	}
	if n := count(t, h, `SELECT count(*) FROM auction_events WHERE auction_id = $1 AND type = 'started' AND version = $2`, due.ID, due.Version+1); n != 1 {
		t.Errorf("%d started events, want 1", n)
	}
}

// The worker's own loops do the same without the job runner: they are what
// Background hands to the worker process.
func TestBackgroundLoopsStartAndClose(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	engine, _ := newEngine(h)
	seller := h.VerifiedSeller(t)
	lot := h.PublishedAuction(t, h.Listing(t, seller, testkit.ListingOptions{}),
		testkit.AuctionOptions{StartsIn: 1500 * time.Millisecond, EndsIn: 3 * time.Second, ExtensionWindowSeconds: 1, ExtensionSeconds: 1})

	// Several workers at once, as in production.
	ctx, stop := context.WithCancel(testCtx)
	var wg sync.WaitGroup
	for range 3 {
		for _, loop := range engine.Background() {
			wg.Go(func() {
				if err := loop(ctx); err != nil {
					t.Errorf("a background loop stopped with %v", err)
				}
			})
		}
	}
	defer func() { stop(); wg.Wait() }()

	// Before the start nobody can bid; no worker is needed for that.
	alice := newBuyer(t, h, lot)
	requireCode(t, alice.client.POST(t, auctionPath(lot.ID, "/bid-quotes"), map[string]any{"amount": amount(openingMinor)}),
		http.StatusConflict, "auction_not_started")

	waitFor := func(what string, done func(ledger) bool) ledger {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for {
			l := readLedger(t, h, lot.ID)
			if done(l) {
				return l
			}
			if time.Now().After(deadline) {
				t.Fatalf("waiting for the lot to be %s: %+v", what, l)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	started := waitFor("started", func(l ledger) bool { return l.Status == "live" })
	if started.Version != lot.Version+1 || started.Events != 1 {
		t.Fatalf("after the start: %+v", started)
	}
	closed := waitFor("closed", func(l ledger) bool { return l.Status == "closed" })
	if closed.Version != lot.Version+2 || closed.Events != 2 || closed.Outcomes != 1 {
		t.Fatalf("three workers left %+v, want one start, one close, one outcome", closed)
	}
	if got := readOutcome(t, h, lot.ID); got.Result != "unsold_no_bids" {
		t.Errorf("outcome = %+v", got)
	}
	requireCode(t, alice.client.POST(t, auctionPath(lot.ID, "/bid-quotes"), map[string]any{"amount": amount(openingMinor)}),
		http.StatusConflict, "auction_closed")
}

// Test 8 of the brief, second half: a closer whose transaction is aborted midway
// leaves no outcome, and the next run completes the close.
func TestAbortedCloseLeavesNothingBehind(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	engine, settlements := newEngine(h)
	auction, seller := overdueLot(t, h, 0)
	winner := pastBid(t, h, auction, openingMinor, 15)
	before := readLedger(t, h, auction.ID)
	jobsBefore := count(t, h, `SELECT count(*) FROM jobs`)
	auditBefore := count(t, h, `SELECT count(*) FROM audit_log`)

	untouched := func(when string) {
		t.Helper()
		now := readLedger(t, h, auction.ID)
		if now.Outcomes != 0 || now.Status != "live" || now.Version != before.Version || now.Events != before.Events {
			t.Fatalf("%s: the aborted close left something behind: %+v", when, now)
		}
		if got := listingStatus(t, h, auction.ListingID); got != "in_auction" {
			t.Fatalf("%s: the listing is %q", when, got)
		}
		if n := count(t, h, `SELECT count(*) FROM jobs`); n != jobsBefore {
			t.Fatalf("%s: %d jobs were left behind", when, n-jobsBefore)
		}
		if n := count(t, h, `SELECT count(*) FROM audit_log`); n != auditBefore {
			t.Fatalf("%s: %d audit entries were left behind", when, n-auditBefore)
		}
		// The lot is still closed to bidders: the deadline decides that, not the worker.
		state := h.GET(t, auctionPath(auction.ID, "/state")).RequireStatus(t, http.StatusOK)
		if field[string](t, state, "phase") != "confirming" || object(t, state)["result"] != nil {
			t.Fatalf("%s: state = %s", when, state.Body)
		}
	}

	// The transaction fails after the outcome and the close were written: the
	// settlement cannot be opened.
	settlements.fail.Store(true)
	if closed, err := engine.CloseAuction(testCtx, auction.ID); closed || !errors.Is(err, errSettlementDown) {
		t.Fatalf("closed=%t err=%v, want the settlement's failure", closed, err)
	}
	untouched("after a failed settlement")
	if n, err := engine.CloseDue(testCtx); n != 0 || err == nil {
		t.Fatalf("a sweep with the settlement down closed %d auctions, err=%v", n, err)
	}
	untouched("after a failed sweep")

	// The worker is killed in the middle of the transaction: its connection's
	// work is cancelled after the outcome was written.
	settlements.fail.Store(false)
	killed, kill := context.WithCancel(testCtx)
	interrupted := bidding.New(h.Deps)
	interrupted.SetSettlementOpener(openerFunc(func(ctx context.Context, tx pgx.Tx, _ uuid.UUID, _ time.Time) error {
		var outcomes int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM auction_outcomes WHERE auction_id = $1`, auction.ID).Scan(&outcomes); err != nil || outcomes != 1 {
			t.Errorf("midway through the close the transaction holds %d outcomes (err=%v), want 1", outcomes, err)
		}
		kill()
		return ctx.Err()
	}))
	if closed, err := interrupted.CloseAuction(killed, auction.ID); closed || err == nil {
		t.Fatalf("closed=%t err=%v, want the interruption", closed, err)
	}
	untouched("after a killed worker")

	// The next run completes it, once.
	if n, err := engine.CloseDue(testCtx); n != 1 || err != nil {
		t.Fatalf("the next run closed %d auctions, err=%v", n, err)
	}
	after := readLedger(t, h, auction.ID)
	if after.Outcomes != 1 || after.Status != "closed" || after.Version != before.Version+1 {
		t.Fatalf("after the next run: %+v", after)
	}
	if got := readOutcome(t, h, auction.ID); got.Result != "sold" || got.Winner == nil || *got.Winner != winner.ID {
		t.Fatalf("outcome = %+v", got)
	}
	if got := settlements.callsFor(auction.ID); got != 1 {
		t.Fatalf("the settlement opener completed %d times, want 1", got)
	}
	if len(notices(t, h, seller.ID, "auction_sold_seller")) != 1 || len(notices(t, h, winner.ID, "auction_won")) != 1 {
		t.Errorf("the notices of the completed close are missing or doubled")
	}
}

// With the real settlement domain behind the closing, the winner and the seller each
// hear of the sale once: from the settlement, which knows the total and the deadline.
func TestASaleIsAnnouncedOnce(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	engine := bidding.New(h.Deps)
	engine.SetSettlementOpener(settlement.New(h.Deps))
	auction, seller := overdueLot(t, h, 0)
	loser := pastBid(t, h, auction, openingMinor, 40)
	winner := pastBid(t, h, auction, openingMinor+incrementMinor, 20)
	if closed, err := engine.CloseAuction(testCtx, auction.ID); !closed || err != nil {
		t.Fatalf("closed=%t err=%v", closed, err)
	}
	for user, noticeType := range map[uuid.UUID]string{winner.ID: "auction_won", seller.ID: "auction_sold_seller"} {
		got := notices(t, h, user, noticeType)
		if len(got) != 1 {
			t.Fatalf("%d %s notices, want 1", len(got), noticeType)
		}
		if data := got[0]["data"].(map[string]any); data["settlement_id"] == nil {
			t.Errorf("the %s notice does not name the settlement: %v", noticeType, data)
		}
	}
	if got := notices(t, h, loser.ID, "auction_lost"); len(got) != 1 {
		t.Errorf("%d auction_lost notices, want 1", len(got))
	}
}

// A sale is never closed without its settlement: a module nothing is connected
// to leaves a sold lot open, to be closed once the settlement can be opened.
func TestSoldLotIsNotClosedWithoutASettlementOpener(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, _ := overdueLot(t, h, 0)
	pastBid(t, h, auction, openingMinor, 15)
	unsold, _ := overdueLot(t, h, 0)

	unconnected := bidding.New(h.Deps)
	closed, err := unconnected.CloseDue(testCtx)
	if closed != 1 || err == nil {
		t.Fatalf("closed=%d err=%v, want the unsold lot closed and the sale refused", closed, err)
	}
	if l := readLedger(t, h, auction.ID); l.Status != "live" || l.Outcomes != 0 {
		t.Fatalf("a sale was closed without a settlement: %+v", l)
	}
	if l := readLedger(t, h, unsold.ID); l.Status != "closed" || l.Outcomes != 1 {
		t.Fatalf("the unsold lot was held up by the other one: %+v", l)
	}
}

// openerFunc adapts a function to bidding.SettlementOpener.
type openerFunc func(ctx context.Context, tx pgx.Tx, auctionID uuid.UUID, closedAt time.Time) error

func (f openerFunc) OpenForSoldAuction(ctx context.Context, tx pgx.Tx, auctionID uuid.UUID, closedAt time.Time) error {
	return f(ctx, tx, auctionID, closedAt)
}
