package notifications_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/notifications"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/events"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/ratelimit"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

const streamPath = "/v1/me/events"

// openStream opens the caller's event stream and reads its first event, which must
// be "ready". It returns the stream and the unread count the event carried.
func openStream(t *testing.T, client *testkit.Client, path string) (*testkit.Stream, int) {
	t.Helper()
	stream := client.Stream(t, path)
	first := stream.Next(t, eventWait)
	if first.Type != "ready" {
		t.Fatalf("the first event is %q, want ready: %s", first.Type, first.Data)
	}
	data := eventData(t, first)
	serverTime, err := time.Parse(time.RFC3339Nano, data["server_time"].(string))
	if err != nil || time.Since(serverTime).Abs() > time.Minute {
		t.Errorf("ready: server_time %v is not the present (%v)", data["server_time"], err)
	}
	return stream, int(data["unread_notifications"].(float64))
}

// The stream needs a session: without one it answers 401, like any private read.
func TestStreamRequiresASession(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)

	response := h.GET(t, streamPath)
	if response.Status != http.StatusUnauthorized || response.Code() != "unauthenticated" {
		t.Fatalf("without a session: %d %s", response.Status, response.Code())
	}
	if strings.Contains(response.Header.Get("Content-Type"), "event-stream") {
		t.Error("a refusal was sent as an event stream")
	}
	// A cookie that names no session is no session.
	forged := h.GET(t, streamPath, testkit.WithHeader("Cookie", h.Config.SessionCookieName+"="+strings.Repeat("A", 43)))
	if forged.Status != http.StatusUnauthorized {
		t.Errorf("with a made-up cookie: %d", forged.Status)
	}
}

// An open stream shows a notification the moment its dispatch commits, to the
// person it is for and to nobody else.
func TestStreamDeliversMyNotificationsOnly(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	me, other := h.VerifiedUser(t), h.VerifiedUser(t)
	waitForFeed(t, h)
	insertNotification(t, h, me.ID, "earlier", time.Hour, false)

	// Asking for somebody else's events changes nothing: the stream belongs to
	// the session, and no parameter or header names an account.
	mine, unread := openStream(t, h.SignIn(t, me), streamPath+"?user_id="+other.ID.String()+"&topic=user:"+other.ID.String())
	if unread != 1 {
		t.Errorf("ready: unread_notifications = %d, want 1", unread)
	}
	theirs, _ := openStream(t, h.SignIn(t, other), streamPath)

	// The other person's notification is dispatched first, so anything of theirs
	// that leaked would reach the caller's stream ahead of the caller's own.
	enqueue(t, h, notify.Notice{UserID: other.ID, Type: notify.AuctionWon, DedupeKey: "theirs",
		Data: map[string]any{"auction_id": uuid.NewString(), "lot_number": 31, "lot_title": "2019 Toyota Corolla"}})
	h.RunJobs(t)
	enqueue(t, h, outbidNotice(me.ID, "mine"))
	h.RunJobs(t)

	event := nextEvent(t, mine)
	if event.Type != "notification" {
		t.Fatalf("the caller's stream got %q: %s", event.Type, event.Data)
	}
	data := eventData(t, event)
	got := data["notification"].(map[string]any)
	stored := notificationsOf(t, h, me.ID)
	if got["title"] != "You've been outbid on Lot 024" || got["id"] != stored[len(stored)-1].ID.String() ||
		got["type"] != "outbid" || got["read_at"] != nil || got["link_path"] != "/lots/024-2022-honda-civic-rs" {
		t.Errorf("notification event: %s", event.Data)
	}
	if data["unread_notifications"] != float64(2) {
		t.Errorf("unread_notifications = %v, want 2 with this one", data["unread_notifications"])
	}
	if event.ID != "" {
		t.Errorf("the event carries id %q; the stream is a hint and replays nothing", event.ID)
	}
	expectQuiet(t, mine, 3*testHeartbeat)

	won := nextEvent(t, theirs)
	if title := eventData(t, won)["notification"].(map[string]any)["title"]; won.Type != "notification" || title != "You won Lot 031" {
		t.Errorf("the other stream got %q: %s", won.Type, won.Data)
	}
	expectQuiet(t, theirs, 3*testHeartbeat)

	// A notification that is switched off in the app is not announced either.
	exec(t, h, `INSERT INTO notification_preferences (user_id, type, in_app, email) VALUES ($1, 'closing_soon', false, true)`, me.ID)
	enqueue(t, h, notify.Notice{UserID: me.ID, Type: notify.ClosingSoon, DedupeKey: "k",
		Data: map[string]any{"auction_id": uuid.NewString(), "ends_at": sampleTime}})
	// And a job that runs again announces nothing again.
	exec(t, h, `UPDATE jobs SET status = 'queued', run_at = now(), finished_at = NULL WHERE kind = $1`, notify.JobKind)
	h.RunJobs(t)
	expectQuiet(t, mine, 3*testHeartbeat)
}

// A change in the caller's bid standing, which bidding publishes on the same
// channel, reaches the caller's stream in the contract's shape and nothing more.
func TestStreamCarriesBidStandingInTheContractsShape(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	me, other := h.VerifiedUser(t), h.VerifiedUser(t)
	waitForFeed(t, h)
	mine, _ := openStream(t, h.SignIn(t, me), streamPath)
	publish := func(payload any) {
		t.Helper()
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		exec(t, h, `SELECT pg_notify('user_events', $1)`, string(encoded))
	}
	auction := uuid.NewString()
	standing := func(userID uuid.UUID, extra map[string]any) map[string]any {
		data := map[string]any{"auction_id": auction, "lot_number": 24, "standing": "outbid", "version": 19}
		for key, value := range extra {
			data[key] = value
		}
		return map[string]any{"user_id": userID.String(), "event": "bid_standing", "data": data}
	}

	// Not for the caller; not an event the stream has; not the contract's shape.
	publish(standing(other.ID, nil))
	publish(map[string]any{"user_id": me.ID.String(), "event": "reserve_revealed", "data": map[string]any{"reserve_minor": 900000000}})
	publish(standing(me.ID, map[string]any{"standing": "winning_by_a_mile"}))
	publish(standing(me.ID, map[string]any{"version": 0}))
	publish(map[string]any{"user_id": me.ID.String(), "event": "notification", "data": map[string]any{"notification": map[string]any{
		"id": uuid.NewString(), "type": "outbid", "title": "Forged", "body": "x", "link_path": "https://elsewhere.example/", "created_at": sampleTime,
	}, "unread_notifications": 1}})
	exec(t, h, `SELECT pg_notify('user_events', 'not json')`)
	// For the caller, with members the contract does not list.
	publish(standing(me.ID, map[string]any{"current_bid_minor": 847500000, "leader_user_id": other.ID.String(), "reserve_met": true}))

	event := nextEvent(t, mine)
	if event.Type != "bid_standing" {
		t.Fatalf("got %q: %s", event.Type, event.Data)
	}
	if want := `{"auction_id":"` + auction + `","lot_number":24,"standing":"outbid","version":19}`; string(event.Data) != want {
		t.Errorf("bid_standing data = %s\nwant %s", event.Data, want)
	}
	expectQuiet(t, mine, 3*testHeartbeat)
}

// When events were lost on the way (the database connection that carries them
// dropped, or the client read too slowly) the stream says "resync" in their
// place, and what follows arrives as usual.
func TestStreamResyncsAfterAGap(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	me := h.VerifiedUser(t)
	waitForFeed(t, h)
	stream, _ := openStream(t, h.SignIn(t, me), streamPath)

	// The connection the bridge listens on is cut. Whatever was announced until
	// it is back is gone for good: NOTIFY keeps nothing.
	exec(t, h, `
		SELECT pg_terminate_backend(pid) FROM pg_stat_activity
		WHERE datname = current_database() AND pid <> pg_backend_pid() AND query ILIKE 'LISTEN%user_events%'`)

	event := nextEvent(t, stream)
	if event.Type != "resync" || string(event.Data) != `{"reason":"events_dropped"}` {
		t.Fatalf("after the gap the stream got %q: %s", event.Type, event.Data)
	}
	// The resync is sent once the bridge listens again, so this is heard.
	enqueue(t, h, outbidNotice(me.ID, "after the gap"))
	h.RunJobs(t)
	if event := nextEvent(t, stream); event.Type != "notification" {
		t.Errorf("after the resync the stream got %q: %s", event.Type, event.Data)
	}

	// A subscriber that fell behind is handed the hub's marker instead of what it
	// missed; the stream turns it into the same event.
	h.Deps.Events.Publish("user:"+me.ID.String(), events.Event{Type: events.TypeResync})
	if event := nextEvent(t, stream); event.Type != "resync" || string(event.Data) != `{"reason":"events_dropped"}` {
		t.Errorf("for the hub's marker the stream sent %q: %s", event.Type, event.Data)
	}
}

// Heartbeats tell an idle client that the connection is alive.
func TestStreamHeartbeat(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	waitForFeed(t, h)
	stream, _ := openStream(t, h.SignIn(t, h.VerifiedUser(t)), streamPath)

	started := time.Now()
	for range 3 {
		event := stream.Next(t, eventWait)
		if event.Type != events.TypeHeartbeat {
			t.Fatalf("an idle stream sent %q: %s", event.Type, event.Data)
		}
		at, err := time.Parse(time.RFC3339Nano, eventData(t, event)["server_time"].(string))
		if err != nil || time.Since(at).Abs() > time.Minute {
			t.Errorf("heartbeat: server_time %s is not the present (%v)", event.Data, err)
		}
	}
	// Three heartbeats take three intervals, give or take the scheduler.
	if elapsed := time.Since(started); elapsed < 2*testHeartbeat || elapsed > 20*testHeartbeat {
		t.Errorf("three heartbeats took %s at an interval of %s", elapsed, testHeartbeat)
	}
	if got := stream.Header.Get("Cache-Control"); !strings.Contains(got, "no-cache") {
		t.Errorf("Cache-Control = %q", got)
	}
}

// One person may hold a limited number of streams, wherever they connect from.
// The next one is refused until one of them closes; other people are unaffected.
func TestStreamConnectionLimitPerPerson(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	me, other := h.VerifiedUser(t), h.VerifiedUser(t)

	var open []*testkit.Stream
	for range notifications.MaxStreamsPerUser {
		// A new session from a new address each time: the limit follows the person.
		stream, _ := openStream(t, h.SignIn(t, me), streamPath)
		open = append(open, stream)
	}
	client := h.SignIn(t, me)
	refused := client.GET(t, streamPath)
	if refused.Status != http.StatusTooManyRequests || refused.Code() != "rate_limited" {
		t.Fatalf("stream %d: %d %s, want 429 rate_limited", notifications.MaxStreamsPerUser+1, refused.Status, refused.Code())
	}
	if refused.Header.Get("Retry-After") == "" {
		t.Error("the refusal has no Retry-After")
	}
	// Somebody else connects as usual.
	theirs, _ := openStream(t, h.SignIn(t, other), streamPath)
	theirs.Close()

	// Closing one makes room for one, as soon as the server has seen it go.
	open[0].Close()
	token, _ := sessionToken(t, h, me)
	deadline := time.Now().Add(eventWait)
	for {
		response, done := rawGet(t, h, token)
		status := response.StatusCode
		done()
		if status == http.StatusOK {
			break
		}
		if status != http.StatusTooManyRequests || time.Now().After(deadline) {
			t.Fatalf("after one stream closed, a new one is answered %d", status)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// rawGet asks for the event stream of a session outside the test kit's client,
// which waits for a response to end and so cannot be used where the answer may be
// an open stream. The caller closes the response.
func rawGet(t *testing.T, h *testkit.Harness, token string) (*http.Response, func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, h.Server.URL+streamPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Cookie", h.Config.SessionCookieName+"="+token)
	request.Header.Set("X-Forwarded-For", "198.19.0.77")
	response, err := h.Server.Client().Do(request)
	if err != nil {
		cancel()
		t.Fatalf("GET %s: %v", streamPath, err)
	}
	return response, func() { _ = response.Body.Close(); cancel() }
}

// sessionToken signs the user in with the application's session store and returns
// the cookie value and the session's id.
func sessionToken(t *testing.T, h *testkit.Harness, user testkit.User) (string, uuid.UUID) {
	t.Helper()
	token, session, err := h.Deps.Auth.Sessions.Create(context.Background(), h.Pool, authn.CreateParams{
		UserID: user.ID, Method: authn.MethodPassword, IP: netip.MustParseAddr("198.19.0.77"), UserAgent: "stream-test",
	})
	if err != nil {
		t.Fatalf("creating a session: %v", err)
	}
	return token, session.ID
}

// The stream ends when the session does, and the reconnection is answered 401.
func TestStreamEndsWithTheSession(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	me := h.VerifiedUser(t)
	token, sessionID := sessionToken(t, h, me)

	response, done := rawGet(t, h, token)
	defer done()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("opening the stream: %d", response.StatusCode)
	}
	body := bufio.NewReader(response.Body)
	if line, err := body.ReadString('\n'); err != nil || line != "event: ready\n" {
		t.Fatalf("first line %q (%v), want the ready event", line, err)
	}

	if err := h.Deps.Auth.Sessions.Revoke(context.Background(), h.Pool, sessionID, "test: signed out"); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, body)
		ended <- err
	}()
	select {
	case <-ended:
	case <-time.After(eventWait):
		t.Fatal("the stream stayed open after its session was revoked")
	}

	again, doneAgain := rawGet(t, h, token)
	defer doneAgain()
	if again.StatusCode != http.StatusUnauthorized {
		t.Errorf("reconnecting with the revoked session: %d, want 401", again.StatusCode)
	}
}

// Opening streams is rate limited per client address, before the session is even
// looked at.
func TestStreamConnectsAreRateLimited(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t, testkit.WithRealRateLimits())
	visitor := h.NewClient()

	// The bucket lets a burst of Limit through and refills at one a second, so a
	// slow run is allowed a few more before the refusal.
	limit, allowed := ratelimit.SSEConnect.Limit, 0
	var limited *testkit.Response
	for allowed <= limit+15 {
		response := visitor.GET(t, streamPath)
		if response.Status == http.StatusTooManyRequests {
			limited = response
			break
		}
		if response.Status != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d, want 401 while within the limit", allowed+1, response.Status)
		}
		allowed++
	}
	if limited == nil || allowed < limit {
		t.Fatalf("%d connects were let through before any refusal; the limit is %d a minute", allowed, limit)
	}
	if limited.Code() != "rate_limited" || limited.Header.Get("Retry-After") == "" {
		t.Errorf("the refusal: %s (Retry-After %q)", limited.Code(), limited.Header.Get("Retry-After"))
	}
	// Another address has its own budget.
	if response := h.NewClient().GET(t, streamPath); response.Status != http.StatusUnauthorized {
		t.Errorf("another visitor: %d, want 401", response.Status)
	}
}
