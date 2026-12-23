package httpx

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
)

func TestRequestIDIsGeneratedAndEchoed(t *testing.T) {
	var seen string
	r, _ := newRouter(RequestID)
	r.Handle("GET /x", func(w http.ResponseWriter, req *http.Request) error {
		seen = RequestIDFrom(req.Context())
		return NoContent(w)
	})

	first := serve(r, "GET", "/x", "")
	id := first.Header().Get(HeaderRequestID)
	if len(id) < 20 || id != seen {
		t.Errorf("generated id = %q, id seen by the handler = %q", id, seen)
	}
	if second := serve(r, "GET", "/x", "").Header().Get(HeaderRequestID); second == id {
		t.Error("two requests received the same id")
	}
}

func TestRequestIDAcceptsOnlySaneInboundIDs(t *testing.T) {
	r, _ := newRouter(RequestID)
	r.Handle("GET /x", ok)

	tests := []struct {
		name    string
		inbound string
		keep    bool
	}{
		{"uuid from the web server", "0f1e2d3c-4b5a-6978-8796-a5b4c3d2e1f0", true},
		{"trace id", "4bf92f3577b34da6a3ce929d0e0e4736", true},
		{"with dots and underscores", "web_1.req-000123", true},
		{"shortest accepted", "abcdefgh", true},
		{"longest accepted", strings.Repeat("a", 64), true},
		{"too short", "abc", false},
		{"too long", strings.Repeat("a", 65), false},
		{"contains a space", "abc def ghi", false},
		{"contains a quote", `abcdefgh"injected`, false},
		{"contains a slash", "abcdefgh/../x", false},
		{"non-ASCII", "abcdefgh\u00e9", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := serve(r, "GET", "/x", "", header(HeaderRequestID, tt.inbound)).Header().Get(HeaderRequestID)
			if tt.keep && got != tt.inbound {
				t.Errorf("id = %q, want the inbound id kept", got)
			}
			if !tt.keep && (got == tt.inbound || got == "") {
				t.Errorf("id = %q, want a generated replacement", got)
			}
		})
	}

	// A raw newline cannot even be set as a header value by net/http, but the
	// validation must not depend on that.
	if isRequestID("abcdefgh\nlevel=ERROR") {
		t.Error("an id containing a newline was accepted")
	}
}

func TestAccessLogFields(t *testing.T) {
	r, logs := newRouter(RequestID, AccessLog)
	r.Handle("GET /v1/lots/{lot_number}", func(w http.ResponseWriter, req *http.Request) error {
		SetUserID(req.Context(), "7b0c9c1e-user")
		return JSON(w, http.StatusOK, map[string]string{"lot": req.PathValue("lot_number")})
	})

	rec := serve(r, "GET", "/v1/lots/lot-in-the-path?token=secret-token&email=a%40b.example", "",
		header("Cookie", "alder_session=secret-cookie"), header("Authorization", "Bearer secret-bearer"))
	entries := logs.entries(t, "request")
	if len(entries) != 1 {
		t.Fatalf("%d access log entries, want 1:\n%s", len(entries), logs.String())
	}
	entry := entries[0]

	want := map[string]any{
		"level":      "INFO",
		"method":     "GET",
		"route":      "/v1/lots/{lot_number}",
		"status":     float64(200),
		"bytes":      float64(rec.Body.Len()),
		"request_id": rec.Header().Get(HeaderRequestID),
		"user_id":    "7b0c9c1e-user",
	}
	for key, value := range want {
		if entry[key] != value {
			t.Errorf("%s = %v, want %v", key, entry[key], value)
		}
	}
	if d, isNumber := entry["duration_ms"].(float64); !isNumber || d < 0 {
		t.Errorf("duration_ms = %v", entry["duration_ms"])
	}
	for _, absent := range []string{"path", "code", "query"} {
		if _, present := entry[absent]; present {
			t.Errorf("unexpected %q in the entry: %v", absent, entry)
		}
	}
	for _, secret := range []string{"secret-token", "secret-cookie", "secret-bearer", "b.example", "lot-in-the-path"} {
		if strings.Contains(logs.String(), secret) {
			t.Errorf("the access log contains %q:\n%s", secret, logs.String())
		}
	}
}

func TestAccessLogRecordsFailuresAsTheClientSawThem(t *testing.T) {
	r, logs := newRouter(RequestID, AccessLog, Recover)
	r.Handle("POST /v1/bids", func(http.ResponseWriter, *http.Request) error {
		return apperr.Unprocessable("bid_too_low", "Your bid is below the minimum.")
	})
	r.Handle("GET /v1/bug", func(http.ResponseWriter, *http.Request) error { return errors.New("boom") })
	r.Handle("GET /v1/panic", func(http.ResponseWriter, *http.Request) error { panic("nil map") })

	tests := []struct {
		method, target string
		status         int
		code, level    string
		route          string
	}{
		{"POST", "/v1/bids", 422, "bid_too_low", "INFO", "/v1/bids"},
		{"GET", "/v1/bug", 500, "internal_error", "ERROR", "/v1/bug"},
		{"GET", "/v1/panic", 500, "internal_error", "ERROR", "/v1/panic"},
		{"GET", "/v1/unknown/path", 404, "not_found", "INFO", ""},
		{"PATCH", "/v1/bids", 405, "method_not_allowed", "INFO", ""},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.target, func(t *testing.T) {
			before := len(logs.entries(t, "request"))
			rec := serve(r, tt.method, tt.target, "")
			wantProblem(t, rec, tt.status, tt.code)

			entries := logs.entries(t, "request")
			if len(entries) != before+1 {
				t.Fatalf("%d new access log entries, want 1", len(entries)-before)
			}
			entry := entries[len(entries)-1]
			if entry["status"] != float64(tt.status) || entry["code"] != tt.code || entry["level"] != tt.level || entry["route"] != tt.route {
				t.Errorf("entry = %v", entry)
			}
			if entry["bytes"] != float64(rec.Body.Len()) {
				t.Errorf("bytes = %v, want the size of the problem document (%d)", entry["bytes"], rec.Body.Len())
			}
			// Only a request that matched no route logs its raw path.
			if _, hasPath := entry["path"]; hasPath != (tt.route == "") {
				t.Errorf("path present = %v for route %q", hasPath, tt.route)
			}
		})
	}
}

func TestAccessLogNamesTheRouteWhenRouterWideMiddlewareRefuses(t *testing.T) {
	// A refusal before routing must not fall back to logging the raw path, which
	// for a matched route may contain a token or an id.
	refuse := func(HandlerFunc) HandlerFunc {
		return func(http.ResponseWriter, *http.Request) error {
			return apperr.Forbidden("cross_origin_forbidden", "Refused.")
		}
	}
	r, logs := newRouter(AccessLog, refuse)
	r.Handle("GET /v1/verify/{token}", ok)

	wantProblem(t, serve(r, "GET", "/v1/verify/secret-token-in-path", ""), 403, "cross_origin_forbidden")
	entry := logs.entries(t, "request")[0]
	if entry["route"] != "/v1/verify/{token}" {
		t.Errorf("route = %v, want the pattern", entry["route"])
	}
	if _, hasPath := entry["path"]; hasPath || strings.Contains(logs.String(), "secret-token-in-path") {
		t.Errorf("the raw path of a matched route was logged: %v", entry)
	}
}

func TestPatternPath(t *testing.T) {
	tests := map[string]string{
		"GET /v1/lots/{lot_number}":  "/v1/lots/{lot_number}",
		"POST   /v1/bids":            "/v1/bids",
		"DELETE\t/v1/watchlist/{id}": "/v1/watchlist/{id}",
		"/healthz":                   "/healthz",
		"":                           "",
	}
	for pattern, want := range tests {
		if got := patternPath(pattern); got != want {
			t.Errorf("patternPath(%q) = %q, want %q", pattern, got, want)
		}
	}
}

func TestAccessLogTruncatesUnmatchedPaths(t *testing.T) {
	r, logs := newRouter(AccessLog)
	serve(r, "GET", "/"+strings.Repeat("a", 5000)+"?q=1", "")
	entry := logs.entries(t, "request")[0]
	if path, _ := entry["path"].(string); len(path) > maxLoggedPath+3 || strings.Contains(path, "q=1") {
		t.Errorf("logged path is %d bytes long: %.40s...", len(path), path)
	}
}

func TestAccessLogStillLogsWhenAPanicEscapes(t *testing.T) {
	// Without Recover inside it, the panic passes through AccessLog on its way up.
	logger, logs := newLogger()
	r := NewRouter(RouterOptions{Logger: logger}, AccessLog)
	r.Handle("GET /v1/panic", func(http.ResponseWriter, *http.Request) error { panic("nil map") })

	func() {
		defer func() {
			if recover() == nil {
				t.Error("the panic was swallowed; only Recover may do that")
			}
		}()
		serve(r, "GET", "/v1/panic", "")
	}()
	entries := logs.entries(t, "request")
	if len(entries) != 1 || entries[0]["status"] != float64(500) {
		t.Errorf("access log entries = %v, want one entry with status 500", entries)
	}
}

func TestAccessLogDefaultsToStatus200(t *testing.T) {
	r, logs := newRouter(AccessLog)
	r.Handle("GET /silent", func(http.ResponseWriter, *http.Request) error { return nil })
	serve(r, "GET", "/silent", "")
	if entry := logs.entries(t, "request")[0]; entry["status"] != float64(200) || entry["bytes"] != float64(0) {
		t.Errorf("entry = %v, want status 200 and no bytes for a handler that wrote nothing", entry)
	}
}

func TestAccessLogWorksOutsideARouter(t *testing.T) {
	// Used directly, the middleware must still render errors and count bytes.
	h := AccessLog(func(http.ResponseWriter, *http.Request) error { return apperr.NotFound("lot") })
	rec := httptest.NewRecorder()
	if err := h(rec, httptest.NewRequest("GET", "/x", nil)); err != nil {
		t.Fatalf("AccessLog returned %v; it should have rendered the error", err)
	}
	wantProblem(t, rec, 404, "not_found")
}

func TestRecoverTurnsPanicsIntoLoggedServerErrors(t *testing.T) {
	r, logs := newRouter(RequestID, Recover)
	r.Handle("GET /nil", func(http.ResponseWriter, *http.Request) error {
		unloadedSettings()["x"] = 1
		return nil
	})
	r.Handle("GET /value", func(http.ResponseWriter, *http.Request) error {
		panic(fmt.Errorf("invariant broken: reserve %d", 9000000))
	})

	for _, target := range []string{"/nil", "/value"} {
		rec := serve(r, "GET", target, "")
		doc := wantProblem(t, rec, 500, "internal_error")
		if strings.Contains(rec.Body.String(), "panic") || strings.Contains(rec.Body.String(), "9000000") || strings.Contains(rec.Body.String(), "goroutine") {
			t.Errorf("%s: panic details reached the client: %s", target, rec.Body.String())
		}
		if doc["request_id"] == nil {
			t.Errorf("%s: no request id to quote to support", target)
		}
	}
	failures := logs.entries(t, "request failed")
	if len(failures) != 2 {
		t.Fatalf("%d failure entries, want 2:\n%s", len(failures), logs.String())
	}
	first := failures[0]
	if !strings.Contains(fmt.Sprint(first["error"]), "assignment to entry in nil map") {
		t.Errorf("error = %v", first["error"])
	}
	if stack := fmt.Sprint(first["stack"]); !strings.Contains(stack, "middleware_observe_test.go") {
		t.Errorf("the stack does not point at the handler that panicked:\n%s", stack)
	}
	if first["request_id"] == nil || first["route"] != "/nil" {
		t.Errorf("entry = %v", first)
	}

	// The server keeps serving afterwards.
	r.Handle("GET /fine", ok)
	if rec := serve(r, "GET", "/fine", ""); rec.Code != 200 {
		t.Errorf("request after a panic: %d", rec.Code)
	}
}

// unloadedSettings returns the nil map behind the handler bug in the test above.
func unloadedSettings() map[string]int { return nil }

func TestRecoverPassesOnDeliberateAborts(t *testing.T) {
	h := Recover(func(http.ResponseWriter, *http.Request) error { panic(http.ErrAbortHandler) })
	defer func() {
		if got := recover(); got != http.ErrAbortHandler {
			t.Errorf("recovered %v, want http.ErrAbortHandler passed on to the server", got)
		}
	}()
	_ = h(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
}

func TestLoggerFromCarriesTheRequestID(t *testing.T) {
	r, logs := newRouter(RequestID)
	r.Handle("GET /x", func(w http.ResponseWriter, req *http.Request) error {
		LoggerFrom(req.Context()).Info("handler note", "lot", 24)
		return NoContent(w)
	})
	rec := serve(r, "GET", "/x", "")
	entries := logs.entries(t, "handler note")
	if len(entries) != 1 || entries[0]["request_id"] != rec.Header().Get(HeaderRequestID) || entries[0]["lot"] != float64(24) {
		t.Errorf("entries = %v", entries)
	}
	if LoggerFrom(httptest.NewRequest("GET", "/", nil).Context()) == nil {
		t.Error("LoggerFrom outside a request must fall back to the default logger")
	}
}

func TestSetUserIDOutsideARequestIsHarmless(t *testing.T) {
	SetUserID(httptest.NewRequest("GET", "/", nil).Context(), "user")
	if got := RequestIDFrom(httptest.NewRequest("GET", "/", nil).Context()); got != "" {
		t.Errorf("RequestIDFrom without the middleware = %q", got)
	}
}
