package bidding_test

import (
	"bytes"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// withPool gives the application under test a connection pool of the given size.
// A request holds one connection for the length of its transaction, so a test
// that wants n bids inside the database at the same moment needs n connections.
func withPool(size int) testkit.Option {
	return testkit.WithConfig(func(cfg *config.Config) {
		u, err := url.Parse(cfg.DatabaseURL)
		if err != nil {
			panic(err)
		}
		q := u.Query()
		q.Set("pool_max_conns", strconv.Itoa(size))
		u.RawQuery = q.Encode()
		cfg.DatabaseURL = u.String()
	})
}

// lockWaiters counts the sessions of the test's database that are waiting for a
// lock right now.
func lockWaiters(h *testkit.Harness) int {
	var n int
	_ = h.Pool.QueryRow(testCtx, `
		SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n)
	return n
}

// Test 1 of the brief: "100 simultaneous eligible bids for the same minimum from
// different accounts must produce exactly one acceptance and one bid-count
// increment."
//
// A hundred approved bidders each hold a valid quote for the opening bid. They
// confirm at the same moment over real HTTP, on a pool large enough for all of
// them to be inside PostgreSQL together, queued on the auction's row lock.
func TestHundredSimultaneousBidsForTheSameMinimum(t *testing.T) {
	const bidders = 100
	h := testkit.NewApp(t, withPool(bidders+40))
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})

	buyers := make([]buyer, bidders)
	quotes := make([]string, bidders)
	for i := range buyers {
		buyers[i] = newBuyer(t, h, auction)
	}
	for i, b := range buyers {
		quotes[i] = b.quote(t, auction.ID, openingMinor)
	}
	before := readLedger(t, h, auction.ID)
	if before.Bids != 0 || before.Version != auction.Version || before.Events != 0 {
		t.Fatalf("before the bids: %+v", before)
	}

	var (
		ready, finished sync.WaitGroup
		release         = make(chan struct{})
		answers         = make([]*testkit.Response, bidders)
	)
	for i := range buyers {
		ready.Add(1)
		finished.Go(func() {
			ready.Done()
			<-release
			answers[i] = buyers[i].confirm(t, auction.ID, quotes[i], openingMinor, newKey())
		})
	}
	ready.Wait()

	// While the bids are in flight, watch how many sessions queue on the lock.
	var peak atomic.Int64
	watching := make(chan struct{})
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		for {
			select {
			case <-watching:
				return
			default:
				peak.Store(max(peak.Load(), int64(lockWaiters(h))))
			}
		}
	}()

	started := time.Now()
	close(release)
	finished.Wait()
	elapsed := time.Since(started)
	close(watching)
	<-watched

	accepted, rejected := 0, 0
	var winner *testkit.Response
	for i, answer := range answers {
		switch {
		case answer == nil:
			t.Fatalf("bidder %d got no answer", i)
		case answer.Status == http.StatusCreated:
			accepted++
			winner = answer
		case answer.Status == http.StatusConflict && answer.Code() == "quote_stale":
			rejected++
			// Every loser is told the state its quote lost to and the new minimum.
			if got := field[int64](t, answer, "state", "version"); got != auction.Version+1 {
				t.Errorf("bidder %d: the rejection carries version %d, want %d", i, got, auction.Version+1)
			}
			if got := field[string](t, answer, "min_next_bid", "amount"); got != amount(openingMinor+incrementMinor) {
				t.Errorf("bidder %d: the rejection names %s as the minimum", i, got)
			}
		default:
			t.Errorf("bidder %d: answer = %d %q, want 201 or 409 quote_stale\nbody: %s", i, answer.Status, answer.Code(), answer.Body)
		}
	}
	if accepted != 1 || rejected != bidders-1 {
		t.Fatalf("accepted %d and rejected %d of %d simultaneous bids, want exactly 1 and %d", accepted, rejected, bidders, bidders-1)
	}
	if seq := field[int64](t, winner, "bid", "seq"); seq != 1 {
		t.Errorf("the accepted bid has seq %d, want 1", seq)
	}

	after := readLedger(t, h, auction.ID)
	if after.BidCount != before.BidCount+1 {
		t.Errorf("bid_count = %d, want %d", after.BidCount, before.BidCount+1)
	}
	if after.Version != before.Version+1 {
		t.Errorf("version = %d, want %d", after.Version, before.Version+1)
	}
	if after.Bids != 1 {
		t.Errorf("%d bid rows, want 1", after.Bids)
	}
	if after.Events != 1 {
		t.Errorf("%d auction events, want 1", after.Events)
	}
	if after.Accepted != 1 || after.Rejected != bidders-1 {
		t.Errorf("%d accepted and %d rejected commands, want 1 and %d", after.Accepted, after.Rejected, bidders-1)
	}
	if after.ConsumedQ != 1 {
		t.Errorf("%d quotes were consumed, want 1", after.ConsumedQ)
	}
	if !after.EndsAt.Equal(before.EndsAt) || after.ExtensionCount != 0 {
		t.Errorf("the deadline moved: %s -> %s", before.EndsAt, after.EndsAt)
	}
	if after.CurrentBid == nil || *after.CurrentBid != openingMinor {
		t.Errorf("current bid = %v, want %d", after.CurrentBid, openingMinor)
	}
	if n := count(t, h, `SELECT count(*) FROM auction_bidders WHERE auction_id = $1`, auction.ID); n != 1 {
		t.Errorf("%d aliases were registered, want 1", n)
	}
	if n := count(t, h, `SELECT count(*) FROM audit_log WHERE action = 'bid.accepted'`); n != 1 {
		t.Errorf("%d accepted bids in the audit log, want 1", n)
	}
	if n := count(t, h, `SELECT count(*) FROM audit_log WHERE action = 'bid.rejected'`); n != bidders-1 {
		t.Errorf("%d rejected bids in the audit log, want %d", n, bidders-1)
	}
	if peak.Load() < 2 {
		t.Errorf("at most %d sessions waited for a lock: the bids did not meet inside the database", peak.Load())
	}
	t.Logf("%d simultaneous bids were decided in %s; up to %d sessions queued on a lock at once", bidders, elapsed, peak.Load())
}

// Test 2 of the brief: duplicate retries.
func TestDuplicateRetriesReturnTheOriginalOutcome(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t, withPool(60))
	engine, settlements := newEngine(h)
	// The lot ends soon, so that the test can replay a command after the close.
	// The bids below arrive well outside its one-second extension window.
	auction, _ := liveLot(t, h, testkit.AuctionOptions{EndsIn: 6 * time.Second, ExtensionWindowSeconds: 1, ExtensionSeconds: 1})
	alice, bilal := newBuyer(t, h, auction), newBuyer(t, h, auction)

	key := newKey()
	quoteID := alice.quote(t, auction.ID, openingMinor)
	original := alice.confirm(t, auction.ID, quoteID, openingMinor, key).RequireStatus(t, http.StatusCreated)
	settled := readLedger(t, h, auction.ID)

	same := func(when string, replay *testkit.Response) {
		t.Helper()
		if replay.Status != original.Status || !bytes.Equal(replay.Body, original.Body) {
			t.Fatalf("%s: the replay differs from the original outcome\noriginal: %d %s\nreplay:   %d %s",
				when, original.Status, original.Body, replay.Status, replay.Body)
		}
	}
	unchanged := func(when string) {
		t.Helper()
		now := readLedger(t, h, auction.ID)
		if now.Bids != settled.Bids || now.Accepted != settled.Accepted || now.Rejected != settled.Rejected ||
			now.Version != settled.Version || now.Events != settled.Events || !now.EndsAt.Equal(settled.EndsAt) ||
			now.ExtensionCount != settled.ExtensionCount {
			t.Fatalf("%s: a retry changed the auction\nbefore: %+v\nafter:  %+v", when, settled, now)
		}
	}

	// Sequentially.
	for range 3 {
		same("sequential retry", alice.confirm(t, auction.ID, quoteID, openingMinor, key))
	}
	// The amount is the same amount however it is written.
	same("the amount without its decimals", alice.client.POST(t, auctionPath(auction.ID, "/bids"),
		map[string]any{"quote_id": quoteID, "amount": "8000000"}, testkit.WithHeader("Idempotency-Key", key)))
	unchanged("sequential retries")

	// Concurrently.
	var wg sync.WaitGroup
	replays := make([]*testkit.Response, 24)
	for i := range replays {
		wg.Go(func() { replays[i] = alice.confirm(t, auction.ID, quoteID, openingMinor, key) })
	}
	wg.Wait()
	for _, replay := range replays {
		same("concurrent retry", replay)
	}
	unchanged("concurrent retries")

	// The same key with different data is refused and changes nothing: another
	// amount, another quote, another auction.
	otherAuction, _ := liveLot(t, h, testkit.AuctionOptions{})
	h.AcceptTerms(t, alice.User, otherAuction)
	otherQuote := alice.quote(t, otherAuction.ID, openingMinor)
	for name, attempt := range map[string]*testkit.Response{
		"another amount":  alice.confirm(t, auction.ID, quoteID, openingMinor+incrementMinor, key),
		"another quote":   alice.confirm(t, auction.ID, newKey(), openingMinor, key),
		"another auction": alice.confirm(t, otherAuction.ID, otherQuote, openingMinor, key),
	} {
		requireCode(t, attempt, http.StatusUnprocessableEntity, "idempotency_key_reused")
		if _, has := object(t, attempt)["state"]; has {
			t.Errorf("%s: an idempotency_key_reused answer carries a state", name)
		}
	}
	unchanged("the key reused with different data")
	if l := readLedger(t, h, otherAuction.ID); l.Bids != 0 || l.Accepted+l.Rejected != 0 {
		t.Fatalf("the reused key reached the other auction: %+v", l)
	}
	same("after the key was misused", alice.confirm(t, auction.ID, quoteID, openingMinor, key))

	// The stored outcome can be read back by its owner, and by nobody else.
	lookup := alice.client.GET(t, "/v1/me/bid-commands/"+key).RequireStatus(t, http.StatusOK)
	if field[string](t, lookup, "status") != "accepted" || field[int64](t, lookup, "http_status") != 201 ||
		field[string](t, lookup, "quote_id") != quoteID || field[string](t, lookup, "amount", "amount") != amount(openingMinor) ||
		field[int64](t, lookup, "auction_version") != auction.Version+1 {
		t.Errorf("stored command = %s", lookup.Body)
	}
	if got, want := field[int64](t, lookup, "result", "state", "version"), field[int64](t, original, "state", "version"); got != want {
		t.Errorf("the stored result carries version %d, want the original %d", got, want)
	}
	if lookup.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("a stored outcome may be cached")
	}
	requireCode(t, bilal.client.GET(t, "/v1/me/bid-commands/"+key), http.StatusNotFound, "not_found")
	requireCode(t, alice.client.GET(t, "/v1/me/bid-commands/"+newKey()), http.StatusNotFound, "not_found")
	requireCode(t, h.GET(t, "/v1/me/bid-commands/"+key), http.StatusUnauthorized, "unauthenticated")

	// A rejection is stored and replayed just the same.
	rejectedKey := newKey()
	lateQuote := bilal.quote(t, auction.ID, openingMinor+incrementMinor)
	chand := newBuyer(t, h, auction)
	chand.mustBid(t, auction.ID, openingMinor+incrementMinor)
	stale := requireCode(t, bilal.confirm(t, auction.ID, lateQuote, openingMinor+incrementMinor, rejectedKey), http.StatusConflict, "quote_stale")
	settled = readLedger(t, h, auction.ID)

	// The auction has moved on: two more versions since Alice's bid. Her retry
	// still gets the answer her bid got, with the state as it was then.
	same("after the auction moved on", alice.confirm(t, auction.ID, quoteID, openingMinor, key))
	if got := field[int64](t, original, "state", "version"); got >= settled.Version {
		t.Fatalf("the auction did not move on: version %d", settled.Version)
	}
	again := bilal.confirm(t, auction.ID, lateQuote, openingMinor+incrementMinor, rejectedKey)
	if again.Status != stale.Status || !bytes.Equal(again.Body, stale.Body) {
		t.Fatalf("a replayed rejection differs\noriginal: %d %s\nreplay:   %d %s", stale.Status, stale.Body, again.Status, again.Body)
	}
	stored := bilal.client.GET(t, "/v1/me/bid-commands/"+rejectedKey).RequireStatus(t, http.StatusOK)
	if field[string](t, stored, "status") != "rejected" || field[string](t, stored, "rejection_code") != "quote_stale" ||
		field[int64](t, stored, "http_status") != 409 || field[string](t, stored, "rejection", "code") != "quote_stale" ||
		object(t, stored)["result"] != nil {
		t.Errorf("stored rejection = %s", stored.Body)
	}
	unchanged("replays after the auction moved on")

	// And after it has closed.
	waitUntil(t, h, settled.EndsAt)
	if closed, err := engine.CloseAuction(testCtx, auction.ID); err != nil || !closed {
		t.Fatalf("closing the auction: closed=%t err=%v", closed, err)
	}
	if settlements.callsFor(auction.ID) != 1 {
		t.Fatalf("the settlement opener was called %d times", settlements.callsFor(auction.ID))
	}
	same("after the auction closed", alice.confirm(t, auction.ID, quoteID, openingMinor, key))
	again = bilal.confirm(t, auction.ID, lateQuote, openingMinor+incrementMinor, rejectedKey)
	if again.Status != stale.Status || !bytes.Equal(again.Body, stale.Body) {
		t.Fatalf("a rejection replayed after the close differs: %d %s", again.Status, again.Body)
	}
	// A new confirmation of the same quote, under a new key, is decided now.
	requireCode(t, alice.confirm(t, auction.ID, quoteID, openingMinor, newKey()), http.StatusConflict, "auction_closed")
	closed := readLedger(t, h, auction.ID)
	if closed.Bids != 2 || closed.Accepted != 2 || closed.Outcomes != 1 || closed.Status != "closed" {
		t.Fatalf("ledger after the close = %+v", closed)
	}
}

// Two first uses of one key at the same moment, with different data: one is
// decided and the other is refused, whichever arrives first.
func TestSameKeyRacedWithDifferentData(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	first, _ := liveLot(t, h, testkit.AuctionOptions{})
	second, _ := liveLot(t, h, testkit.AuctionOptions{})
	alice := newBuyer(t, h, first)
	h.AcceptTerms(t, alice.User, second)

	for round := range 10 {
		price := openingMinor + int64(round)*2*incrementMinor
		// Somebody else leads both lots, so that Alice may bid on either.
		if round > 0 {
			rival := newBuyer(t, h, first)
			h.AcceptTerms(t, rival.User, second)
			rival.mustBid(t, first.ID, price-incrementMinor)
			rival.mustBid(t, second.ID, price-incrementMinor)
		}
		key := newKey()
		quotes := []string{alice.quote(t, first.ID, price), alice.quote(t, second.ID, price)}
		lots := []testkit.Auction{first, second}
		answers := make([]*testkit.Response, 2)
		var wg sync.WaitGroup
		for i := range answers {
			wg.Go(func() { answers[i] = alice.confirm(t, lots[i].ID, quotes[i], price, key) })
		}
		wg.Wait()

		accepted, reused := 0, 0
		for _, answer := range answers {
			switch {
			case answer.Status == http.StatusCreated:
				accepted++
			case answer.Status == http.StatusUnprocessableEntity && answer.Code() == "idempotency_key_reused":
				reused++
			default:
				t.Fatalf("round %d: answer = %d %q\nbody: %s", round, answer.Status, answer.Code(), answer.Body)
			}
		}
		if accepted != 1 || reused != 1 {
			t.Fatalf("round %d: %d accepted and %d refused, want one of each", round, accepted, reused)
		}
		if n := count(t, h, `SELECT count(*) FROM bid_commands WHERE user_id = $1 AND idempotency_key = $2`, alice.ID, key); n != 1 {
			t.Fatalf("round %d: %d commands stored under one key", round, n)
		}
		if n := count(t, h, `SELECT count(*) FROM bids WHERE bidder_user_id = $1 AND amount_minor = $2`, alice.ID, price); n != 1 {
			t.Fatalf("round %d: Alice has %d bids at this price, want 1", round, n)
		}
	}
}

// A request that is refused before a decision stores nothing, so its key is still
// free: a missing or malformed key, a malformed body, an auction that does not
// exist, a draft, no session.
func TestRefusalsBeforeADecisionStoreNothing(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, seller := liveLot(t, h, testkit.AuctionOptions{})
	draft := h.DraftAuction(t, h.Listing(t, seller, testkit.ListingOptions{}), testkit.AuctionOptions{})
	alice := newBuyer(t, h, auction)
	quoteID := alice.quote(t, auction.ID, openingMinor)
	body := map[string]any{"quote_id": quoteID, "amount": amount(openingMinor)}
	path := auctionPath(auction.ID, "/bids")
	key := newKey()

	requireCode(t, alice.client.POST(t, path, body), http.StatusBadRequest, "validation_failed")
	requireCode(t, alice.client.POST(t, path, body, testkit.WithHeader("Idempotency-Key", "too-short")), http.StatusBadRequest, "validation_failed")
	requireCode(t, alice.client.POST(t, path, body, testkit.WithHeader("Idempotency-Key", string(bytes.Repeat([]byte("k"), 129)))),
		http.StatusBadRequest, "validation_failed")
	requireCode(t, alice.client.POST(t, path, map[string]any{"quote_id": "not-a-uuid", "amount": amount(openingMinor)},
		testkit.WithHeader("Idempotency-Key", key)), http.StatusBadRequest, "validation_failed")
	requireCode(t, alice.client.POST(t, path, map[string]any{"quote_id": quoteID, "amount": "lots"},
		testkit.WithHeader("Idempotency-Key", key)), http.StatusBadRequest, "validation_failed")
	requireCode(t, alice.client.POST(t, path, map[string]any{"quote_id": quoteID, "amount": amount(openingMinor), "decided_at": "2026-01-01T00:00:00Z"},
		testkit.WithHeader("Idempotency-Key", key)), http.StatusBadRequest, "validation_failed")
	requireCode(t, alice.client.POST(t, auctionPath(draft.ID, "/bids"), body, testkit.WithHeader("Idempotency-Key", key)),
		http.StatusNotFound, "not_found")
	requireCode(t, alice.client.POST(t, "/v1/auctions/"+newKey()+"/bids", body, testkit.WithHeader("Idempotency-Key", key)),
		http.StatusNotFound, "not_found")
	requireCode(t, h.POST(t, path, body, testkit.WithHeader("Idempotency-Key", key)), http.StatusUnauthorized, "unauthenticated")
	requireCode(t, alice.client.POST(t, path, body, testkit.WithHeader("Idempotency-Key", key), testkit.WithoutCSRF()),
		http.StatusForbidden, "csrf_invalid")

	if n := count(t, h, `SELECT count(*) FROM bid_commands`); n != 0 {
		t.Fatalf("%d commands were stored for requests that were never decided", n)
	}
	if l := readLedger(t, h, auction.ID); l.Bids != 0 || l.Version != auction.Version {
		t.Fatalf("ledger = %+v", l)
	}
	// The same key, with the real request, is then decided as if nothing happened.
	alice.confirm(t, auction.ID, quoteID, openingMinor, key).RequireStatus(t, http.StatusCreated)
}

// Test 4 of the brief: a bid that is waiting for the auction's row lock when the
// deadline passes is rejected. The decision time is the database clock sampled
// after the lock, not the moment the request arrived.
func TestBidWaitingOnTheRowLockPastTheDeadline(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{EndsIn: 2500 * time.Millisecond, ExtensionWindowSeconds: 1, ExtensionSeconds: 1})
	alice := newBuyer(t, h, auction)
	quoteID := alice.quote(t, auction.ID, openingMinor)

	// The test holds the row lock, as a slow transaction would.
	holder, err := h.Pool.BeginTx(testCtx, pgx.TxOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(testCtx) }()
	if _, err := holder.Exec(testCtx, `SELECT 1 FROM auctions WHERE id = $1 FOR UPDATE`, auction.ID); err != nil {
		t.Fatal(err)
	}

	answer := make(chan *testkit.Response, 1)
	go func() { answer <- alice.confirm(t, auction.ID, quoteID, openingMinor, newKey()) }()

	// The bid arrives in time: it is queued on the lock before the deadline.
	queuedAt := time.Time{}
	for queuedAt.IsZero() {
		if lockWaiters(h) > 0 {
			if err := h.Pool.QueryRow(testCtx, `SELECT clock_timestamp()`).Scan(&queuedAt); err != nil {
				t.Fatal(err)
			}
			break
		}
		select {
		case early := <-answer:
			t.Fatalf("the bid was answered while the row was locked: %d %s", early.Status, early.Body)
		case <-time.After(2 * time.Millisecond):
		}
	}
	if !queuedAt.Before(auction.EndsAt) {
		t.Fatalf("the bid only reached the lock at %s, after the deadline %s: the test proves nothing", queuedAt, auction.EndsAt)
	}

	waitUntil(t, h, auction.EndsAt.Add(50*time.Millisecond))
	select {
	case early := <-answer:
		t.Fatalf("the bid was answered while the row was locked: %d %s", early.Status, early.Body)
	default:
	}
	if err := holder.Commit(testCtx); err != nil {
		t.Fatal(err)
	}

	late := requireCode(t, <-answer, http.StatusConflict, "auction_closed")
	if got := field[string](t, late, "state", "phase"); got != "confirming" {
		t.Errorf("the rejection's state is in phase %q, want confirming: the deadline has passed and no closer has run", got)
	}
	l := readLedger(t, h, auction.ID)
	if l.Bids != 0 || l.Version != auction.Version || l.Events != 0 || !l.EndsAt.Equal(auction.EndsAt) || l.Rejected != 1 || l.ConsumedQ != 0 {
		t.Fatalf("a late bid changed the auction: %+v", l)
	}
	var decidedAt time.Time
	if err := h.Pool.QueryRow(testCtx, `SELECT decided_at FROM bid_commands WHERE auction_id = $1`, auction.ID).Scan(&decidedAt); err != nil {
		t.Fatal(err)
	}
	if decidedAt.Before(auction.EndsAt) {
		t.Errorf("the decision time %s is before the deadline %s: it was not sampled after the lock", decidedAt, auction.EndsAt)
	}
	t.Logf("queued on the lock %s before the deadline, decided %s after it",
		auction.EndsAt.Sub(queuedAt).Round(time.Millisecond), decidedAt.Sub(auction.EndsAt).Round(time.Millisecond))
}

// Test 5 of the brief: repeated extensions. Each accepted bid inside the window
// moves the deadline to the decision time plus the extension, never backwards;
// rejections and duplicates move nothing.
func TestRepeatedExtensions(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	// One minute left on a lot with the market's 120 second window: every bid is
	// inside it.
	auction, _ := liveLot(t, h, testkit.AuctionOptions{EndsIn: time.Minute})
	window, extension := h.Market.Bidding.ExtensionWindow(), h.Market.Bidding.Extension()
	alice, bilal := newBuyer(t, h, auction), newBuyer(t, h, auction)
	turn := []buyer{alice, bilal}

	type bidRow struct {
		acceptedAt, before, after time.Time
		extended                  bool
	}
	rowOf := func(seq int) bidRow {
		var r bidRow
		err := h.Pool.QueryRow(testCtx, `
			SELECT accepted_at, ends_at_before, ends_at_after, extended FROM bids WHERE auction_id = $1 AND seq = $2`,
			auction.ID, seq).Scan(&r.acceptedAt, &r.before, &r.after, &r.extended)
		if err != nil {
			t.Fatalf("reading bid %d: %v", seq, err)
		}
		return r
	}

	deadline := auction.EndsAt
	price := openingMinor - incrementMinor
	var lastKey, lastQuote string
	for i := range 6 {
		price += incrementMinor
		bidder := turn[i%2]
		lastKey, lastQuote = newKey(), bidder.quote(t, auction.ID, price)
		accepted := bidder.confirm(t, auction.ID, lastQuote, price, lastKey).RequireStatus(t, http.StatusCreated)

		row := rowOf(i + 1)
		if !row.before.Equal(deadline) {
			t.Fatalf("bid %d was decided against %s, want the deadline before it, %s", i+1, row.before, deadline)
		}
		if remaining := row.before.Sub(row.acceptedAt); remaining > window || remaining <= 0 {
			t.Fatalf("bid %d had %s remaining: the test expects it inside the %s window", i+1, remaining, window)
		}
		// The rule, exactly: the later of the existing deadline and the decision
		// time plus the extension.
		want := row.acceptedAt.Add(extension)
		if want.Before(row.before) {
			want = row.before
		}
		if !row.after.Equal(want) || !row.extended {
			t.Fatalf("bid %d accepted at %s moved the deadline %s -> %s (extended=%t), want %s",
				i+1, row.acceptedAt, row.before, row.after, row.extended, want)
		}
		if row.after.Before(deadline) {
			t.Fatalf("bid %d moved the deadline backwards: %s -> %s", i+1, deadline, row.after)
		}
		// The response says the same as the ledger.
		if !field[bool](t, accepted, "extended") || !timeField(t, accepted, "previous_ends_at").Equal(deadline) ||
			!timeField(t, accepted, "state", "ends_at").Equal(want) || !timeField(t, accepted, "bid", "accepted_at").Equal(row.acceptedAt) ||
			!field[bool](t, accepted, "bid", "extended") || !field[bool](t, accepted, "state", "extended") {
			t.Fatalf("bid %d: the response disagrees with the ledger\nbody: %s", i+1, accepted.Body)
		}
		if got := field[int64](t, accepted, "state", "extension_count"); got != int64(i+1) {
			t.Fatalf("bid %d: extension_count = %d, want %d", i+1, got, i+1)
		}
		if !timeField(t, accepted, "state", "scheduled_ends_at").Equal(auction.EndsAt) {
			t.Fatalf("bid %d changed the scheduled end", i+1)
		}
		l := readLedger(t, h, auction.ID)
		if !l.EndsAt.Equal(want) || l.ExtensionCount != i+1 || l.Version != auction.Version+int64(i+1) {
			t.Fatalf("after bid %d the auction row says %+v", i+1, l)
		}
		deadline = want
	}

	settled := readLedger(t, h, auction.ID)
	unmoved := func(what string) {
		t.Helper()
		now := readLedger(t, h, auction.ID)
		if !now.EndsAt.Equal(settled.EndsAt) || now.ExtensionCount != settled.ExtensionCount ||
			now.Version != settled.Version || now.Bids != settled.Bids || now.Events != settled.Events {
			t.Fatalf("%s moved the auction\nbefore: %+v\nafter:  %+v", what, settled, now)
		}
	}

	// A duplicate of the last accepted bid.
	leader, challenger := turn[1], turn[0]
	leader.confirm(t, auction.ID, lastQuote, price, lastKey).RequireStatus(t, http.StatusCreated)
	unmoved("a duplicate request")

	// Rejections decided under the lock, all inside the extension window.
	staleQuote := challenger.quote(t, auction.ID, price+incrementMinor)
	third := newBuyer(t, h, auction)
	thirdQuote := third.quote(t, auction.ID, price+incrementMinor)
	requireCode(t, challenger.confirm(t, auction.ID, thirdQuote, price+incrementMinor, newKey()), http.StatusUnprocessableEntity, "quote_mismatch")
	requireCode(t, challenger.confirm(t, auction.ID, staleQuote, price+2*incrementMinor, newKey()), http.StatusUnprocessableEntity, "quote_mismatch")
	requireCode(t, leader.client.POST(t, auctionPath(auction.ID, "/bid-quotes"), map[string]any{"amount": amount(price + incrementMinor)}),
		http.StatusConflict, "already_leading")
	requireCode(t, challenger.client.POST(t, auctionPath(auction.ID, "/bid-quotes"), map[string]any{"amount": amount(price)}),
		http.StatusConflict, "bid_too_low")
	unmoved("rejections")

	// An accepted bid moves it again; the quote that lost the race is then stale.
	third.confirm(t, auction.ID, thirdQuote, price+incrementMinor, newKey()).RequireStatus(t, http.StatusCreated)
	settled = readLedger(t, h, auction.ID)
	if settled.ExtensionCount != 7 || !settled.EndsAt.After(deadline) {
		t.Fatalf("the seventh bid did not extend: %+v", settled)
	}
	staleKey := newKey()
	requireCode(t, challenger.confirm(t, auction.ID, staleQuote, price+incrementMinor, staleKey), http.StatusConflict, "quote_stale")
	requireCode(t, challenger.confirm(t, auction.ID, staleQuote, price+incrementMinor, staleKey), http.StatusConflict, "quote_stale")
	unmoved("a stale confirmation and its duplicate")
}
