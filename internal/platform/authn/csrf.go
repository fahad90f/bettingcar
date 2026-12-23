package authn

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strings"

	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/secrets"
)

const (
	// anonymousCSRFCookie is the cookie half of a visitor's CSRF pair.
	anonymousCSRFCookie = "alder_csrf"
	// hostPrefix is the cookie name prefix that binds a cookie to one host over
	// HTTPS. The session cookie carries it in deployed environments.
	hostPrefix = "__Host-"

	anonymousCSRFBytes = 32
	// anonymousCSRFLabel separates this use of the derived key from any other.
	anonymousCSRFLabel = "anon-csrf:"

	// WebhookPathPrefix is where providers deliver signed events. Such a request
	// carries no cookie and no CSRF token: its signature authenticates it.
	WebhookPathPrefix = "/v1/webhooks/"
)

// AnonymousCSRF issues and checks the CSRF pair of a visitor: a random cookie and,
// derived from it with a server key, the token the visitor's page sends back in
// the X-CSRF-Token header. Another site can make a browser send the cookie but
// cannot read the token, and without the key cannot compute a token for a cookie
// of its own choosing.
type AnonymousCSRF struct {
	// CookieName is alder_csrf, with the __Host- prefix wherever the session
	// cookie has it.
	CookieName string
	Secure     bool
	key        []byte
}

// NewAnonymousCSRF returns the visitor CSRF settings of a configuration. The key
// is derived from the URL signing key, so the two uses cannot stand in for each
// other.
func NewAnonymousCSRF(cfg config.Config) AnonymousCSRF {
	name := anonymousCSRFCookie
	if strings.HasPrefix(cfg.SessionCookieName, hostPrefix) {
		name = hostPrefix + name
	}
	mac := hmac.New(sha256.New, cfg.URLSigningKey)
	mac.Write([]byte("alder derived key: anonymous csrf"))
	return AnonymousCSRF{CookieName: name, Secure: cfg.CookieSecure, key: mac.Sum(nil)}
}

// Token returns the header value that belongs to a cookie value.
func (a AnonymousCSRF) Token(cookieValue string) string {
	mac := hmac.New(sha256.New, a.key)
	mac.Write([]byte(anonymousCSRFLabel + cookieValue))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// NewCookie returns a cookie with a fresh random value, as Issue sets it. It lasts
// as long as the browser session: a visitor who comes back reads a new pair.
func (a AnonymousCSRF) NewCookie() *http.Cookie {
	value := make([]byte, anonymousCSRFBytes)
	rand.Read(value) // never fails; see crypto/rand
	return &http.Cookie{
		Name:     a.CookieName,
		Value:    base64.RawURLEncoding.EncodeToString(value),
		Path:     "/",
		Secure:   a.Secure,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
}

// Issue returns the token for the visitor behind r, setting the cookie when the
// request does not carry a usable one. The session endpoint calls it for requests
// without a session and returns the token in its JSON, nowhere else.
func (a AnonymousCSRF) Issue(w http.ResponseWriter, r *http.Request) string {
	if value, ok := a.cookieValue(r); ok {
		return a.Token(value)
	}
	cookie := a.NewCookie()
	http.SetCookie(w, cookie)
	return a.Token(cookie.Value)
}

// Valid reports whether the request carries a matching pair.
func (a AnonymousCSRF) Valid(r *http.Request) bool {
	value, ok := a.cookieValue(r)
	if !ok {
		return false
	}
	header := r.Header.Get(HeaderCSRFToken)
	return header != "" && secrets.ConstantTimeEqual(header, a.Token(value))
}

func (a AnonymousCSRF) cookieValue(r *http.Request) (string, bool) {
	cookie, err := r.Cookie(a.CookieName)
	// A value this package did not mint is replaced rather than signed: the token
	// must never vouch for a cookie somebody else planted.
	if err != nil || !looksLikeToken(cookie.Value) || len(a.key) == 0 {
		return "", false
	}
	return cookie.Value, true
}

type anonymousCSRFKey struct{}

func withAnonymousCSRF(ctx context.Context, a AnonymousCSRF) context.Context {
	return context.WithValue(ctx, anonymousCSRFKey{}, a)
}

func anonymousCSRFFrom(ctx context.Context) (AnonymousCSRF, bool) {
	a, ok := ctx.Value(anonymousCSRFKey{}).(AnonymousCSRF)
	return a, ok
}
