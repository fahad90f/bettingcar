package identity_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"

	"github.com/fahad90f/bettingcar/internal/identity"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// A password the policy accepts, and another for changes.
const (
	goodPassword  = "correct horse battery staple"
	otherPassword = "a longer passphrase than before"
)

// obj reads a response body as a JSON object.
func obj(t testing.TB, r *testkit.Response) map[string]any {
	t.Helper()
	m, ok := r.JSON.(map[string]any)
	if !ok {
		t.Fatalf("the %d response is not a JSON object: %s", r.Status, r.Body)
	}
	return m
}

// want checks the status and, for a refusal, the problem code.
func want(t testing.TB, r *testkit.Response, status int, code string) *testkit.Response {
	t.Helper()
	if r.Status != status || r.Code() != code {
		t.Fatalf("got %d %q, want %d %q\nbody: %s", r.Status, r.Code(), status, code, r.Body)
	}
	return r
}

// exec runs a statement that arranges the database for a test.
func exec(t testing.TB, h *testkit.Harness, sql string, args ...any) {
	t.Helper()
	if _, err := h.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// scalar reads one value.
func scalar[T any](t testing.TB, h *testkit.Harness, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := h.Pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

// member is an account that signed up through the API.
type member struct {
	ID       uuid.UUID
	Email    string
	Password string
	Client   *testkit.Client
}

var memberSeq atomic.Int64

func init() { memberSeq.Store(time.Now().UnixNano()) }

func uniqueEmail(prefix string) string {
	return fmt.Sprintf("%s-%d@test.alder.example", prefix, memberSeq.Add(1))
}

// signUp creates an account through the API and returns it with the client that
// holds its session.
func signUp(t testing.TB, h *testkit.Harness) member {
	t.Helper()
	client := h.NewClient()
	email := uniqueEmail("member")
	created := client.POST(t, "/v1/auth/sign-up", map[string]any{
		"email": email, "password": goodPassword, "display_name": "Test Member",
	}).RequireStatus(t, http.StatusCreated)
	id := uuid.MustParse(obj(t, created)["user"].(map[string]any)["id"].(string))
	return member{ID: id, Email: email, Password: goodPassword, Client: client}
}

// setPassword gives a fixture account a password.
func setPassword(t testing.TB, h *testkit.Harness, userID uuid.UUID, password string) {
	t.Helper()
	hash, err := identity.HashPassword(h.Config, password)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, h, `UPDATE users SET password_hash = $2, password_changed_at = now() WHERE id = $1`, userID, hash)
}

// signIn signs in over HTTP with a fresh client and returns it with the answer.
func signIn(t testing.TB, h *testkit.Harness, email, password string) (*testkit.Client, *testkit.Response) {
	t.Helper()
	client := h.NewClient()
	return client, client.POST(t, "/v1/auth/sign-in", map[string]any{"email": email, "password": password})
}

// session reads GET /v1/session.
func session(t testing.TB, c *testkit.Client) map[string]any {
	t.Helper()
	return obj(t, c.GET(t, "/v1/session").RequireStatus(t, http.StatusOK))
}

// cookieOf returns the cookie a response set under name, or nil.
func cookieOf(r *testkit.Response, name string) *http.Cookie {
	for _, cookie := range (&http.Response{Header: r.Header}).Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	return nil
}

// lastMessage returns the newest captured message to an address, read through the
// local mailbox the way an end-to-end test would.
func lastMessage(t testing.TB, h *testkit.Harness, to, template string) map[string]any {
	t.Helper()
	list := obj(t, h.NewClient().GET(t, "/v1/dev/mailbox?to="+url.QueryEscape(to)).RequireStatus(t, http.StatusOK))
	for _, item := range list["items"].([]any) {
		message := item.(map[string]any)
		if message["template"] == template {
			return message
		}
	}
	t.Fatalf("no %s message to %s in the mailbox: %v", template, to, list["items"])
	return nil
}

// linkToken returns the token of the first link in a captured message.
func linkToken(t testing.TB, message map[string]any) string {
	t.Helper()
	links, _ := message["links"].([]any)
	for _, link := range links {
		u, err := url.Parse(link.(string))
		if err == nil && u.Query().Get("token") != "" {
			return u.Query().Get("token")
		}
	}
	t.Fatalf("the message carries no link with a token: %v", message)
	return ""
}

// messageCode returns the one-time code of a captured message.
func messageCode(t testing.TB, message map[string]any) string {
	t.Helper()
	codes, _ := message["codes"].([]any)
	if len(codes) != 1 {
		t.Fatalf("the message carries %d codes, want 1: %v", len(codes), message)
	}
	return codes[0].(string)
}

// dbNow is the database clock, which decides every expiry.
func dbNow(t testing.TB, h *testkit.Harness) time.Time {
	t.Helper()
	return scalar[time.Time](t, h, `SELECT clock_timestamp()`)
}

// totpAt returns the code an authenticator shows for secret, offset periods away
// from now.
func totpAt(t testing.TB, h *testkit.Harness, secret string, offset int) string {
	t.Helper()
	code, err := totp.GenerateCode(secret, dbNow(t, h).Add(time.Duration(offset)*30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// enrollTOTP sets an authenticator up for the client's account and returns its
// secret and recovery codes. The session must be fresh.
func enrollTOTP(t testing.TB, h *testkit.Harness, c *testkit.Client) (secret string, recoveryCodes []string) {
	t.Helper()
	enrolled := obj(t, c.POST(t, "/v1/me/totp/enroll", nil).RequireStatus(t, http.StatusOK))
	secret = enrolled["secret"].(string)
	confirmed := obj(t, c.POST(t, "/v1/me/totp/confirm", map[string]any{"code": totpAt(t, h, secret, 0)}).RequireStatus(t, http.StatusOK))
	for _, code := range confirmed["recovery_codes"].([]any) {
		recoveryCodes = append(recoveryCodes, code.(string))
	}
	return secret, recoveryCodes
}

// nextCode returns a code for the time step after the one last used, which the
// server accepts thanks to its tolerance for clock skew. Tests use it to present
// a second valid code without waiting thirty seconds.
func nextCode(t testing.TB, h *testkit.Harness, secret string) string {
	t.Helper()
	return totpAt(t, h, secret, 1)
}

// notices returns the queued notifications of a type for a user.
func notices(t testing.TB, h *testkit.Harness, userID uuid.UUID, noticeType string) []map[string]any {
	t.Helper()
	rows, err := h.Pool.Query(context.Background(), `
		SELECT payload FROM jobs
		WHERE kind = 'notification.dispatch' AND payload->>'user_id' = $1 AND payload->>'type' = $2
		ORDER BY id`, userID.String(), noticeType)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var notice map[string]any
		if err := json.Unmarshal(raw, &notice); err != nil {
			t.Fatal(err)
		}
		out = append(out, notice)
	}
	return out
}

// securityEvents lists the events of the account-security notices sent to a user.
func securityEvents(t testing.TB, h *testkit.Harness, userID uuid.UUID) []string {
	t.Helper()
	var events []string
	for _, notice := range notices(t, h, userID, "account_security") {
		events = append(events, notice["data"].(map[string]any)["event"].(string))
	}
	return events
}

// auditActions lists the audit actions recorded about a target, oldest first.
func auditActions(t testing.TB, h *testkit.Harness, targetType string, targetID uuid.UUID) []string {
	t.Helper()
	return scalar[[]string](t, h, `
		SELECT COALESCE(array_agg(action ORDER BY id), '{}') FROM audit_log WHERE target_type = $1 AND target_id = $2`,
		targetType, targetID.String())
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func joined(list []string) string { return strings.Join(list, ",") }

func toJSON(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(raw)
}

// identityCode is the code an authenticator shows for secret at a time.
func identityCode(secret string, at time.Time) (string, error) {
	return totp.GenerateCode(secret, at)
}
