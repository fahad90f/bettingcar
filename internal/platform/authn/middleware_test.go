package authn

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
)

func TestAnonymousRequests(t *testing.T) {
	a := newApp(t)

	if r := a.get("/whoami", ""); r.status != 200 || r.body["authenticated"] != false {
		t.Errorf("/whoami without a session: %d %v", r.status, r.body)
	}
	for _, path := range []string{"/user", "/verified", "/email-verified", "/staff/payouts", "/fresh"} {
		a.want(a.get(path, ""), http.StatusUnauthorized, "unauthenticated")
	}
	// A visitor's state-changing request needs the visitor's CSRF pair.
	a.want(a.request("POST", "/public", "", ""), http.StatusForbidden, "csrf_invalid")
	cookie, csrf := a.visitorPair()
	a.want(a.visitor("POST", "/public", cookie, csrf), 200, "")
}

func TestAuthenticateAttachesThePrincipal(t *testing.T) {
	a := newApp(t)
	userID := newUser(t, user{emailVerified: true})
	token, session := signIn(t, userID)

	r := a.get("/whoami", token)
	if r.status != 200 {
		t.Fatalf("status %d: %v", r.status, r.body)
	}
	want := map[string]any{
		"authenticated":  true,
		"user_id":        userID.String(),
		"session_id":     session.ID.String(),
		"status":         "active",
		"is_staff":       false,
		"email_verified": true,
		"phone_verified": false,
		"auth_method":    "password",
		"mfa_verified":   false,
		"csrf_token":     session.CSRFToken,
	}
	for key, value := range want {
		if r.body[key] != value {
			t.Errorf("%s = %v, want %v", key, r.body[key], value)
		}
	}
	if roles, _ := r.body["roles"].([]any); len(roles) != 0 {
		t.Errorf("roles = %v, want none for a member", r.body["roles"])
	}
	if email, _ := r.body["email"].(string); !strings.HasSuffix(email, "@demo.alder.example") {
		t.Errorf("email = %v", r.body["email"])
	}
	a.want(a.get("/user", token), 200, "")
}

func TestCookiesThatCannotBeSessions(t *testing.T) {
	a := newApp(t)
	token, _ := signIn(t, newUser(t, verifiedMember()))

	invalid := map[string]string{
		"unknown token":           strings.Repeat("A", 43),
		"valid token, one letter": flipLastChar(token),
		"too short":               token[:42],
		"too long":                token + "A",
		"not base64url":           strings.Repeat("!", 43),
		"sql":                     "' OR '1'='1",
	}
	for name, value := range invalid {
		t.Run(name, func(t *testing.T) {
			if r := a.get("/whoami", value); r.status != 200 || r.body["authenticated"] != false {
				t.Errorf("/whoami: %d %v, want an anonymous request that still succeeds", r.status, r.body)
			}
			a.want(a.get("/user", value), http.StatusUnauthorized, "unauthenticated")
		})
	}
}

func flipLastChar(token string) string {
	last := byte('A')
	if token[len(token)-1] == 'A' {
		last = 'B'
	}
	return token[:len(token)-1] + string(last)
}

func TestRequireVerified(t *testing.T) {
	a := newApp(t)
	const (
		both  = "Verify your email address and mobile number to continue."
		email = "Verify your email address to continue."
		phone = "Verify your mobile number to continue."
	)
	tests := []struct {
		name string
		user user
		path string
		// what the refusal names as missing; nil when the request is admitted
		missing []any
		detail  string
	}{
		{"contact: nothing verified", user{}, "/verified", []any{"email", "phone"}, both},
		{"contact: email only", user{emailVerified: true}, "/verified", []any{"phone"}, phone},
		{"contact: phone only", user{phoneVerified: true}, "/verified", []any{"email"}, email},
		{"contact: both", verifiedMember(), "/verified", nil, ""},

		{"email: nothing verified", user{}, "/email-verified", []any{"email"}, email},
		{"email: phone only", user{phoneVerified: true}, "/email-verified", []any{"email"}, email},
		{"email: email only is enough", user{emailVerified: true}, "/email-verified", nil, ""},
		{"email: both", verifiedMember(), "/email-verified", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			token, _ := signIn(t, newUser(t, tt.user))
			r := a.get(tt.path, token)
			if tt.missing == nil {
				a.want(r, 200, "")
				return
			}
			a.want(r, http.StatusForbidden, "verification_required")
			if got, _ := r.body["missing"].([]any); !slices.Equal(got, tt.missing) {
				t.Errorf("missing = %v, want %v", r.body["missing"], tt.missing)
			}
			if r.body["detail"] != tt.detail {
				t.Errorf("detail = %v, want %q", r.body["detail"], tt.detail)
			}
		})
	}
}

func TestRequireStaff(t *testing.T) {
	a := newApp(t)
	ctx := context.Background()

	t.Run("a member is forbidden", func(t *testing.T) {
		token, _ := signIn(t, newUser(t, verifiedMember()))
		a.want(a.get("/staff/payouts", token), http.StatusForbidden, "forbidden")
	})

	t.Run("staff without the permission is forbidden, with or without MFA", func(t *testing.T) {
		token, session := signIn(t, newUser(t, staff(authz.RoleReviewer)))
		a.want(a.get("/staff/payouts", token), http.StatusForbidden, "forbidden")
		if err := a.auth.Sessions.MarkMFA(ctx, pool, session.ID, MFATOTP); err != nil {
			t.Fatal(err)
		}
		a.want(a.get("/staff/payouts", token), http.StatusForbidden, "forbidden")
	})

	t.Run("the permission needs a second factor", func(t *testing.T) {
		token, session := signIn(t, newUser(t, staff(authz.RoleFinance)))
		a.want(a.get("/staff/payouts", token), http.StatusForbidden, "mfa_required")

		if err := a.auth.Sessions.MarkMFA(ctx, pool, session.ID, MFATOTP); err != nil {
			t.Fatal(err)
		}
		a.want(a.get("/staff/payouts", token), 200, "")
		// Finance may release payouts but not look up users.
		a.want(a.get("/staff/users", token), http.StatusForbidden, "forbidden")
	})

	t.Run("a second factor verified at sign-in counts", func(t *testing.T) {
		token, _ := signInWith(t, CreateParams{UserID: newUser(t, staff(authz.RoleAdmin)), Method: MethodPasskey, MFAMethod: MFAPasskey})
		a.want(a.get("/staff/payouts", token), 200, "")
		a.want(a.get("/staff/users", token), 200, "")
	})

	t.Run("several roles combine", func(t *testing.T) {
		token, _ := signInWith(t, CreateParams{
			UserID: newUser(t, staff(authz.RoleSupport, authz.RoleFinance)), Method: MethodPassword, MFAMethod: MFATOTP,
		})
		a.want(a.get("/staff/payouts", token), 200, "")
		a.want(a.get("/staff/users", token), 200, "")
		if roles := a.get("/whoami", token).body["roles"]; fmt.Sprint(roles) != "[finance support]" {
			t.Errorf("roles = %v, want them sorted", roles)
		}
	})

	t.Run("a role taken away stops working at once", func(t *testing.T) {
		userID := newUser(t, staff(authz.RoleFinance))
		token, _ := signInWith(t, CreateParams{UserID: userID, Method: MethodPassword, MFAMethod: MFATOTP})
		a.want(a.get("/staff/payouts", token), 200, "")
		exec(t, `DELETE FROM staff_roles WHERE user_id = $1`, userID)
		a.want(a.get("/staff/payouts", token), http.StatusForbidden, "forbidden")
	})
}

func TestRequireFreshAuth(t *testing.T) {
	a := newApp(t)
	ctx := context.Background()

	token, session := signIn(t, newUser(t, verifiedMember()))
	a.want(a.get("/fresh", token), 200, "")

	exec(t, `UPDATE sessions SET reauthenticated_at = now() - interval '4 minutes' WHERE id = $1`, session.ID)
	a.want(a.get("/fresh", token), 200, "")

	exec(t, `UPDATE sessions SET reauthenticated_at = now() - interval '6 minutes' WHERE id = $1`, session.ID)
	a.want(a.get("/fresh", token), http.StatusForbidden, "reauth_required")
	// An ordinary route is unaffected.
	a.want(a.get("/user", token), 200, "")

	if err := a.auth.Sessions.MarkReauthenticated(ctx, pool, session.ID); err != nil {
		t.Fatal(err)
	}
	a.want(a.get("/fresh", token), 200, "")
}

func TestRecoverySessionsAreNotFresh(t *testing.T) {
	a := newApp(t)
	ctx := context.Background()

	// A session opened through account recovery has presented no credential yet.
	token, session := signInWith(t, CreateParams{UserID: newUser(t, verifiedMember()), Method: MethodRecovery})
	a.want(a.get("/user", token), 200, "")
	a.want(a.get("/fresh", token), http.StatusForbidden, "reauth_required")

	// Passing a second factor is a fresh proof of identity.
	if err := a.auth.Sessions.MarkMFA(ctx, pool, session.ID, MFARecoveryCode); err != nil {
		t.Fatal(err)
	}
	a.want(a.get("/fresh", token), 200, "")
}

func TestVerifyCSRF(t *testing.T) {
	a := newApp(t)
	token, session := signIn(t, newUser(t, verifiedMember()))
	_, other := signIn(t, newUser(t, verifiedMember()))

	tests := []struct {
		name   string
		method string
		csrf   string
		status int
		code   string
	}{
		{"read without a token", "GET", "", 200, ""},
		{"write with the token", "POST", session.CSRFToken, 200, ""},
		{"delete with the token", "DELETE", session.CSRFToken, 200, ""},
		{"write without a token", "POST", "", 403, "csrf_invalid"},
		{"delete without a token", "DELETE", "", 403, "csrf_invalid"},
		{"write with a wrong token", "POST", strings.Repeat("A", 43), 403, "csrf_invalid"},
		{"write with another session's token", "POST", other.CSRFToken, 403, "csrf_invalid"},
		{"write with a truncated token", "POST", session.CSRFToken[:42], 403, "csrf_invalid"},
		{"write with the session token as CSRF token", "POST", token, 403, "csrf_invalid"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a.want(a.request(tt.method, "/user", token, tt.csrf), tt.status, tt.code)
		})
	}

	// The check also covers routes that do not require a user: a session is present.
	a.want(a.request("POST", "/public", token, ""), http.StatusForbidden, "csrf_invalid")
	a.want(a.request("POST", "/public", token, session.CSRFToken), 200, "")
}

func TestCSRFTokenIsNeverSentInACookieOrHeader(t *testing.T) {
	a := newApp(t)
	token, session := signIn(t, newUser(t, verifiedMember()))
	for _, path := range []string{"/user", "/whoami"} {
		r := a.get(path, token)
		for name, values := range r.header {
			if strings.Contains(strings.Join(values, ","), session.CSRFToken) {
				t.Errorf("%s: the CSRF token appears in the %s response header", path, name)
			}
		}
	}
	if strings.Contains(a.logs.String(), session.CSRFToken) || strings.Contains(a.logs.String(), token) {
		t.Error("a session or CSRF token was written to the log")
	}
}

func TestAccessLogNamesTheUser(t *testing.T) {
	a := newApp(t)
	userID := newUser(t, verifiedMember())
	token, _ := signIn(t, userID)
	a.get("/user", token)
	if !strings.Contains(a.logs.String(), `"user_id":"`+userID.String()+`"`) {
		t.Errorf("the access log does not carry the user id:\n%s", a.logs.String())
	}
}

// brokenDB fails every query, as the database would during an outage.
type brokenDB struct{}

func (brokenDB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errors.New("connection refused")
}
func (brokenDB) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errors.New("connection refused")
}
func (brokenDB) QueryRow(context.Context, string, ...any) pgx.Row { return brokenRow{} }

type brokenRow struct{}

func (brokenRow) Scan(...any) error { return errors.New("connection refused") }

func TestAuthenticateNeverFailsTheRequest(t *testing.T) {
	token, _ := signIn(t, newUser(t, verifiedMember()))
	auth := New(config.ForTest(), brokenDB{})

	var sawPrincipal bool
	handler := auth.Authenticate(func(w http.ResponseWriter, r *http.Request) error {
		_, sawPrincipal = PrincipalFrom(r.Context())
		return httpx.OK(w)
	})
	req := httptest.NewRequest("GET", "/v1/auctions", nil)
	req.AddCookie(&http.Cookie{Name: auth.Cookies.Name, Value: token})
	rec := httptest.NewRecorder()

	if err := handler(rec, req); err != nil {
		t.Fatalf("Authenticate returned %v; a public page must still load when sessions cannot be read", err)
	}
	if rec.Code != 200 || sawPrincipal {
		t.Errorf("status %d, principal attached = %v; want an anonymous request", rec.Code, sawPrincipal)
	}
}

func TestSessionCookieOverHTTP(t *testing.T) {
	// The whole round trip as a browser does it: the server sets the cookie, the
	// client's jar returns it, signing out clears it.
	cfg := config.ForTest()
	auth := New(cfg, pool)
	userID := newUser(t, verifiedMember())

	router := httpx.NewRouter(httpx.RouterOptions{})
	api := router.Group(auth.Authenticate, VerifyCSRF)
	api.Handle("POST /sign-in", func(w http.ResponseWriter, r *http.Request) error {
		token, session, err := auth.Sessions.Create(r.Context(), pool, CreateParams{
			UserID: userID, Method: MethodPassword, IP: httpx.ClientIPFrom(r.Context()), UserAgent: r.UserAgent(),
		})
		if err != nil {
			return err
		}
		auth.Cookies.Set(w, token, session.AbsoluteExpiresAt)
		return httpx.JSON(w, 200, map[string]string{"csrf_token": session.CSRFToken})
	})
	api.Handle("POST /sign-out", func(w http.ResponseWriter, r *http.Request) error {
		p, _ := PrincipalFrom(r.Context())
		if err := auth.Sessions.Revoke(r.Context(), pool, p.SessionID, "signed out"); err != nil {
			return err
		}
		auth.Cookies.Clear(w)
		return httpx.NoContent(w)
	}, RequireUser)
	api.Handle("GET /whoami", whoami)
	api.Handle("GET /session", func(w http.ResponseWriter, r *http.Request) error {
		return httpx.JSON(w, 200, map[string]string{"csrf_token": auth.CSRF.Issue(w, r)})
	})

	server := httptest.NewServer(router)
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	post := func(path, csrf string) *http.Response {
		req, _ := http.NewRequest("POST", server.URL+path, nil)
		req.Header.Set(HeaderCSRFToken, csrf)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		return resp
	}
	authenticated := func() bool {
		resp, err := client.Get(server.URL + "/whoami")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var body map[string]any
		if err := decodeJSON(resp, &body); err != nil {
			t.Fatal(err)
		}
		return body["authenticated"] == true
	}

	if authenticated() {
		t.Fatal("authenticated before signing in")
	}
	// A visitor reads the session endpoint first: signing in changes state, so it
	// needs the visitor's CSRF token.
	visitorResp, err := client.Get(server.URL + "/session")
	if err != nil {
		t.Fatal(err)
	}
	var visitor map[string]string
	if err := decodeJSON(visitorResp, &visitor); err != nil {
		t.Fatal(err)
	}
	_ = visitorResp.Body.Close()
	if refused := post("/sign-in", ""); refused.StatusCode != http.StatusForbidden {
		t.Fatalf("sign-in without the visitor's token: %d, want 403", refused.StatusCode)
	}
	resp := post("/sign-in", visitor["csrf_token"])
	var signedIn map[string]string
	if err := decodeJSON(resp, &signedIn); err != nil || resp.StatusCode != 200 {
		t.Fatalf("sign-in: %d %v", resp.StatusCode, err)
	}
	if !authenticated() {
		t.Fatal("the cookie set at sign-in did not authenticate the next request")
	}
	if resp := post("/sign-out", signedIn["csrf_token"]); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("sign-out: %d", resp.StatusCode)
	}
	if authenticated() {
		t.Error("still authenticated after signing out")
	}
	for _, cookie := range jar.Cookies(mustParseURL(t, server.URL)) {
		if cookie.Name == auth.Cookies.Name {
			t.Error("the browser still holds the session cookie after sign-out")
		}
	}
}
