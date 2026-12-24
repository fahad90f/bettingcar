package bidding_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/bidding"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// The lot most tests bid on: the kit's default opening price and the increment the
// market's ladder gives for it.
const (
	openingMinor   = int64(800_000_000) // PKR 8,000,000
	incrementMinor = int64(2_500_000)   // PKR 25,000
	currency       = "PKR"
	// termsVersion is the buyer terms version of config/market.json.
	termsVersion = "0.1-draft"
)

var testCtx = context.Background()

// amount renders minor units the way a client sends them.
func amount(minor int64) string { return money.Format(minor, currency) }

func auctionPath(id uuid.UUID, suffix string) string {
	return "/v1/auctions/" + id.String() + suffix
}

// liveLot inserts a published, live auction for a new verified seller.
func liveLot(t testing.TB, h *testkit.Harness, opts testkit.AuctionOptions) (testkit.Auction, testkit.User) {
	t.Helper()
	seller := h.VerifiedSeller(t)
	return h.PublishedAuction(t, h.Listing(t, seller, testkit.ListingOptions{}), opts), seller
}

// buyer is an approved bidder who has accepted the auction's terms, signed in.
type buyer struct {
	testkit.User
	client *testkit.Client
}

func newBuyer(t testing.TB, h *testkit.Harness, auction testkit.Auction) buyer {
	t.Helper()
	user := h.ApprovedBidder(t)
	h.AcceptTerms(t, user, auction)
	return buyer{User: user, client: h.SignIn(t, user)}
}

// quote asks for a review quote and returns its id, failing the test when the
// quote is refused.
func (b buyer) quote(t testing.TB, auction uuid.UUID, minor int64) string {
	t.Helper()
	answer := b.client.POST(t, auctionPath(auction, "/bid-quotes"), map[string]any{"amount": amount(minor)}).
		RequireStatus(t, http.StatusCreated)
	return field[string](t, answer, "quote_id")
}

// confirm submits the bid of a quote under an idempotency key.
func (b buyer) confirm(t testing.TB, auction uuid.UUID, quoteID string, minor int64, key string) *testkit.Response {
	t.Helper()
	return b.client.POST(t, auctionPath(auction, "/bids"),
		map[string]any{"quote_id": quoteID, "amount": amount(minor)},
		testkit.WithHeader("Idempotency-Key", key))
}

// bid quotes and confirms in one go, under a fresh key.
func (b buyer) bid(t testing.TB, auction uuid.UUID, minor int64) *testkit.Response {
	t.Helper()
	return b.confirm(t, auction, b.quote(t, auction, minor), minor, newKey())
}

// mustBid places a bid that has to be accepted.
func (b buyer) mustBid(t testing.TB, auction uuid.UUID, minor int64) *testkit.Response {
	t.Helper()
	return b.bid(t, auction, minor).RequireStatus(t, http.StatusCreated)
}

func newKey() string { return uuid.NewString() }

// object returns the JSON object of a response.
func object(t testing.TB, r *testkit.Response) map[string]any {
	t.Helper()
	document, ok := r.JSON.(map[string]any)
	if !ok {
		t.Fatalf("the %d response is not a JSON object\nbody: %s", r.Status, r.Body)
	}
	return document
}

// at walks a decoded JSON document: at(doc, "state", "version").
func at(t testing.TB, document any, path ...string) any {
	t.Helper()
	current := document
	for _, name := range path {
		next, ok := current.(map[string]any)
		if !ok {
			t.Fatalf("%s: not an object on the way to %q", strings.Join(path, "."), name)
		}
		current = next[name]
	}
	return current
}

// field reads one member of a response's JSON object as T. Numbers are
// json.Number; ask for int64 to have one converted.
func field[T any](t testing.TB, r *testkit.Response, path ...string) T {
	t.Helper()
	return as[T](t, at(t, object(t, r), path...), strings.Join(path, "."))
}

func as[T any](t testing.TB, value any, name string) T {
	t.Helper()
	var zero T
	if number, isNumber := value.(json.Number); isNumber {
		if _, wantsInt := any(zero).(int64); wantsInt {
			n, err := number.Int64()
			if err != nil {
				t.Fatalf("%s = %s is not an integer", name, number)
			}
			return any(n).(T)
		}
	}
	typed, ok := value.(T)
	if !ok {
		t.Fatalf("%s = %#v (%T), want a %T", name, value, value, zero)
	}
	return typed
}

// timeField reads a timestamp member.
func timeField(t testing.TB, r *testkit.Response, path ...string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339Nano, field[string](t, r, path...))
	if err != nil {
		t.Fatalf("%s is not a timestamp: %v", strings.Join(path, "."), err)
	}
	return parsed
}

// requireCode fails unless the response is the given problem.
func requireCode(t testing.TB, r *testkit.Response, status int, code string) *testkit.Response {
	t.Helper()
	if r.Status != status || r.Code() != code {
		t.Fatalf("answer = %d %q, want %d %q\nbody: %s", r.Status, r.Code(), status, code, r.Body)
	}
	return r
}

// count runs a query that returns one number.
func count(t testing.TB, h *testkit.Harness, sql string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := h.Pool.QueryRow(testCtx, sql, args...).Scan(&n); err != nil {
		t.Fatalf("counting with %q: %v", sql, err)
	}
	return n
}

// ledger is what the tables say about one auction.
type ledger struct {
	Status         string
	BidCount       int
	Version        int64
	EndsAt         time.Time
	ExtensionCount int
	CurrentBid     *int64
	Leader         *uuid.UUID

	Bids      int64
	Events    int64
	Accepted  int64
	Rejected  int64
	Outcomes  int64
	ConsumedQ int64
}

func readLedger(t testing.TB, h *testkit.Harness, auction uuid.UUID) ledger {
	t.Helper()
	var l ledger
	err := h.Pool.QueryRow(testCtx, `
		SELECT a.status, a.bid_count, a.version, a.ends_at, a.extension_count, a.current_bid_minor, a.leader_user_id,
		       (SELECT count(*) FROM bids b WHERE b.auction_id = a.id),
		       (SELECT count(*) FROM auction_events e WHERE e.auction_id = a.id),
		       (SELECT count(*) FROM bid_commands c WHERE c.auction_id = a.id AND c.status = 'accepted'),
		       (SELECT count(*) FROM bid_commands c WHERE c.auction_id = a.id AND c.status = 'rejected'),
		       (SELECT count(*) FROM auction_outcomes o WHERE o.auction_id = a.id),
		       (SELECT count(*) FROM bid_quotes q WHERE q.auction_id = a.id AND q.consumed_at IS NOT NULL)
		FROM auctions a WHERE a.id = $1`, auction).
		Scan(&l.Status, &l.BidCount, &l.Version, &l.EndsAt, &l.ExtensionCount, &l.CurrentBid, &l.Leader,
			&l.Bids, &l.Events, &l.Accepted, &l.Rejected, &l.Outcomes, &l.ConsumedQ)
	if err != nil {
		t.Fatalf("reading the ledger of auction %s: %v", auction, err)
	}
	return l
}

// settlementDouble stands in for the settlement domain, which is a skeleton in
// this package's tests: it records each call and, when told to, fails.
type settlementDouble struct {
	mu    sync.Mutex
	calls []uuid.UUID
	// seen is what the closing transaction had written when the opener ran.
	seen []string
	fail atomic.Bool
}

var errSettlementDown = errors.New("the settlement double was told to fail")

func (d *settlementDouble) OpenForSoldAuction(ctx context.Context, tx pgx.Tx, auctionID uuid.UUID, closedAt time.Time) error {
	if d.fail.Load() {
		return errSettlementDown
	}
	// The opener runs inside the closing transaction, after the outcome and the
	// close: it sees both, which nobody outside the transaction can yet.
	var status, result string
	err := tx.QueryRow(ctx, `
		SELECT a.status, o.result FROM auctions a JOIN auction_outcomes o ON o.auction_id = a.id WHERE a.id = $1`,
		auctionID).Scan(&status, &result)
	if err != nil {
		return fmt.Errorf("the settlement double could not see the outcome: %w", err)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, auctionID)
	d.seen = append(d.seen, status+"/"+result)
	return nil
}

func (d *settlementDouble) callsFor(auction uuid.UUID) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, id := range d.calls {
		if id == auction {
			n++
		}
	}
	return n
}

func (d *settlementDouble) total() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.calls)
}

// newEngine builds a bidding module of the test's own on the harness's
// dependencies, connected to a settlement double. The application the harness
// serves has its own module, connected to the settlement skeleton; this one is
// what the tests drive the closing worker with.
func newEngine(h *testkit.Harness) (*bidding.Module, *settlementDouble) {
	double := &settlementDouble{}
	module := bidding.New(h.Deps)
	module.SetSettlementOpener(double)
	return module, double
}

// waitUntil sleeps until the database clock has passed the given time.
func waitUntil(t testing.TB, h *testkit.Harness, deadline time.Time) {
	t.Helper()
	for {
		var now time.Time
		if err := h.Pool.QueryRow(testCtx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
			t.Fatalf("reading the database clock: %v", err)
		}
		if !now.Before(deadline) {
			return
		}
		time.Sleep(min(deadline.Sub(now)+time.Millisecond, 50*time.Millisecond))
	}
}

// jobsOf lists the payloads of the queued jobs of one kind.
func jobsOf(t testing.TB, h *testkit.Harness, kind string) []map[string]any {
	t.Helper()
	rows, err := h.Pool.Query(testCtx, `SELECT payload FROM jobs WHERE kind = $1 ORDER BY id`, kind)
	if err != nil {
		t.Fatalf("listing %s jobs: %v", kind, err)
	}
	payloads, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var raw []byte
		if err := row.Scan(&raw); err != nil {
			return nil, err
		}
		var payload map[string]any
		return payload, json.Unmarshal(raw, &payload)
	})
	if err != nil {
		t.Fatalf("listing %s jobs: %v", kind, err)
	}
	return payloads
}

// notices lists the queued notifications of one type for one user.
func notices(t testing.TB, h *testkit.Harness, user uuid.UUID, noticeType string) []map[string]any {
	t.Helper()
	var matching []map[string]any
	for _, payload := range jobsOf(t, h, "notification.dispatch") {
		if payload["user_id"] == user.String() && payload["type"] == noticeType {
			matching = append(matching, payload)
		}
	}
	return matching
}
