package authn

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/config"
)

func decodeJSON(resp *http.Response, dst any) error {
	return json.NewDecoder(resp.Body).Decode(dst)
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

var validToken = strings.Repeat("aB3-_", 8) + "xyz" // 43 characters of the token alphabet

func TestCookieAttributes(t *testing.T) {
	expires := time.Date(2027, 1, 23, 13, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		cookies Cookies
		want    string
	}{
		{"local", Cookies{Name: "alder_session"},
			"alder_session=" + validToken + "; Path=/; Expires=Sat, 23 Jan 2027 13:00:00 GMT; HttpOnly; SameSite=Lax"},
		{"production", Cookies{Name: "__Host-alder_session", Secure: true},
			"__Host-alder_session=" + validToken + "; Path=/; Expires=Sat, 23 Jan 2027 13:00:00 GMT; HttpOnly; Secure; SameSite=Lax"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			tt.cookies.Set(rec, validToken, expires)
			got := rec.Header().Get("Set-Cookie")
			if got != tt.want {
				t.Errorf("Set-Cookie = %q\nwant         %q", got, tt.want)
			}
			if strings.Contains(got, "Domain") {
				t.Error("the cookie must be host-only: no Domain attribute")
			}
		})
	}
}

func TestClearCookieExpiresIt(t *testing.T) {
	rec := httptest.NewRecorder()
	Cookies{Name: "__Host-alder_session", Secure: true}.Clear(rec)
	got := rec.Header().Get("Set-Cookie")
	// The same attributes as when it was set, or a __Host- cookie is not replaced.
	want := "__Host-alder_session=; Path=/; Expires=Thu, 01 Jan 1970 00:00:00 GMT; Max-Age=0; HttpOnly; Secure; SameSite=Lax"
	if got != want {
		t.Errorf("Set-Cookie = %q\nwant         %q", got, want)
	}
}

func TestCookiesFollowTheConfiguration(t *testing.T) {
	cfg := config.ForTest()
	cfg.SessionCookieName = "__Host-alder_session"
	cfg.CookieSecure = true
	if got := NewCookies(cfg); got != (Cookies{Name: "__Host-alder_session", Secure: true}) {
		t.Errorf("NewCookies = %+v", got)
	}
	if got := New(config.ForTest(), nil).Cookies; got != (Cookies{Name: "alder_session"}) {
		t.Errorf("test configuration cookies = %+v", got)
	}
}

func TestCookieToken(t *testing.T) {
	cookies := Cookies{Name: "alder_session"}
	tests := []struct {
		name   string
		header string
		want   string
	}{
		{"session cookie", "alder_session=" + validToken, validToken},
		{"among other cookies", "theme=dark; alder_session=" + validToken + "; _ga=1", validToken},
		{"no cookies", "", ""},
		{"another cookie only", "other_session=" + validToken, ""},
		{"empty value", "alder_session=", ""},
		{"too short", "alder_session=" + validToken[:42], ""},
		{"too long", "alder_session=" + validToken + "a", ""},
		{"wrong alphabet", "alder_session=" + strings.Repeat("+", 43), ""},
		{"padded base64", "alder_session=" + validToken[:42] + "=", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			if tt.header != "" {
				r.Header.Set("Cookie", tt.header)
			}
			got, ok := cookies.Token(r)
			if got != tt.want || ok != (tt.want != "") {
				t.Errorf("Token = %q, %v; want %q", got, ok, tt.want)
			}
		})
	}
}

func TestPrincipalInContext(t *testing.T) {
	if _, ok := PrincipalFrom(context.Background()); ok {
		t.Error("an empty context has a principal")
	}
	p := Principal{UserID: uuid.New(), Roles: []string{authz.RoleFinance}, IsStaff: true}
	got, ok := PrincipalFrom(WithPrincipal(context.Background(), p))
	if !ok || got.UserID != p.UserID {
		t.Errorf("PrincipalFrom = %+v, %v", got, ok)
	}
	if !got.Can(authz.ReleasePayouts) || got.Can(authz.ManageStaff) {
		t.Error("Can does not follow the principal's roles")
	}
}

func TestPrincipalFreshness(t *testing.T) {
	now := time.Date(2026, 12, 24, 13, 0, 0, 0, time.UTC)
	at := func(ago time.Duration) *time.Time { t := now.Add(-ago); return &t }
	tests := []struct {
		name   string
		reauth *time.Time
		maxAge time.Duration
		want   bool
	}{
		{"never", nil, time.Hour, false},
		{"just now", at(0), 5 * time.Minute, true},
		{"inside the window", at(4 * time.Minute), 5 * time.Minute, true},
		{"exactly at the limit", at(5 * time.Minute), 5 * time.Minute, true},
		{"just outside", at(5*time.Minute + time.Second), 5 * time.Minute, false},
	}
	for _, tt := range tests {
		p := Principal{AsOf: now, ReauthenticatedAt: tt.reauth}
		if got := p.FreshWithin(tt.maxAge); got != tt.want {
			t.Errorf("%s: FreshWithin(%v) = %v, want %v", tt.name, tt.maxAge, got, tt.want)
		}
	}
}

func TestPrincipalIsLoggedWithoutItsSecrets(t *testing.T) {
	p := Principal{
		UserID: uuid.New(), SessionID: uuid.New(), Email: "ayesha.buyer@demo.alder.example",
		DisplayName: "Ayesha Khan", CSRFToken: "csrf-token-value", IsStaff: false,
	}
	var out bytes.Buffer
	slog.New(slog.NewJSONHandler(&out, nil)).Info("bid placed", "principal", p)

	logged := out.String()
	for _, secret := range []string{"csrf-token-value", "ayesha", "Ayesha Khan"} {
		if strings.Contains(logged, secret) {
			t.Errorf("the log line contains %q: %s", secret, logged)
		}
	}
	if !strings.Contains(logged, p.UserID.String()) || !strings.Contains(logged, p.SessionID.String()) {
		t.Errorf("the log line should identify the user and session: %s", logged)
	}
}
