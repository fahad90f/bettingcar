package auctions_test

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

func TestHome(t *testing.T) {
	t.Parallel()
	s := newStock(t)

	home := s.GET(t, "/v1/home").RequireStatus(t, http.StatusOK)
	requireNoStore(t, "GET /v1/home", home)
	page := object(t, home)

	// Nobody has featured a lot: there is no featured lot, and none is invented
	// although five lots are live.
	if page["featured"] != nil || page["featured_reason"] != "none" {
		t.Errorf("featured = %v (%v) with no ranked lot, want null and none", page["featured"], page["featured_reason"])
	}
	// Ending soon is open lots only, soonest deadline first: the lot whose
	// deadline has passed is being confirmed, not ending.
	if got, want := numbersOf(t, objects(t, page["ending_soon"])), numbers(s.corolla, s.fortuner, s.alto, s.civic); !slices.Equal(got, want) {
		t.Errorf("ending_soon = %v, want %v", got, want)
	}
	if got, want := numbersOf(t, objects(t, page["upcoming"])), numbers(s.oriel, s.sportage); !slices.Equal(got, want) {
		t.Errorf("upcoming = %v, want %v", got, want)
	}
	// Results are lots that closed, most recent first. The cancelled lot is none.
	if got, want := numbersOf(t, objects(t, page["recent_results"])), numbers(s.noBids, s.reserveNotMet, s.sold); !slices.Equal(got, want) {
		t.Errorf("recent_results = %v, want %v", got, want)
	}
	// The counts are the sizes of the catalogue views they link to.
	counts := page["counts"].(map[string]any)
	if number(t, counts["live"]) != len(s.live()) || number(t, counts["upcoming"]) != len(s.upcoming()) {
		t.Errorf("counts = %v, want %d live and %d upcoming", counts, len(s.live()), len(s.upcoming()))
	}
	if _, err := time.Parse(time.RFC3339Nano, page["server_time"].(string)); err != nil {
		t.Errorf("server_time = %v", page["server_time"])
	}
	// A visitor is told nothing about watching.
	for _, card := range objects(t, page["ending_soon"]) {
		if card["watching"] != nil {
			t.Errorf("a visitor's card says watching = %v", card["watching"])
		}
	}
}

func TestHomeFeaturedLot(t *testing.T) {
	t.Parallel()
	s := newStock(t)
	featured := func() (lotNumber any, reason any) {
		page := object(t, s.GET(t, "/v1/home").RequireStatus(t, http.StatusOK))
		if card, ok := page["featured"].(map[string]any); ok {
			return number(t, card["lot_number"]), page["featured_reason"]
		}
		return nil, page["featured_reason"]
	}
	rank := func(l lot, rank any) {
		s.exec(t, `UPDATE auctions SET featured_rank = $2 WHERE id = $1`, l.Auction.ID, rank)
	}
	expect := func(step string, want *lot, reason string) {
		t.Helper()
		got, gotReason := featured()
		switch {
		case want == nil && got != nil, want != nil && got != want.Auction.LotNumber, gotReason != reason:
			wanted := any(nil)
			if want != nil {
				wanted = want.Auction.LotNumber
			}
			t.Errorf("%s: featured lot %v (%v), want %v (%s)", step, got, gotReason, wanted, reason)
		}
	}

	expect("nothing is ranked", nil, "none")

	// Lots that are over, or not public, are never featured, whatever their rank.
	rank(s.sold, 1)
	rank(s.cancelled, 1)
	rank(s.confirming, 1)
	rank(s.draft, 1)
	expect("only finished lots and a draft are ranked", nil, "none")

	// Among upcoming lots the next one to start is featured, not the best rank.
	rank(s.sportage, 1) // starts in five hours
	expect("one upcoming lot is ranked", &s.sportage, "upcoming")
	rank(s.oriel, 9) // starts in two hours
	expect("two upcoming lots are ranked", &s.oriel, "upcoming")

	// A live ranked lot wins over any upcoming one.
	rank(s.alto, 5)
	expect("a live lot is ranked", &s.alto, "live")
	// Among live lots the best rank wins, 1 being the best.
	rank(s.civic, 2)
	expect("a better-ranked live lot", &s.civic, "live")
	// Equal ranks: the one that ends first.
	rank(s.corolla, 2)
	expect("two live lots share the best rank", &s.corolla, "live")

	// Taking the rank away takes the lot out of the selection.
	rank(s.corolla, nil)
	rank(s.civic, nil)
	rank(s.alto, nil)
	expect("the live lots lose their rank", &s.oriel, "upcoming")
	rank(s.oriel, nil)
	rank(s.sportage, nil)
	expect("no open lot is ranked any more", nil, "none")
}

func TestHomeListsAreCapped(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seller := w.VerifiedSeller(t)
	var live, upcoming []lot
	for i := range 14 {
		live = append(live, w.lot(t, seller, spec{EndsIn: time.Duration(i+1) * time.Hour}))
		upcoming = append(upcoming, w.lot(t, seller, spec{StartsIn: time.Duration(i+1) * time.Hour, EndsIn: 48 * time.Hour}))
	}
	page := object(t, w.GET(t, "/v1/home").RequireStatus(t, http.StatusOK))
	if got, want := numbersOf(t, objects(t, page["ending_soon"])), numbers(live[:12]...); !slices.Equal(got, want) {
		t.Errorf("ending_soon = %v, want the twelve that end first, %v", got, want)
	}
	if got, want := numbersOf(t, objects(t, page["upcoming"])), numbers(upcoming[:12]...); !slices.Equal(got, want) {
		t.Errorf("upcoming = %v, want the twelve that start first, %v", got, want)
	}
	counts := page["counts"].(map[string]any)
	if number(t, counts["live"]) != 14 || number(t, counts["upcoming"]) != 14 {
		t.Errorf("counts = %v, want 14 of each: they count the views, not the lists", counts)
	}
	if recent := objects(t, page["recent_results"]); len(recent) != 0 {
		t.Errorf("recent_results = %v, want none", recent)
	}
}

func TestHomeReportsWatchingForTheSession(t *testing.T) {
	t.Parallel()
	s := newStock(t)
	s.exec(t, `UPDATE auctions SET featured_rank = 1 WHERE id = $1`, s.civic.Auction.ID)
	watcher := s.SignIn(t, s.VerifiedUser(t))
	watcher.PUT(t, "/v1/me/watchlist/"+s.civic.Auction.ID.String(), nil).RequireStatus(t, http.StatusOK)

	for _, who := range []struct {
		name   string
		client *testkit.Client
		want   any
	}{{"a visitor", s.Client, nil}, {"the watcher", watcher, true}, {"another account", s.SignIn(t, s.VerifiedUser(t)), false}} {
		page := object(t, who.client.GET(t, "/v1/home").RequireStatus(t, http.StatusOK))
		if got := page["featured"].(map[string]any)["watching"]; got != who.want {
			t.Errorf("%s: the featured card says watching = %v, want %v", who.name, got, who.want)
		}
		for _, card := range objects(t, page["ending_soon"]) {
			want := who.want
			if want == true && number(t, card["lot_number"]) != s.civic.Auction.LotNumber {
				want = false
			}
			if card["watching"] != want {
				t.Errorf("%s: lot %v says watching = %v, want %v", who.name, card["lot_number"], card["watching"], want)
			}
		}
	}
}
