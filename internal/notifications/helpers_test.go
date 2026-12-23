package notifications_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/notifications"
	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/events"
	"github.com/fahad90f/bettingcar/internal/platform/mail"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// testHeartbeat is the stream heartbeat in this package's tests. A running process
// uses notifications.HeartbeatEvery, which TestHeartbeatIntervalIsTheContracts pins.
const testHeartbeat = 200 * time.Millisecond

// eventWait is how long a test waits for an event it expects.
const eventWait = 10 * time.Second

func TestMain(m *testing.M) {
	notifications.SetTestHeartbeat(testHeartbeat)
	os.Exit(m.Run())
}

// bareModule builds the domain without a database, for the tests of wording and
// layout. adjust may change the configuration first.
func bareModule(t *testing.T, adjust func(*config.Config)) *notifications.Module {
	t.Helper()
	cfg := config.ForTest()
	if adjust != nil {
		adjust(&cfg)
	}
	marketConfig, err := market.Load()
	if err != nil {
		t.Fatalf("loading the market configuration: %v", err)
	}
	return notifications.New(platform.Deps{
		Config: cfg,
		Market: marketConfig,
		Logger: slog.New(slog.DiscardHandler),
	})
}

// decoded passes a notice through the encoding a job payload gets, so that the
// tests word exactly what the handler would: numbers as json.Number, times and
// identifiers as text. It fails the test when the catalogue refuses the notice.
func decoded(t *testing.T, notice notify.Notice) notify.Notice {
	t.Helper()
	payload, err := json.Marshal(notice)
	if err != nil {
		t.Fatalf("encoding the %s notice: %v", notice.Type, err)
	}
	out, err := notify.Decode(payload)
	if err != nil {
		t.Fatalf("the catalogue refuses the %s notice: %v", notice.Type, err)
	}
	return out
}

// enqueue asks for a notification the way a domain does.
func enqueue(t *testing.T, h *testkit.Harness, notice notify.Notice) {
	t.Helper()
	if err := notify.Enqueue(context.Background(), h.Pool, notice); err != nil {
		t.Fatalf("enqueueing the %s notice: %v", notice.Type, err)
	}
}

// outbidNotice is a complete notice about the acceptance lot.
func outbidNotice(userID uuid.UUID, key string) notify.Notice {
	return notify.Notice{
		UserID:    userID,
		Type:      notify.Outbid,
		DedupeKey: key,
		Link:      "/lots/024-2022-honda-civic-rs",
		Data: map[string]any{
			"auction_id":        uuid.NewString(),
			"lot_number":        24,
			"lot_title":         "2022 Honda Civic RS",
			"current_bid_minor": int64(847500000),
			"currency":          "PKR",
			"ends_at":           "2026-12-24T13:00:00Z",
		},
	}
}

// storedNotification is a row of the notifications table.
type storedNotification struct {
	ID       uuid.UUID
	Type     string
	Title    string
	Body     string
	LinkPath *string
	Data     map[string]any
	ReadAt   *time.Time
}

// notificationsOf reads a user's notifications from the table, oldest first.
func notificationsOf(t *testing.T, h *testkit.Harness, userID uuid.UUID) []storedNotification {
	t.Helper()
	rows, err := h.Pool.Query(context.Background(), `
		SELECT id, type, title, body, link_path, data, read_at
		FROM notifications WHERE user_id = $1 ORDER BY created_at, id`, userID)
	if err != nil {
		t.Fatalf("reading notifications: %v", err)
	}
	defer rows.Close()
	var out []storedNotification
	for rows.Next() {
		var (
			n    storedNotification
			data []byte
		)
		if err := rows.Scan(&n.ID, &n.Type, &n.Title, &n.Body, &n.LinkPath, &data, &n.ReadAt); err != nil {
			t.Fatalf("reading notifications: %v", err)
		}
		if err := json.Unmarshal(data, &n.Data); err != nil {
			t.Fatalf("notifications.data is not an object: %v", err)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("reading notifications: %v", err)
	}
	return out
}

// emailState returns data.email.status of a stored notification.
func (n storedNotification) emailState() string {
	email, _ := n.Data["email"].(map[string]any)
	status, _ := email["status"].(string)
	return status
}

// emailsOf reads the outbox rows addressed to a user, newest first.
func emailsOf(t *testing.T, h *testkit.Harness, userID uuid.UUID) []mail.EmailRecord {
	t.Helper()
	records, err := h.Deps.Mail.ListEmails(context.Background(), h.Pool, mail.EmailFilter{UserID: &userID, Limit: mail.MaxListLimit})
	if err != nil {
		t.Fatalf("reading the outbox: %v", err)
	}
	return records
}

// count runs a query that returns one number.
func count(t *testing.T, h *testkit.Harness, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := h.Pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// exec runs a statement and fails the test when the database refuses it.
func exec(t *testing.T, h *testkit.Harness, sql string, args ...any) {
	t.Helper()
	if _, err := h.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// insertNotification writes a notification row directly, for the tests of the
// inbox, and returns its id. age moves its creation into the past.
func insertNotification(t *testing.T, h *testkit.Harness, userID uuid.UUID, title string, age time.Duration, read bool) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := h.Pool.QueryRow(context.Background(), `
		INSERT INTO notifications (user_id, type, title, body, link_path, dedupe_key, created_at, read_at)
		VALUES ($1, 'outbid', $2, 'Another bidder now leads Lot 024.', '/lots/024-2022-honda-civic-rs', $3,
		        now() - make_interval(secs => $4::float8),
		        CASE WHEN $5 THEN now() - make_interval(secs => $4::float8) END)
		RETURNING id`,
		userID, title, "outbid:"+uuid.NewString(), age.Seconds(), read).Scan(&id)
	if err != nil {
		t.Fatalf("inserting a notification: %v", err)
	}
	return id
}

// waitForFeed waits until the application's user_events listener is listening, so
// that a test does not race the start of the live feeds.
func waitForFeed(t *testing.T, h *testkit.Harness) {
	t.Helper()
	deadline := time.Now().Add(eventWait)
	for {
		if listenerCount(t, h) > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the user_events listener did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// listenerCount counts the connections whose last statement was the LISTEN of the
// user_events bridge. A listener issues nothing after it.
func listenerCount(t *testing.T, h *testkit.Harness) int {
	t.Helper()
	return count(t, h, `
		SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND pid <> pg_backend_pid()
		  AND state = 'idle' AND query ILIKE 'LISTEN%user_events%'`)
}

// nextEvent returns the next event of the stream that is not a heartbeat.
func nextEvent(t *testing.T, stream *testkit.Stream) events.Event {
	t.Helper()
	deadline := time.Now().Add(eventWait)
	for {
		event := stream.Next(t, time.Until(deadline))
		if event.Type != events.TypeHeartbeat {
			return event
		}
	}
}

// expectQuiet fails the test when anything but heartbeats arrives within d.
func expectQuiet(t *testing.T, stream *testkit.Stream, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		// Heartbeats keep coming, so Next never times out here.
		if event := stream.Next(t, eventWait); event.Type != events.TypeHeartbeat {
			t.Fatalf("unexpected %q event: %s", event.Type, event.Data)
		}
	}
}

// eventData decodes the data of a stream event.
func eventData(t *testing.T, event events.Event) map[string]any {
	t.Helper()
	var data map[string]any
	if err := json.Unmarshal(event.Data, &data); err != nil {
		t.Fatalf("the data of the %q event is not an object: %v\n%s", event.Type, err, event.Data)
	}
	return data
}

// items returns the "items" of a list response.
func items(t *testing.T, response *testkit.Response) []map[string]any {
	t.Helper()
	document, _ := response.JSON.(map[string]any)
	list, ok := document["items"].([]any)
	if !ok {
		t.Fatalf("the response has no items: %s", response.Body)
	}
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		out = append(out, item.(map[string]any))
	}
	return out
}

// number reads a JSON number of a decoded response.
func number(t *testing.T, value any) int {
	t.Helper()
	n, ok := value.(json.Number)
	if !ok {
		t.Fatalf("%v (%T) is not a number", value, value)
	}
	i, err := n.Int64()
	if err != nil {
		t.Fatalf("%v is not a whole number", value)
	}
	return int(i)
}

// titles lists the titles of a list response, in order.
func titles(t *testing.T, response *testkit.Response) string {
	t.Helper()
	var out []string
	for _, item := range items(t, response) {
		out = append(out, item["title"].(string))
	}
	return strings.Join(out, ",")
}

// fieldCodes lists "field:code" for every field error of a problem response.
func fieldCodes(response *testkit.Response) []string {
	document, _ := response.JSON.(map[string]any)
	list, _ := document["errors"].([]any)
	var out []string
	for _, entry := range list {
		fieldError, _ := entry.(map[string]any)
		out = append(out, fieldError["field"].(string)+":"+fieldError["code"].(string))
	}
	return out
}
