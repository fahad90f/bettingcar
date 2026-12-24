package httpx

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/netip"
	"time"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/ratelimit"
)

// hstsValue tells browsers to use HTTPS for a year, on this host and its subdomains.
const hstsValue = "max-age=31536000; includeSubDomains"

// SecurityHeaders sets the response headers appropriate for a JSON API: nothing it
// returns may be framed, sniffed, embedded by another site or used as a document.
// Pass hsts as the configuration's CookieSecure: when cookies require HTTPS, the
// browser is told to require it too.
func SecurityHeaders(hsts bool) Middleware {
	return func(next HandlerFunc) HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) error {
			h := w.Header()
			h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Referrer-Policy", "no-referrer")
			h.Set("Cross-Origin-Resource-Policy", "same-site")
			h.Set("X-Frame-Options", "DENY")
			if hsts {
				h.Set("Strict-Transport-Security", hstsValue)
			}
			return next(w, r)
		}
	}
}

// NoStore forbids caches from keeping the response. Use it for anything private or
// priced: session data, account pages and live auction state.
func NoStore(next HandlerFunc) HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		w.Header().Set("Cache-Control", "no-store")
		return next(w, r)
	}
}

// MaxBody limits request bodies to n bytes. A request that declares a larger body is
// refused before it is read; one that turns out larger fails when the handler reads
// past the limit.
func MaxBody(n int64) Middleware {
	return func(next HandlerFunc) HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) error {
			if r.ContentLength > n {
				return errPayloadTooLarge
			}
			r.Body = http.MaxBytesReader(w, r.Body, n)
			return next(w, r)
		}
	}
}

// Timeout gives the request d to finish by putting a deadline on its context.
// Database calls made with that context stop when it passes, and the client is
// told to try again. It does not interrupt a handler that ignores its context, and
// it must not wrap event streams, which are meant to stay open.
func Timeout(d time.Duration) Middleware {
	return func(next HandlerFunc) HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) error {
			ctx, cancel := context.WithTimeout(r.Context(), d)
			defer cancel()
			return next(w, r.WithContext(ctx))
		}
	}
}

// CrossOrigin rejects state-changing requests that a browser sent from another
// site, using the standard library's http.CrossOriginProtection (Sec-Fetch-Site,
// with Origin as the fallback). Safe methods and requests from non-browser clients
// pass. trustedOrigins, normally the configuration's PublicWebOrigin, are allowed
// even when they differ from the API's own host, as they do when the web server
// proxies /api.
//
// This is the first of the two CSRF defences; the session's X-CSRF-Token check in
// package authn is the second.
func CrossOrigin(trustedOrigins ...string) (Middleware, error) {
	protection := http.NewCrossOriginProtection()
	for _, origin := range trustedOrigins {
		if err := protection.AddTrustedOrigin(origin); err != nil {
			return nil, fmt.Errorf("httpx: %w", err)
		}
	}
	return func(next HandlerFunc) HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) error {
			if err := protection.Check(r); err != nil {
				return errCrossOrigin.Wrap(err)
			}
			return next(w, r)
		}
	}, nil
}

var errCrossOrigin = apperr.Forbidden("cross_origin_forbidden", "This request came from another site and was refused.")

// RequireJSON refuses state-changing requests whose body is not declared as
// application/json. HTML forms cannot send that type, which keeps form posts from
// other sites away from JSON endpoints, and it keeps clients honest about what
// they send. Requests without a body pass. Do not apply it to upload routes.
func RequireJSON(next HandlerFunc) HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		if isUnsafeMethod(r.Method) && hasBody(r) && !hasJSONContentType(r) {
			return errUnsupportedMediaType
		}
		return next(w, r)
	}
}

func isUnsafeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
		return false
	}
	return true
}

func hasBody(r *http.Request) bool {
	return r.ContentLength != 0 && r.Body != nil && r.Body != http.NoBody
}

// KeyFunc chooses the rate limit bucket for a request. An empty key exempts the
// request from the limit.
type KeyFunc func(r *http.Request) string

// KeyByIP buckets requests by client address (see ClientIPFrom), and those from
// IPv6 by /64 network: a customer is handed at least that much and can use a new
// address in it for every request.
//
// A request whose client address is one of the router's trusted proxies is exempt.
// Such a request was made by our own infrastructure without a browser address: a
// server-side render that did not forward X-Forwarded-For, or a health check.
// Counting all of them against the proxy's address would let one busy page throttle
// every visitor. Per-visitor limits on rendered pages therefore depend on the web
// server forwarding the browser's address.
func KeyByIP(r *http.Request) string {
	st := stateFrom(r.Context())
	if st == nil {
		return ipKey(ClientIP(r, nil))
	}
	if st.viaProxyOnly {
		return ""
	}
	return ipKey(st.clientIP)
}

// ClientKey names the client of a request for anything else counted per client, such
// as open event streams. It is the bucket of KeyByIP, without its exemption.
func ClientKey(ctx context.Context) string { return ipKey(ClientIPFrom(ctx)) }

func ipKey(addr netip.Addr) string {
	if !addr.IsValid() {
		// An unknown peer still shares one bucket rather than escaping the limit.
		return "ip:unknown"
	}
	if addr.Is6() && !addr.Is4In6() {
		return "ip:" + netip.PrefixFrom(addr.WithZone(""), 64).Masked().String()
	}
	return "ip:" + addr.String()
}

// KeyByUser buckets requests by the signed-in user and falls back to the client
// address for anonymous requests.
func KeyByUser(r *http.Request) string {
	if st := stateFrom(r.Context()); st != nil && st.userID != "" {
		return "user:" + st.userID
	}
	return KeyByIP(r)
}

// RateLimit applies policy to each request, in the bucket chosen by key. A refused
// request gets 429 with a Retry-After header and a detail that says how long to
// wait.
func RateLimit(limiter ratelimit.Limiter, policy ratelimit.Policy, key KeyFunc) Middleware {
	return func(next HandlerFunc) HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) error {
			bucket := key(r)
			if bucket == "" {
				return next(w, r)
			}
			decision, err := limiter.Allow(r.Context(), policy, bucket)
			if err != nil {
				return fmt.Errorf("httpx: rate limit %s: %w", policy.Name, err)
			}
			if !decision.Allowed {
				return apperr.TooManyRequests(decision.RetryAfter,
					"Too many requests. Please try again in "+describeWait(decision.RetryAfter)+".")
			}
			return next(w, r)
		}
	}
}

// describeWait phrases a delay for a person: whole seconds up to a minute and a
// half, whole minutes beyond, always rounded up.
func describeWait(d time.Duration) string {
	seconds := max(int(math.Ceil(d.Seconds())), 1)
	if seconds == 1 {
		return "1 second"
	}
	if seconds <= 90 {
		return fmt.Sprintf("%d seconds", seconds)
	}
	return fmt.Sprintf("%d minutes", (seconds+59)/60)
}
