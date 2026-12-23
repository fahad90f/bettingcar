package httpx

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
)

// trace returns a middleware that records when it runs.
func trace(order *[]string, name string) Middleware {
	return func(next HandlerFunc) HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) error {
			*order = append(*order, name)
			return next(w, r)
		}
	}
}

func TestRouterRoutesByMethodAndPath(t *testing.T) {
	r, _ := newRouter()
	r.Handle("GET /v1/lots/{lot_number}", func(w http.ResponseWriter, req *http.Request) error {
		return JSON(w, http.StatusOK, map[string]string{"lot": req.PathValue("lot_number")})
	})
	r.Handle("POST /v1/lots/{lot_number}/watch", func(w http.ResponseWriter, _ *http.Request) error {
		return NoContent(w)
	})

	rec := serve(r, "GET", "/v1/lots/024", "")
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"lot":"024"}` {
		t.Errorf("GET: %d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q", got)
	}
	if rec := serve(r, "POST", "/v1/lots/024/watch", ""); rec.Code != 204 || rec.Body.Len() != 0 {
		t.Errorf("POST: %d %q", rec.Code, rec.Body.String())
	}
	// ServeMux answers HEAD for a GET route.
	if rec := serve(r, "HEAD", "/v1/lots/024", ""); rec.Code != 200 {
		t.Errorf("HEAD: %d", rec.Code)
	}
}

func TestUnmatchedRequestsGetProblemDocuments(t *testing.T) {
	r, _ := newRouter(RequestID)
	r.Handle("GET /v1/lots/{lot_number}", ok)
	r.Handle("PUT /v1/lots/{lot_number}", ok)

	notFound := serve(r, "GET", "/v1/nothing-here", "")
	doc := wantProblem(t, notFound, http.StatusNotFound, "not_found")
	if doc["request_id"] == nil || notFound.Header().Get(HeaderRequestID) == "" {
		t.Error("router-wide middleware did not run for a request that matched no route")
	}

	wrongMethod := serve(r, "DELETE", "/v1/lots/024", "")
	doc = wantProblem(t, wrongMethod, http.StatusMethodNotAllowed, "method_not_allowed")
	if got := wrongMethod.Header().Get("Allow"); got != "GET, HEAD, PUT" {
		t.Errorf("Allow = %q, want the methods the path does support", got)
	}
	if doc["detail"] != "This address does not support the DELETE method." {
		t.Errorf("detail = %v", doc["detail"])
	}

	// A path that only needs cleaning but still matches nothing is simply not found.
	if rec := serve(r, "GET", "/v1//nothing", ""); rec.Code != http.StatusNotFound {
		t.Errorf("uncleaned unknown path: status %d, want 404", rec.Code)
	}
}

func TestMiddlewareOrder(t *testing.T) {
	var order []string
	logger, _ := newLogger()
	r := NewRouter(RouterOptions{Logger: logger}, trace(&order, "global-1"), trace(&order, "global-2"))
	group := r.Group(trace(&order, "group-1"), trace(&order, "group-2"))
	nested := group.Group(trace(&order, "nested"))
	nested.Handle("GET /x", func(w http.ResponseWriter, _ *http.Request) error {
		order = append(order, "handler")
		return NoContent(w)
	}, trace(&order, "route-1"), trace(&order, "route-2"))

	serve(r, "GET", "/x", "")
	want := []string{"global-1", "global-2", "group-1", "group-2", "nested", "route-1", "route-2", "handler"}
	if !slices.Equal(order, want) {
		t.Errorf("order = %v\nwant   %v", order, want)
	}
}

func TestGroupsDoNotAffectTheirParentOrSiblings(t *testing.T) {
	var order []string
	r, _ := newRouter()
	base := r.Group(trace(&order, "base"))

	// Derive twice from the same router; each must keep only its own additions.
	staff := base.Group(trace(&order, "staff"))
	member := base.With(trace(&order, "member"))
	base.With(trace(&order, "discarded")) // a result that is not used adds nothing

	base.Handle("GET /base", ok)
	staff.Handle("GET /staff", ok)
	member.Handle("GET /member", ok)

	tests := map[string][]string{
		"/base":   {"base"},
		"/staff":  {"base", "staff"},
		"/member": {"base", "member"},
	}
	for path, want := range tests {
		order = nil
		serve(r, "GET", path, "")
		if !slices.Equal(order, want) {
			t.Errorf("%s ran %v, want %v", path, order, want)
		}
	}
}

func TestMiddlewareCanAnswerInsteadOfTheHandler(t *testing.T) {
	deny := func(HandlerFunc) HandlerFunc {
		return func(http.ResponseWriter, *http.Request) error { return apperr.Unauthenticated() }
	}
	called := false
	handler := func(w http.ResponseWriter, _ *http.Request) error { called = true; return NoContent(w) }

	levels := map[string]func(r *Router){
		"router-wide": func(r *Router) { r.Handle("GET /x", handler) },
		"group":       func(r *Router) { r.Group(deny).Handle("GET /x", handler) },
		"route":       func(r *Router) { r.Handle("GET /x", handler, deny) },
	}
	for name, register := range levels {
		t.Run(name, func(t *testing.T) {
			called = false
			var r *Router
			if name == "router-wide" {
				r, _ = newRouter(deny)
			} else {
				r, _ = newRouter()
			}
			register(r)
			wantProblem(t, serve(r, "GET", "/x", ""), http.StatusUnauthorized, "unauthenticated")
			if called {
				t.Error("the handler ran although the middleware refused the request")
			}
		})
	}
}

func TestHandlerErrorsBecomeProblems(t *testing.T) {
	r, logs := newRouter(RequestID)
	r.Handle("GET /rule", func(http.ResponseWriter, *http.Request) error {
		return apperr.Unprocessable("bid_too_low", "Your bid is below the minimum.")
	})
	r.Handle("GET /bug", func(http.ResponseWriter, *http.Request) error {
		return errors.New("pq: connection to 10.0.0.5 refused; password=hunter2")
	})

	doc := wantProblem(t, serve(r, "GET", "/rule", ""), 422, "bid_too_low")
	if doc["detail"] != "Your bid is below the minimum." {
		t.Errorf("detail = %v", doc["detail"])
	}
	if len(logs.entries(t, "request failed")) != 0 {
		t.Error("an expected business refusal was logged as a failure")
	}

	rec := serve(r, "GET", "/bug", "")
	doc = wantProblem(t, rec, 500, "internal_error")
	if strings.Contains(rec.Body.String(), "hunter2") || strings.Contains(rec.Body.String(), "10.0.0.5") {
		t.Errorf("internal details reached the client: %s", rec.Body.String())
	}
	failures := logs.entries(t, "request failed")
	if len(failures) != 1 {
		t.Fatalf("%d failure log entries, want 1", len(failures))
	}
	entry := failures[0]
	if entry["request_id"] != doc["request_id"] || entry["request_id"] == nil {
		t.Errorf("log request_id = %v, response request_id = %v; they must match", entry["request_id"], doc["request_id"])
	}
	if entry["route"] != "/bug" || entry["level"] != "ERROR" || !strings.Contains(fmt.Sprint(entry["error"]), "connection to 10.0.0.5 refused") {
		t.Errorf("log entry = %v", entry)
	}
}

func TestRouterResolvesTheClientAddress(t *testing.T) {
	logger, _ := newLogger()
	r := NewRouter(RouterOptions{Logger: logger, TrustedProxies: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}})
	r.Handle("GET /ip", func(w http.ResponseWriter, req *http.Request) error {
		return JSON(w, 200, ClientIPFrom(req.Context()).String())
	})

	// httptest requests come from 192.0.2.1, which the router was told to trust.
	rec := serve(r, "GET", "/ip", "", header("X-Forwarded-For", "203.0.113.50"))
	if got := strings.TrimSpace(rec.Body.String()); got != `"203.0.113.50"` {
		t.Errorf("client address = %s, want the forwarded address", got)
	}

	untrusting := NewRouter(RouterOptions{Logger: logger})
	untrusting.Handle("GET /ip", func(w http.ResponseWriter, req *http.Request) error {
		return JSON(w, 200, ClientIPFrom(req.Context()).String())
	})
	rec = serve(untrusting, "GET", "/ip", "", header("X-Forwarded-For", "203.0.113.50"))
	if got := strings.TrimSpace(rec.Body.String()); got != `"192.0.2.1"` {
		t.Errorf("client address = %s, want the peer when no proxy is trusted", got)
	}
}

func TestAdaptRegistersStandardHandlers(t *testing.T) {
	r, _ := newRouter()
	r.Handle("GET /robots.txt", Adapt(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "User-agent: *\nDisallow: /\n")
	})))
	if rec := serve(r, "GET", "/robots.txt", ""); rec.Code != 200 || !strings.HasPrefix(rec.Body.String(), "User-agent") {
		t.Errorf("%d %q", rec.Code, rec.Body.String())
	}
}

func TestHandlerFuncIsAnHTTPHandler(t *testing.T) {
	var h http.Handler = HandlerFunc(func(http.ResponseWriter, *http.Request) error {
		return apperr.NotFound("lot")
	})
	wantProblem(t, serve(h, "GET", "/", ""), 404, "not_found")
}

// TestStreamingPassesThroughTheRouter checks, over a real connection, that a
// handler can flush partial output through the router's writer: event streams
// depend on it.
func TestStreamingPassesThroughTheRouter(t *testing.T) {
	release := make(chan struct{})
	r, _ := newRouter(RequestID, AccessLog, Recover, SecurityHeaders(false))
	r.Handle("GET /events", func(w http.ResponseWriter, req *http.Request) error {
		w.Header().Set("Content-Type", "text/event-stream")
		if _, err := io.WriteString(w, "event: snapshot\ndata: {}\n\n"); err != nil {
			return err
		}
		if err := http.NewResponseController(w).Flush(); err != nil {
			return err
		}
		select {
		case <-release:
		case <-req.Context().Done():
		}
		_, err := io.WriteString(w, "event: update\ndata: {}\n\n")
		w.(http.Flusher).Flush()
		return err
	})
	server := httptest.NewServer(r)
	defer server.Close()

	resp, err := http.Get(server.URL + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	lines := make(chan string, 8)
	go func() {
		scanner := bufio.NewScanner(resp.Body)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
		close(lines)
	}()
	select {
	case line := <-lines:
		if line != "event: snapshot" {
			t.Fatalf("first line = %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the first event did not arrive while the handler was still running: Flush is not reaching the connection")
	}
	close(release)
	var rest []string
	for line := range lines {
		rest = append(rest, line)
	}
	if !slices.Contains(rest, "event: update") {
		t.Errorf("second event missing; got %q", rest)
	}
}
