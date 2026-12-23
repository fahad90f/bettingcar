package notifications_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// Every operation of this domain needs a session.
func TestOperationsRequireASession(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	id := uuid.NewString()

	for _, request := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/v1/me/notifications", nil},
		{http.MethodPost, "/v1/me/notifications/" + id + "/read", nil},
		{http.MethodPost, "/v1/me/notifications/read-all", nil},
		{http.MethodGet, "/v1/me/notification-preferences", nil},
		{http.MethodPut, "/v1/me/notification-preferences", map[string]any{"preferences": []map[string]any{
			{"type": "outbid", "in_app": true, "email": false}}}},
		{http.MethodGet, "/v1/me/events", nil},
	} {
		response := h.Do(t, request.method, request.path, request.body)
		if response.Status != http.StatusUnauthorized || response.Code() != "unauthenticated" {
			t.Errorf("%s %s without a session: %d %s", request.method, request.path, response.Status, response.Code())
		}
	}
	if got := count(t, h, `SELECT count(*) FROM notification_preferences`); got != 0 {
		t.Errorf("a visitor stored %d preferences", got)
	}
}

// The inbox is the caller's own: newest first, paged, with the unread count of the
// whole inbox whatever the page and the filter.
func TestListNotifications(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user, other := h.VerifiedUser(t), h.VerifiedUser(t)
	client := h.SignIn(t, user)

	empty := client.GET(t, "/v1/me/notifications").RequireStatus(t, http.StatusOK)
	document := empty.JSON.(map[string]any)
	if len(items(t, empty)) != 0 || number(t, document["unread_count"]) != 0 || number(t, document["page"].(map[string]any)["total"]) != 0 {
		t.Errorf("empty inbox: %s", empty.Body)
	}
	if got := empty.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}

	// Five of the caller's, oldest first by age; the second and fourth are read.
	insertNotification(t, h, user.ID, "e", 5*time.Hour, false)
	insertNotification(t, h, user.ID, "d", 4*time.Hour, true)
	insertNotification(t, h, user.ID, "c", 3*time.Hour, false)
	insertNotification(t, h, user.ID, "b", 2*time.Hour, true)
	insertNotification(t, h, user.ID, "a", time.Hour, false)
	// Somebody else's inbox is busier and none of the caller's business.
	for range 7 {
		insertNotification(t, h, other.ID, "theirs", time.Minute, false)
	}

	all := client.GET(t, "/v1/me/notifications").RequireStatus(t, http.StatusOK)
	if got := titles(t, all); got != "a,b,c,d,e" {
		t.Errorf("order = %s, want the newest first", got)
	}
	document = all.JSON.(map[string]any)
	page := document["page"].(map[string]any)
	if number(t, document["unread_count"]) != 3 || number(t, page["total"]) != 5 ||
		number(t, page["page"]) != 1 || number(t, page["page_size"]) != 24 || number(t, page["total_pages"]) != 1 {
		t.Errorf("counts: %s", all.Body)
	}
	first := items(t, all)[0]
	if first["type"] != "outbid" || first["link_path"] != "/lots/024-2022-honda-civic-rs" || first["read_at"] != nil {
		t.Errorf("item: %v", first)
	}
	if read := items(t, all)[1]; read["read_at"] == nil {
		t.Errorf("a read notification has no read_at: %v", read)
	}

	// Paging keeps the order and the totals; the unread count stays the inbox's.
	second := client.GET(t, "/v1/me/notifications?page=2&page_size=2").RequireStatus(t, http.StatusOK)
	document = second.JSON.(map[string]any)
	page = document["page"].(map[string]any)
	if titles(t, second) != "c,d" || number(t, page["total"]) != 5 || number(t, page["total_pages"]) != 3 ||
		number(t, document["unread_count"]) != 3 {
		t.Errorf("page 2 of 3: %s", second.Body)
	}
	beyond := client.GET(t, "/v1/me/notifications?page=9&page_size=2").RequireStatus(t, http.StatusOK)
	if len(items(t, beyond)) != 0 || number(t, beyond.JSON.(map[string]any)["unread_count"]) != 3 {
		t.Errorf("a page past the end: %s", beyond.Body)
	}

	unread := client.GET(t, "/v1/me/notifications?unread=true").RequireStatus(t, http.StatusOK)
	document = unread.JSON.(map[string]any)
	if titles(t, unread) != "a,c,e" || number(t, document["page"].(map[string]any)["total"]) != 3 || number(t, document["unread_count"]) != 3 {
		t.Errorf("unread only: %s", unread.Body)
	}
	if got := titles(t, client.GET(t, "/v1/me/notifications?unread=false").RequireStatus(t, http.StatusOK)); got != "a,b,c,d,e" {
		t.Errorf("unread=false: %s", got)
	}

	// The other person sees their own seven and nothing else.
	theirs := h.SignIn(t, other).GET(t, "/v1/me/notifications?page_size=60").RequireStatus(t, http.StatusOK)
	if got := len(items(t, theirs)); got != 7 || number(t, theirs.JSON.(map[string]any)["unread_count"]) != 7 {
		t.Errorf("the other inbox has %d items: %s", got, theirs.Body)
	}

	for _, query := range []string{"page=0", "page=x", "page_size=0", "page_size=61", "unread=yes", "unread=1"} {
		response := client.GET(t, "/v1/me/notifications?"+query)
		if response.Status != http.StatusBadRequest || response.Code() != "validation_failed" {
			t.Errorf("?%s: %d %s, want 400 validation_failed", query, response.Status, response.Code())
		}
	}
}

// Marking read is idempotent, keeps the first time, and reaches only the caller's
// own notifications: somebody else's answers 404 and stays unread.
func TestMarkNotificationRead(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user, other := h.VerifiedUser(t), h.VerifiedUser(t)
	client := h.SignIn(t, user)
	mine := insertNotification(t, h, user.ID, "mine", time.Hour, false)
	untouched := insertNotification(t, h, user.ID, "also mine", time.Hour, false)
	theirs := insertNotification(t, h, other.ID, "theirs", time.Hour, false)

	readAt := func(id uuid.UUID) *time.Time {
		t.Helper()
		var at *time.Time
		if err := h.Pool.QueryRow(context.Background(), `SELECT read_at FROM notifications WHERE id = $1`, id).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}

	client.POST(t, "/v1/me/notifications/"+mine.String()+"/read", nil).RequireStatus(t, http.StatusOK)
	first := readAt(mine)
	if first == nil {
		t.Fatal("the notification is still unread")
	}
	client.POST(t, "/v1/me/notifications/"+mine.String()+"/read", nil).RequireStatus(t, http.StatusOK)
	if again := readAt(mine); again == nil || !again.Equal(*first) {
		t.Errorf("read_at moved from %v to %v on the second call", first, again)
	}
	if readAt(untouched) != nil {
		t.Error("marking one notification read marked another")
	}

	// Somebody else's notification, and one that does not exist, look the same.
	for name, id := range map[string]string{"another person's": theirs.String(), "an unknown": uuid.NewString()} {
		response := client.POST(t, "/v1/me/notifications/"+id+"/read", nil)
		if response.Status != http.StatusNotFound || response.Code() != "not_found" {
			t.Errorf("%s notification: %d %s, want 404 not_found", name, response.Status, response.Code())
		}
	}
	if readAt(theirs) != nil {
		t.Error("another person's notification was marked read")
	}

	if response := client.POST(t, "/v1/me/notifications/not-a-uuid/read", nil); response.Status != http.StatusBadRequest {
		t.Errorf("an id that is not a UUID: %d, want 400", response.Status)
	}
	// A state change needs the session's CSRF token.
	forged := client.POST(t, "/v1/me/notifications/"+untouched.String()+"/read", nil, testkit.WithoutCSRF())
	if forged.Status != http.StatusForbidden || forged.Code() != "csrf_invalid" || readAt(untouched) != nil {
		t.Errorf("without the CSRF token: %d %s", forged.Status, forged.Code())
	}

	inbox := client.GET(t, "/v1/me/notifications").RequireStatus(t, http.StatusOK)
	if got := number(t, inbox.JSON.(map[string]any)["unread_count"]); got != 1 {
		t.Errorf("unread_count = %d, want 1", got)
	}
}

// Read-all marks the caller's unread notifications, keeps the times of those
// already read, and leaves every other inbox alone.
func TestMarkAllNotificationsRead(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user, other := h.VerifiedUser(t), h.VerifiedUser(t)
	client := h.SignIn(t, user)
	insertNotification(t, h, user.ID, "one", 3*time.Hour, false)
	insertNotification(t, h, user.ID, "two", 2*time.Hour, false)
	earlier := insertNotification(t, h, user.ID, "read before", 5*time.Hour, true)
	insertNotification(t, h, other.ID, "theirs", time.Hour, false)

	var before time.Time
	if err := h.Pool.QueryRow(context.Background(), `SELECT read_at FROM notifications WHERE id = $1`, earlier).Scan(&before); err != nil {
		t.Fatal(err)
	}

	if forged := client.POST(t, "/v1/me/notifications/read-all", nil, testkit.WithoutCSRF()); forged.Status != http.StatusForbidden {
		t.Errorf("without the CSRF token: %d", forged.Status)
	}
	if got := count(t, h, `SELECT count(*) FROM notifications WHERE user_id = $1 AND read_at IS NULL`, user.ID); got != 2 {
		t.Fatalf("a refused request marked notifications read: %d unread", got)
	}

	client.POST(t, "/v1/me/notifications/read-all", nil).RequireStatus(t, http.StatusOK)
	client.POST(t, "/v1/me/notifications/read-all", nil).RequireStatus(t, http.StatusOK) // nothing left: still fine

	if got := count(t, h, `SELECT count(*) FROM notifications WHERE user_id = $1 AND read_at IS NULL`, user.ID); got != 0 {
		t.Errorf("%d of the caller's notifications are still unread", got)
	}
	var after time.Time
	if err := h.Pool.QueryRow(context.Background(), `SELECT read_at FROM notifications WHERE id = $1`, earlier).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if !after.Equal(before) {
		t.Errorf("read_at of a notification read earlier moved from %v to %v", before, after)
	}
	if got := count(t, h, `SELECT count(*) FROM notifications WHERE user_id = $1 AND read_at IS NULL`, other.ID); got != 1 {
		t.Errorf("another person's inbox has %d unread notifications, want its 1", got)
	}
	inbox := client.GET(t, "/v1/me/notifications?unread=true").RequireStatus(t, http.StatusOK)
	if len(items(t, inbox)) != 0 || number(t, inbox.JSON.(map[string]any)["unread_count"]) != 0 {
		t.Errorf("after read-all: %s", inbox.Body)
	}
}
