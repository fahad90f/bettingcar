package authn

import (
	"net/http"
	"time"

	"github.com/fahad90f/bettingcar/internal/platform/config"
)

// tokenLen is the length of a session token: 32 bytes in unpadded base64url.
const tokenLen = 43

// Cookies reads and writes the session cookie. The cookie is HttpOnly, SameSite=Lax,
// scoped to the whole host with Path=/ and no Domain attribute, and Secure when the
// configuration says so. Those are also the requirements of the __Host- name prefix
// used in production.
type Cookies struct {
	Name   string
	Secure bool
}

// NewCookies returns the cookie settings from the configuration.
func NewCookies(cfg config.Config) Cookies {
	return Cookies{Name: cfg.SessionCookieName, Secure: cfg.CookieSecure}
}

// Set stores a session token in the browser until expires, which should be the
// session's absolute expiry: the server decides earlier expiry on its own.
func (c Cookies) Set(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, c.cookie(token, expires, 0))
}

// Clear removes the session cookie from the browser.
func (c Cookies) Clear(w http.ResponseWriter) {
	http.SetCookie(w, c.cookie("", time.Unix(0, 0), -1))
}

// Token returns the session token sent with the request. It reports false when
// there is no cookie or its value cannot be a token, which spares a database lookup.
func (c Cookies) Token(r *http.Request) (string, bool) {
	cookie, err := r.Cookie(c.Name)
	if err != nil || !looksLikeToken(cookie.Value) {
		return "", false
	}
	return cookie.Value, true
}

func (c Cookies) cookie(value string, expires time.Time, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     c.Name,
		Value:    value,
		Path:     "/",
		Expires:  expires,
		MaxAge:   maxAge,
		Secure:   c.Secure,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
}

func looksLikeToken(s string) bool {
	if len(s) != tokenLen {
		return false
	}
	for i := range len(s) {
		c := s[i]
		ok := c == '-' || c == '_' ||
			(c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
		if !ok {
			return false
		}
	}
	return true
}
