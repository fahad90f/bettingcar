package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
)

// contractRoot is the shared part of the API contract, relative to this package.
const contractRoot = "../../../api/src/_root.yaml"

// contract loads the shared components of the API contract.
func contract(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile(contractRoot)
	if err != nil {
		t.Fatalf("loading the API contract: %v", err)
	}
	return doc
}

// contractSchema returns a named component schema from the contract.
func contractSchema(t *testing.T, name string) *openapi3.Schema {
	t.Helper()
	ref := contract(t).Components.Schemas[name]
	if ref == nil || ref.Value == nil {
		t.Fatalf("the contract has no %s schema", name)
	}
	return ref.Value
}

// respond runs WriteProblem for err inside a router with a request id.
func respond(t *testing.T, err error, opts ...requestOption) (*httptest.ResponseRecorder, *logCapture) {
	t.Helper()
	r, logs := newRouter(RequestID)
	r.Handle("POST /v1/thing", func(http.ResponseWriter, *http.Request) error { return err })
	return serve(r, "POST", "/v1/thing", "", opts...), logs
}

func TestProblemDocumentMatchesTheContract(t *testing.T) {
	schema := contractSchema(t, "Problem")
	errs := map[string]error{
		"validation": apperr.Validation(
			apperr.Field("amount", "invalid_amount", "Enter an amount in rupees."),
			apperr.Field("quote_id", "required", "A quote is required.")),
		"unauthenticated":   apperr.Unauthenticated(),
		"forbidden":         apperr.Forbidden("csrf_invalid", "Your session token is missing or out of date."),
		"not found":         apperr.NotFound("auction"),
		"conflict":          apperr.Conflict("already_leading", "You are already the highest bidder."),
		"unprocessable":     apperr.Unprocessable("quote_stale", "The price changed.").WithExtra("current", map[string]any{"version": 14}),
		"too many requests": apperr.TooManyRequests(42*time.Second, "Too many requests."),
		"internal":          errors.New("boom"),
		"timeout":           context.DeadlineExceeded,
		"too large":         &http.MaxBytesError{Limit: 10},
	}
	for name, err := range errs {
		t.Run(name, func(t *testing.T) {
			rec, _ := respond(t, err)
			var doc any
			if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
				t.Fatalf("not JSON: %s", rec.Body.String())
			}
			if err := schema.VisitJSON(doc); err != nil {
				t.Errorf("document does not satisfy the contract's Problem schema: %v\n%s", err, rec.Body.String())
			}
			problemOf(t, rec)
		})
	}
}

func TestProblemDocumentExactly(t *testing.T) {
	err := apperr.Validation(apperr.Field("amount", "invalid_amount", "Enter an amount in rupees.")).
		WithExtra("hint", "Amounts are whole rupees.")
	rec, _ := respond(t, err, header(HeaderRequestID, "req-12345678"))

	want := `{"type":"https://alder.example/problems/validation","title":"The request is not valid","status":400,` +
		`"code":"validation_failed","detail":"Some of the information provided is not valid.","request_id":"req-12345678",` +
		`"errors":[{"field":"amount","code":"invalid_amount","message":"Enter an amount in rupees."}],` +
		`"hint":"Amounts are whole rupees."}` + "\n"
	if got := rec.Body.String(); got != want {
		t.Errorf("body:\n%s\nwant:\n%s", got, want)
	}
	if rec.Code != 400 {
		t.Errorf("status = %d", rec.Code)
	}
	wantHeaders := map[string]string{
		"Content-Type":           "application/problem+json",
		"Cache-Control":          "no-store",
		"X-Content-Type-Options": "nosniff",
	}
	for name, value := range wantHeaders {
		if got := rec.Header().Get(name); got != value {
			t.Errorf("%s = %q, want %q", name, got, value)
		}
	}
}

func TestProblemTypeAndTitleFollowTheKindOfFailure(t *testing.T) {
	tests := []struct {
		err   error
		typ   string
		title string
	}{
		{apperr.Validation(), ProblemTypeBase + "validation", "The request is not valid"},
		{apperr.Unauthenticated(), ProblemTypeBase + "unauthenticated", "Sign-in required"},
		{apperr.Forbidden("mfa_required", "x"), ProblemTypeBase + "forbidden", "Not allowed"},
		{apperr.NotFound("lot"), ProblemTypeBase + "not-found", "Not found"},
		{apperr.Conflict("c", "x"), ProblemTypeBase + "conflict", "Conflict with the current state"},
		{apperr.Unprocessable("u", "x"), ProblemTypeBase + "unprocessable", "The request could not be carried out"},
		{apperr.TooManyRequests(time.Second, "x"), ProblemTypeBase + "rate-limited", "Too many requests"},
		{errors.New("boom"), ProblemTypeBase + "internal", "Something went wrong"},
		// Statuses without a dedicated kind use the generic RFC 9457 form.
		{apperr.New("gone", http.StatusGone, "x"), "about:blank", "Gone"},
		{context.DeadlineExceeded, "about:blank", "Service Unavailable"},
	}
	for _, tt := range tests {
		rec, _ := respond(t, tt.err)
		doc := problemOf(t, rec)
		if doc["type"] != tt.typ || doc["title"] != tt.title {
			t.Errorf("%v: type=%v title=%v, want %q %q", tt.err, doc["type"], doc["title"], tt.typ, tt.title)
		}
	}
}

func TestRateLimitProblemCarriesRetryAfter(t *testing.T) {
	rec, _ := respond(t, apperr.TooManyRequests(1500*time.Millisecond, "Too many requests. Please try again in 2 seconds."))
	doc := wantProblem(t, rec, http.StatusTooManyRequests, "rate_limited")
	if got := rec.Header().Get("Retry-After"); got != "2" {
		t.Errorf("Retry-After = %q, want 2", got)
	}
	if doc["retry_after_seconds"] != float64(2) {
		t.Errorf("retry_after_seconds = %v, want 2", doc["retry_after_seconds"])
	}
	if doc["detail"] != "Too many requests. Please try again in 2 seconds." {
		t.Errorf("detail = %v", doc["detail"])
	}
}

func TestExtraMembers(t *testing.T) {
	err := apperr.Unprocessable("not_eligible", "You cannot bid on this lot yet.").
		WithExtra("blockers", []string{"phone_unverified", "bidder_not_approved"}).
		WithExtra("auction", map[string]any{"version": 7}).
		// An extra must never be able to replace a standard member.
		WithExtra("status", 200).
		WithExtra("code", "ok").
		WithExtra("request_id", "forged")
	rec, _ := respond(t, err, header(HeaderRequestID, "req-12345678"))
	doc := wantProblem(t, rec, 422, "not_eligible")

	if doc["request_id"] != "req-12345678" {
		t.Errorf("request_id = %v", doc["request_id"])
	}
	if got := fmt.Sprint(doc["blockers"]); got != "[phone_unverified bidder_not_approved]" {
		t.Errorf("blockers = %v", got)
	}
	// Standard members first, extras after them in a stable order.
	body := rec.Body.String()
	if i, j := strings.Index(body, `"auction"`), strings.Index(body, `"blockers"`); i < 0 || j < i || i < strings.Index(body, `"detail"`) {
		t.Errorf("member order is not stable: %s", body)
	}
	if strings.Count(body, `"status"`) != 1 || strings.Count(body, `"code"`) != 1 {
		t.Errorf("a reserved member was duplicated: %s", body)
	}
}

func TestExtraThatCannotBeEncodedIsDroppedAndLogged(t *testing.T) {
	err := apperr.Conflict("quote_stale", "The price changed.").WithExtra("state", make(chan int))
	rec, logs := respond(t, err)
	doc := wantProblem(t, rec, 409, "quote_stale")
	if _, present := doc["state"]; present {
		t.Error("the unencodable member was written")
	}
	if !strings.Contains(logs.String(), "problem extras could not be encoded") {
		t.Error("the encoding failure was not logged")
	}
}

func TestServerErrorsAreLoggedWithTheirCause(t *testing.T) {
	cause := errors.New("pq: deadlock detected")
	rec, logs := respond(t, apperr.Internal(cause))
	wantProblem(t, rec, 500, "internal_error")
	if strings.Contains(rec.Body.String(), "deadlock") {
		t.Errorf("the cause reached the client: %s", rec.Body.String())
	}
	entries := logs.entries(t, "request failed")
	if len(entries) != 1 || !strings.Contains(fmt.Sprint(entries[0]["error"]), "deadlock detected") || entries[0]["code"] != "internal_error" {
		t.Errorf("log entries = %v", entries)
	}

	// A deliberate 503 is also a server-side failure worth a log line.
	rec, logs = respond(t, apperr.New("payments_unavailable", http.StatusServiceUnavailable, "Payments are not configured."))
	wantProblem(t, rec, 503, "payments_unavailable")
	if len(logs.entries(t, "request failed")) != 1 {
		t.Error("a 5xx application error was not logged")
	}
}

func TestClientDisconnectIsNotAnError(t *testing.T) {
	r, logs := newRouter(RequestID)
	r.Handle("GET /slow", func(_ http.ResponseWriter, req *http.Request) error {
		<-req.Context().Done()
		return fmt.Errorf("querying: %w", req.Context().Err())
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest("GET", "/slow", nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	wantProblem(t, rec, 499, "client_closed_request")
	entries := logs.entries(t, "request failed")
	if len(entries) != 1 || entries[0]["level"] != "DEBUG" {
		t.Errorf("a client going away should be a debug entry, got %v", entries)
	}
}

func TestCancellationThatIsNotTheClientsIsAServerError(t *testing.T) {
	// context.Canceled from some internal operation, while the request itself is
	// still live, is a bug to look at, not a disconnect.
	rec, logs := respond(t, fmt.Errorf("worker pool: %w", context.Canceled))
	wantProblem(t, rec, 500, "internal_error")
	if len(logs.entries(t, "request failed")) != 1 {
		t.Error("not logged")
	}
}

func TestErrorAfterTheResponseStartedIsNotAppended(t *testing.T) {
	r, logs := newRouter()
	r.Handle("GET /partial", func(w http.ResponseWriter, _ *http.Request) error {
		w.WriteHeader(http.StatusOK)
		if _, err := io.WriteString(w, `{"items":[`); err != nil {
			return err
		}
		return errors.New("rows: connection lost")
	})
	rec := serve(r, "GET", "/partial", "")
	if rec.Code != 200 || rec.Body.String() != `{"items":[` {
		t.Errorf("a second response was written over the first: %d %q", rec.Code, rec.Body.String())
	}
	log := logs.String()
	if !strings.Contains(log, "connection lost") || !strings.Contains(log, "error after the response had started") {
		t.Errorf("the failure must still be logged:\n%s", log)
	}
}

func TestWriteProblemOutsideARouter(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteProblem(rec, httptest.NewRequest("GET", "/", nil), apperr.NotFound("lot"))
	doc := wantProblem(t, rec, 404, "not_found")
	if _, present := doc["request_id"]; present {
		t.Error("request_id should be omitted when the request has none")
	}
	if _, present := doc["errors"]; present {
		t.Error("errors should be omitted when there are none")
	}
}
