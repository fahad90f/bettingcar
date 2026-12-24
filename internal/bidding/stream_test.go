package bidding_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/bidding"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/events"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// eventWait is how long a test waits for something the feed should deliver at
// once. It is generous because the machine may be busy; it is far below the
// heartbeat interval, so no test can mistake a heartbeat for an update.
const eventWait = 10 * time.Second

// nextState returns the next event that carries a state, passing over heartbeats.
func nextState(t testing.TB, stream *testkit.Stream) events.Event {
	t.Helper()
	for {
		if event := stream.Next(t, eventWait); event.Type != events.TypeHeartbeat {
			return event
		}
	}
}

// decoded parses the data of an event, keeping numbers exact.
func decoded(t testing.TB, event events.Event) map[string]any {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(event.Data))
	decoder.UseNumber()
	var document map[string]any
	if err := decoder.Decode(&document); err != nil {
		t.Fatalf("the data of a %s event is not a JSON object: %v\ndata: %s", event.Type, err, event.Data)
	}
	return document
}

// stateVersion checks that an event is named and numbered as it should be and
// that its id and its state agree, and returns the version.
func stateVersion(t testing.TB, event events.Event, wantName string) int64 {
	t.Helper()
	if event.Type != wantName {
		t.Fatalf("event = %q, want %q\ndata: %s", event.Type, wantName, event.Data)
	}
	version := as[int64](t, at(t, decoded(t, event), "state", "version"), "state.version")
	if event.ID != strconv.FormatInt(version, 10) {
		t.Fatalf("the %s event has id %q and state version %d; they must be the same", event.Type, event.ID, version)
	}
	return version
}

func lastEventID(id string) testkit.RequestOption { return testkit.WithHeader("Last-Event-ID", id) }

// A connection starts with a snapshot of the committed state, and every later
// version arrives as an update, in order, whichever bidder caused it.
func TestStreamSnapshotThenUpdates(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{EndsIn: time.Minute})
	alice, bilal := newBuyer(t, h, auction), newBuyer(t, h, auction)
	alice.mustBid(t, auction.ID, openingMinor)

	visitor := h.NewClient()
	stream := visitor.Stream(t, auctionPath(auction.ID, "/events"))
	if got := stream.Header.Get("Content-Type"); !strings.HasPrefix(got, "text/event-stream") {
		t.Errorf("Content-Type = %q", got)
	}
	if got := stream.Header.Get("Cache-Control"); !strings.Contains(got, "no-cache") {
		t.Errorf("Cache-Control = %q: a stream must never come from a cache", got)
	}

	// The first event is a snapshot, and it is what the state endpoint says.
	first := stream.Next(t, eventWait)
	version := stateVersion(t, first, "snapshot")
	if version != auction.Version+1 {
		t.Fatalf("the snapshot is at version %d, want %d", version, auction.Version+1)
	}
	polled := object(t, visitor.GET(t, auctionPath(auction.ID, "/state")).RequireStatus(t, http.StatusOK))
	sent := at(t, decoded(t, first), "state").(map[string]any)
	for name, value := range polled {
		if name != "server_time" && !jsonEqual(t, sent[name], value) {
			t.Errorf("snapshot %s = %v, the state endpoint says %v", name, sent[name], value)
		}
	}
	if names, want := slices.Sorted(maps.Keys(sent)), slices.Sorted(maps.Keys(polled)); !slices.Equal(names, want) {
		t.Errorf("the snapshot has members %v, the state endpoint %v", names, want)
	}

	price, turn := openingMinor, []buyer{bilal, alice}
	for i := range 8 {
		price += incrementMinor
		accepted := turn[i%2].mustBid(t, auction.ID, price)
		update := nextState(t, stream)
		if got := stateVersion(t, update, "update"); got != version+1 {
			t.Fatalf("after version %d came version %d", version, got)
		}
		version++
		document := decoded(t, update)
		if got := at(t, document, "type"); got != "bid_accepted" {
			t.Fatalf("update type = %v", got)
		}
		// What followers see is what the bidder was told, the extended
		// deadline and the last bid included.
		if !jsonEqual(t, at(t, document, "state"), at(t, object(t, accepted), "state")) {
			t.Fatalf("the update differs from the bidder's own answer\nupdate: %s\nanswer: %s", update.Data, accepted.Body)
		}
	}
	// A refused bid is no news: nothing is sent for it. The next event is the
	// next accepted bid, at the next version.
	requireCode(t, alice.confirm(t, auction.ID, newKey(), price+incrementMinor, newKey()), http.StatusConflict, "already_leading")
	bilal.mustBid(t, auction.ID, price+incrementMinor)
	if got := stateVersion(t, nextState(t, stream), "update"); got != version+1 {
		t.Fatalf("after a refused bid the stream went from version %d to %d", version, got)
	}
}

func jsonEqual(t testing.TB, a, b any) bool {
	t.Helper()
	left, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	right, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Equal(left, right)
}

// A client that reconnects receives exactly what it missed, then the present
// time, then what happens next. When what it missed cannot be replayed it gets
// one resync with the current state.
func TestStreamReplayAndResync(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	alice, bilal := newBuyer(t, h, auction), newBuyer(t, h, auction)
	price, turn := openingMinor, []buyer{alice, bilal}
	for i := range 5 {
		turn[i%2].mustBid(t, auction.ID, price)
		price += incrementMinor
	}
	latest := auction.Version + 5
	path := auctionPath(auction.ID, "/events")

	t.Run("missed versions are replayed in order", func(t *testing.T) {
		seen := auction.Version + 2
		stream := h.NewClient().Stream(t, path, lastEventID(strconv.FormatInt(seen, 10)))
		for want := seen + 1; want <= latest; want++ {
			if got := stateVersion(t, stream.Next(t, eventWait), "update"); got != want {
				t.Fatalf("replayed version %d, want %d", got, want)
			}
		}
		// A replayed update tells the time of its commit; the heartbeat behind it
		// tells the present one.
		if next := stream.Next(t, eventWait); next.Type != "heartbeat" {
			t.Fatalf("after the replay came %q, want a heartbeat", next.Type)
		}
	})
	t.Run("a client that missed nothing is told the time and nothing else", func(t *testing.T) {
		stream := h.NewClient().Stream(t, path, lastEventID(strconv.FormatInt(latest, 10)))
		beat := stream.Next(t, eventWait)
		if beat.Type != "heartbeat" || beat.ID != "" {
			t.Fatalf("event = %q with id %q, want a heartbeat without one", beat.Type, beat.ID)
		}
		requireServerTime(t, h, beat)
	})
	// The fixture publishes the lot without writing its first events, so those
	// versions are not in the table: a run with a hole cannot be replayed.
	for name, id := range map[string]string{
		"versions that are not in the table": strconv.FormatInt(auction.Version-1, 10),
		"a version from the future":          strconv.FormatInt(latest+1, 10),
		"zero":                               "0",
		"a negative version":                 "-4",
		"not a number":                       "abc",
		"a number beyond any version":        "99999999999999999999999",
	} {
		t.Run("resync for "+name, func(t *testing.T) {
			stream := h.NewClient().Stream(t, path, lastEventID(id))
			event := stream.Next(t, eventWait)
			if got := stateVersion(t, event, "resync"); got != latest {
				t.Fatalf("the resync is at version %d, want the current %d", got, latest)
			}
			if got := at(t, decoded(t, event), "reason"); got != "replay_unavailable" {
				t.Errorf("reason = %v", got)
			}
		})
	}
	t.Run("a blank id is a first connection", func(t *testing.T) {
		stream := h.NewClient().Stream(t, path, lastEventID(" "))
		if got := stateVersion(t, stream.Next(t, eventWait), "snapshot"); got != latest {
			t.Fatalf("the snapshot is at version %d, want %d", got, latest)
		}
	})
	t.Run("the replay runs into the live updates without a gap or a repeat", func(t *testing.T) {
		stream := h.NewClient().Stream(t, path, lastEventID(strconv.FormatInt(auction.Version, 10)))
		turn[1].mustBid(t, auction.ID, price)
		for want := auction.Version + 1; want <= latest+1; want++ {
			if got := stateVersion(t, nextState(t, stream), "update"); got != want {
				t.Fatalf("version %d arrived, want %d", got, want)
			}
		}
	})
}

// Whatever the feed delivers, late, twice, out of order or with a hole, a
// connection sends each version once and in order; and when the hub had to drop
// events for a slow connection it sends the current state in their place.
func TestStreamKeepsItsOrderWhateverTheFeedDoes(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	alice, bilal := newBuyer(t, h, auction), newBuyer(t, h, auction)
	topic := "auction:" + auction.ID.String()
	hub := h.Deps.Events
	forged := func(version int64) events.Event {
		return events.Event{ID: strconv.FormatInt(version, 10), Type: "update", Data: []byte(`{"type":"bid_accepted","state":{"forged":true}}`)}
	}

	alice.mustBid(t, auction.ID, openingMinor)
	version := auction.Version + 1
	stream := h.NewClient().Stream(t, auctionPath(auction.ID, "/events"))
	if got := stateVersion(t, stream.Next(t, eventWait), "snapshot"); got != version {
		t.Fatalf("snapshot at version %d, want %d", got, version)
	}

	// Repeats and stragglers of versions the client has, and an id that is no
	// version at all, are swallowed.
	hub.Publish(topic, forged(version))
	hub.Publish(topic, forged(version-1))
	hub.Publish(topic, events.Event{ID: "nonsense", Type: "update", Data: []byte(`{}`)})
	bilal.mustBid(t, auction.ID, openingMinor+incrementMinor)
	version++
	update := nextState(t, stream)
	if got := stateVersion(t, update, "update"); got != version || bytes.Contains(update.Data, []byte("forged")) {
		t.Fatalf("version %d arrived with %s, want the real version %d", got, update.Data, version)
	}

	// An event for a version beyond the next one is a sign of a hole. The hole is
	// filled from the table; where the table has no such version the client is
	// given the current state, never the event it cannot place.
	hub.Publish(topic, forged(version+3))
	resync := nextState(t, stream)
	if got := stateVersion(t, resync, "resync"); got != version || bytes.Contains(resync.Data, []byte("forged")) {
		t.Fatalf("a hole was answered with version %d: %s", got, resync.Data)
	}

	// The hub's own marker for "this connection was too slow".
	hub.Publish(topic, events.Event{Type: events.TypeResync})
	dropped := nextState(t, stream)
	if got := stateVersion(t, dropped, "resync"); got != version {
		t.Fatalf("the resync is at version %d, want %d", got, version)
	}
	if got := at(t, decoded(t, dropped), "reason"); got != "events_dropped" {
		t.Errorf("reason = %v, want events_dropped", got)
	}

	// The stream carries on from there.
	alice.mustBid(t, auction.ID, openingMinor+2*incrementMinor)
	if got := stateVersion(t, nextState(t, stream), "update"); got != version+1 {
		t.Fatalf("after the resync came version %d, want %d", got, version+1)
	}
}

func requireServerTime(t testing.TB, h *testkit.Harness, beat events.Event) {
	t.Helper()
	told, err := time.Parse(time.RFC3339Nano, as[string](t, at(t, decoded(t, beat), "server_time"), "server_time"))
	if err != nil {
		t.Fatalf("server_time: %v", err)
	}
	var now time.Time
	if err := h.Pool.QueryRow(testCtx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		t.Fatal(err)
	}
	if off := now.Sub(told); off < -time.Second || off > 3*time.Second {
		t.Errorf("the heartbeat tells %s when the database clock says %s", told, now)
	}
}

// Heartbeats arrive on their own on a quiet lot, carry the server's time and no
// id, so that a reconnection still names the last version.
func TestStreamHeartbeats(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	stream := h.NewClient().Stream(t, auctionPath(auction.ID, "/events"))
	stateVersion(t, stream.Next(t, eventWait), "snapshot")

	opened := time.Now()
	for i := range 2 {
		beat := stream.Next(t, bidding.HeartbeatInterval+eventWait)
		if beat.Type != "heartbeat" || beat.ID != "" {
			t.Fatalf("event = %q with id %q, want a heartbeat without one", beat.Type, beat.ID)
		}
		requireServerTime(t, h, beat)
		due := time.Duration(i+1) * bidding.HeartbeatInterval
		if waited := time.Since(opened); waited < due-2*time.Second {
			t.Errorf("heartbeat %d came after %s, want about %s", i+1, waited, due)
		}
	}
}

// followRaw reads a stream to its end with a plain HTTP client and returns its
// events. It fails the test when the server does not end the stream in time.
func followRaw(t testing.TB, h *testkit.Harness, path string, header http.Header, within time.Duration) []events.Event {
	t.Helper()
	ctx, cancel := context.WithTimeout(testCtx, within)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, h.Server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	maps.Copy(request.Header, header)
	answer, err := h.Server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = answer.Body.Close() }()
	if answer.StatusCode != http.StatusOK {
		t.Fatalf("the stream answered %d", answer.StatusCode)
	}
	var (
		all     []events.Event
		current events.Event
	)
	reader := bufio.NewReader(answer.Body)
	for {
		line, err := reader.ReadString('\n')
		if errors.Is(err, io.EOF) {
			return all
		}
		if err != nil {
			t.Fatalf("the server did not end the stream: %v (after %d events)", err, len(all))
		}
		name, value, _ := strings.Cut(strings.TrimSuffix(line, "\n"), ": ")
		switch name {
		case "":
			all, current = append(all, current), events.Event{}
		case "id":
			current.ID = value
		case "event":
			current.Type = value
		case "data":
			current.Data = []byte(value)
		}
	}
}

// The closed event is the last one: the server ends the stream after it, and
// answers anyone who comes back with 204, which tells EventSource to stop.
func TestStreamEndsWithTheAuction(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	engine, _ := newEngine(h)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{EndsIn: 4 * time.Second, ExtensionWindowSeconds: 1, ExtensionSeconds: 1})
	alice := newBuyer(t, h, auction)
	path := auctionPath(auction.ID, "/events")

	followed := make(chan []events.Event, 1)
	go func() { followed <- followRaw(t, h, path, nil, 30*time.Second) }()
	for h.Deps.Events.Subscribers("auction:"+auction.ID.String()) == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	alice.mustBid(t, auction.ID, openingMinor)
	waitUntil(t, h, readLedger(t, h, auction.ID).EndsAt)

	// The deadline alone ends nothing: until the close is committed a new
	// connection is told "confirming" and stays open.
	waiting := h.NewClient().Stream(t, path)
	snapshot := waiting.Next(t, eventWait)
	if got := at(t, decoded(t, snapshot), "state", "phase"); got != "confirming" {
		t.Fatalf("after the deadline and before the close the phase is %v, want confirming", got)
	}
	if at(t, decoded(t, snapshot), "state", "result") != nil {
		t.Fatalf("a result was announced before the close: %s", snapshot.Data)
	}

	if closed, err := engine.CloseAuction(testCtx, auction.ID); err != nil || !closed {
		t.Fatalf("closing: closed=%t err=%v", closed, err)
	}
	final := nextState(t, waiting)
	stateVersion(t, final, "update")
	if document := decoded(t, final); at(t, document, "type") != "closed" || at(t, document, "state", "result") != "sold" {
		t.Fatalf("the last event = %s", final.Data)
	}

	var got []string
	last := int64(0)
	for _, event := range <-followed {
		if event.Type == events.TypeHeartbeat {
			continue
		}
		version := stateVersion(t, event, event.Type)
		if version <= last {
			t.Fatalf("version %d came after %d", version, last)
		}
		last = version
		kind := event.Type
		if kind == "update" {
			kind = as[string](t, at(t, decoded(t, event), "type"), "type")
		}
		got = append(got, kind)
	}
	if want := []string{"snapshot", "bid_accepted", "closed"}; !slices.Equal(got, want) {
		t.Fatalf("the whole stream was %v, want %v", got, want)
	}

	// A client that missed the ending, or never saw the lot, is told there is
	// nothing to follow.
	for _, header := range [][]testkit.RequestOption{nil, {lastEventID("1")}, {lastEventID(strconv.FormatInt(last, 10))}} {
		answer := h.GET(t, path, header...).RequireStatus(t, http.StatusNoContent)
		if len(answer.Body) != 0 || answer.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("the 204 carries %q with Cache-Control %q", answer.Body, answer.Header.Get("Cache-Control"))
		}
	}
	// Nobody is left subscribed.
	waitForNoSubscribers(t, h, auction.ID)
}

func waitForNoSubscribers(t testing.TB, h *testkit.Harness, auction uuid.UUID) {
	t.Helper()
	deadline := time.Now().Add(eventWait)
	for h.Deps.Events.Subscribers("auction:"+auction.String()) != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("%d subscriptions are left behind", h.Deps.Events.Subscribers("auction:"+auction.String()))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A lot that is not public has no stream, and neither has one that does not exist.
func TestStreamOfALotThatIsNotPublic(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	draft := h.DraftAuction(t, h.Listing(t, h.VerifiedSeller(t), testkit.ListingOptions{}), testkit.AuctionOptions{})
	for _, id := range []uuid.UUID{draft.ID, uuid.New()} {
		for _, suffix := range []string{"/events", "/state", "/bids"} {
			requireCode(t, h.GET(t, auctionPath(id, suffix)), http.StatusNotFound, "not_found")
		}
	}
	requireCode(t, h.GET(t, "/v1/auctions/not-a-uuid/events"), http.StatusBadRequest, "validation_failed")
	if topics := h.Deps.Events.Topics(); len(topics) != 0 {
		t.Errorf("refused streams left subscriptions behind: %v", topics)
	}
}

// Two API processes on one database: a bid accepted by one reaches a browser
// connected to the other, through PostgreSQL and nothing else.
func TestUpdatesReachAnotherServer(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	other := testkit.NewApp(t, testkit.WithConfig(func(cfg *config.Config) { cfg.DatabaseURL = h.URL }))
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	alice, bilal := newBuyer(t, h, auction), newBuyer(t, h, auction)

	stream := other.NewClient().Stream(t, auctionPath(auction.ID, "/events"))
	version := stateVersion(t, stream.Next(t, eventWait), "snapshot")
	for i, bidder := range []buyer{alice, bilal, alice} {
		bidder.mustBid(t, auction.ID, openingMinor+int64(i)*incrementMinor)
		version++
		if got := stateVersion(t, nextState(t, stream), "update"); got != version {
			t.Fatalf("the other server sent version %d, want %d", got, version)
		}
	}
	// The same key against the other process gets the first process's answer.
	key, quoteID := newKey(), bilal.quote(t, auction.ID, openingMinor+3*incrementMinor)
	first := bilal.confirm(t, auction.ID, quoteID, openingMinor+3*incrementMinor, key).RequireStatus(t, http.StatusCreated)
	replay := other.SignIn(t, bilal.User).POST(t, auctionPath(auction.ID, "/bids"),
		map[string]any{"quote_id": quoteID, "amount": amount(openingMinor + 3*incrementMinor)}, testkit.WithHeader("Idempotency-Key", key))
	if replay.Status != first.Status || !bytes.Equal(replay.Body, first.Body) {
		t.Fatalf("the other server answered the retry with %d %s", replay.Status, replay.Body)
	}
}

// The two ways a process hears of a change work each on its own: the
// announcement without the poll, and the poll without any announcement.
func TestFeedByNotificationAndByPolling(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	alice, bilal := newBuyer(t, h, auction), newBuyer(t, h, auction)

	// A process of its own: a module with a hub nobody else publishes to.
	process := func() (*bidding.Module, <-chan events.Event) {
		deps := h.Deps
		deps.Events = events.NewHub(0)
		updates, cancel := deps.Events.Subscribe("auction:" + auction.ID.String())
		t.Cleanup(cancel)
		return bidding.New(deps), updates
	}
	receive := func(updates <-chan events.Event, want int64) {
		t.Helper()
		select {
		case event := <-updates:
			if got := stateVersion(t, event, "update"); got != want {
				t.Fatalf("version %d was delivered, want %d", got, want)
			}
		case <-time.After(eventWait):
			t.Fatalf("version %d was not delivered", want)
		}
	}

	listening, announced := process()
	polling, polled := process()
	ctx, stop := context.WithCancel(testCtx)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		go listening.DeliverAnnounced(ctx)
		if err := listening.ListenFeed(ctx); err != nil {
			t.Errorf("the listener stopped with %v", err)
		}
	}()
	defer func() { stop(); <-finished }()
	waitForListener(t, h, 2) // the harness's own and this one

	alice.mustBid(t, auction.ID, openingMinor)
	receive(announced, auction.Version+1)
	select {
	case event := <-polled:
		t.Fatalf("a process that neither listens nor polls received %s", event.Data)
	default:
	}
	polling.PollFeed(testCtx)
	receive(polled, auction.Version+1)
	polling.PollFeed(testCtx) // nothing new, nothing sent

	// Three changes between two polls: the poll delivers each of them.
	for i, bidder := range []buyer{bilal, alice, bilal} {
		bidder.mustBid(t, auction.ID, openingMinor+int64(i+1)*incrementMinor)
	}
	polling.PollFeed(testCtx)
	for i := range 3 {
		receive(announced, auction.Version+2+int64(i))
		receive(polled, auction.Version+2+int64(i))
	}
	select {
	case event := <-polled:
		t.Fatalf("a version was delivered twice: %s", event.Data)
	default:
	}
}

// waitForListener waits until n sessions have run LISTEN on the auction channel.
func waitForListener(t testing.TB, h *testkit.Harness, n int64) {
	t.Helper()
	deadline := time.Now().Add(eventWait)
	for count(t, h, `
		SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND query = 'LISTEN "auction_events"'`) < n {
		if time.Now().After(deadline) {
			t.Fatalf("fewer than %d sessions listen on the channel", n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// One address may hold a limited number of streams open. Closing one makes room.
func TestStreamConnectionLimit(t *testing.T) {
	t.Parallel()
	const limit = 30 // platform.MaxStreamsPerClient
	h := testkit.NewApp(t)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	path := auctionPath(auction.ID, "/events")
	visitor := h.NewClient()
	streams := make([]*testkit.Stream, limit)
	for i := range streams {
		streams[i] = visitor.Stream(t, path)
		streams[i].Next(t, eventWait)
	}
	refused := requireCode(t, visitor.GET(t, path), http.StatusTooManyRequests, "rate_limited")
	if after, err := strconv.Atoi(refused.Header.Get("Retry-After")); err != nil || after < 1 {
		t.Errorf("Retry-After = %q", refused.Header.Get("Retry-After"))
	}
	// Another address is not affected, and neither are the open streams.
	h.NewClient().Stream(t, path).Next(t, eventWait)
	alice := newBuyer(t, h, auction)
	alice.mustBid(t, auction.ID, openingMinor)
	for _, i := range []int{0, limit - 1} {
		if got := stateVersion(t, nextState(t, streams[i]), "update"); got != auction.Version+1 {
			t.Errorf("stream %d is at version %d", i, got)
		}
	}

	streams[7].Close()
	deadline := time.Now().Add(eventWait)
	for h.Deps.Events.Subscribers("auction:"+auction.ID.String()) > limit {
		if time.Now().After(deadline) {
			t.Fatal("closing a stream did not end its subscription")
		}
		time.Sleep(5 * time.Millisecond)
	}
	visitor.Stream(t, path).Next(t, eventWait)
}

// Opening streams is limited per address and minute as well.
func TestStreamConnectRateLimit(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t, testkit.WithRealRateLimits())
	engine, _ := newEngine(h)
	// An ended lot answers at once, so that the test only opens and never holds.
	auction, _ := overdueLot(t, h, 0)
	if _, err := engine.CloseAuction(testCtx, auction.ID); err != nil {
		t.Fatal(err)
	}
	path := auctionPath(auction.ID, "/events")
	visitor := h.NewClient()
	allowed := 0
	for range 90 {
		answer := visitor.GET(t, path)
		if answer.Status == http.StatusNoContent {
			allowed++
			continue
		}
		requireCode(t, answer, http.StatusTooManyRequests, "rate_limited")
		if after, err := strconv.Atoi(answer.Header.Get("Retry-After")); err != nil || after < 1 {
			t.Errorf("Retry-After = %q", answer.Header.Get("Retry-After"))
		}
		break
	}
	// 60 a minute; a bucket refills while the test runs, so a few more may pass.
	if allowed < 60 || allowed > 75 {
		t.Errorf("%d connections were allowed before the limit, want about 60", allowed)
	}
	h.NewClient().GET(t, path).RequireStatus(t, http.StatusNoContent)
}

// publicStateMembers is everything an AuctionState may say. A member that is
// not on this list has no business in a public payload.
var publicStateMembers = []string{
	"auction_id", "bid_count", "bid_unit", "closed_at", "currency", "current_bid", "ends_at", "extended",
	"extension_count", "extension_seconds", "extension_window_seconds", "final_amount", "increment", "last_bid",
	"leader_alias", "lot_number", "min_next_bid", "opening_bid", "phase", "reserve_status", "result",
	"scheduled_ends_at", "server_time", "starts_at", "status", "version",
}

// Every kind of event (snapshot, live update, replayed update, resync, heartbeat)
// carries the public state and nothing else: no reserve value, no account.
func TestStreamPayloadsArePublic(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	const reserve = int64(912_345_678)
	auction, seller := liveLot(t, h, testkit.AuctionOptions{Reserve: reserve})
	alice, bilal := newBuyer(t, h, auction), newBuyer(t, h, auction)
	path := auctionPath(auction.ID, "/events")

	live := h.NewClient().Stream(t, path)
	seen := []events.Event{live.Next(t, eventWait)}
	alice.mustBid(t, auction.ID, openingMinor)
	seen = append(seen, nextState(t, live))
	// The bid that meets the reserve changes the status and says nothing else.
	bilal.mustBid(t, auction.ID, reserve+22) // rounded to a whole rupee above it
	met := nextState(t, live)
	seen = append(seen, met)
	if got := at(t, decoded(t, met), "state", "reserve_status"); got != "reserve_met" {
		t.Fatalf("reserve_status = %v after a bid above the reserve", got)
	}
	replay := h.NewClient().Stream(t, path, lastEventID(strconv.FormatInt(auction.Version, 10)))
	seen = append(seen, replay.Next(t, eventWait), replay.Next(t, eventWait), replay.Next(t, eventWait))
	seen = append(seen, h.NewClient().Stream(t, path, lastEventID("1")).Next(t, eventWait))

	kinds := map[string]bool{}
	for _, event := range seen {
		kinds[event.Type] = true
		document := decoded(t, event)
		allowed := map[string][]string{
			"snapshot": {"state"}, "update": {"state", "type"}, "resync": {"reason", "state"}, "heartbeat": {"server_time"},
		}[event.Type]
		if names := slices.Sorted(maps.Keys(document)); !slices.Equal(names, allowed) {
			t.Errorf("a %s event has members %v, want %v", event.Type, names, allowed)
		}
		if state, has := document["state"]; has {
			if names := slices.Sorted(maps.Keys(state.(map[string]any))); !slices.Equal(names, publicStateMembers) {
				t.Errorf("the state of a %s event has members %v, want %v", event.Type, names, publicStateMembers)
			}
		}
		marks := []string{"912345678", "9123456.78"}
		for _, user := range []testkit.User{alice.User, bilal.User, seller} {
			marks = append(marks, user.ID.String(), user.Email, user.DisplayName, user.Phone)
		}
		for _, mark := range marks {
			if bytes.Contains(event.Data, []byte(mark)) {
				t.Errorf("a %s event contains %q: %s", event.Type, mark, event.Data)
			}
		}
	}
	if len(kinds) != 4 {
		t.Errorf("only %v were looked at", slices.Sorted(maps.Keys(kinds)))
	}
}
