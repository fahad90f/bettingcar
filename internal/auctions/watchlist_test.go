package auctions_test

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

func watchPath(l lot) string { return "/v1/me/watchlist/" + l.Auction.ID.String() }

func TestWatchlist(t *testing.T) {
	t.Parallel()
	s := newStock(t)
	member := s.SignIn(t, s.VerifiedUser(t))
	watched := func(client *testkit.Client) []int {
		t.Helper()
		response := client.GET(t, "/v1/me/watchlist").RequireStatus(t, http.StatusOK)
		requireNoStore(t, "the watchlist", response)
		if _, err := time.Parse(time.RFC3339Nano, object(t, response)["server_time"].(string)); err != nil {
			t.Errorf("server_time = %v", object(t, response)["server_time"])
		}
		for _, card := range items(t, response) {
			if card["watching"] != true {
				t.Errorf("a card of the watchlist says watching = %v", card["watching"])
			}
		}
		return lotNumbers(t, response)
	}

	if got := watched(member); len(got) != 0 {
		t.Errorf("a new account watches %v", got)
	}
	// Lots of every public state can be watched. Most recently added first.
	for _, l := range []lot{s.civic, s.oriel, s.sold, s.cancelled} {
		member.PUT(t, watchPath(l), nil).RequireStatus(t, http.StatusOK)
	}
	want := numbers(s.cancelled, s.sold, s.oriel, s.civic)
	if got := watched(member); !slices.Equal(got, want) {
		t.Errorf("the watchlist = %v, want %v", got, want)
	}
	// Watching twice changes nothing: neither the list nor its order.
	member.PUT(t, watchPath(s.civic), nil).RequireStatus(t, http.StatusOK)
	if got := watched(member); !slices.Equal(got, want) {
		t.Errorf("after watching a lot twice the watchlist = %v, want %v", got, want)
	}
	if rows := scalar[int](t, s.world, `SELECT count(*)::int FROM watchlist`); rows != 4 {
		t.Errorf("%d watchlist rows, want 4", rows)
	}

	// Pages and totals.
	paged := member.GET(t, "/v1/me/watchlist"+query("page_size", "3", "page", "2")).RequireStatus(t, http.StatusOK)
	if got := lotNumbers(t, paged); !slices.Equal(got, want[3:]) || total(t, paged) != 4 {
		t.Errorf("the second page of three = %v of %d", got, total(t, paged))
	}
	requireInvalid(t, member.GET(t, "/v1/me/watchlist"+query("page_size", "61")), "page_size")

	// Removing is idempotent too, and removing what does not exist succeeds.
	member.DELETE(t, watchPath(s.sold)).RequireStatus(t, http.StatusOK)
	member.DELETE(t, watchPath(s.sold)).RequireStatus(t, http.StatusOK)
	member.DELETE(t, watchPath(s.alto)).RequireStatus(t, http.StatusOK)
	member.DELETE(t, "/v1/me/watchlist/"+uuid.NewString()).RequireStatus(t, http.StatusOK)
	if got, want := watched(member), numbers(s.cancelled, s.oriel, s.civic); !slices.Equal(got, want) {
		t.Errorf("after removing the sold lot the watchlist = %v, want %v", got, want)
	}

	// A draft cannot be watched, nor a lot that does not exist.
	requireProblem(t, member.PUT(t, watchPath(s.draft), nil), http.StatusNotFound, "not_found")
	requireProblem(t, member.PUT(t, "/v1/me/watchlist/"+uuid.NewString(), nil), http.StatusNotFound, "not_found")
	requireInvalid(t, member.PUT(t, "/v1/me/watchlist/lot-24", nil), "auction_id")
	requireInvalid(t, member.DELETE(t, "/v1/me/watchlist/lot-24"), "auction_id")

	// The watchlist needs a session, and a change needs its CSRF token.
	requireProblem(t, s.GET(t, "/v1/me/watchlist"), http.StatusUnauthorized, "unauthenticated")
	requireProblem(t, s.PUT(t, watchPath(s.civic), nil), http.StatusUnauthorized, "unauthenticated")
	requireProblem(t, s.DELETE(t, watchPath(s.civic)), http.StatusUnauthorized, "unauthenticated")
	requireProblem(t, member.PUT(t, watchPath(s.alto), nil, testkit.WithoutCSRF()), http.StatusForbidden, "csrf_invalid")
	requireProblem(t, member.DELETE(t, watchPath(s.civic), testkit.WithoutCSRF()), http.StatusForbidden, "csrf_invalid")
	if got, want := watched(member), numbers(s.cancelled, s.oriel, s.civic); !slices.Equal(got, want) {
		t.Errorf("refused changes left the watchlist as %v, want %v", got, want)
	}
}

// One account's watchlist is nobody else's business: not to read, and not to change.
func TestWatchlistIsPrivateToItsOwner(t *testing.T) {
	t.Parallel()
	s := newStock(t)
	alice, bob := s.VerifiedUser(t), s.VerifiedUser(t)
	aliceC, bobC := s.SignIn(t, alice), s.SignIn(t, bob)

	aliceC.PUT(t, watchPath(s.civic), nil).RequireStatus(t, http.StatusOK)
	aliceC.PUT(t, watchPath(s.fortuner), nil).RequireStatus(t, http.StatusOK)
	bobC.PUT(t, watchPath(s.alto), nil).RequireStatus(t, http.StatusOK)

	list := func(client *testkit.Client, path string) []int {
		return lotNumbers(t, client.GET(t, path).RequireStatus(t, http.StatusOK))
	}
	if got, want := list(aliceC, "/v1/me/watchlist"), numbers(s.fortuner, s.civic); !slices.Equal(got, want) {
		t.Errorf("Alice watches %v, want %v", got, want)
	}
	if got, want := list(bobC, "/v1/me/watchlist"), numbers(s.alto); !slices.Equal(got, want) {
		t.Errorf("Bob watches %v, want %v", got, want)
	}
	// No parameter names another account: whatever Bob sends, he gets his own list.
	for _, attempt := range []string{
		query("user_id", alice.ID.String()), query("user", alice.ID.String()), query("owner", alice.Email),
	} {
		if got, want := list(bobC, "/v1/me/watchlist"+attempt), numbers(s.alto); !slices.Equal(got, want) {
			t.Errorf("with %s Bob reads %v, want his own %v", attempt, got, want)
		}
	}
	// Bob removing a lot removes it from his list only.
	bobC.DELETE(t, watchPath(s.civic)).RequireStatus(t, http.StatusOK)
	bobC.DELETE(t, watchPath(s.fortuner)).RequireStatus(t, http.StatusOK)
	if got, want := list(aliceC, "/v1/me/watchlist"), numbers(s.fortuner, s.civic); !slices.Equal(got, want) {
		t.Errorf("after Bob's deletions Alice watches %v, want %v", got, want)
	}
	// Each sees their own flags in the catalogue.
	flags := func(client *testkit.Client) map[int]any {
		out := map[int]any{}
		for _, card := range items(t, client.GET(t, "/v1/auctions").RequireStatus(t, http.StatusOK)) {
			out[number(t, card["lot_number"])] = card["watching"]
		}
		return out
	}
	a, b := flags(aliceC), flags(bobC)
	if a[s.civic.Auction.LotNumber] != true || a[s.alto.Auction.LotNumber] != false ||
		b[s.civic.Auction.LotNumber] != false || b[s.alto.Auction.LotNumber] != true {
		t.Errorf("watching flags: Alice %v, Bob %v", a, b)
	}
}
