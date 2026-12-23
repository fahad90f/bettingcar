package authn

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
)

func TestAnonymousCSRFPair(t *testing.T) {
	cfg := config.ForTest()
	csrf := NewAnonymousCSRF(cfg)

	rec := httptest.NewRecorder()
	token := csrf.Issue(rec, httptest.NewRequest("GET", "/v1/session", nil))
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("Issue set %d cookies, want 1", len(cookies))
	}
	cookie := cookies[0]
	if cookie.Name != "alder_csrf" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode ||
		cookie.Path != "/" || cookie.Secure || cookie.Domain != "" || len(cookie.Value) != 43 {
		t.Errorf("cookie = %s", rec.Header().Get("Set-Cookie"))
	}

	// The token is what the architecture document says it is, so that another
	// implementation of the check would accept it.
	derive := hmac.New(sha256.New, cfg.URLSigningKey)
	derive.Write([]byte("alder derived key: anonymous csrf"))
	mac := hmac.New(sha256.New, derive.Sum(nil))
	mac.Write([]byte("anon-csrf:" + cookie.Value))
	if want := base64.RawURLEncoding.EncodeToString(mac.Sum(nil)); token != want {
		t.Errorf("token = %q, want %q", token, want)
	}
	if token == cookie.Value || strings.Contains(rec.Header().Get("Set-Cookie"), token) {
		t.Error("the token travels in the cookie")
	}

	// A visitor who already holds a cookie keeps it and gets the same token.
	again := httptest.NewRequest("GET", "/v1/session", nil)
	again.AddCookie(cookie)
	rec = httptest.NewRecorder()
	if got := csrf.Issue(rec, again); got != token || len(rec.Result().Cookies()) != 0 {
		t.Errorf("second Issue = %q with %d new cookies, want the same token and none", got, len(rec.Result().Cookies()))
	}

	// A value this server did not mint is replaced, never vouched for.
	planted := httptest.NewRequest("GET", "/v1/session", nil)
	planted.AddCookie(&http.Cookie{Name: "alder_csrf", Value: "chosen-by-someone-else"})
	rec = httptest.NewRecorder()
	replaced := csrf.Issue(rec, planted)
	if fresh := rec.Result().Cookies(); len(fresh) != 1 || fresh[0].Value == "chosen-by-someone-else" || replaced == csrf.Token("chosen-by-someone-else") {
		t.Error("a planted cookie value was kept")
	}

	// Two visitors never share a pair.
	if a, b := csrf.NewCookie(), csrf.NewCookie(); a.Value == b.Value || csrf.Token(a.Value) == csrf.Token(b.Value) {
		t.Error("two fresh pairs are equal")
	}
}

func TestAnonymousCSRFCookieFollowsTheSessionCookie(t *testing.T) {
	cfg := config.ForTest()
	cfg.SessionCookieName = "__Host-alder_session"
	cfg.CookieSecure = true
	csrf := NewAnonymousCSRF(cfg)

	rec := httptest.NewRecorder()
	csrf.Issue(rec, httptest.NewRequest("GET", "/v1/session", nil))
	got := rec.Header().Get("Set-Cookie")
	if !strings.HasPrefix(got, "__Host-alder_csrf=") || !strings.HasSuffix(got, "; Path=/; HttpOnly; Secure; SameSite=Lax") {
		t.Errorf("Set-Cookie = %q, want a __Host- cookie with Path=/, HttpOnly, Secure and SameSite=Lax", got)
	}

	// Another deployment's key gives another token for the same cookie.
	other := config.ForTest()
	other.URLSigningKey = make([]byte, config.KeyLen)
	if NewAnonymousCSRF(other).Token("value") == NewAnonymousCSRF(config.ForTest()).Token("value") {
		t.Error("the token does not depend on the signing key")
	}
}

func TestVerifyCSRFForVisitors(t *testing.T) {
	a := newApp(t)
	cookie, token := a.visitorPair()
	otherCookie, otherToken := a.visitorPair()
	sessionToken, session := signIn(t, newUser(t, verifiedMember()))

	tests := []struct {
		name   string
		method string
		path   string
		cookie string
		csrf   string
		status int
		code   string
	}{
		{"read without a pair", "GET", "/whoami", "", "", 200, ""},
		{"write with the pair", "POST", "/public", cookie, token, 200, ""},
		{"write without anything", "POST", "/public", "", "", 403, "csrf_invalid"},
		{"write with the cookie only", "POST", "/public", cookie, "", 403, "csrf_invalid"},
		{"write with the token only", "POST", "/public", "", token, 403, "csrf_invalid"},
		{"write with a wrong token", "POST", "/public", cookie, strings.Repeat("A", 43), 403, "csrf_invalid"},
		{"write with another visitor's token", "POST", "/public", cookie, otherToken, 403, "csrf_invalid"},
		{"write with another visitor's cookie", "POST", "/public", otherCookie, token, 403, "csrf_invalid"},
		{"write with the cookie value as token", "POST", "/public", cookie, cookie, 403, "csrf_invalid"},
		{"write with a truncated token", "POST", "/public", cookie, token[:42], 403, "csrf_invalid"},
		{"write with a session's token", "POST", "/public", cookie, session.CSRFToken, 403, "csrf_invalid"},
		{"write with a planted cookie and its own value", "POST", "/public", "planted", "planted", 403, "csrf_invalid"},
		{"a route that needs a user answers 403 before 401", "POST", "/user", "", "", 403, "csrf_invalid"},
		{"a route that needs a user, with the pair", "POST", "/user", cookie, token, 401, "unauthenticated"},
		{"a webhook delivery carries neither", "POST", "/v1/webhooks/payments/sandbox", "", "", 200, ""},
		{"a path that only resembles the webhooks", "POST", "/public?next=/v1/webhooks/", "", "", 403, "csrf_invalid"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a.want(a.visitor(tt.method, tt.path, tt.cookie, tt.csrf), tt.status, tt.code)
		})
	}

	// With a session the session's own token is the only one that counts, even
	// when the browser still holds a visitor's pair.
	withBoth := func(csrf string) response {
		return a.send("POST", "/user", csrf,
			&http.Cookie{Name: a.auth.Cookies.Name, Value: sessionToken},
			&http.Cookie{Name: a.auth.CSRF.CookieName, Value: cookie})
	}
	a.want(withBoth(token), http.StatusForbidden, "csrf_invalid")
	a.want(withBoth(session.CSRFToken), 200, "")
	// The webhook exemption is for requests without a session only.
	a.want(a.request("POST", "/v1/webhooks/payments/sandbox", sessionToken, ""), http.StatusForbidden, "csrf_invalid")

	if strings.Contains(a.logs.String(), token) || strings.Contains(a.logs.String(), cookie) {
		t.Error("a visitor's CSRF pair was written to the log")
	}
}

func TestVerifyCSRFRefusesVisitorsWithoutAuthenticate(t *testing.T) {
	// Wired without Authenticate there is nothing to check a visitor's pair
	// against, and the middleware must not fall back to letting requests through.
	csrf := NewAnonymousCSRF(config.ForTest())
	cookie := csrf.NewCookie()
	handler := VerifyCSRF(func(w http.ResponseWriter, _ *http.Request) error { return httpx.OK(w) })

	req := httptest.NewRequest("POST", "/public", nil)
	req.AddCookie(cookie)
	req.Header.Set(HeaderCSRFToken, csrf.Token(cookie.Value))
	if err := handler(httptest.NewRecorder(), req); err == nil {
		t.Error("a state-changing request passed VerifyCSRF without Authenticate in front of it")
	}
	if err := handler(httptest.NewRecorder(), httptest.NewRequest("GET", "/public", nil)); err != nil {
		t.Errorf("a read was refused: %v", err)
	}

	// The zero value has no key and accepts nothing.
	var unset AnonymousCSRF
	unset.CookieName = csrf.CookieName
	if unset.Valid(req) {
		t.Error("an AnonymousCSRF without a key accepted a request")
	}
}
