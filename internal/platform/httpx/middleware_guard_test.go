package httpx

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/fahad90f/bettingcar/internal/platform/ratelimit"
)

func TestSecurityHeaders(t *testing.T) {
	want := map[string]string{
		"Content-Security-Policy":      "default-src 'none'; frame-ancestors 'none'",
		"X-Content-Type-Options":       "nosniff",
		"Referrer-Policy":              "no-referrer",
		"Cross-Origin-Resource-Policy": "same-site",
		"X-Frame-Options":              "DENY",
	}
	for _, secure := range []bool{true, false} {
		r, _ := newRouter(SecurityHeaders(secure))
		r.Handle("GET /x", ok)

		// The headers belong on every answer, including errors and unknown paths.
		for _, target := range []string{"/x", "/missing"} {
			rec := serve(r, "GET", target, "")
			for name, value := range want {
				if got := rec.Header().Get(name); got != value {
					t.Errorf("secure=%v %s: %s = %q, want %q", secure, target, name, got, value)
				}
			}
			hsts := rec.Header().Get("Strict-Transport-Security")
			if secure && hsts != "max-age=31536000; includeSubDomains" {
				t.Errorf("%s: Strict-Transport-Security = %q", target, hsts)
			}
			if !secure && hsts != "" {
				t.Errorf("%s: Strict-Transport-Security = %q, want none for a plain-HTTP deployment", target, hsts)
			}
		}
	}
}

func TestNoStore(t *testing.T) {
	r, _ := newRouter()
	r.Handle("GET /private", ok, NoStore)
	r.Handle("GET /public", ok)
	if got := serve(r, "GET", "/private", "").Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	if got := serve(r, "GET", "/public", "").Header().Get("Cache-Control"); got != "" {
		t.Errorf("Cache-Control on a route without NoStore = %q", got)
	}
}

func TestMaxBody(t *testing.T) {
	r, _ := newRouter()
	r.Handle("POST /upload", func(w http.ResponseWriter, req *http.Request) error {
		data, err := io.ReadAll(req.Body)
		if err != nil {
			return err // the raw *http.MaxBytesError, as a careless handler would return it
		}
		return JSON(w, http.StatusOK, len(data))
	}, MaxBody(10))

	if rec := serve(r, "POST", "/upload", "0123456789"); rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "10" {
		t.Errorf("body at the limit: %d %s", rec.Code, rec.Body.String())
	}
	// Declared too large: refused before the body is read.
	wantProblem(t, serve(r, "POST", "/upload", "0123456789A"), http.StatusRequestEntityTooLarge, "payload_too_large")

	// Length not declared: refused when the handler reads past the limit.
	req := httptest.NewRequest("POST", "/upload", io.NopCloser(strings.NewReader("0123456789ABCDEF")))
	req.ContentLength = -1
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	wantProblem(t, rec, http.StatusRequestEntityTooLarge, "payload_too_large")
}

func TestTimeout(t *testing.T) {
	r, logs := newRouter(RequestID)
	r.Handle("GET /slow", func(_ http.ResponseWriter, req *http.Request) error {
		select {
		case <-req.Context().Done():
			// What a database call returns when its context expires.
			return errors.Join(errors.New("query failed"), req.Context().Err())
		case <-time.After(5 * time.Second):
			return errors.New("the deadline never arrived")
		}
	}, Timeout(20*time.Millisecond))
	r.Handle("GET /fast", func(w http.ResponseWriter, req *http.Request) error {
		if _, hasDeadline := req.Context().Deadline(); !hasDeadline {
			return errors.New("no deadline on the request context")
		}
		return NoContent(w)
	}, Timeout(time.Minute))

	doc := wantProblem(t, serve(r, "GET", "/slow", ""), http.StatusServiceUnavailable, "timeout")
	if doc["detail"] != "This took too long. Please try again." {
		t.Errorf("detail = %v", doc["detail"])
	}
	if entries := logs.entries(t, "request failed"); len(entries) != 1 || entries[0]["level"] != "WARN" {
		t.Errorf("a timeout should be logged once as a warning: %v", entries)
	}
	if rec := serve(r, "GET", "/fast", ""); rec.Code != 204 {
		t.Errorf("fast request: %d %s", rec.Code, rec.Body.String())
	}
}

func TestCrossOrigin(t *testing.T) {
	guard, err := CrossOrigin("https://alder.example")
	if err != nil {
		t.Fatal(err)
	}
	r, _ := newRouter(guard)
	r.Handle("GET /v1/session", ok)
	r.Handle("POST /v1/bids", ok)
	r.Handle("DELETE /v1/watchlist/1", ok)

	// httptest requests are addressed to example.com.
	tests := []struct {
		name    string
		method  string
		target  string
		headers map[string]string
		allowed bool
	}{
		{"same-origin fetch", "POST", "/v1/bids", map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "https://example.com"}, true},
		{"user-initiated navigation", "POST", "/v1/bids", map[string]string{"Sec-Fetch-Site": "none"}, true},
		{"server-side render or API client", "POST", "/v1/bids", nil, true},
		{"cross-site form post", "POST", "/v1/bids", map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"}, false},
		{"cross-site without an origin", "POST", "/v1/bids", map[string]string{"Sec-Fetch-Site": "cross-site"}, false},
		{"sibling subdomain", "POST", "/v1/bids", map[string]string{"Sec-Fetch-Site": "same-site", "Origin": "https://blog.alder.example"}, false},
		{"cross-site delete", "DELETE", "/v1/watchlist/1", map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"}, false},

		// The browser talks to the web origin, which proxies to the API on another host.
		{"trusted web origin through the proxy", "POST", "/v1/bids", map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://alder.example"}, true},
		{"trusted web origin, older browser", "POST", "/v1/bids", map[string]string{"Origin": "https://alder.example"}, true},
		{"trusted origin over plain HTTP is another origin", "POST", "/v1/bids", map[string]string{"Origin": "http://alder.example"}, false},

		// Browsers that predate Sec-Fetch-Site: Origin must match the host.
		{"older browser, same host", "POST", "/v1/bids", map[string]string{"Origin": "https://example.com"}, true},
		{"older browser, other host", "POST", "/v1/bids", map[string]string{"Origin": "https://evil.example"}, false},

		{"cross-site read is not a state change", "GET", "/v1/session", map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var opts []requestOption
			for name, value := range tt.headers {
				opts = append(opts, header(name, value))
			}
			rec := serve(r, tt.method, tt.target, "", opts...)
			if tt.allowed {
				if rec.Code != 200 {
					t.Errorf("refused with %d: %s", rec.Code, rec.Body.String())
				}
				return
			}
			doc := wantProblem(t, rec, http.StatusForbidden, "cross_origin_forbidden")
			if doc["detail"] != "This request came from another site and was refused." {
				t.Errorf("detail = %v", doc["detail"])
			}
		})
	}
}

func TestCrossOriginRejectsMalformedTrustedOrigins(t *testing.T) {
	for _, origin := range []string{"alder.example", "https://alder.example/", "https://alder.example/app", ""} {
		if _, err := CrossOrigin(origin); err == nil {
			t.Errorf("CrossOrigin(%q) accepted a value that is not an origin", origin)
		}
	}
	if _, err := CrossOrigin(); err != nil {
		t.Errorf("CrossOrigin() with no trusted origins: %v", err)
	}
}

func TestRequireJSON(t *testing.T) {
	r, _ := newRouter(RequireJSON)
	r.Handle("GET /v1/thing", ok)
	r.Handle("POST /v1/thing", ok)
	r.Handle("DELETE /v1/thing", ok)

	tests := []struct {
		name        string
		method      string
		body        string
		contentType string
		allowed     bool
	}{
		{"json body", "POST", `{"a":1}`, "application/json", true},
		{"json with charset", "POST", `{"a":1}`, "application/json; charset=utf-8", true},
		{"no body", "POST", "", "", true},
		{"delete without a body", "DELETE", "", "", true},
		{"form post", "POST", "a=1", "application/x-www-form-urlencoded", false},
		{"multipart form", "POST", "--x--", "multipart/form-data; boundary=x", false},
		{"text/plain, the cross-site form trick", "POST", `{"a":1}`, "text/plain", false},
		{"body without a content type", "POST", `{"a":1}`, "", false},
		{"delete with a form body", "DELETE", "a=1", "application/x-www-form-urlencoded", false},
		{"safe method is never checked", "GET", "", "text/plain", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var opts []requestOption
			if tt.contentType != "" {
				opts = append(opts, header("Content-Type", tt.contentType))
			}
			rec := serve(r, tt.method, "/v1/thing", tt.body, opts...)
			if tt.allowed && rec.Code != 200 {
				t.Errorf("refused with %d: %s", rec.Code, rec.Body.String())
			}
			if !tt.allowed {
				wantProblem(t, rec, http.StatusUnsupportedMediaType, "unsupported_media_type")
			}
		})
	}
}

func TestRateLimit(t *testing.T) {
	clock := time.Date(2026, 12, 24, 13, 0, 0, 0, time.UTC)
	limiter := ratelimit.NewMemory(ratelimit.MemoryOptions{Now: func() time.Time { return clock }})
	policy := ratelimit.Policy{Name: "test", Limit: 2, Window: time.Minute}

	r, _ := newRouter()
	r.Handle("POST /v1/quotes", ok, RateLimit(limiter, policy, KeyByIP))

	from := func(addr string) requestOption {
		return func(req *http.Request) { req.RemoteAddr = addr + ":40000" }
	}
	for i := range 2 {
		if rec := serve(r, "POST", "/v1/quotes", "", from("203.0.113.7")); rec.Code != 200 {
			t.Fatalf("request %d within the limit: %d", i+1, rec.Code)
		}
	}
	rec := serve(r, "POST", "/v1/quotes", "", from("203.0.113.7"))
	doc := wantProblem(t, rec, http.StatusTooManyRequests, "rate_limited")
	if got := rec.Header().Get("Retry-After"); got != "30" {
		t.Errorf("Retry-After = %q, want 30 (one token refills every 30s)", got)
	}
	if doc["retry_after_seconds"] != float64(30) || doc["detail"] != "Too many requests. Please try again in 30 seconds." {
		t.Errorf("problem = %v", doc)
	}
	if rec := serve(r, "POST", "/v1/quotes", "", from("203.0.113.8")); rec.Code != 200 {
		t.Errorf("another client was limited too: %d", rec.Code)
	}

	clock = clock.Add(30 * time.Second)
	if rec := serve(r, "POST", "/v1/quotes", "", from("203.0.113.7")); rec.Code != 200 {
		t.Errorf("after waiting Retry-After: %d", rec.Code)
	}
}

func TestRateLimitKeys(t *testing.T) {
	logger, _ := newLogger()
	r := NewRouter(RouterOptions{Logger: logger, TrustedProxies: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}})
	var byIP, byUser string
	signIn := func(next HandlerFunc) HandlerFunc {
		return func(w http.ResponseWriter, req *http.Request) error {
			if user := req.Header.Get("X-Test-User"); user != "" {
				SetUserID(req.Context(), user)
			}
			return next(w, req)
		}
	}
	r.Handle("GET /keys", func(w http.ResponseWriter, req *http.Request) error {
		byIP, byUser = KeyByIP(req), KeyByUser(req)
		return NoContent(w)
	}, signIn)

	serve(r, "GET", "/keys", "", header("X-Forwarded-For", "203.0.113.50"))
	if byIP != "ip:203.0.113.50" || byUser != "ip:203.0.113.50" {
		t.Errorf("anonymous: KeyByIP=%q KeyByUser=%q, want the forwarded client address for both", byIP, byUser)
	}
	serve(r, "GET", "/keys", "", header("X-Forwarded-For", "203.0.113.50"), header("X-Test-User", "u-1"))
	if byIP != "ip:203.0.113.50" || byUser != "user:u-1" {
		t.Errorf("signed in: KeyByIP=%q KeyByUser=%q", byIP, byUser)
	}

	// Outside a router the peer address is used and never escapes the limit.
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "@"
	if got := KeyByIP(req); got != "ip:unknown" {
		t.Errorf("KeyByIP with an unknown peer = %q", got)
	}
	req.RemoteAddr = "203.0.113.9:1234"
	if got := KeyByIP(req); got != "ip:203.0.113.9" {
		t.Errorf("KeyByIP outside a router = %q", got)
	}
}

func TestRequestsFromOurOwnProxiesAreNotLimitedByAddress(t *testing.T) {
	limiter := ratelimit.NewMemory(ratelimit.MemoryOptions{})
	strict := ratelimit.Policy{Name: "strict", Limit: 1, Window: time.Hour}
	logger, _ := newLogger()
	r := NewRouter(RouterOptions{Logger: logger, TrustedProxies: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}})
	r.Handle("GET /page-data", ok, RateLimit(limiter, strict, KeyByIP))

	// A server-side render that does not forward the visitor's address: every such
	// request has the web server's own address, and must not share one bucket.
	for i := range 5 {
		if rec := serve(r, "GET", "/page-data", ""); rec.Code != 200 {
			t.Fatalf("request %d from the web server itself was limited: %d", i+1, rec.Code)
		}
	}
	// With the visitor's address forwarded, each visitor is limited individually.
	visitor := header("X-Forwarded-For", "203.0.113.50")
	if rec := serve(r, "GET", "/page-data", "", visitor); rec.Code != 200 {
		t.Fatalf("first request for a visitor: %d", rec.Code)
	}
	if rec := serve(r, "GET", "/page-data", "", visitor); rec.Code != http.StatusTooManyRequests {
		t.Errorf("second request for the same visitor: %d, want 429", rec.Code)
	}
	if rec := serve(r, "GET", "/page-data", "", header("X-Forwarded-For", "203.0.113.51")); rec.Code != 200 {
		t.Errorf("another visitor was limited: %d", rec.Code)
	}
	// A visitor cannot claim to be the proxy: the address appended by the proxy counts.
	spoof := header("X-Forwarded-For", "192.0.2.1, 203.0.113.50")
	if rec := serve(r, "GET", "/page-data", "", spoof); rec.Code != http.StatusTooManyRequests {
		t.Errorf("a forged proxy address escaped the limit: %d", rec.Code)
	}
}

// An IPv6 customer is handed a /64 or more and can use a new address for every
// request, so the network is what counts.
func TestRateLimitKeyOfAnIPv6ClientIsItsNetwork(t *testing.T) {
	logger, _ := newLogger()
	r := NewRouter(RouterOptions{Logger: logger, TrustedProxies: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}})
	var byIP, stream string
	r.Handle("GET /keys", func(w http.ResponseWriter, req *http.Request) error {
		byIP, stream = KeyByIP(req), ClientKey(req.Context())
		return NoContent(w)
	})
	keyOf := func(address string) string {
		serve(r, "GET", "/keys", "", header("X-Forwarded-For", address))
		if byIP != stream {
			t.Errorf("KeyByIP = %q but ClientKey = %q for %s", byIP, stream, address)
		}
		return byIP
	}
	one, other := keyOf("2001:db8:1:2::1"), keyOf("2001:db8:1:2:ffff:eeee:dddd:cccc")
	if one != other {
		t.Errorf("two addresses of one network have the keys %q and %q, want one bucket", one, other)
	}
	if neighbour := keyOf("2001:db8:1:3::1"); neighbour == one {
		t.Errorf("another network shares the bucket %q", neighbour)
	}
	if a, b := keyOf("203.0.113.50"), keyOf("203.0.113.51"); a == b {
		t.Errorf("two IPv4 clients share the bucket %q", a)
	}
}

// Only a request that carries no address at all is our own. One that carries an
// address nobody can read must not escape the limit by it.
func TestAMalformedForwardedAddressIsStillLimited(t *testing.T) {
	limiter := ratelimit.NewMemory(ratelimit.MemoryOptions{})
	strict := ratelimit.Policy{Name: "strict", Limit: 1, Window: time.Hour}
	logger, _ := newLogger()
	r := NewRouter(RouterOptions{Logger: logger, TrustedProxies: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}})
	r.Handle("GET /x", ok, RateLimit(limiter, strict, KeyByIP))

	// Counted against the web server itself, and against the proxy of ours named.
	serve(r, "GET", "/x", "", header("X-Forwarded-For", "unknown"))
	serve(r, "GET", "/x", "", header("X-Forwarded-For", "garbage, 192.0.2.7"))
	for _, value := range []string{"unknown", "", "203.0.113.50, garbage", "garbage, 192.0.2.7"} {
		if rec := serve(r, "GET", "/x", "", header("X-Forwarded-For", value)); rec.Code != http.StatusTooManyRequests {
			t.Errorf("X-Forwarded-For %q escaped the limit: %d", value, rec.Code)
		}
	}
}

func TestRateLimitExemptsAnEmptyKey(t *testing.T) {
	limiter := ratelimit.NewMemory(ratelimit.MemoryOptions{})
	policy := ratelimit.Policy{Name: "strict", Limit: 1, Window: time.Hour}
	staffOnly := func(req *http.Request) string {
		if req.Header.Get("X-Test-Staff") != "" {
			return "" // exempt
		}
		return "everyone-else"
	}
	r, _ := newRouter()
	r.Handle("GET /x", ok, RateLimit(limiter, policy, staffOnly))

	serve(r, "GET", "/x", "")
	if rec := serve(r, "GET", "/x", ""); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("the limit of one is not enforced: %d", rec.Code)
	}
	for range 3 {
		if rec := serve(r, "GET", "/x", "", header("X-Test-Staff", "1")); rec.Code != 200 {
			t.Errorf("a request with an empty key was limited: %d", rec.Code)
		}
	}
}

type brokenLimiter struct{}

func (brokenLimiter) Allow(context.Context, ratelimit.Policy, string) (ratelimit.Decision, error) {
	return ratelimit.Decision{}, errors.New("limiter storage corrupted")
}

func TestRateLimitFailsClosedWhenTheLimiterFails(t *testing.T) {
	called := false
	r, logs := newRouter()
	r.Handle("POST /v1/sign-in", func(w http.ResponseWriter, _ *http.Request) error {
		called = true
		return NoContent(w)
	}, RateLimit(brokenLimiter{}, ratelimit.AuthIP, KeyByIP))

	rec := serve(r, "POST", "/v1/sign-in", "")
	wantProblem(t, rec, 500, "internal_error")
	if called {
		t.Error("the handler ran although the limit could not be checked")
	}
	if strings.Contains(rec.Body.String(), "corrupted") || !strings.Contains(logs.String(), "limiter storage corrupted") {
		t.Errorf("the cause must be logged and not shown; body: %s", rec.Body.String())
	}
}

func TestDescribeWait(t *testing.T) {
	tests := []struct {
		wait time.Duration
		want string
	}{
		{0, "1 second"},
		{300 * time.Millisecond, "1 second"},
		{time.Second, "1 second"},
		{1100 * time.Millisecond, "2 seconds"},
		{42 * time.Second, "42 seconds"},
		{90 * time.Second, "90 seconds"},
		{91 * time.Second, "2 minutes"},
		{5 * time.Minute, "5 minutes"},
		{5*time.Minute + time.Second, "6 minutes"},
	}
	for _, tt := range tests {
		if got := describeWait(tt.wait); got != tt.want {
			t.Errorf("describeWait(%v) = %q, want %q", tt.wait, got, tt.want)
		}
	}
}
