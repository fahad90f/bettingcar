package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOKMatchesTheContract(t *testing.T) {
	rec := httptest.NewRecorder()
	if err := OK(rec); err != nil {
		t.Fatal(err)
	}
	if rec.Code != 200 || rec.Body.String() != "{\"ok\":true}\n" || rec.Header().Get("Content-Type") != "application/json" {
		t.Errorf("%d %q %q", rec.Code, rec.Body.String(), rec.Header().Get("Content-Type"))
	}
	var value any
	if err := json.Unmarshal(rec.Body.Bytes(), &value); err != nil {
		t.Fatal(err)
	}
	if err := contractSchema(t, "Ok").VisitJSON(value); err != nil {
		t.Errorf("the body does not satisfy the contract's Ok schema: %v", err)
	}
}

func TestJSONSendsNothingWhenEncodingFails(t *testing.T) {
	r, logs := newRouter()
	r.Handle("GET /broken", func(w http.ResponseWriter, _ *http.Request) error {
		return JSON(w, http.StatusOK, map[string]any{"lots": make(chan int)})
	})
	rec := serve(r, "GET", "/broken", "")
	wantProblem(t, rec, 500, "internal_error")
	if !strings.Contains(logs.String(), "encoding the response") {
		t.Errorf("the encoding failure was not logged:\n%s", logs.String())
	}
}

func TestJSONEscapesMarkup(t *testing.T) {
	rec := httptest.NewRecorder()
	if err := JSON(rec, http.StatusOK, map[string]string{"note": `<script>alert("x")</script>`}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rec.Body.String(), "<script>") {
		t.Errorf("markup is not escaped: %s", rec.Body.String())
	}
}

func TestDescribeTypeForNumbers(t *testing.T) {
	var dst struct {
		Ratio *float64 `json:"ratio"`
	}
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"ratio":"half"}`))
	r.Header.Set("Content-Type", "application/json")
	err := DecodeJSON(httptest.NewRecorder(), r, &dst, DefaultJSONLimit)
	if fe := fieldError(t, err); fe.Message != "Must be a number." {
		t.Errorf("message = %q", fe.Message)
	}
}

func TestRouterWithoutALoggerUsesTheDefault(t *testing.T) {
	r := NewRouter(RouterOptions{})
	r.Handle("GET /x", ok)
	if rec := serve(r, "GET", "/x", ""); rec.Code != 200 {
		t.Errorf("status = %d", rec.Code)
	}
}

// TestResponseWriterKeepsItsCapabilities runs over a real connection: the router's
// writer must still let a handler copy a file efficiently and control the
// connection through http.ResponseController.
func TestResponseWriterKeepsItsCapabilities(t *testing.T) {
	payload := strings.Repeat("0123456789", 5000)
	var deadlineErr error
	r, logs := newRouter(AccessLog)
	r.Handle("GET /file", func(w http.ResponseWriter, _ *http.Request) error {
		deadlineErr = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Minute))
		w.Header().Set("Content-Type", "text/plain")
		// io.Copy hands a plain reader to the writer's ReadFrom, as it does for a
		// file; that path must count the bytes too.
		_, err := io.Copy(w, io.LimitReader(strings.NewReader(payload), int64(len(payload))))
		return err
	})
	server := httptest.NewServer(r)
	defer server.Close()

	resp, err := http.Get(server.URL + "/file")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil || string(body) != payload {
		t.Fatalf("read %d bytes, %v; want %d", len(body), err, len(payload))
	}
	if errors.Is(deadlineErr, http.ErrNotSupported) || deadlineErr != nil {
		t.Errorf("SetWriteDeadline through the router's writer: %v", deadlineErr)
	}
	entry := logs.entries(t, "request")[0]
	if entry["bytes"] != float64(len(payload)) || entry["status"] != float64(200) {
		t.Errorf("access log entry = %v, want %d bytes and status 200", entry, len(payload))
	}
}
