package authn

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/pg/pgtest"
)

// pool is one migrated database shared by the tests of this package. Tests do not
// interfere with each other because each creates its own users.
var pool *pgxpool.Pool

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	url, drop, err := pgtest.CreateMigrated(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer drop()
	if pool, err = pg.Connect(ctx, url); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer pool.Close()
	return m.Run()
}

// user describes an account to create.
type user struct {
	emailVerified bool
	phoneVerified bool
	status        string
	roles         []string
}

func verifiedMember() user { return user{emailVerified: true, phoneVerified: true} }

func staff(roles ...string) user {
	return user{emailVerified: true, phoneVerified: true, roles: roles}
}

// newUser inserts an account and returns its id.
func newUser(t *testing.T, u user) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	if u.status == "" {
		u.status = StatusActive
	}
	tag := strings.ToLower(rand.Text()[:12])
	var id uuid.UUID
	err := pool.QueryRow(ctx, `
		INSERT INTO users (email, display_name, status, email_verified_at, phone_e164, phone_verified_at)
		VALUES ($1, $2, $3,
		        CASE WHEN $4 THEN now() END,
		        $5,
		        CASE WHEN $6 THEN now() END)
		RETURNING id`,
		tag+"@demo.alder.example", "User "+tag, u.status, u.emailVerified, randomPhone(), u.phoneVerified).Scan(&id)
	if err != nil {
		t.Fatalf("creating user: %v", err)
	}
	for _, role := range u.roles {
		grant(t, id, role)
	}
	return id
}

func randomPhone() string {
	var b [8]byte
	rand.Read(b[:])
	digits := make([]byte, 10)
	for i := range digits {
		digits[i] = '0' + b[i%8]%10
	}
	return "+923" + string(digits)
}

func grant(t *testing.T, userID uuid.UUID, role string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `INSERT INTO staff_roles (user_id, role) VALUES ($1, $2)`, userID, role); err != nil {
		t.Fatalf("granting %s: %v", role, err)
	}
}

// exec runs a statement that adjusts a session or user for a test.
func exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	tag, err := pool.Exec(context.Background(), sql, args...)
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	if tag.RowsAffected() == 0 {
		t.Fatalf("%s: affected no rows", sql)
	}
}

func testStore() *SessionStore { return NewSessionStore(StoreOptions{DemoAllowed: true}) }

// signIn creates a password session for the user.
func signIn(t *testing.T, userID uuid.UUID) (token string, session Session) {
	t.Helper()
	return signInWith(t, CreateParams{UserID: userID, Method: MethodPassword})
}

func signInWith(t *testing.T, p CreateParams) (token string, session Session) {
	t.Helper()
	token, session, err := testStore().Create(context.Background(), pool, p)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return token, session
}

// app is the API under test: a router with one route per middleware, served over
// HTTP the way the real API is.
type app struct {
	t      *testing.T
	server *httptest.Server
	auth   *Authenticator
	logs   *strings.Builder
}

func newApp(t *testing.T) *app {
	t.Helper()
	cfg := config.ForTest()
	logs := &strings.Builder{}
	auth := New(cfg, pool)

	router := httpx.NewRouter(
		httpx.RouterOptions{Logger: slog.New(slog.NewJSONHandler(logs, nil))},
		httpx.RequestID, httpx.AccessLog, httpx.Recover)
	api := router.Group(auth.Authenticate, VerifyCSRF)

	done := func(w http.ResponseWriter, _ *http.Request) error { return httpx.OK(w) }
	api.Handle("GET /whoami", whoami)
	api.Handle("GET /session", func(w http.ResponseWriter, r *http.Request) error {
		// What the session endpoint does for a visitor.
		return httpx.JSON(w, http.StatusOK, map[string]any{"csrf_token": auth.CSRF.Issue(w, r)})
	})
	api.Handle("POST /public", done)
	api.Handle("POST /v1/webhooks/payments/{provider}", done)
	api.Handle("GET /user", done, RequireUser)
	api.Handle("POST /user", done, RequireUser)
	api.Handle("DELETE /user", done, RequireUser)
	api.Handle("GET /verified", done, RequireVerifiedContact)
	api.Handle("GET /email-verified", done, RequireVerifiedEmail)
	api.Handle("GET /staff/payouts", done, RequireStaff(authz.ReleasePayouts))
	api.Handle("GET /staff/users", done, RequireStaff(authz.ViewUsers))
	api.Handle("GET /fresh", done, RequireFreshAuth(5*time.Minute))

	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return &app{t: t, server: server, auth: auth, logs: logs}
}

// whoami returns what a session endpoint would: the principal, or anonymous.
func whoami(w http.ResponseWriter, r *http.Request) error {
	p, ok := PrincipalFrom(r.Context())
	if !ok {
		return httpx.JSON(w, http.StatusOK, map[string]any{"authenticated": false})
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{
		"authenticated":  true,
		"user_id":        p.UserID,
		"session_id":     p.SessionID,
		"email":          p.Email,
		"display_name":   p.DisplayName,
		"status":         p.UserStatus,
		"roles":          p.Roles,
		"is_staff":       p.IsStaff,
		"email_verified": p.EmailVerified,
		"phone_verified": p.PhoneVerified,
		"auth_method":    p.AuthMethod,
		"mfa_verified":   p.MFAVerified(),
		"csrf_token":     p.CSRFToken,
	})
}

// response is a decoded reply.
type response struct {
	status int
	header http.Header
	body   map[string]any
}

// code returns the problem code of an error response.
func (r response) code() string {
	code, _ := r.body["code"].(string)
	return code
}

// request sends a request with the given session token and CSRF token; either may
// be empty.
func (a *app) request(method, path, token, csrf string) response {
	a.t.Helper()
	var cookies []*http.Cookie
	if token != "" {
		cookies = append(cookies, &http.Cookie{Name: a.auth.Cookies.Name, Value: token})
	}
	return a.send(method, path, csrf, cookies...)
}

// visitor sends a request without a session, with the given alder_csrf cookie
// value and CSRF token; either may be empty.
func (a *app) visitor(method, path, cookie, csrf string) response {
	a.t.Helper()
	var cookies []*http.Cookie
	if cookie != "" {
		cookies = append(cookies, &http.Cookie{Name: a.auth.CSRF.CookieName, Value: cookie})
	}
	return a.send(method, path, csrf, cookies...)
}

// visitorPair asks the session route for a visitor's CSRF pair.
func (a *app) visitorPair() (cookie, token string) {
	a.t.Helper()
	r := a.send(http.MethodGet, "/session", "")
	token, _ = r.body["csrf_token"].(string)
	for _, c := range (&http.Response{Header: r.header}).Cookies() {
		if c.Name == a.auth.CSRF.CookieName {
			cookie = c.Value
		}
	}
	if cookie == "" || token == "" {
		a.t.Fatalf("the session route issued no pair: cookie %q, token %q", cookie, token)
	}
	return cookie, token
}

func (a *app) send(method, path, csrf string, cookies ...*http.Cookie) response {
	a.t.Helper()
	req, err := http.NewRequest(method, a.server.URL+path, nil)
	if err != nil {
		a.t.Fatal(err)
	}
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	if csrf != "" {
		req.Header.Set(HeaderCSRFToken, csrf)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	raw, err := io.ReadAll(resp.Body)
	if closeErr := resp.Body.Close(); err != nil || closeErr != nil {
		a.t.Fatal(err, closeErr)
	}
	out := response{status: resp.StatusCode, header: resp.Header}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out.body); err != nil {
			a.t.Fatalf("%s %s: response is not JSON: %s", method, path, raw)
		}
	}
	return out
}

// get is a GET with a session token.
func (a *app) get(path, token string) response {
	a.t.Helper()
	return a.request(http.MethodGet, path, token, "")
}

// want checks the status and, for errors, the problem code.
func (a *app) want(r response, status int, code string) {
	a.t.Helper()
	if r.status != status || r.code() != code {
		a.t.Errorf("got %d %q, want %d %q (body %v)", r.status, r.code(), status, code, r.body)
	}
}
