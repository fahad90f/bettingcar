package auctions_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/auctions"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// published enqueues the job the bidding domain enqueues when it publishes an
// auction, and runs the worker until it has been handled.
func (w *world) published(t *testing.T, auctionID uuid.UUID) int64 {
	t.Helper()
	id, err := jobs.Enqueue(w.ctx, w.Pool, auctions.JobAuctionPublished, auctions.AuctionPublishedJob{AuctionID: auctionID})
	if err != nil {
		t.Fatalf("enqueueing %s: %v", auctions.JobAuctionPublished, err)
	}
	w.RunJobs(t)
	return id
}

// save stores a saved search for the client and returns its id.
func save(t *testing.T, client *testkit.Client, name string, inApp, email bool, filters map[string]any) string {
	t.Helper()
	response := client.POST(t, savedSearches, map[string]any{
		"name": name, "filters": filters, "notify_in_app": inApp, "notify_email": email,
	}).RequireStatus(t, http.StatusCreated)
	return fmt.Sprint(object(t, response)["id"])
}

func TestSavedSearchAlerts(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seller := w.VerifiedSeller(t)
	alice, bob, carol := w.VerifiedUser(t), w.VerifiedUser(t), w.VerifiedUser(t)
	aliceC, bobC := w.SignIn(t, alice), w.SignIn(t, bob)

	// Alice: one search that fits the Civic, and several that must stay silent.
	civics := save(t, aliceC, "Civics in Lahore", true, false, map[string]any{
		"make": []string{"honda"}, "model": []string{"Civic"}, "city": []string{"Lahore"}, "price_max": "9000000",
		"year_min": 2020, "transmission": "automatic", "fuel_type": []string{"petrol"}, "body_type": []string{"sedan"},
		"reserve": "no_reserve", "mileage_max": 50000, "q": "civic rs",
	})
	toyotas := save(t, aliceC, "Toyotas", true, true, map[string]any{"make": []string{"Toyota"}})
	tooCheap := save(t, aliceC, "Civics under 7 million", true, false, map[string]any{"model": []string{"Civic"}, "price_max": "7000000"})
	silent := save(t, aliceC, "Civics, no alerts", false, false, map[string]any{"model": []string{"Civic"}})
	// A search on the results view asks about lots that have ended.
	results := save(t, aliceC, "Sold Civics", true, true, map[string]any{"view": "results", "model": []string{"Civic"}})
	// Bob: a search saved on the upcoming view, by free text, by email.
	bobs := save(t, bobC, "Anything Honda", false, true, map[string]any{"view": "upcoming", "q": "honda"})
	// The seller's own search fits their own lot.
	sellers := save(t, w.SignIn(t, seller), "My own make", true, true, map[string]any{"make": []string{"Honda"}})
	// An account that can no longer sign in is not written to.
	carols := save(t, w.SignIn(t, carol), "Hondas", true, true, map[string]any{"make": []string{"Honda"}})
	w.exec(t, `UPDATE users SET status = 'suspended', status_reason = 'fixture' WHERE id = $1`, carol.ID)

	civic := w.lot(t, seller, spec{Make: "Honda", Model: "Civic", Trim: "RS", Year: 2022, Mileage: 38_400, City: "Lahore", Opening: rupees(8_000_000)})

	matches := func() map[string]notify.Notice {
		t.Helper()
		out := map[string]notify.Notice{}
		for _, notice := range w.notices(t, notify.SavedSearchMatch) {
			key := notice.Text("saved_search_id") + " " + notice.Text("auction_id")
			if _, twice := out[key]; twice {
				t.Errorf("search and lot %s were announced twice", key)
			}
			out[key] = notice
		}
		return out
	}
	notified := func(id string) bool {
		return scalar[bool](t, w, `SELECT last_notified_at IS NOT NULL FROM saved_searches WHERE id = $1`, id)
	}

	// Nothing is announced before the job runs.
	if got := matches(); len(got) != 0 {
		t.Fatalf("notices before publication: %v", got)
	}
	w.published(t, civic.Auction.ID)

	got := matches()
	wantKeys := []string{civics + " " + civic.Auction.ID.String(), bobs + " " + civic.Auction.ID.String()}
	if len(got) != 2 || got[wantKeys[0]].UserID != alice.ID || got[wantKeys[1]].UserID != bob.ID {
		t.Fatalf("after the Civic was published the notices are %v, want one for Alice's and one for Bob's search", got)
	}
	notice := got[wantKeys[0]]
	if notice.Text("search_name") != "Civics in Lahore" || notice.Text("lot_title") != "2022 Honda Civic RS" ||
		notice.Link != "/lots/"+civic.Auction.Slug || notice.Data["notify_in_app"] != true || notice.Data["notify_email"] != false {
		t.Errorf("Alice's notice = %+v", notice)
	}
	if count, ok := notice.Int64("match_count"); !ok || count != 1 {
		t.Errorf("match_count = %v", notice.Data["match_count"])
	}
	if email := got[wantKeys[1]]; email.Data["notify_in_app"] != false || email.Data["notify_email"] != true {
		t.Errorf("Bob chose email only; his notice says %v", email.Data)
	}
	for id, want := range map[string]bool{civics: true, bobs: true, toyotas: false, tooCheap: false, silent: false, results: false, sellers: false, carols: false} {
		if notified(id) != want {
			t.Errorf("saved search %s: notified = %v, want %v", id, notified(id), want)
		}
	}
	listed := items(t, aliceC.GET(t, savedSearches))
	for _, item := range listed {
		if (item["last_notified_at"] != nil) != (item["id"] == civics) {
			t.Errorf("Alice's list shows %v as last notified at %v", item["name"], item["last_notified_at"])
		}
	}

	// Sent once: the job arriving again, as an at-least-once queue may deliver it,
	// tells nobody twice.
	w.published(t, civic.Auction.ID)
	w.published(t, civic.Auction.ID)
	if again := matches(); len(again) != 2 {
		t.Errorf("after the job ran three times there are %d notices, want 2", len(again))
	}
	if rows := scalar[int](t, w, `SELECT count(*)::int FROM jobs WHERE kind = $1 AND payload->>'type' = 'saved_search_match'`, notify.JobKind); rows != 2 {
		t.Errorf("%d saved_search_match jobs, want 2", rows)
	}

	// Another lot, another match: the Toyota search now, and Bob's not.
	corolla := w.lot(t, seller, spec{Make: "Toyota", Model: "Corolla", Trim: "Altis", Year: 2019, City: "Karachi",
		Opening: rupees(3_000_000), StartsIn: 2 * time.Hour, EndsIn: 26 * time.Hour})
	w.published(t, corolla.Auction.ID)
	got = matches()
	if _, told := got[toyotas+" "+corolla.Auction.ID.String()]; len(got) != 3 || !told {
		t.Errorf("after the Corolla was published the notices are %v", got)
	}
	// A cheaper Civic that is still upcoming fits the search saved on the live
	// view as well: a new lot is announced whichever of the two it was saved on.
	cheap := w.lot(t, seller, spec{Make: "Honda", Model: "Civic", Trim: "RS", Year: 2021, Mileage: 45_000, City: "Lahore",
		Opening: rupees(6_500_000), StartsIn: 3 * time.Hour, EndsIn: 27 * time.Hour})
	w.published(t, cheap.Auction.ID)
	got = matches()
	var searches []string
	for key := range got {
		if strings.HasSuffix(key, cheap.Auction.ID.String()) {
			searches = append(searches, strings.Fields(key)[0])
		}
	}
	slices.Sort(searches)
	want := []string{civics, tooCheap, bobs}
	slices.Sort(want)
	if !slices.Equal(searches, want) {
		t.Errorf("the cheaper Civic matched %v, want %v", searches, want)
	}

	// A job about something that is not a published, open lot announces nothing.
	before := len(matches())
	draft := w.lot(t, seller, spec{Make: "Honda", Model: "Civic", Trim: "RS", Year: 2022, City: "Lahore", Draft: true})
	closed := w.lot(t, seller, ended(spec{Make: "Honda", Model: "Civic", Trim: "RS", Year: 2022, City: "Lahore", Close: true}))
	cancelled := w.lot(t, seller, spec{Make: "Honda", Model: "Civic", Trim: "RS", Year: 2022, City: "Lahore",
		StartsIn: time.Hour, EndsIn: 25 * time.Hour, Cancel: true})
	for _, id := range []uuid.UUID{draft.Auction.ID, closed.Auction.ID, cancelled.Auction.ID, uuid.New()} {
		job := w.published(t, id)
		if status := scalar[string](t, w, `SELECT status FROM jobs WHERE id = $1`, job); status != "done" {
			t.Errorf("the job for auction %s is %s, want done", id, status)
		}
	}
	if after := len(matches()); after != before {
		t.Errorf("%d notices were sent for lots that are not open", after-before)
	}
}

// A payload that names no auction can never succeed: the job is not retried.
func TestAuctionPublishedJobWithoutAnAuction(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for _, payload := range []any{map[string]any{}, map[string]any{"auction_id": "lot-24"}, map[string]any{"auction_id": uuid.Nil}} {
		id, err := jobs.Enqueue(w.ctx, w.Pool, auctions.JobAuctionPublished, payload)
		if err != nil {
			t.Fatal(err)
		}
		w.RunJobs(t)
		if status := scalar[string](t, w, `SELECT status FROM jobs WHERE id = $1`, id); status != "dead" {
			t.Errorf("the job with payload %v is %s, want dead", payload, status)
		}
	}
}

func TestWatchlistReminders(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seller := w.VerifiedSeller(t)
	alice, bob, carol := w.VerifiedUser(t), w.VerifiedUser(t), w.VerifiedUser(t)
	aliceC, bobC, carolC := w.SignIn(t, alice), w.SignIn(t, bob), w.SignIn(t, carol)

	endingSoon := w.lot(t, seller, spec{EndsIn: 30 * time.Minute, Bids: []int64{rupees(8_000_000)}})
	endingLater := w.lot(t, seller, spec{EndsIn: 5 * time.Hour})
	unwatched := w.lot(t, seller, spec{EndsIn: 20 * time.Minute})
	startingSoon := w.lot(t, seller, spec{StartsIn: 10 * time.Minute, EndsIn: 24 * time.Hour})
	startingLater := w.lot(t, seller, spec{StartsIn: 3 * time.Hour, EndsIn: 27 * time.Hour})
	_ = unwatched

	watch := func(client *testkit.Client, lots ...lot) {
		for _, l := range lots {
			client.PUT(t, watchPath(l), nil).RequireStatus(t, http.StatusOK)
		}
	}
	watch(aliceC, endingSoon, endingLater, startingLater)
	watch(bobC, endingSoon, startingSoon, startingLater)
	// An account that can no longer sign in is not reminded.
	watch(carolC, endingSoon, startingSoon)
	w.exec(t, `UPDATE users SET status = 'closed', status_reason = 'fixture' WHERE id = $1`, carol.ID)

	module := auctions.New(w.Deps)
	run := func() {
		t.Helper()
		if err := module.ScheduleWatchlistReminders(w.ctx); err != nil {
			t.Fatalf("the periodic task: %v", err)
		}
		w.RunJobs(t)
	}
	recipients := func(kind notify.Type) []string {
		var out []string
		for _, notice := range w.notices(t, kind) {
			out = append(out, notice.UserID.String()+" "+notice.Text("auction_id"))
		}
		slices.Sort(out)
		return out
	}
	pairs := func(entries ...string) []string {
		slices.Sort(entries)
		return entries
	}
	run()

	wantClosing := pairs(alice.ID.String()+" "+endingSoon.Auction.ID.String(), bob.ID.String()+" "+endingSoon.Auction.ID.String())
	if got := recipients(notify.ClosingSoon); !slices.Equal(got, wantClosing) {
		t.Errorf("closing_soon went to %v, want %v", got, wantClosing)
	}
	wantStarting := pairs(bob.ID.String() + " " + startingSoon.Auction.ID.String())
	if got := recipients(notify.WatchlistStarting); !slices.Equal(got, wantStarting) {
		t.Errorf("watchlist_starting went to %v, want %v", got, wantStarting)
	}
	closing := w.noticesFor(t, notify.ClosingSoon, alice.ID)[0]
	endsAt, ok := closing.Time("ends_at")
	bid, hasBid := closing.Int64("current_bid_minor")
	if !ok || !endsAt.Equal(endingSoon.Auction.EndsAt.Truncate(time.Second)) || closing.Text("lot_title") != "2022 Honda Civic RS" ||
		closing.Link != "/lots/"+endingSoon.Auction.Slug || !hasBid || bid != rupees(8_000_000) || closing.Text("currency") != "PKR" {
		t.Errorf("the closing_soon notice = %+v (the lot ends at %s)", closing, endingSoon.Auction.EndsAt)
	}
	starting := w.noticesFor(t, notify.WatchlistStarting, bob.ID)[0]
	if startsAt, ok := starting.Time("starts_at"); !ok || !startsAt.Equal(startingSoon.Auction.StartsAt.Truncate(time.Second)) ||
		starting.Link != "/lots/"+startingSoon.Auction.Slug {
		t.Errorf("the watchlist_starting notice = %+v", starting)
	}

	// The task runs every minute. Each lot is still announced once, also to
	// someone who starts watching afterwards and after the deadline has moved.
	watch(w.SignIn(t, w.VerifiedUser(t)), endingSoon)
	run()
	run()
	if got := recipients(notify.ClosingSoon); !slices.Equal(got, wantClosing) {
		t.Errorf("after three runs closing_soon went to %v, want %v", got, wantClosing)
	}
	if got := recipients(notify.WatchlistStarting); !slices.Equal(got, wantStarting) {
		t.Errorf("after three runs watchlist_starting went to %v, want %v", got, wantStarting)
	}
	for kind, want := range map[string]int{auctions.JobClosingSoon: 1, auctions.JobStartingSoon: 1} {
		if got := scalar[int](t, w, `SELECT count(*)::int FROM jobs WHERE kind = $1`, kind); got != want {
			t.Errorf("%d %s jobs, want %d: one per lot", got, kind, want)
		}
	}
}

// A reminder that was scheduled for a lot which has meanwhile been cancelled tells
// nobody anything.
func TestWatchlistRemindersSkipLotsThatAreOver(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seller := w.VerifiedSeller(t)
	watcher := w.SignIn(t, w.VerifiedUser(t))
	upcoming := w.lot(t, seller, spec{StartsIn: 10 * time.Minute, EndsIn: 24 * time.Hour})
	watcher.PUT(t, watchPath(upcoming), nil).RequireStatus(t, http.StatusOK)

	module := auctions.New(w.Deps)
	if err := module.ScheduleWatchlistReminders(w.ctx); err != nil {
		t.Fatal(err)
	}
	// Cancelled between the task and the job.
	w.cancelScheduled(t, upcoming.Auction)
	w.RunJobs(t)
	if got := w.notices(t, notify.WatchlistStarting); len(got) != 0 {
		t.Errorf("a cancelled lot was announced as starting: %v", got)
	}
	if status := scalar[string](t, w, `SELECT status FROM jobs WHERE kind = $1`, auctions.JobStartingSoon); status != "done" {
		t.Errorf("the reminder job is %s, want done", status)
	}
}

// The periodic task is registered with the application's workers: a worker that
// starts finds the watched lot and reminds its watcher without being asked.
func TestWatchlistRemindersRunOnAWorker(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	watcher := w.VerifiedUser(t)
	soon := w.lot(t, w.VerifiedSeller(t), spec{EndsIn: 30 * time.Minute})
	w.SignIn(t, watcher).PUT(t, watchPath(soon), nil).RequireStatus(t, http.StatusOK)

	for _, kind := range []string{auctions.JobAuctionPublished, auctions.JobClosingSoon, auctions.JobStartingSoon} {
		if !slices.Contains(w.Deps.Jobs.Kinds(), kind) {
			t.Errorf("no handler is registered for %s", kind)
		}
	}

	ctx, stop := context.WithCancel(context.Background())
	runner := &jobs.Runner{Pool: w.Pool, Registry: w.Deps.Jobs, PollInterval: 20 * time.Millisecond, Logger: w.Deps.Logger}
	finished := make(chan error, 1)
	go func() { finished <- runner.Run(ctx) }()
	defer func() {
		stop()
		if err := <-finished; err != nil {
			t.Errorf("the worker did not stop cleanly: %v", err)
		}
	}()

	deadline := time.Now().Add(30 * time.Second)
	for len(w.noticesFor(t, notify.ClosingSoon, watcher.ID)) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("a running worker did not remind the watcher of a lot that ends in half an hour")
		}
		time.Sleep(25 * time.Millisecond)
	}
}
