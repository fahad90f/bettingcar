package httpx

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// logCapture collects JSON log lines written while a test runs.
type logCapture struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (c *logCapture) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.Write(p)
}

func (c *logCapture) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}

// entries returns the captured lines whose "msg" is message.
func (c *logCapture) entries(t *testing.T, message string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for line := range strings.Lines(c.String()) {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("log line is not JSON: %q", line)
		}
		if entry["msg"] == message {
			out = append(out, entry)
		}
	}
	return out
}

func newLogger() (*slog.Logger, *logCapture) {
	capture := &logCapture{}
	return slog.New(slog.NewJSONHandler(capture, &slog.HandlerOptions{Level: slog.LevelDebug})), capture
}

// newRouter returns a router that logs to the returned capture.
func newRouter(mws ...Middleware) (*Router, *logCapture) {
	logger, capture := newLogger()
	return NewRouter(RouterOptions{Logger: logger}, mws...), capture
}

type requestOption func(*http.Request)

func header(name, value string) requestOption {
	return func(r *http.Request) { r.Header.Set(name, value) }
}

func jsonBody() requestOption { return header("Content-Type", "application/json") }

// serve runs one request through h and returns the recorded response.
func serve(h http.Handler, method, target, body string, opts ...requestOption) *httptest.ResponseRecorder {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	r := httptest.NewRequest(method, target, reader)
	for _, opt := range opts {
		opt(r)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

// problemOf decodes a problem response and checks its media type.
func problemOf(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	if got := rec.Header().Get("Content-Type"); got != "application/problem+json" {
		t.Fatalf("Content-Type = %q, want application/problem+json; body: %s", got, rec.Body.String())
	}
	var doc map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("problem body is not JSON: %v: %s", err, rec.Body.String())
	}
	if status, _ := doc["status"].(float64); int(status) != rec.Code {
		t.Fatalf("problem status member = %v, HTTP status = %d", doc["status"], rec.Code)
	}
	return doc
}

// wantProblem checks the status and code of a problem response and returns it.
func wantProblem(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) map[string]any {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, status, rec.Body.String())
	}
	doc := problemOf(t, rec)
	if doc["code"] != code {
		t.Fatalf("code = %v, want %q; body: %s", doc["code"], code, rec.Body.String())
	}
	return doc
}

func ok(w http.ResponseWriter, _ *http.Request) error {
	return JSON(w, http.StatusOK, map[string]string{"result": "ok"})
}
