package auctions_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// world is the application on a database of the test's own.
type world struct {
	*testkit.Harness
	ctx context.Context

	// bidders place the bids of the fixtures, taking turns.
	bidders []testkit.User
}

func newWorld(t *testing.T, opts ...testkit.Option) *world {
	t.Helper()
	h := testkit.NewApp(t, opts...)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	return &world{Harness: h, ctx: ctx}
}

// exec runs one statement of test set-up. The schema's constraints and triggers
// apply: a fixture the database refuses fails the test with its message.
func (w *world) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := w.Pool.Exec(w.ctx, sql, args...); err != nil {
		t.Fatalf("set-up: %v\n%s", err, sql)
	}
}

// scalar reads one value.
func scalar[T any](t *testing.T, w *world, sql string, args ...any) T {
	t.Helper()
	var value T
	if err := w.Pool.QueryRow(w.ctx, sql, args...).Scan(&value); err != nil {
		t.Fatalf("query: %v\n%s", err, sql)
	}
	return value
}

// rupees converts whole rupees to minor units (paisa).
func rupees(n int64) int64 { return n * 100 }

// spec describes a lot to build. The zero value is the kit's 2022 Honda Civic RS
// in Lahore, open for bidding for a day at PKR 8,000,000 without a reserve.
type spec struct {
	Make, Model, Trim string
	Year              int
	Mileage           int
	City              string
	Body              string // sedan when empty
	Fuel              string // petrol when empty
	Transmission      string // cvt when empty
	NoViewing         bool

	Opening  int64 // minor units
	Reserve  int64 // minor units; zero is no reserve
	StartsIn time.Duration
	EndsIn   time.Duration
	// Bids are placed in order by alternating bidders. For a lot whose deadline
	// has passed they are dated inside its bidding window.
	Bids []int64
	// Close closes a lot whose deadline has passed; Cancel cancels one that has
	// not started.
	Close, Cancel bool
	// Draft leaves the auction unpublished.
	Draft bool
	// Featured is the lot's rank in the featured selection, when positive.
	Featured int
}

// lot is a built lot.
type lot struct {
	Listing testkit.Listing
	Auction testkit.Auction
	Seller  testkit.User
}

// ended is the timing of a lot whose deadline passed a minute ago.
func ended(s spec) spec {
	s.StartsIn, s.EndsIn = -2*time.Hour, -time.Minute
	return s
}

// lot builds one lot for the seller.
func (w *world) lot(t *testing.T, seller testkit.User, s spec) lot {
	t.Helper()
	listing := w.Listing(t, seller, testkit.ListingOptions{
		Make: s.Make, Model: s.Model, Trim: s.Trim, ModelYear: s.Year, MileageKM: s.Mileage, PickupCity: s.City,
	})
	// What the kit's listing options do not cover is set while the listing can
	// still change: publication freezes it.
	w.exec(t, `
		UPDATE listings
		SET body_type = coalesce(nullif($2, ''), body_type),
		    fuel_type = coalesce(nullif($3, ''), fuel_type),
		    transmission = coalesce(nullif($4, ''), transmission),
		    viewing_available = NOT $5
		WHERE id = $1`, listing.ID, s.Body, s.Fuel, s.Transmission, s.NoViewing)

	options := testkit.AuctionOptions{Opening: s.Opening, Reserve: s.Reserve, StartsIn: s.StartsIn, EndsIn: s.EndsIn}
	if s.Draft {
		return lot{Listing: listing, Seller: seller, Auction: w.DraftAuction(t, listing, options)}
	}
	auction := w.PublishedAuction(t, listing, options)
	if s.Featured > 0 {
		w.exec(t, `UPDATE auctions SET featured_rank = $2 WHERE id = $1`, auction.ID, s.Featured)
	}
	for i, amount := range s.Bids {
		for len(w.bidders) < 2 {
			w.bidders = append(w.bidders, w.ApprovedBidder(t))
		}
		bidder := w.bidders[i%2]
		w.AcceptTerms(t, bidder, auction)
		if s.EndsIn < 0 {
			at := auction.StartsAt.Add(time.Duration(i+1) * 10 * time.Minute)
			w.PlaceBidSQLAt(t, auction, bidder, amount, at)
		} else {
			w.PlaceBidSQL(t, auction, bidder, amount)
		}
	}
	switch {
	case s.Close:
		w.CloseAuctionSQL(t, auction)
	case s.Cancel:
		w.cancelScheduled(t, auction)
	}
	return lot{Listing: listing, Seller: seller, Auction: w.LoadAuction(t, auction.ID)}
}

// cancelScheduled cancels a published auction that has not opened, which one
// member of staff may do alone.
func (w *world) cancelScheduled(t *testing.T, auction testkit.Auction) {
	t.Helper()
	err := pg.InTx(w.ctx, w.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(w.ctx, `
			INSERT INTO auction_outcomes (auction_id, result, decided_by) VALUES ($1, 'cancelled', 'staff')`,
			auction.ID); err != nil {
			return err
		}
		_, err := tx.Exec(w.ctx, `
			UPDATE auctions SET status = 'cancelled', cancelled_at = clock_timestamp(),
			                    cancel_reason = 'Fixture: withdrawn by the seller.', version = version + 1
			WHERE id = $1`, auction.ID)
		return err
	})
	if err != nil {
		t.Fatalf("cancelling the scheduled auction: %v", err)
	}
}

// ---------------------------------------------------------------------------
// Reading responses
// ---------------------------------------------------------------------------

// object returns the body of a JSON response as an object.
func object(t *testing.T, r *testkit.Response) map[string]any {
	t.Helper()
	document, ok := r.JSON.(map[string]any)
	if !ok {
		t.Fatalf("the %d response is not a JSON object: %s", r.Status, r.Body)
	}
	return document
}

// items returns the "items" of a collection response.
func items(t *testing.T, r *testkit.Response) []map[string]any {
	t.Helper()
	return objects(t, object(t, r)["items"])
}

func objects(t *testing.T, value any) []map[string]any {
	t.Helper()
	list, ok := value.([]any)
	if !ok {
		t.Fatalf("not a list: %v", value)
	}
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		entry, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("not an object: %v", item)
		}
		out = append(out, entry)
	}
	return out
}

// number reads a JSON number.
func number(t *testing.T, value any) int {
	t.Helper()
	n, ok := value.(json.Number)
	if !ok {
		t.Fatalf("not a number: %v (%T)", value, value)
	}
	i, err := n.Int64()
	if err != nil {
		t.Fatalf("not an integer: %v", value)
	}
	return int(i)
}

// lotNumbers returns the lot numbers of the cards of a response, in order.
func lotNumbers(t *testing.T, r *testkit.Response) []int {
	t.Helper()
	return numbersOf(t, items(t, r))
}

func numbersOf(t *testing.T, cards []map[string]any) []int {
	t.Helper()
	out := make([]int, 0, len(cards))
	for _, card := range cards {
		out = append(out, number(t, card["lot_number"]))
	}
	return out
}

// total returns page.total of a collection response.
func total(t *testing.T, r *testkit.Response) int {
	t.Helper()
	page, ok := object(t, r)["page"].(map[string]any)
	if !ok {
		t.Fatalf("the response has no page: %s", r.Body)
	}
	return number(t, page["total"])
}

// numbers returns the lot numbers of lots, in order.
func numbers(lots ...lot) []int {
	out := make([]int, 0, len(lots))
	for _, l := range lots {
		out = append(out, l.Auction.LotNumber)
	}
	return out
}

func sorted(values []int) []int {
	out := slices.Clone(values)
	slices.Sort(out)
	return out
}

// fieldCodes returns "field:code" for every field error of a validation problem.
func fieldCodes(t *testing.T, r *testkit.Response) []string {
	t.Helper()
	list, _ := object(t, r)["errors"].([]any)
	var out []string
	for _, entry := range objects(t, list) {
		out = append(out, fmt.Sprintf("%v:%v", entry["field"], entry["code"]))
	}
	return out
}

// requireInvalid asserts a 400 validation problem that names the field.
func requireInvalid(t *testing.T, r *testkit.Response, field string) {
	t.Helper()
	if r.Status != http.StatusBadRequest || r.Code() != "validation_failed" {
		t.Errorf("status %d code %q, want 400 validation_failed for %s\nbody: %s", r.Status, r.Code(), field, r.Body)
		return
	}
	for _, entry := range fieldCodes(t, r) {
		if name, _, _ := strings.Cut(entry, ":"); name == field {
			return
		}
	}
	t.Errorf("the validation problem names %v, want an error for %q", fieldCodes(t, r), field)
}

// requireProblem asserts a problem response with the status and code.
func requireProblem(t *testing.T, r *testkit.Response, status int, code string) {
	t.Helper()
	if r.Status != status || r.Code() != code {
		t.Errorf("status %d code %q, want %d %s\nbody: %s", r.Status, r.Code(), status, code, r.Body)
	}
}

// requireNoStore asserts that a response may not be cached.
func requireNoStore(t *testing.T, what string, r *testkit.Response) {
	t.Helper()
	if got := r.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("%s: Cache-Control = %q, want no-store", what, got)
	}
}

// query builds a query string from pairs.
func query(pairs ...string) string {
	values := url.Values{}
	for i := 0; i+1 < len(pairs); i += 2 {
		values.Add(pairs[i], pairs[i+1])
	}
	return "?" + values.Encode()
}

// ---------------------------------------------------------------------------
// Notifications
// ---------------------------------------------------------------------------

// notices returns the notifications of a type that have been enqueued, in order.
// The notifications domain delivers them; what this domain owes is the job.
func (w *world) notices(t *testing.T, kind notify.Type) []notify.Notice {
	t.Helper()
	rows, err := w.Pool.Query(w.ctx, `
		SELECT payload FROM jobs WHERE kind = $1 AND payload->>'type' = $2 ORDER BY id`, notify.JobKind, string(kind))
	if err != nil {
		t.Fatalf("reading the notification jobs: %v", err)
	}
	payloads, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
	if err != nil {
		t.Fatalf("reading the notification jobs: %v", err)
	}
	out := make([]notify.Notice, 0, len(payloads))
	for _, payload := range payloads {
		notice, err := notify.Decode(payload)
		if err != nil {
			t.Fatalf("an enqueued notice does not decode: %v\n%s", err, payload)
		}
		out = append(out, notice)
	}
	return out
}

// noticesFor returns the enqueued notices of a type addressed to one user.
func (w *world) noticesFor(t *testing.T, kind notify.Type, user uuid.UUID) []notify.Notice {
	t.Helper()
	var out []notify.Notice
	for _, notice := range w.notices(t, kind) {
		if notice.UserID == user {
			out = append(out, notice)
		}
	}
	return out
}
