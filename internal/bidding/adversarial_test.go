package bidding_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/app"
	"github.com/fahad90f/bettingcar/internal/bidding"
	"github.com/fahad90f/bettingcar/internal/fees"
	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// Attempts to break the engine where a mistake would cost somebody money: at the
// exact boundaries of time, with keys and quotes used in ways they were not meant
// to be, with transactions that meet in the wrong order, and with a server that
// runs out of connections or a client that hangs up in the middle.

// Nothing that decides an outcome may read this process's clock. The stream
// carries the database's time forward between two reads of it, for display; no
// other file of the package may mention the local clock at all.
func TestOnlyTheStreamReadsTheLocalClock(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	queries, err := filepath.Glob("queries/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	local := regexp.MustCompile(`\btime\.(Now|Since|Until)\(`)
	// now() is the time a transaction began: a transaction that waited for the
	// row lock would decide by a time long gone.
	transaction := regexp.MustCompile(`(?i)\b(now\(\)|current_timestamp|transaction_timestamp|statement_timestamp)`)
	looked := 0
	for _, name := range append(files, queries...) {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		source, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		looked++
		for i, line := range strings.Split(string(source), "\n") {
			code, _, _ := strings.Cut(line, "//")
			code, _, _ = strings.Cut(code, "-- ")
			if local.MatchString(code) && name != "stream.go" {
				t.Errorf("%s:%d reads this process's clock: %s", name, i+1, strings.TrimSpace(line))
			}
			if transaction.MatchString(code) && strings.HasSuffix(name, ".sql") {
				t.Errorf("%s:%d reads the start of the transaction instead of clock_timestamp(): %s", name, i+1, strings.TrimSpace(line))
			}
		}
	}
	if looked < 12 {
		t.Fatalf("only %d files were looked at", looked)
	}
}

// The ledger's guard and the engine's rules draw the bidding window at the same
// microsecond: bidding opens at starts_at and a bid at exactly ends_at is late.
// Decide's own boundaries, the 120 seconds of the extension window included, are
// tested in decide_test.go; this pins the database to the same edges.
func TestTheLedgerDrawsTheSameWindow(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	for _, tt := range []struct {
		name string
		at   func(testkit.Auction) time.Time
		in   bool
	}{
		{"a microsecond before the start", func(a testkit.Auction) time.Time { return a.StartsAt.Add(-time.Microsecond) }, false},
		{"at exactly the start", func(a testkit.Auction) time.Time { return a.StartsAt }, true},
		{"a microsecond before the deadline", func(a testkit.Auction) time.Time { return a.EndsAt.Add(-time.Microsecond) }, true},
		{"at exactly the deadline", func(a testkit.Auction) time.Time { return a.EndsAt }, false},
		{"a microsecond after the deadline", func(a testkit.Auction) time.Time { return a.EndsAt.Add(time.Microsecond) }, false},
	} {
		auction, _ := overdueLot(t, h, 0)
		bidder := h.ApprovedBidder(t)
		h.AcceptTerms(t, bidder, auction)
		err := inSQL(t, h, func(ctx context.Context, tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SET LOCAL alder.seed_mode = 'on'`); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO auction_bidders (auction_id, user_id, alias_no) VALUES ($1, $2, 1)`, auction.ID, bidder.ID); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `
				INSERT INTO bids (auction_id, bidder_user_id, alias_no, seq, amount_minor, currency, accepted_at, ends_at_before, ends_at_after, terms_version_id)
				VALUES ($1, $2, 1, 1, $3, 'PKR', $4, $5, $5, $6)`, auction.ID, bidder.ID, openingMinor, tt.at(auction), auction.EndsAt, auction.TermsVersionID)
			return err
		})
		if tt.in && err != nil {
			t.Errorf("%s: the ledger refused the bid: %v", tt.name, err)
		}
		if !tt.in && sqlState(err) != sqlCheckViolation {
			t.Errorf("%s: err = %v, want the ledger to refuse the bid", tt.name, err)
		}
	}
}

// Bidding opens and closes by the clock, not by the workers: a lot whose start
// worker never ran takes bids from its start time, and a lot whose closer never
// ran takes none after its deadline.
func TestBiddingOpensAndClosesWithoutWorkers(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	lot := h.PublishedAuction(t, h.Listing(t, h.VerifiedSeller(t), testkit.ListingOptions{}),
		testkit.AuctionOptions{StartsIn: 1500 * time.Millisecond, EndsIn: 3500 * time.Millisecond, ExtensionWindowSeconds: 1, ExtensionSeconds: 1})
	alice, bilal := newBuyer(t, h, lot), newBuyer(t, h, lot)
	bids := auctionPath(lot.ID, "/bids")
	unknown := map[string]any{"quote_id": uuid.NewString(), "amount": amount(openingMinor)}

	early := requireCode(t, alice.client.POST(t, bids, unknown, testkit.WithHeader("Idempotency-Key", newKey())), http.StatusConflict, "auction_not_started")
	if got := field[string](t, early, "state", "phase"); got != "upcoming" {
		t.Errorf("phase before the start = %s", got)
	}
	waitUntil(t, h, lot.StartsAt)
	accepted := alice.mustBid(t, lot.ID, openingMinor)
	if got := field[string](t, accepted, "state", "status"); got != "live" {
		t.Errorf("after the first bid the lot is %s, want live", got)
	}
	// Every kind of refused bid, all before the deadline and some inside the
	// extension window: none moves the deadline or the version.
	settled := readLedger(t, h, lot.ID)
	requireCode(t, bilal.client.POST(t, bids, unknown, testkit.WithHeader("Idempotency-Key", newKey())), http.StatusUnprocessableEntity, "quote_mismatch")
	bilalQuote := bilal.quote(t, lot.ID, openingMinor+incrementMinor)

	waitUntil(t, h, settled.EndsAt)
	requireCode(t, bilal.confirm(t, lot.ID, bilalQuote, openingMinor+incrementMinor, newKey()), http.StatusConflict, "auction_closed")
	requireCode(t, bilal.client.POST(t, auctionPath(lot.ID, "/bid-quotes"), map[string]any{"amount": amount(openingMinor + incrementMinor)}),
		http.StatusConflict, "auction_closed")
	me := bilal.client.GET(t, auctionPath(lot.ID, "/me")).RequireStatus(t, http.StatusOK)
	if field[bool](t, me, "can_bid") {
		t.Errorf("a lot past its deadline still says can_bid: %s", me.Body)
	}
	l := readLedger(t, h, lot.ID)
	if l.Status != "live" || l.Bids != 1 || l.Version != settled.Version || !l.EndsAt.Equal(settled.EndsAt) || l.Outcomes != 0 {
		t.Fatalf("without a closer the lot is %+v", l)
	}
}

// A quote is worth something to one buyer, on one lot, for one amount, under the
// fees and terms it was issued with. Everything else that is in the table is
// checked again at confirmation.
func TestTamperedQuotesAreWorthless(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	alice := newBuyer(t, h, auction)
	var otherSchedule, otherTerms uuid.UUID
	err := h.Pool.QueryRow(testCtx, `
		INSERT INTO fee_schedules (code, version, label, currency, buyer_fee_bps, seller_commission_bps, payment_window_hours, status, published_at)
		VALUES ('PK-OTHER', 1, 'Another schedule', 'PKR', 100, 200, 72, 'published', now()) RETURNING id`).Scan(&otherSchedule)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Pool.QueryRow(testCtx, `SELECT id FROM terms_versions WHERE kind = 'seller_terms'`).Scan(&otherTerms); err != nil {
		t.Fatal(err)
	}

	for name, tt := range map[string]struct {
		change string
		args   []any
		code   string
	}{
		"a smaller fee":                {`buyer_fee_minor = buyer_fee_minor - 100, total_minor = total_minor - 100`, nil, "quote_mismatch"},
		"an invented tax":              {`buyer_tax_minor = 100, total_minor = total_minor + 100`, nil, "quote_mismatch"},
		"another fee schedule":         {`fee_schedule_id = $2`, []any{otherSchedule}, "quote_mismatch"},
		"other terms":                  {`terms_version_id = $2`, []any{otherTerms}, "quote_mismatch"},
		"another currency":             {`currency = 'USD'`, nil, "quote_mismatch"},
		"an earlier version":           {`auction_version = auction_version - 1`, nil, "quote_stale"},
		"a later version":              {`auction_version = auction_version + 1`, nil, "quote_stale"},
		"a moment too old":             {`expires_at = clock_timestamp()`, nil, "quote_expired"},
		"used already":                 {`consumed_at = now()`, nil, "quote_mismatch"},
		"somebody else's":              {`user_id = $2`, []any{auction.SellerID}, "quote_mismatch"},
		"a lower amount in the ledger": {`amount_minor = amount_minor - 100, total_minor = total_minor - 100`, nil, "quote_mismatch"},
	} {
		quoteID := alice.quote(t, auction.ID, openingMinor)
		exec(t, h, `UPDATE bid_quotes SET `+tt.change+` WHERE id = $1`, append([]any{quoteID}, tt.args...)...)
		if answer := alice.confirm(t, auction.ID, quoteID, openingMinor, newKey()); answer.Code() != tt.code {
			t.Errorf("a quote with %s was answered %d %s, want %s", name, answer.Status, answer.Code(), tt.code)
		}
	}
	if l := readLedger(t, h, auction.ID); l.Bids != 0 || l.Version != auction.Version || !l.EndsAt.Equal(auction.EndsAt) || l.ConsumedQ != 1 {
		t.Fatalf("after the tampered quotes: %+v", l)
	}

	// A schedule and terms published after the lot change nothing about it: a
	// quote issued before them is still good after them.
	quoteID := alice.quote(t, auction.ID, openingMinor)
	exec(t, h, `UPDATE fee_schedules SET status = 'retired' WHERE id = $1`, *auction.FeeScheduleID)
	exec(t, h, `UPDATE terms_versions SET status = 'superseded' WHERE id = $1`, *auction.TermsVersionID)
	exec(t, h, `INSERT INTO terms_versions (kind, version, title, body_markdown, content_sha256, status, published_at)
		VALUES ('buyer_terms', '9.9', 'Buyer Terms', 'New.', '\x01', 'published', now())`)
	alice.confirm(t, auction.ID, quoteID, openingMinor, newKey()).RequireStatus(t, http.StatusCreated)
}

// Every reason to refuse a bid, met inside the extension window of a lot that is
// about to end: each is stored and repeated under its key, and none moves the
// deadline, the version, the price or the count, or announces anything.
func TestNoRejectionMovesTheAuction(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{EndsIn: time.Minute})
	leader, bidder := newBuyer(t, h, auction), newBuyer(t, h, auction)
	leader.mustBid(t, auction.ID, openingMinor)
	notes := listenTo(t, h, "auction_events")
	settled := readLedger(t, h, auction.ID)
	next := openingMinor + incrementMinor

	// forged puts a quote into the table that the API would never issue: priced
	// correctly, at the current version, for whatever amount and account.
	forged := func(user testkit.User, minor int64) string {
		var id string
		err := h.Pool.QueryRow(testCtx, `
			INSERT INTO bid_quotes (auction_id, user_id, amount_minor, currency, buyer_fee_minor, total_minor, breakdown, fee_schedule_id,
			                        terms_version_id, auction_version, min_required_minor, expires_at)
			SELECT id, $2, $3, currency, $4, $3::bigint + $4::bigint, '{}', fee_schedule_id, terms_version_id, version, 1, clock_timestamp() + interval '1 minute'
			FROM auctions WHERE id = $1 RETURNING id`, auction.ID, user.ID, minor, feeOf(t, h, minor)).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	profile := func(sql string) { exec(t, h, `UPDATE bidder_profiles SET `+sql+` WHERE user_id = $1`, bidder.ID) }

	for _, tt := range []struct {
		code    string
		by      buyer
		minor   int64
		arrange func() (quoteID string)
		restore func()
	}{
		{"already_leading", leader, next, func() string { return forged(leader.User, next) }, nil},
		{"bid_too_low", bidder, next - 100, func() string { return forged(bidder.User, next-100) }, nil},
		{"invalid_amount", bidder, next + 50, func() string { return forged(bidder.User, next+50) }, nil},
		{"quote_mismatch", bidder, next, uuid.NewString, nil},
		{"quote_expired", bidder, next, func() string {
			id := bidder.quote(t, auction.ID, next)
			exec(t, h, `UPDATE bid_quotes SET expires_at = clock_timestamp() WHERE id = $1`, id)
			return id
		}, nil},
		{"quote_stale", bidder, next, func() string {
			id := forged(bidder.User, next)
			exec(t, h, `UPDATE bid_quotes SET auction_version = auction_version - 1 WHERE id = $1`, id)
			return id
		}, nil},
		{"bid_limit_exceeded", bidder, next, func() string {
			id := bidder.quote(t, auction.ID, next)
			profile(fmt.Sprintf("bid_limit_minor = %d", next-100))
			return id
		}, func() { profile("bid_limit_minor = NULL") }},
		{"not_eligible", bidder, next, func() string {
			id := bidder.quote(t, auction.ID, next)
			profile("status = 'suspended'")
			return id
		}, func() { profile("status = 'approved'") }},
	} {
		key, quoteID := newKey(), tt.arrange()
		refused := tt.by.confirm(t, auction.ID, quoteID, tt.minor, key)
		if refused.Code() != tt.code {
			t.Errorf("answer = %d %s, want %s", refused.Status, refused.Code(), tt.code)
		}
		if tt.restore != nil {
			tt.restore()
		}
		// The reason may be gone by now. The answer to this key is not.
		if again := tt.by.confirm(t, auction.ID, quoteID, tt.minor, key); again.Status != refused.Status || !bytes.Equal(again.Body, refused.Body) {
			t.Errorf("%s: the retry was answered %d %s", tt.code, again.Status, again.Body)
		}
		l := readLedger(t, h, auction.ID)
		if !l.EndsAt.Equal(settled.EndsAt) || l.ExtensionCount != settled.ExtensionCount || l.Version != settled.Version ||
			l.Bids != settled.Bids || *l.CurrentBid != *settled.CurrentBid || l.Events != settled.Events || l.ConsumedQ != settled.ConsumedQ ||
			l.Rejected != settled.Rejected+1 {
			t.Fatalf("%s moved the auction\nbefore: %+v\nafter:  %+v", tt.code, settled, l)
		}
		settled = l
	}
	if got := notes(); len(got) != 0 {
		t.Errorf("rejections were announced: %v", got)
	}
	// The same buyer, with nothing in the way, moves all of it.
	bidder.mustBid(t, auction.ID, next)
	if l := readLedger(t, h, auction.ID); l.Version != settled.Version+1 || !l.EndsAt.After(settled.EndsAt) {
		t.Errorf("after an accepted bid: %+v", l)
	}
}

// feeOf is the buyer fee of the sample schedule: 1%, to the whole rupee.
func feeOf(t testing.TB, h *testkit.Harness, minor int64) int64 {
	t.Helper()
	schedule, err := market.CurrentFeeSchedule(testCtx, h.Pool, currency)
	if err != nil {
		t.Fatal(err)
	}
	breakdown, err := fees.Buyer(schedule, minor)
	if err != nil {
		t.Fatal(err)
	}
	return breakdown.FeeMinor
}

// Too many confirmations in a minute are turned away before anything is decided:
// the key of a refused request is free.
func TestBidRateLimit(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t, testkit.WithRealRateLimits())
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	alice, bilal := newBuyer(t, h, auction), newBuyer(t, h, auction)
	quoteID := bilal.quote(t, auction.ID, openingMinor)
	decided := 0
	for range 60 {
		key := newKey()
		answer := alice.confirm(t, auction.ID, uuid.NewString(), openingMinor, key)
		if answer.Status != http.StatusTooManyRequests {
			requireCode(t, answer, http.StatusUnprocessableEntity, "quote_mismatch")
			decided++
			continue
		}
		requireCode(t, answer, http.StatusTooManyRequests, "rate_limited")
		if answer.Header.Get("Retry-After") == "" {
			t.Error("no Retry-After")
		}
		requireCode(t, alice.client.GET(t, "/v1/me/bid-commands/"+key), http.StatusNotFound, "not_found")
		break
	}
	if decided < 30 || decided > 40 {
		t.Errorf("%d confirmations were decided before the limit, want about 30", decided)
	}
	// The limit is one account's own.
	bilal.confirm(t, auction.ID, quoteID, openingMinor, newKey()).RequireStatus(t, http.StatusCreated)
}

// Values the contract does not allow are refused before anything is decided, and
// what a client says about itself cannot make the server fail.
func TestStrangeRequests(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	alice := newBuyer(t, h, auction)
	quotes := auctionPath(auction.ID, "/bid-quotes")

	// Null is not a version of the terms.
	if answer := alice.client.POST(t, quotes, map[string]any{"amount": amount(openingMinor), "accept_terms_version": nil}); answer.Status != http.StatusBadRequest {
		t.Errorf("accept_terms_version null was answered %d %s, want 400", answer.Status, answer.Code())
	}
	// The largest amount the contract can express, and one digit more.
	huge := alice.client.POST(t, quotes, map[string]any{"amount": "999999999999999"}).RequireStatus(t, http.StatusCreated)
	if got := field[string](t, huge, "total", "amount"); got != "1009999999999998.99" && got != "1009999999999999.00" {
		t.Errorf("total of the largest bid = %s", got)
	}
	requireCode(t, alice.client.POST(t, quotes, map[string]any{"amount": "1000000000000000"}), http.StatusBadRequest, "validation_failed")

	// A browser may describe itself in bytes that are no text at all.
	fresh := h.ApprovedBidder(t)
	client := h.SignIn(t, fresh)
	quote := client.POST(t, quotes, map[string]any{"amount": amount(openingMinor), "accept_terms_version": termsVersion},
		testkit.WithHeader("User-Agent", "Fahrzeugsuche f\xfcr alle\xff"))
	if quote.Status != http.StatusCreated {
		t.Fatalf("a quote for a browser with a Latin-1 name was answered %d %s", quote.Status, quote.Code())
	}
	client.POST(t, auctionPath(auction.ID, "/bids"), map[string]any{"quote_id": field[string](t, quote, "quote_id"), "amount": amount(openingMinor)},
		testkit.WithHeader("Idempotency-Key", newKey()), testkit.WithHeader("User-Agent", "Fahrzeugsuche f\xfcr alle\xff")).
		RequireStatus(t, http.StatusCreated)
}

// A key whose first request never reached a decision is still free: here the
// client hung up while its bid was waiting for the lot. Nothing is left behind,
// no lock is kept, and the same key is decided when it comes again.
func TestClientHangsUpMidTransaction(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	alice, bilal := newBuyer(t, h, auction), newBuyer(t, h, auction)
	session := newRawSession(t, h, alice.User)
	key, quoteID := newKey(), alice.quote(t, auction.ID, openingMinor)

	holder, err := h.Pool.Begin(testCtx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(testCtx) }()
	if _, err := holder.Exec(testCtx, `SELECT 1 FROM auctions WHERE id = $1 FOR UPDATE`, auction.ID); err != nil {
		t.Fatal(err)
	}
	ctx, hangUp := context.WithCancel(testCtx)
	defer hangUp()
	body, _ := json.Marshal(map[string]any{"quote_id": quoteID, "amount": amount(openingMinor)})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, h.Server.URL+auctionPath(auction.ID, "/bids"), bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	session.sign(request)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", key)
	finished := make(chan error, 1)
	go func() {
		answer, err := h.Server.Client().Do(request)
		if err == nil {
			_ = answer.Body.Close()
			err = fmt.Errorf("the bid was answered %d", answer.StatusCode)
		}
		finished <- err
	}()
	waitForLockOr(t, h, finished)
	hangUp()
	if err := <-finished; !errors.Is(err, context.Canceled) {
		t.Fatalf("the request ended with %v, want it cut off", err)
	}
	if err := holder.Commit(testCtx); err != nil {
		t.Fatal(err)
	}

	// The lot is free for somebody else at once.
	bilal.client.GET(t, "/v1/me/bid-commands/"+key)
	requireCode(t, alice.client.GET(t, "/v1/me/bid-commands/"+key), http.StatusNotFound, "not_found")
	if l := readLedger(t, h, auction.ID); l.Bids != 0 || l.Version != auction.Version || l.Accepted+l.Rejected != 0 || l.ConsumedQ != 0 {
		t.Fatalf("a request that was cut off left something behind: %+v", l)
	}
	alice.confirm(t, auction.ID, quoteID, openingMinor, key).RequireStatus(t, http.StatusCreated)
	bilal.mustBid(t, auction.ID, openingMinor+incrementMinor)
}

// Far more bids than connections: every one of them waits its turn and is
// decided. A request that needed a second connection while it held one would
// lock the server up here.
func TestMoreBidsThanConnections(t *testing.T) {
	t.Parallel()
	const bidders = 40
	h := testkit.NewApp(t, withPool(3))
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	buyers, quotes := make([]buyer, bidders), make([]string, bidders)
	for i := range buyers {
		buyers[i] = newBuyer(t, h, auction)
		quotes[i] = buyers[i].quote(t, auction.ID, openingMinor)
	}
	var wg sync.WaitGroup
	answers := make([]*testkit.Response, bidders)
	for i, b := range buyers {
		wg.Go(func() { answers[i] = b.confirm(t, auction.ID, quotes[i], openingMinor, newKey()) })
		wg.Go(func() { b.client.GET(t, auctionPath(auction.ID, "/me")).RequireStatus(t, http.StatusOK) })
	}
	wg.Wait()
	accepted := 0
	for i, answer := range answers {
		if answer.Status == http.StatusCreated {
			accepted++
		} else if answer.Code() != "quote_stale" {
			t.Errorf("bidder %d was answered %d %s", i, answer.Status, answer.Code())
		}
	}
	if l := readLedger(t, h, auction.ID); accepted != 1 || l.Bids != 1 || l.Rejected != bidders-1 {
		t.Fatalf("%d accepted, ledger %+v", accepted, l)
	}
}

// Suspending an account and deciding its bid meet on the account: a bid that is
// decided while the suspension is being committed must not be accepted for an
// account that is suspended by then.
func TestSuspensionMeetsABid(t *testing.T) {
	t.Parallel()
	for name, first := range map[string]bool{"a first bid": true, "a bidder who has bid before": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := testkit.NewApp(t)
			auction, _ := liveLot(t, h, testkit.AuctionOptions{})
			alice, bilal := newBuyer(t, h, auction), newBuyer(t, h, auction)
			price := openingMinor
			if !first {
				alice.mustBid(t, auction.ID, price)
				price += incrementMinor
			}
			bilal.mustBid(t, auction.ID, price)
			price += incrementMinor
			quoteID := alice.quote(t, auction.ID, price)
			before := readLedger(t, h, auction.ID)

			// The suspension as the identity domain carries it out: the account's
			// row is locked, changed, and committed a moment later.
			suspension, err := h.Pool.Begin(testCtx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = suspension.Rollback(testCtx) }()
			for _, sql := range []string{
				`SELECT 1 FROM users WHERE id = $1 FOR UPDATE`,
				`UPDATE users SET status = 'suspended', status_changed_at = clock_timestamp() WHERE id = $1`,
			} {
				if _, err := suspension.Exec(testCtx, sql, alice.ID); err != nil {
					t.Fatal(err)
				}
			}
			answer := make(chan *testkit.Response, 1)
			go func() { answer <- alice.confirm(t, auction.ID, quoteID, price, newKey()) }()
			deadline := time.Now().Add(eventWait)
			for lockWaiters(h) == 0 && len(answer) == 0 && time.Now().Before(deadline) {
				time.Sleep(2 * time.Millisecond)
			}
			if err := suspension.Commit(testCtx); err != nil {
				t.Fatal(err)
			}
			refused := <-answer
			after := readLedger(t, h, auction.ID)
			if refused.Status != http.StatusUnauthorized || after.Bids != before.Bids || after.Version != before.Version {
				t.Fatalf("the bid of an account that was suspended first was answered %d %s; bids %d -> %d",
					refused.Status, refused.Code(), before.Bids, after.Bids)
			}
		})
	}
}

// A review suspends a seller and the bidder who has been driving up his price, at
// the moment that bidder's lot closes. Both sides lock both accounts: they have to
// do it in the same order, or PostgreSQL kills one of them.
func TestSuspensionMeetsAClose(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	engine := newEngineWithSettlement(h)
	// The sale refers to the winner first and the seller second; the accounts are
	// locked by id. The two orders differ when the winner has the higher id, which is
	// so for every second pair: both are drawn again, because a seller with a very
	// high id would otherwise need thousands of winners.
	auction, seller := overdueLot(t, h, 0)
	winner := h.ApprovedBidder(t)
	for bytes.Compare(winner.ID[:], seller.ID[:]) < 0 {
		auction, seller = overdueLot(t, h, 0)
		winner = h.ApprovedBidder(t)
	}
	h.AcceptTerms(t, winner, auction)
	h.PlaceBidSQLAt(t, auction, winner, openingMinor, auction.EndsAt.Add(-time.Minute))

	suspension, err := h.Pool.Begin(testCtx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = suspension.Rollback(testCtx) }()
	lock := func(user testkit.User) {
		t.Helper()
		if _, err := suspension.Exec(testCtx, `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, user.ID); err != nil {
			t.Fatalf("the suspension was killed: %v", err)
		}
	}
	lock(seller)
	closing := make(chan error, 1)
	go func() {
		closed, err := engine.CloseAuction(testCtx, auction.ID)
		if err == nil && !closed {
			err = errors.New("the lot was left open")
		}
		closing <- err
	}()
	waitForLockOr(t, h, closing)
	lock(winner)
	if err := suspension.Commit(testCtx); err != nil {
		t.Fatal(err)
	}
	if err := <-closing; err != nil {
		t.Fatalf("the close was killed: %v", err)
	}
	if got := readOutcome(t, h, auction.ID); got.Result != "sold" || *got.Winner != winner.ID {
		t.Errorf("outcome = %+v", got)
	}
}

// Bidder approval is withdrawn at the very moment a bid is being written. The
// bid was decided first, so it stands, and the withdrawal comes after it; what may
// not happen is that the decision says yes and the ledger, reading a moment later,
// says no and the bidder is told of an internal error.
func TestApprovalWithdrawnWhileABidIsWritten(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	alice := newBuyer(t, h, auction)
	quoteID := alice.quote(t, auction.ID, openingMinor)

	// The bid is stopped after its decision, on its way into the ledger.
	pause, err := h.Pool.Begin(testCtx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pause.Rollback(testCtx) }()
	if _, err := pause.Exec(testCtx, `LOCK TABLE auction_bidders IN SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	answer := make(chan *testkit.Response, 1)
	go func() { answer <- alice.confirm(t, auction.ID, quoteID, openingMinor, newKey()) }()
	for lockWaiters(h) == 0 {
		time.Sleep(2 * time.Millisecond)
	}
	withdrawn := make(chan error, 1)
	go func() {
		_, err := h.Pool.Exec(testCtx, `UPDATE bidder_profiles SET status = 'suspended' WHERE user_id = $1`, alice.ID)
		withdrawn <- err
	}()
	time.Sleep(200 * time.Millisecond)
	if err := pause.Rollback(testCtx); err != nil {
		t.Fatal(err)
	}
	if got := <-answer; got.Status != http.StatusCreated {
		t.Errorf("the bid was answered %d %s", got.Status, got.Code())
	}
	if err := <-withdrawn; err != nil {
		t.Fatal(err)
	}
	refused := requireCode(t, alice.client.POST(t, auctionPath(auction.ID, "/bids"), map[string]any{"quote_id": quoteID, "amount": amount(openingMinor)},
		testkit.WithHeader("Idempotency-Key", newKey())), http.StatusForbidden, "not_eligible")
	if got := blockerCodes(t, refused, "blockers"); len(got) != 1 || got[0] != "bidder_approval_suspended" {
		t.Errorf("blockers = %v", got)
	}
}

// One lot that somebody holds locked must not keep the closers from closing the
// others, nor the starters from starting them.
func TestALockedLotDoesNotHoldUpTheOthers(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	engine, _ := newEngine(h)
	stuck, _ := liveLot(t, h, testkit.AuctionOptions{StartsIn: -5 * time.Hour, EndsIn: -2 * time.Hour})
	others := []testkit.Auction{}
	for range 3 {
		lot, _ := overdueLot(t, h, 0)
		others = append(others, lot)
	}
	due := func() testkit.Auction {
		return h.PublishedAuction(t, h.Listing(t, h.VerifiedSeller(t), testkit.ListingOptions{}), testkit.AuctionOptions{StartsIn: 200 * time.Millisecond})
	}
	stuckStart, nextStart := due(), due()
	waitUntil(t, h, nextStart.StartsAt)

	holder, err := h.Pool.Begin(testCtx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(testCtx) }()
	if _, err := holder.Exec(testCtx, `SELECT 1 FROM auctions WHERE id = ANY($1) FOR UPDATE`, []uuid.UUID{stuck.ID, stuckStart.ID}); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(testCtx, 15*time.Second)
	defer cancel()
	// A pass that had to leave a lot out says so or does not; the others are done.
	_, _ = engine.CloseDue(ctx)
	_, _ = engine.StartDue(ctx)
	if ctx.Err() != nil {
		t.Fatal("a pass was still waiting for one locked lot after 15 seconds")
	}
	for i, lot := range others {
		if l := readLedger(t, h, lot.ID); l.Status != "closed" {
			t.Errorf("lot %d is still %s: it was held up by another one", i, l.Status)
		}
	}
	if l := readLedger(t, h, nextStart.ID); l.Status != "live" {
		t.Errorf("the lot due to start is still %s", l.Status)
	}
	if err := holder.Rollback(testCtx); err != nil {
		t.Fatal(err)
	}
	// Once it is free the next pass closes it.
	if n, err := engine.CloseDue(testCtx); n != 1 || err != nil {
		t.Errorf("the next pass closed %d lots, err=%v", n, err)
	}
	if n, err := engine.StartDue(testCtx); n != 1 || err != nil {
		t.Errorf("the next pass started %d lots, err=%v", n, err)
	}
}

// Lots that cannot be closed, however many, do not use up the pass: the ones
// that ended after them are closed all the same.
func TestFailingLotsDoNotStarveTheOthers(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	engine, settlements := newEngine(h)
	engine.SetBatch(2)
	settlements.fail.Store(true)
	var sold []testkit.Auction
	for i := range 5 {
		lot, _ := liveLot(t, h, testkit.AuctionOptions{StartsIn: -5 * time.Hour, EndsIn: -2*time.Hour + time.Duration(i)*time.Second})
		pastBid(t, h, lot, openingMinor, 10)
		sold = append(sold, lot)
	}
	var unsold []testkit.Auction
	for range 3 {
		lot, _ := overdueLot(t, h, 0)
		unsold = append(unsold, lot)
	}
	if n, err := engine.CloseDue(testCtx); n != 3 || !errors.Is(err, errSettlementDown) {
		t.Errorf("with the settlement down %d lots were closed (err=%v), want the 3 that need none", n, err)
	}
	for _, lot := range unsold {
		if l := readLedger(t, h, lot.ID); l.Status != "closed" {
			t.Errorf("an unsold lot is still %s", l.Status)
		}
	}
	settlements.fail.Store(false)
	if n, err := engine.CloseDue(testCtx); n != len(sold) || err != nil {
		t.Errorf("once the settlement is back %d lots were closed (err=%v), want %d", n, err, len(sold))
	}
}

// Nothing leaves before the commit: while a close is in flight no notification,
// no job and no event can be seen by anybody, and when it fails none ever is.
func TestNothingLeavesBeforeTheCommit(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, _ := overdueLot(t, h, 0)
	winner := pastBid(t, h, auction, openingMinor, 15)
	auctionNotes, userNotes, jobNotes := listenTo(t, h, "auction_events"), listenTo(t, h, "user_events"), listenTo(t, h, "jobs")
	stream := h.NewClient().Stream(t, auctionPath(auction.ID, "/events"))
	stateVersion(t, stream.Next(t, eventWait), "snapshot")

	// The settlement is opened after the outcome is written, and here also after
	// the rest of the transaction would have announced itself: it waits.
	inside, held := make(chan struct{}), make(chan struct{})
	var fail bool
	engine := bidding.New(h.Deps)
	engine.SetSettlementOpener(openerFunc(func(context.Context, pgx.Tx, uuid.UUID, time.Time) error {
		inside <- struct{}{}
		<-held
		if fail {
			return errSettlementDown
		}
		return nil
	}))
	quiet := func(when string) {
		t.Helper()
		time.Sleep(200 * time.Millisecond)
		if a, u, j := auctionNotes(), userNotes(), jobNotes(); len(a)+len(u)+len(j) != 0 {
			t.Fatalf("%s: announced %v %v %v", when, a, u, j)
		}
		if n := count(t, h, `SELECT count(*) FROM jobs`); n != 0 {
			t.Fatalf("%s: %d jobs can be seen", when, n)
		}
		if state := h.GET(t, auctionPath(auction.ID, "/state")); field[string](t, state, "phase") != "confirming" {
			t.Fatalf("%s: the public sees %s", when, state.Body)
		}
	}
	for _, fail = range []bool{true, false} {
		done := make(chan error, 1)
		go func() { _, err := engine.CloseAuction(testCtx, auction.ID); done <- err }()
		<-inside
		quiet("while the close is in flight")
		held <- struct{}{}
		if err := <-done; (err != nil) != fail {
			t.Fatalf("closing: %v (meant to fail: %t)", err, fail)
		}
		if fail {
			quiet("after the close failed")
		}
	}
	if got := at(t, decoded(t, nextState(t, stream)), "type"); got != "closed" {
		t.Errorf("after the commit came %v", got)
	}
	deadline := time.Now().Add(eventWait)
	for len(userNotes()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if len(auctionNotes()) != 1 || len(userNotes()) != 1 || !strings.Contains(userNotes()[0], winner.ID.String()) {
		t.Errorf("after the commit: %v and %v", auctionNotes(), userNotes())
	}
}

// Bids, closes, cancellations by one and by two people, requests for a
// cancellation, suspensions of the bidders and new flags all run into each other
// on a handful of lots. PostgreSQL reports a deadlock by killing one side, and
// the API would answer 500: neither may happen, and every ledger adds up.
//
// It runs alone: it keeps the machine too busy for the tests that watch a clock.
func TestLifecycleOperationsDoNotDeadlock(t *testing.T) {
	const lots, bidders, rounds = 4, 8, 3
	h := testkit.NewApp(t, withPool(80))
	engine, _ := newEngine(h)
	managers := []*testkit.Client{}
	for range 2 {
		client, _ := staffClient(t, h, authz.RoleAuctionManager)
		managers = append(managers, client)
	}
	compliance, complianceUser := staffClient(t, h, authz.RoleCompliance)
	buyers := make([]buyer, bidders)
	for i := range buyers {
		user := h.ApprovedBidder(t)
		buyers[i] = buyer{User: user, client: h.SignIn(t, user)}
	}
	fine := func(what string, answer *testkit.Response) {
		if answer.Status >= http.StatusInternalServerError {
			t.Errorf("%s was answered %d: %s", what, answer.Status, answer.Body)
		}
	}
	for range rounds {
		auctions := make([]testkit.Auction, lots)
		for i := range auctions {
			auctions[i], _ = liveLot(t, h, testkit.AuctionOptions{EndsIn: 1200 * time.Millisecond, ExtensionWindowSeconds: 1, ExtensionSeconds: 1})
			for _, b := range buyers {
				h.AcceptTerms(t, b.User, auctions[i])
			}
		}
		stop := time.Now().Add(1500 * time.Millisecond)
		var wg sync.WaitGroup
		for i, b := range buyers {
			wg.Go(func() {
				for n := 0; time.Now().Before(stop); n++ {
					lot := auctions[(i+n)%lots]
					state := b.client.GET(t, auctionPath(lot.ID, "/state"))
					next := field[string](t, state, "min_next_bid", "amount")
					quote := b.client.POST(t, auctionPath(lot.ID, "/bid-quotes"), map[string]any{"amount": next})
					fine("a quote", quote)
					if quote.Status == http.StatusCreated {
						fine("a bid", b.client.POST(t, auctionPath(lot.ID, "/bids"), map[string]any{"quote_id": field[string](t, quote, "quote_id"), "amount": next},
							testkit.WithHeader("Idempotency-Key", newKey())))
					}
				}
			})
		}
		for i, manager := range managers {
			wg.Go(func() {
				for n := 0; time.Now().Before(stop); n++ {
					lot := auctions[(i+n)%2] // half of the lots are cancelled, the others closed
					answer := manager.POST(t, adminPath(lot.ID, "/cancel"), because("Called off in the middle of it."))
					fine("a request to cancel", answer)
					if answer.Status == http.StatusAccepted {
						time.Sleep(300 * time.Millisecond)
						fine("an approval", approveRequest(t, compliance, field[string](t, answer, "id")))
					}
					fine("a rank", manager.PUT(t, adminPath(lot.ID, "/featured"), with(because("In the middle of it."), "rank", n%9+1)))
				}
			})
		}
		// Pairs of accounts, a bidder and the seller of a lot he bids on among them,
		// are locked one after the other and let go, as their suspension by a
		// review does it.
		wg.Go(func() {
			for n := 0; time.Now().Before(stop); n++ {
				tx, err := h.Pool.Begin(testCtx)
				if err != nil {
					t.Error(err)
					return
				}
				pair := []uuid.UUID{buyers[n%bidders].ID, buyers[(n+3)%bidders].ID}
				if n%2 == 0 {
					pair[1] = auctions[n%lots].SellerID
				}
				slices.SortFunc(pair, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
				for _, id := range pair {
					if _, err := tx.Exec(testCtx, `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, id); err != nil {
						t.Errorf("locking an account: %v", err)
					}
				}
				time.Sleep(3 * time.Millisecond)
				if _, err := tx.Exec(testCtx, `INSERT INTO audit_log (actor_user_id, actor_kind, action, target_type, target_id, reason) VALUES ($1, 'staff', 'user.reviewed', 'user', 'x', 'Reviewed.')`, complianceUser.ID); err != nil {
					t.Errorf("recording a review: %v", err)
				}
				if err := tx.Commit(testCtx); err != nil {
					t.Error(err)
				}
			}
		})
		for range 3 {
			wg.Go(func() {
				for time.Now().Before(stop.Add(1500 * time.Millisecond)) {
					if _, err := engine.CloseDue(testCtx); err != nil {
						t.Errorf("closing: %v", err)
					}
					time.Sleep(2 * time.Millisecond)
				}
			})
		}
		wg.Wait()
		// The analysis of everything that was bid, while nothing else runs
		// slows nothing down; its own races are tested with the flags.
		for _, lot := range auctions {
			l := readLedger(t, h, lot.ID)
			if l.Status != "closed" && l.Status != "cancelled" {
				t.Errorf("a lot is still %s: %+v", l.Status, l)
			}
			if l.Bids != int64(l.BidCount) || l.Accepted != l.Bids || l.ConsumedQ != l.Bids || l.Outcomes != 1 ||
				l.Version != lot.Version+l.Bids+1 || l.Events != l.Bids+1 {
				t.Errorf("the ledger of a %s lot does not add up: %+v", l.Status, l)
			}
		}
	}
	// Give the statistics a moment to arrive, then ask PostgreSQL itself.
	time.Sleep(1100 * time.Millisecond)
	if n := count(t, h, `SELECT deadlocks FROM pg_stat_database WHERE datname = current_database()`); n != 0 {
		t.Errorf("PostgreSQL broke %d deadlocks", n)
	}
	t.Logf("%d bids were accepted on %d lots", count(t, h, `SELECT count(*) FROM bids`), lots*rounds)
}

// Neither the log of an API process nor what it answers when something is
// refused lets out a reserve, or who a bidder is.
func TestLogsKeepSecrets(t *testing.T) {
	t.Parallel()
	const reserve = int64(912_345_600)
	h := testkit.NewApp(t)
	auction, seller := liveLot(t, h, testkit.AuctionOptions{Reserve: reserve, EndsIn: 4 * time.Second, ExtensionWindowSeconds: 1, ExtensionSeconds: 1})
	alice, bilal := newBuyer(t, h, auction), newBuyer(t, h, auction)

	// A second process on the same database whose log the test can read.
	var log lockedBuffer
	logged, err := app.New(testCtx, h.Config, platform.WithLogger(slog.New(slog.NewJSONHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(logged.Handler())
	defer func() { logged.EndStreams(); server.Close(); _ = logged.Close() }()
	manager := h.Staff(t, authz.RoleAuctionManager)
	sessions := map[uuid.UUID]rawSession{}
	for _, user := range []testkit.User{alice.User, bilal.User, manager} {
		sessions[user.ID] = newRawSession(t, h, user)
	}
	send := func(user testkit.User, method, path string, body map[string]any, key string) map[string]any {
		t.Helper()
		var payload io.Reader
		if body != nil {
			encoded, _ := json.Marshal(body)
			payload = bytes.NewReader(encoded)
		}
		request, err := http.NewRequest(method, server.URL+path, payload)
		if err != nil {
			t.Fatal(err)
		}
		sessions[user.ID].sign(request)
		request.Header.Set("Content-Type", "application/json")
		if key != "" {
			request.Header.Set("Idempotency-Key", key)
		}
		answer, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = answer.Body.Close() }()
		var document map[string]any
		_ = json.NewDecoder(answer.Body).Decode(&document)
		return document
	}
	quotes, bids := auctionPath(auction.ID, "/bid-quotes"), auctionPath(auction.ID, "/bids")
	place := func(user testkit.User, minor int64) {
		quote := send(user, http.MethodPost, quotes, map[string]any{"amount": amount(minor)}, "")
		if got := send(user, http.MethodPost, bids, map[string]any{"quote_id": quote["quote_id"], "amount": amount(minor)}, newKey()); got["status"] != "accepted" {
			t.Fatalf("bid = %v", got)
		}
	}
	place(alice.User, openingMinor)
	place(bilal.User, openingMinor+incrementMinor)
	send(alice.User, http.MethodPost, bids, map[string]any{"quote_id": uuid.NewString(), "amount": amount(openingMinor)}, newKey())
	if got := send(manager, http.MethodGet, adminPath(auction.ID, ""), nil, ""); got["terms"] == nil {
		t.Fatalf("the console answered %v", got)
	}

	// Closing with a settlement that fails, and then without one: the reserve is
	// not met, so what the closer logs is about a lot that has one.
	waitUntil(t, h, readLedger(t, h, auction.ID).EndsAt)
	worker := bidding.New(logged.Deps())
	ctx, stop := context.WithCancel(testCtx)
	var wg sync.WaitGroup
	for _, loop := range worker.Background() {
		wg.Go(func() { _ = loop(ctx) })
	}
	deadline := time.Now().Add(eventWait)
	for readLedger(t, h, auction.ID).Status != "closed" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	stop()
	wg.Wait()

	written := log.String()
	if !strings.Contains(written, "/v1/auctions/{auction_id}/bids") {
		t.Fatalf("the log does not show the requests: the test is not looking at anything\n%s", written)
	}
	for what, mark := range map[string]string{
		"the reserve": "912345600", "the reserve as an amount": "9123456", "a bidder's email": alice.Email, "a bidder's name": bilal.DisplayName,
		"a bidder's phone": alice.Phone, "the seller's email": seller.Email, "a cookie": "alder_session",
	} {
		if mark != "" && strings.Contains(written, mark) {
			t.Errorf("the log contains %s (%q)", what, mark)
		}
	}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}
