package bidding_test

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/bidding"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
	"github.com/fahad90f/bettingcar/internal/settlement"
)

// The bidding engine as internal/app wires it: closing with the real settlement
// domain. The tests that need a sale with everything that follows from it use
// this one instead of the double.
func newEngineWithSettlement(h *testkit.Harness) *bidding.Module {
	module := bidding.New(h.Deps)
	module.SetSettlementOpener(settlement.New(h.Deps))
	return module
}

// Every standing a bidder can have, in one list: leading, outbid, won, lost,
// closed_unsold and cancelled, open auctions first by deadline, then the ended
// ones by how recently they ended.
func TestMyBidsShowEveryStanding(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	engine := newEngineWithSettlement(h)
	alice := buyer{User: h.ApprovedBidder(t)}
	alice.client = h.SignIn(t, alice.User)
	rival := h.ApprovedBidder(t)

	// Lots that ended: Alice won one, lost one, and offered less than the
	// reserve of a third. They are closed one after another.
	ended := func(reserve int64, aliceMinor, rivalMinor int64) testkit.Auction {
		lot, _ := overdueLot(t, h, reserve)
		h.AcceptTerms(t, alice.User, lot)
		h.AcceptTerms(t, rival, lot)
		if rivalMinor > 0 && rivalMinor < aliceMinor {
			h.PlaceBidSQLAt(t, lot, rival, rivalMinor, lot.EndsAt.Add(-50*time.Minute))
		}
		h.PlaceBidSQLAt(t, lot, alice.User, aliceMinor, lot.EndsAt.Add(-40*time.Minute))
		if rivalMinor > aliceMinor {
			h.PlaceBidSQLAt(t, lot, rival, rivalMinor, lot.EndsAt.Add(-30*time.Minute))
		}
		if closed, err := engine.CloseAuction(testCtx, lot.ID); err != nil || !closed {
			t.Fatalf("closing: closed=%t err=%v", closed, err)
		}
		return lot
	}
	won := ended(0, openingMinor+incrementMinor, openingMinor)
	lost := ended(0, openingMinor, openingMinor+incrementMinor)
	unsold := ended(openingMinor+10*incrementMinor, openingMinor, 0)

	// Open lots: one she leads, one where she was outbid, and one whose deadline
	// has passed while its close is still outstanding.
	leading, _ := liveLot(t, h, testkit.AuctionOptions{EndsIn: 20 * time.Hour})
	outbid, _ := liveLot(t, h, testkit.AuctionOptions{EndsIn: 10 * time.Hour})
	cancelled, _ := liveLot(t, h, testkit.AuctionOptions{})
	confirming, _ := overdueLot(t, h, 0)
	h.AcceptTerms(t, alice.User, leading)
	h.AcceptTerms(t, rival, leading)
	h.PlaceBidSQLAt(t, confirming, alice.User, openingMinor, confirming.EndsAt.Add(-10*time.Minute))
	alice.mustBid(t, leading.ID, openingMinor)
	alice.mustBid(t, outbid.ID, openingMinor)
	h.PlaceBidSQL(t, outbid, rival, openingMinor+incrementMinor)
	alice.mustBid(t, outbid.ID, openingMinor+2*incrementMinor)
	h.PlaceBidSQL(t, outbid, rival, openingMinor+3*incrementMinor)
	alice.mustBid(t, cancelled.ID, openingMinor)
	cancelLive(t, h, cancelled.ID, "The car was damaged this morning and cannot be sold.").RequireStatus(t, http.StatusOK)

	// A lot Alice only watches is no part of her bids.
	watched, _ := liveLot(t, h, testkit.AuctionOptions{})
	if _, err := h.Pool.Exec(testCtx, `INSERT INTO watchlist (user_id, auction_id) VALUES ($1, $2)`, alice.ID, watched.ID); err != nil {
		t.Fatal(err)
	}

	type entry struct {
		auction  testkit.Auction
		standing string
		highest  int64
		bids     int64
	}
	active := []entry{
		{confirming, "leading", openingMinor, 1},
		{outbid, "outbid", openingMinor + 2*incrementMinor, 2},
		{leading, "leading", openingMinor, 1},
	}
	past := []entry{
		{cancelled, "cancelled", openingMinor, 1},
		{unsold, "closed_unsold", openingMinor, 1},
		{lost, "lost", openingMinor, 1},
		{won, "won", openingMinor + incrementMinor, 1},
	}
	var settlementID string
	if err := h.Pool.QueryRow(testCtx, `SELECT id FROM settlements WHERE auction_id = $1`, won.ID).Scan(&settlementID); err != nil {
		t.Fatalf("the sale opened no settlement: %v", err)
	}

	list := func(query string, want []entry, total int) {
		t.Helper()
		answer := alice.client.GET(t, "/v1/me/bids"+query).RequireStatus(t, http.StatusOK)
		if answer.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: the caller's bids may be cached", query)
		}
		items := field[[]any](t, answer, "items")
		if len(items) != len(want) || field[int64](t, answer, "page", "total") != int64(total) {
			t.Fatalf("%q lists %d of %d auctions, want %d of %d\nbody: %s", query, len(items),
				field[int64](t, answer, "page", "total"), len(want), total, answer.Body)
		}
		for i, item := range items {
			w := want[i]
			if got := at(t, item, "lot", "auction_id"); got != w.auction.ID.String() {
				t.Fatalf("%q entry %d is lot %v, want %s (%s)", query, i, got, w.auction.ID, w.standing)
			}
			if got := at(t, item, "standing"); got != w.standing {
				t.Errorf("%q entry %d: standing = %v, want %s", query, i, got, w.standing)
			}
			if got := at(t, item, "my_highest_bid", "amount"); got != amount(w.highest) {
				t.Errorf("%s: my_highest_bid = %v, want %s", w.standing, got, amount(w.highest))
			}
			if got := as[int64](t, at(t, item, "my_bid_count"), "my_bid_count"); got != w.bids {
				t.Errorf("%s: my_bid_count = %d, want %d", w.standing, got, w.bids)
			}
			// Only a win has a settlement to go to.
			var wantSettlement any
			if w.standing == "won" {
				wantSettlement = settlementID
			}
			if got := at(t, item, "settlement_id"); got != wantSettlement {
				t.Errorf("%s: settlement_id = %v, want %v", w.standing, got, wantSettlement)
			}
		}
		for _, mark := range []string{rival.ID.String(), rival.Email, rival.DisplayName} {
			if bytes.Contains(answer.Body, []byte(mark)) {
				t.Errorf("%q names the rival: %s", query, mark)
			}
		}
	}
	everything := append(append([]entry{}, active...), past...)
	list("", everything, 7)
	list("?filter=active", active, 3)
	list("?filter=past", past, 4)
	list("?page_size=3", everything[:3], 7)
	list("?page_size=3&page=2", everything[3:6], 7)
	list("?page_size=3&page=3", everything[6:], 7)
	list("?page_size=3&page=4", nil, 7)
	for _, bad := range []string{"?filter=all", "?page=0", "?page_size=0", "?page_size=61", "?page=x"} {
		requireCode(t, alice.client.GET(t, "/v1/me/bids"+bad), http.StatusBadRequest, "validation_failed")
	}

	// The lot that waits for its close is confirming: nobody is told they won.
	first := field[[]any](t, alice.client.GET(t, "/v1/me/bids?filter=active"), "items")[0]
	if got := at(t, first, "lot", "phase"); got != "confirming" {
		t.Errorf("the overdue lot is shown as %v, want confirming", got)
	}

	// The account home counts what those lists hold.
	overview := alice.client.GET(t, "/v1/me/overview").RequireStatus(t, http.StatusOK)
	for name, want := range map[string]int64{
		"active_bids": 3, "leading": 2, "outbid": 1, "wins_awaiting_payment": 1, "watchlist": 1, "unread_notifications": 0,
	} {
		if got := field[int64](t, overview, name); got != want {
			t.Errorf("overview %s = %d, want %d", name, got, want)
		}
	}
	h.RunJobs(t)
	unread := count(t, h, `SELECT count(*) FROM notifications WHERE user_id = $1 AND read_at IS NULL`, alice.ID)
	overview = alice.client.GET(t, "/v1/me/overview").RequireStatus(t, http.StatusOK)
	if got := field[int64](t, overview, "unread_notifications"); got != unread || got == 0 {
		t.Errorf("overview unread_notifications = %d, the table has %d", got, unread)
	}

	// Someone who has never bid has an empty list and zeros, not an error.
	stranger := h.SignIn(t, h.User(t))
	empty := stranger.GET(t, "/v1/me/bids").RequireStatus(t, http.StatusOK)
	if len(field[[]any](t, empty, "items")) != 0 || field[int64](t, empty, "page", "total") != 0 {
		t.Errorf("a stranger's bids: %s", empty.Body)
	}
	blank := stranger.GET(t, "/v1/me/overview").RequireStatus(t, http.StatusOK)
	if field[int64](t, blank, "active_bids") != 0 || field[int64](t, blank, "watchlist") != 0 {
		t.Errorf("a stranger's overview: %s", blank.Body)
	}
}

// The public history pages through the whole ledger, newest first, by alias.
func TestPublicBidHistoryPages(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, seller := liveLot(t, h, testkit.AuctionOptions{})
	bidders := []testkit.User{h.ApprovedBidder(t), h.ApprovedBidder(t), h.ApprovedBidder(t)}
	for _, bidder := range bidders {
		h.AcceptTerms(t, bidder, auction)
	}
	const total = 7
	for i := range total {
		h.PlaceBidSQL(t, auction, bidders[i%3], openingMinor+int64(i)*incrementMinor)
	}
	path := auctionPath(auction.ID, "/bids")

	wantSeq := int64(total)
	for page := 1; page <= 3; page++ {
		answer := h.GET(t, fmt.Sprintf("%s?page=%d&page_size=3", path, page)).RequireStatus(t, http.StatusOK)
		if field[int64](t, answer, "page", "total") != total || field[int64](t, answer, "page", "total_pages") != 3 ||
			field[int64](t, answer, "page", "page") != int64(page) {
			t.Errorf("page %d says %s", page, answer.Body)
		}
		for _, item := range field[[]any](t, answer, "items") {
			seq := as[int64](t, at(t, item, "seq"), "seq")
			if seq != wantSeq {
				t.Fatalf("seq = %d, want %d", seq, wantSeq)
			}
			if got, want := at(t, item, "alias"), fmt.Sprintf("Bidder %d", (seq-1)%3+1); got != want {
				t.Errorf("bid %d is by %v, want %s", seq, got, want)
			}
			if got, want := at(t, item, "amount", "amount"), amount(openingMinor+(seq-1)*incrementMinor); got != want {
				t.Errorf("bid %d is %v, want %s", seq, got, want)
			}
			wantSeq--
		}
		for _, user := range append(bidders, seller) {
			for _, mark := range []string{user.ID.String(), user.Email, user.DisplayName} {
				if bytes.Contains(answer.Body, []byte(mark)) {
					t.Errorf("the public history names an account: %s", mark)
				}
			}
		}
	}
	if wantSeq != 0 {
		t.Fatalf("the pages stopped at seq %d", wantSeq)
	}
	past := h.GET(t, path+"?page=9&page_size=3").RequireStatus(t, http.StatusOK)
	if len(field[[]any](t, past, "items")) != 0 || field[int64](t, past, "page", "total") != total {
		t.Errorf("a page past the end: %s", past.Body)
	}
	for _, bad := range []string{"?page=0", "?page_size=0", "?page_size=61", "?page=two"} {
		requireCode(t, h.GET(t, path+bad), http.StatusBadRequest, "validation_failed")
	}
	none, _ := liveLot(t, h, testkit.AuctionOptions{})
	empty := h.GET(t, auctionPath(none.ID, "/bids")).RequireStatus(t, http.StatusOK)
	if len(field[[]any](t, empty, "items")) != 0 || field[int64](t, empty, "page", "total") != 0 {
		t.Errorf("a lot without bids: %s", empty.Body)
	}
}

// A stored outcome is found by its owner alone. Two accounts may use the same
// key without ever meeting: each is decided on its own and reads its own.
func TestStoredOutcomeBelongsToItsOwner(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	alice, bilal := newBuyer(t, h, auction), newBuyer(t, h, auction)
	compliance, _ := staffClient(t, h, "compliance", "admin")

	shared := newKey()
	aliceQuote, bilalQuote := alice.quote(t, auction.ID, openingMinor), bilal.quote(t, auction.ID, openingMinor)
	accepted := alice.confirm(t, auction.ID, aliceQuote, openingMinor, shared).RequireStatus(t, http.StatusCreated)
	lookup := "/v1/me/bid-commands/" + shared
	requireCode(t, bilal.client.GET(t, lookup), http.StatusNotFound, "not_found")
	// Bilal's first use of the same key is a request of his own: it is decided,
	// not answered with Alice's bid.
	stale := requireCode(t, bilal.confirm(t, auction.ID, bilalQuote, openingMinor, shared), http.StatusConflict, "quote_stale")

	mine := alice.client.GET(t, lookup).RequireStatus(t, http.StatusOK)
	if field[string](t, mine, "status") != "accepted" || !jsonEqual(t, at(t, object(t, mine), "result"), accepted.JSON) {
		t.Errorf("Alice reads %s", mine.Body)
	}
	his := bilal.client.GET(t, lookup).RequireStatus(t, http.StatusOK)
	if field[string](t, his, "status") != "rejected" || !jsonEqual(t, at(t, object(t, his), "rejection"), stale.JSON) ||
		field[string](t, his, "quote_id") != bilalQuote {
		t.Errorf("Bilal reads %s", his.Body)
	}
	// Not even staff with every permission read it here.
	requireCode(t, compliance.GET(t, lookup), http.StatusNotFound, "not_found")
	requireCode(t, h.GET(t, lookup), http.StatusUnauthorized, "unauthenticated")
	if n := count(t, h, `SELECT count(*) FROM bid_commands WHERE idempotency_key = $1`, shared); n != 2 {
		t.Errorf("%d commands are stored under the shared key, want one for each account", n)
	}

	// A key may hold any visible character, and is read back exactly.
	odd := "a%2Fb?c#d+e;f=g&h:~!" + uuid.NewString()[:8]
	rejected := bilal.confirm(t, auction.ID, uuid.NewString(), openingMinor+incrementMinor, odd)
	requireCode(t, rejected, http.StatusUnprocessableEntity, "quote_mismatch")
	back := bilal.client.GET(t, "/v1/me/bid-commands/"+url.PathEscape(odd)).RequireStatus(t, http.StatusOK)
	if field[string](t, back, "idempotency_key") != odd {
		t.Errorf("the key came back as %s", back.Body)
	}
	for _, bad := range []string{"short", strings.Repeat("k", 129), "sixteen%20chars%20or%20more", "sixteen%C3%A9characters-more"} {
		if answer := bilal.client.GET(t, "/v1/me/bid-commands/"+bad); answer.Status != http.StatusBadRequest {
			t.Errorf("the key %q answered %d %s, want 400", bad, answer.Status, answer.Code())
		}
	}
}
