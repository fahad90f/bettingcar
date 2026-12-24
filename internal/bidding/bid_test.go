package bidding_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// Test 3 of the brief: increasing bids from alternating bidders; self-outbid
// refused; below-increment refused; first bid below opening refused; off-unit
// amount refused.
func TestAscendingBidsFromAlternatingBidders(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	alice, bilal := newBuyer(t, h, auction), newBuyer(t, h, auction)
	bids := auctionPath(auction.ID, "/bid-quotes")

	// Before the first bid the minimum is the opening bid.
	requireCode(t, alice.client.POST(t, bids, map[string]any{"amount": amount(openingMinor - 100)}),
		http.StatusConflict, "bid_too_low")
	// PKR 0.50 is not a whole bid unit.
	requireCode(t, alice.client.POST(t, bids, map[string]any{"amount": amount(openingMinor + 50)}),
		http.StatusUnprocessableEntity, "invalid_amount")
	if before := readLedger(t, h, auction.ID); before.Bids != 0 || before.Version != auction.Version {
		t.Fatalf("refused quotes changed the auction: %+v", before)
	}

	first := alice.mustBid(t, auction.ID, openingMinor)
	if got := field[string](t, first, "status"); got != "accepted" {
		t.Errorf("status = %q", got)
	}
	if seq, alias := field[int64](t, first, "bid", "seq"), field[string](t, first, "bid", "alias"); seq != 1 || alias != "Bidder 1" {
		t.Errorf("first bid = seq %d as %q, want seq 1 as Bidder 1", seq, alias)
	}
	if got := field[string](t, first, "state", "current_bid", "amount"); got != amount(openingMinor) {
		t.Errorf("current bid = %s, want %s", got, amount(openingMinor))
	}
	if got := field[string](t, first, "state", "min_next_bid", "amount"); got != amount(openingMinor+incrementMinor) {
		t.Errorf("next minimum = %s, want %s", got, amount(openingMinor+incrementMinor))
	}
	if got := field[int64](t, first, "state", "version"); got != auction.Version+1 {
		t.Errorf("version = %d, want %d", got, auction.Version+1)
	}
	if field[bool](t, first, "extended") || !timeField(t, first, "previous_ends_at").Equal(auction.EndsAt) {
		t.Errorf("a bid a day before the deadline must not extend it\nbody: %s", first.Body)
	}

	// The leader cannot outbid themselves, by any amount.
	requireCode(t, alice.client.POST(t, bids, map[string]any{"amount": amount(openingMinor + incrementMinor)}),
		http.StatusConflict, "already_leading")

	// Somebody else must add at least the increment.
	short := bilal.client.POST(t, bids, map[string]any{"amount": amount(openingMinor + incrementMinor - 100)})
	requireCode(t, short, http.StatusConflict, "bid_too_low")
	if got := field[string](t, short, "min_next_bid", "amount"); got != amount(openingMinor+incrementMinor) {
		t.Errorf("the rejection names %s as the minimum, want %s", got, amount(openingMinor+incrementMinor))
	}
	requireCode(t, bilal.client.POST(t, bids, map[string]any{"amount": amount(openingMinor)}),
		http.StatusConflict, "bid_too_low")
	requireCode(t, bilal.client.POST(t, bids, map[string]any{"amount": amount(openingMinor + incrementMinor + 1)}),
		http.StatusUnprocessableEntity, "invalid_amount")

	// Six more bids, the two taking turns, each exactly the minimum.
	price := openingMinor
	turn := []buyer{bilal, alice}
	for i := range 6 {
		price += incrementMinor
		accepted := turn[i%2].mustBid(t, auction.ID, price)
		wantAlias := []string{"Bidder 2", "Bidder 1"}[i%2]
		if seq, alias := field[int64](t, accepted, "bid", "seq"), field[string](t, accepted, "bid", "alias"); seq != int64(i+2) || alias != wantAlias {
			t.Fatalf("bid %d = seq %d as %q, want seq %d as %s", i+2, seq, alias, i+2, wantAlias)
		}
		if got := field[string](t, accepted, "state", "leader_alias"); got != wantAlias {
			t.Fatalf("leader after bid %d = %q, want %s", i+2, got, wantAlias)
		}
		// The bidder who has just been accepted leads, and may not bid again.
		requireCode(t, turn[i%2].client.POST(t, bids, map[string]any{"amount": amount(price + incrementMinor)}),
			http.StatusConflict, "already_leading")
	}

	after := readLedger(t, h, auction.ID)
	if after.Bids != 7 || after.BidCount != 7 || after.Version != auction.Version+7 || after.Events != 7 || after.Accepted != 7 {
		t.Fatalf("ledger = %+v, want seven bids, seven versions, seven events and seven accepted commands", after)
	}
	if after.CurrentBid == nil || *after.CurrentBid != price || after.Leader == nil || *after.Leader != alice.ID {
		t.Fatalf("leader = %v at %v, want %s at %d", after.Leader, after.CurrentBid, alice.ID, price)
	}
	if !after.EndsAt.Equal(auction.EndsAt) || after.ExtensionCount != 0 {
		t.Fatalf("the deadline moved without a bid in the extension window: %+v", after)
	}
	// Quotes were refused, so none was stored and nothing was rejected under a key.
	if after.Rejected != 0 || after.ConsumedQ != 7 {
		t.Fatalf("commands and quotes = %+v, want no stored rejection and seven used quotes", after)
	}

	// The public history is the ledger, newest first, by alias.
	history := h.GET(t, auctionPath(auction.ID, "/bids")).RequireStatus(t, http.StatusOK)
	items := field[[]any](t, history, "items")
	if len(items) != 7 || field[int64](t, history, "page", "total") != 7 {
		t.Fatalf("history has %d items\nbody: %s", len(items), history.Body)
	}
	wantSeq := int64(7)
	for _, item := range items {
		if got := as[int64](t, at(t, item, "seq"), "seq"); got != wantSeq {
			t.Fatalf("history seq = %d, want %d: it must run without gaps, newest first", got, wantSeq)
		}
		wantSeq--
	}
	if history.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("the bid history may be cached: Cache-Control %q", history.Header.Get("Cache-Control"))
	}

	// The public state says the same as the last accepted bid.
	state := h.GET(t, auctionPath(auction.ID, "/state")).RequireStatus(t, http.StatusOK)
	if field[int64](t, state, "bid_count") != 7 || field[string](t, state, "current_bid", "amount") != amount(price) ||
		field[string](t, state, "phase") != "live" || field[string](t, state, "leader_alias") != "Bidder 1" {
		t.Errorf("state = %s", state.Body)
	}
	if state.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("the live state may be cached: Cache-Control %q", state.Header.Get("Cache-Control"))
	}
}

// A confirmation is checked against the quote the buyer reviewed: another amount,
// another auction, somebody else's quote, a used quote and an unknown quote are
// all refused, stored under their key, and change nothing.
func TestConfirmationMustMatchTheQuote(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	other, _ := liveLot(t, h, testkit.AuctionOptions{})
	alice, bilal := newBuyer(t, h, auction), newBuyer(t, h, auction)
	h.AcceptTerms(t, alice.User, other)

	quoteID := alice.quote(t, auction.ID, openingMinor)

	// The amount of the quote, repeated: a different amount is a wrong pairing.
	requireCode(t, alice.confirm(t, auction.ID, quoteID, openingMinor+incrementMinor, newKey()),
		http.StatusUnprocessableEntity, "quote_mismatch")
	// The quote belongs to one auction.
	requireCode(t, alice.confirm(t, other.ID, quoteID, openingMinor, newKey()),
		http.StatusUnprocessableEntity, "quote_mismatch")
	// And to one buyer.
	requireCode(t, bilal.confirm(t, auction.ID, quoteID, openingMinor, newKey()),
		http.StatusUnprocessableEntity, "quote_mismatch")
	// A quote nobody issued.
	requireCode(t, alice.confirm(t, auction.ID, newKey(), openingMinor, newKey()),
		http.StatusUnprocessableEntity, "quote_mismatch")

	before := readLedger(t, h, auction.ID)
	if before.Bids != 0 || before.Version != auction.Version || before.Events != 0 || before.Rejected != 3 {
		t.Fatalf("after four refused confirmations: %+v, want no bid, no new version and three stored rejections on this lot", before)
	}

	// The quote itself is still good for its one use.
	alice.confirm(t, auction.ID, quoteID, openingMinor, newKey()).RequireStatus(t, http.StatusCreated)
	// Used once, it cannot be used again under another key, by anyone.
	requireCode(t, alice.confirm(t, auction.ID, quoteID, openingMinor, newKey()),
		http.StatusConflict, "already_leading")
	requireCode(t, bilal.confirm(t, auction.ID, quoteID, openingMinor, newKey()),
		http.StatusUnprocessableEntity, "quote_mismatch")

	// A second lot for the same buyer needs its own quote.
	alice.mustBid(t, other.ID, openingMinor)
	if got := readLedger(t, h, other.ID); got.Bids != 1 {
		t.Fatalf("the other lot has %d bids, want 1", got.Bids)
	}
}

// A quote is good for a short time and for one version of the auction. A stale
// or expired quote is refused with the new minimum, so that the interface can
// explain and ask again; the server never resubmits anything by itself.
func TestStaleAndExpiredQuotes(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	alice, bilal, chand := newBuyer(t, h, auction), newBuyer(t, h, auction), newBuyer(t, h, auction)

	// Two buyers review the same minimum; the first to confirm takes it.
	aliceQuote := alice.quote(t, auction.ID, openingMinor)
	bilalQuote := bilal.quote(t, auction.ID, openingMinor)
	alice.confirm(t, auction.ID, aliceQuote, openingMinor, newKey()).RequireStatus(t, http.StatusCreated)

	stale := requireCode(t, bilal.confirm(t, auction.ID, bilalQuote, openingMinor, newKey()), http.StatusConflict, "quote_stale")
	if got := field[string](t, stale, "min_next_bid", "amount"); got != amount(openingMinor+incrementMinor) {
		t.Errorf("the stale rejection names %s as the minimum, want %s", got, amount(openingMinor+incrementMinor))
	}
	if got := field[int64](t, stale, "state", "version"); got != auction.Version+1 {
		t.Errorf("the stale rejection carries version %d, want the current %d", got, auction.Version+1)
	}
	if got := field[string](t, stale, "state", "current_bid", "amount"); got != amount(openingMinor) {
		t.Errorf("the stale rejection carries current bid %s", got)
	}
	// Nothing was placed for Bilal: one bid, and the next one needs a new quote.
	if l := readLedger(t, h, auction.ID); l.Bids != 1 || l.Version != auction.Version+1 {
		t.Fatalf("ledger after a stale confirmation = %+v", l)
	}

	// A quote that has run out of time, even though nothing else changed.
	expiring := chand.quote(t, auction.ID, openingMinor+incrementMinor)
	if _, err := h.Pool.Exec(testCtx, `UPDATE bid_quotes SET expires_at = clock_timestamp() - interval '1 second' WHERE id = $1`, expiring); err != nil {
		t.Fatal(err)
	}
	expired := requireCode(t, chand.confirm(t, auction.ID, expiring, openingMinor+incrementMinor, newKey()), http.StatusConflict, "quote_expired")
	if got := field[string](t, expired, "min_next_bid", "amount"); got != amount(openingMinor+incrementMinor) {
		t.Errorf("the expired rejection names %s as the minimum", got)
	}
	if l := readLedger(t, h, auction.ID); l.Bids != 1 || l.Version != auction.Version+1 || !l.EndsAt.Equal(auction.EndsAt) {
		t.Fatalf("ledger after an expired confirmation = %+v", l)
	}

	// A fresh quote, reviewed again, goes through.
	chand.mustBid(t, auction.ID, openingMinor+incrementMinor)
}

// A borrowed session must not be able to commit its owner to an expensive car: from
// the configured amount on, the costs are prepared only for somebody who has proved
// who they are recently, and without the costs there is nothing to confirm.
func TestHighBidsNeedARecentVerification(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	high := h.Market.Bidding.HighBid
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	alice := newBuyer(t, h, auction)
	path := auctionPath(auction.ID, "/bid-quotes")
	verified := func(ago time.Duration) {
		t.Helper()
		if _, err := h.Pool.Exec(testCtx, `UPDATE sessions SET reauthenticated_at = now() - $2 * interval '1 second' WHERE user_id = $1`,
			alice.ID, int(ago.Seconds())); err != nil {
			t.Fatal(err)
		}
	}

	verified(high.VerifiedWithin() + time.Minute)
	below := high.FromMinor - h.Market.Bidding.BidUnitMinor
	alice.quote(t, auction.ID, below)
	requireCode(t, alice.client.POST(t, path, map[string]any{"amount": amount(high.FromMinor)}),
		http.StatusForbidden, "reauth_required")
	if n := count(t, h, `SELECT count(*) FROM bid_quotes WHERE user_id = $1 AND amount_minor >= $2`, alice.ID, high.FromMinor); n != 0 {
		t.Fatalf("%d quotes stored for a bid that needs a verification first", n)
	}
	// A quote for less does not carry a higher bid either.
	requireCode(t, alice.confirm(t, auction.ID, alice.quote(t, auction.ID, below), high.FromMinor, newKey()),
		http.StatusUnprocessableEntity, "quote_mismatch")

	verified(high.VerifiedWithin() - time.Minute)
	alice.mustBid(t, auction.ID, high.FromMinor)
}

func TestQuoteIsBoundToWhatTheBuyerReviewed(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	alice := newBuyer(t, h, auction)

	price := openingMinor + 3*incrementMinor // PKR 8,075,000
	answer := alice.client.POST(t, auctionPath(auction.ID, "/bid-quotes"), map[string]any{"amount": "8075000"}).
		RequireStatus(t, http.StatusCreated)
	// The sample schedule charges the buyer 1% and no tax.
	fee := price / 100
	want := map[string]string{"amount": amount(price), "buyer_fee": amount(fee), "taxes": amount(0), "total": amount(price + fee)}
	for name, value := range want {
		if got := field[string](t, answer, name, "amount"); got != value {
			t.Errorf("%s = %s, want %s", name, got, value)
		}
	}
	if got := field[int64](t, answer, "auction_version"); got != auction.Version {
		t.Errorf("auction_version = %d, want %d", got, auction.Version)
	}
	if got := field[string](t, answer, "min_required", "amount"); got != amount(openingMinor) {
		t.Errorf("min_required = %s, want the opening bid", got)
	}
	if got := field[string](t, answer, "terms", "version"); got != termsVersion {
		t.Errorf("terms version = %q", got)
	}
	if got := field[string](t, answer, "lot", "auction_id"); got != auction.ID.String() {
		t.Errorf("lot = %q", got)
	}
	issued, expires := timeField(t, answer, "issued_at"), timeField(t, answer, "expires_at")
	if ttl := expires.Sub(issued); ttl != h.Market.Bidding.QuoteTTL() {
		t.Errorf("the quote is good for %s, want %s", ttl, h.Market.Bidding.QuoteTTL())
	}
	lines := field[[]any](t, answer, "lines")
	if len(lines) != 2 || at(t, lines[0], "code") != "hammer" || at(t, lines[1], "code") != "buyer_fee" {
		t.Errorf("lines = %v", lines)
	}

	// What was stored is what was shown, bound to the user, the lot, the fee
	// schedule, the terms and the auction version.
	var (
		amountMinor, feeMinor, totalMinor, version int64
		stored                                     time.Time
	)
	err := h.Pool.QueryRow(testCtx, `
		SELECT amount_minor, buyer_fee_minor, total_minor, auction_version, expires_at
		FROM bid_quotes
		WHERE id = $1 AND user_id = $2 AND auction_id = $3 AND fee_schedule_id = $4 AND terms_version_id = $5 AND consumed_at IS NULL`,
		field[string](t, answer, "quote_id"), alice.ID, auction.ID, auction.FeeScheduleID, auction.TermsVersionID).
		Scan(&amountMinor, &feeMinor, &totalMinor, &version, &stored)
	if err != nil {
		t.Fatalf("the stored quote is not bound to the user, lot, schedule and terms: %v", err)
	}
	if amountMinor != price || feeMinor != fee || totalMinor != price+fee || version != auction.Version || !stored.Equal(expires) {
		t.Errorf("stored quote = %d + %d = %d at version %d until %s", amountMinor, feeMinor, totalMinor, version, stored)
	}

	// Asking for a quote places nothing.
	if l := readLedger(t, h, auction.ID); l.Bids != 0 || l.Version != auction.Version {
		t.Fatalf("a quote changed the auction: %+v", l)
	}

	// Malformed amounts never reach a decision.
	for _, bad := range []any{"", "abc", "-5", "8,075,000", "8075000.123", "0", 8075000, nil} {
		refused := alice.client.POST(t, auctionPath(auction.ID, "/bid-quotes"), map[string]any{"amount": bad})
		if refused.Status != http.StatusBadRequest {
			t.Errorf("amount %#v answered %d %s, want 400", bad, refused.Status, refused.Code())
		}
	}
	requireCode(t, alice.client.POST(t, auctionPath(auction.ID, "/bid-quotes"), map[string]any{"amount": "8075000", "proxy_max": "9000000"}),
		http.StatusBadRequest, "validation_failed")
}
