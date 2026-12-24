package testkit

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fahad90f/bettingcar/internal/platform/config"
)

// fakeAPI serves handler in place of the application, checked against the real
// contract, so that a test can make "the application" answer wrongly on purpose.
func fakeAPI(t *testing.T, handler http.Handler, outside ...string) *Harness {
	t.Helper()
	apiContract, err := loadContract()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	h := &Harness{Server: server, Config: config.ForTest(), contract: apiContract, outside: outside}
	h.Client = h.NewClient()
	return h
}

// answer is a handler that always gives the same response.
func answer(status int, contentType, body string, headers ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		for i := 0; i+1 < len(headers); i += 2 {
			w.Header().Set(headers[i], headers[i+1])
		}
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
}

const (
	jsonType    = "application/json"
	problemType = "application/problem+json"

	visitorSession = `{"authenticated": false, "user": null, "roles": [], "permissions": [], "is_staff": false,
		"email_verified": false, "phone_verified": false,
		"mfa": {"required": false, "enrolled": false, "verified": false},
		"csrf_token": "YW5vbnltb3VzLXNhbXBsZS10b2tlbi1ub3Qtc2VjcmV0",
		"bidder_status": null, "seller_status": null, "unread_notifications": 0}`
)

func problem(status int, code string) string {
	return fmt.Sprintf(`{"type": "https://alder.example/problems/x", "title": "Refused", "status": %d, "code": %q, "detail": "No."}`,
		status, code)
}

func TestContractCheckCatchesWrongResponses(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		method string
		path   string
		body   any
		answer http.Handler
		// want lists fragments of the reported violation; none means the
		// exchange conforms.
		want []string
	}{
		{
			name: "a conforming response", method: "GET", path: "/healthz",
			answer: answer(200, jsonType, `{"status": "ok"}`),
		},
		{
			name: "a value outside the enumeration", method: "GET", path: "/healthz",
			answer: answer(200, jsonType, `{"status": "fine"}`),
			want:   []string{"contract violation: GET /healthz (getHealth)", "200 response", "at /status:", `got "fine"`, "response body:"},
		},
		{
			name: "a property the schema does not have", method: "GET", path: "/healthz",
			answer: answer(200, jsonType, `{"status": "ok", "uptime_seconds": 12}`),
			want:   []string{"at /:", `property "uptime_seconds" is unsupported`},
		},
		{
			name: "a missing required property", method: "GET", path: "/readyz",
			answer: answer(200, jsonType, `{"status": "ready"}`),
			want:   []string{"GET /readyz (getReadiness)", `property "checks" is missing`},
		},
		{
			name: "several differences deep in the body are all reported", method: "GET", path: "/readyz",
			answer: answer(503, jsonType, `{"status": "not_ready", "checks": [
				{"name": "database", "status": "ok"}, {"name": "Migrations!", "status": 0}]}`),
			want: []string{"503 response", "at /checks/1/name:", `got "Migrations!"`, "at /checks/1/status:", "got 0"},
		},
		{
			name: "the wrong media type", method: "GET", path: "/healthz",
			answer: answer(200, "text/plain", `ok`),
			want:   []string{"Content-Type", "text/plain"},
		},
		{
			name: "a status the operation does not document", method: "GET", path: "/healthz",
			answer: answer(418, jsonType, `{"status": "ok"}`),
			want:   []string{"status 418", "is not documented for this operation"},
		},
		{
			name: "a platform refusal needs no documentation", method: "GET", path: "/healthz",
			answer: answer(429, problemType, problem(429, "rate_limited"), "Retry-After", "3"),
		},
		{
			name: "but it must be a complete problem document", method: "GET", path: "/healthz",
			answer: answer(429, problemType, `{"code": "rate_limited"}`),
			want:   []string{`property "title" is missing`, `property "status" is missing`},
		},
		{
			name: "and travel under its own status", method: "GET", path: "/healthz",
			answer: answer(500, problemType, problem(500, "rate_limited")),
			want:   []string{"status 500", `code "rate_limited"`, "is not documented"},
		},
		{
			name: "a domain's own refusal must be documented by the operation", method: "GET", path: "/healthz",
			answer: answer(409, problemType, problem(409, "listing_not_editable")),
			want:   []string{"status 409", `code "listing_not_editable"`},
		},
		{
			name: "a path the contract does not have, served", method: "GET", path: "/v1/secret-door",
			answer: answer(200, jsonType, `{}`),
			want:   []string{"GET /v1/secret-door answered 200", "the contract has no such path", "testkit.OutsideContract"},
		},
		{
			name: "a path the contract does not have, refused", method: "GET", path: "/v1/secret-door",
			answer: answer(404, problemType, problem(404, "not_found")),
		},
		{
			name: "a method the contract does not allow, served", method: "DELETE", path: "/healthz",
			answer: answer(204, "", ""),
			want:   []string{"DELETE /healthz answered 204", "does not allow this method"},
		},
		{
			name: "a method the contract does not allow, refused", method: "DELETE", path: "/healthz",
			answer: answer(405, problemType, problem(405, "method_not_allowed")),
		},
		{
			name: "a refusal of an unknown path that is not a problem document", method: "GET", path: "/v1/secret-door",
			answer: answer(404, "text/plain", "404 page not found"),
			want:   []string{"not a valid problem document", "text/plain"},
		},
		{
			name: "a request the contract does not allow, accepted", method: "POST", path: "/v1/auth/recovery/start",
			body:   map[string]any{"e_mail": "someone@test.alder.example"},
			answer: answer(202, jsonType, `{"channel": "email", "delivery": "queued", "expires_at": "2026-12-23T11:30:00Z"}`),
			want: []string{"POST /v1/auth/recovery/start (startPasswordRecovery) answered 202 to a request the contract does not allow",
				"request body:", `property "email" is missing`, `"e_mail"`},
		},
		{
			name: "the same request, refused", method: "POST", path: "/v1/auth/recovery/start",
			body:   map[string]any{"e_mail": "someone@test.alder.example"},
			answer: answer(400, problemType, problem(400, "validation_failed")),
		},
		{
			name: "a path parameter of the wrong type, accepted", method: "GET", path: "/v1/lots/twenty-four",
			answer: answer(200, jsonType, `{}`),
			want:   []string{"a request the contract does not allow", `path parameter "lot_number"`},
		},
		{
			name: "a required response header is missing", method: "GET", path: "/v1/session",
			answer: answer(200, jsonType, visitorSession),
			want:   []string{`response header "Cache-Control" missing`},
		},
		{
			name: "a response with its required header", method: "GET", path: "/v1/session",
			answer: answer(200, jsonType, visitorSession, "Cache-Control", "no-store"),
		},
		{
			name: "a string in the wrong format", method: "GET", path: "/v1/session",
			answer: answer(200, jsonType, strings.Replace(visitorSession, `"user": null`,
				`"user": {"id": "not-a-uuid", "display_name": "A", "email": "a@test.alder.example"}`, 1), "Cache-Control", "no-store"),
			want: []string{"at /user:", "not alternative 1: at /user/id:", `the format "uuid"`, "not alternative 2: at /user:"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := fakeAPI(t, tc.answer)
			got := failuresOf(t, func(tb testing.TB) { h.Do(tb, tc.method, tc.path, tc.body) })
			if len(tc.want) == 0 {
				if got != "" {
					t.Errorf("a conforming exchange was reported:\n%s", got)
				}
				return
			}
			if got == "" {
				t.Fatalf("no violation was reported; want one mentioning %q", tc.want)
			}
			for _, fragment := range tc.want {
				if !strings.Contains(got, fragment) {
					t.Errorf("the report does not mention %q:\n%s", fragment, got)
				}
			}
			t.Logf("report:\n%s", got)
		})
	}
}

func TestOnlyMarkedPathsEscapeTheContract(t *testing.T) {
	t.Parallel()
	wrong := answer(200, jsonType, `{"anything": "goes"}`)
	h := fakeAPI(t, wrong, "/internal/", "/v1/exactly-this")

	for _, path := range []string{"/internal/metrics", "/internal/deep/er", "/v1/exactly-this"} {
		if got := failuresOf(t, func(tb testing.TB) { h.GET(tb, path) }); got != "" {
			t.Errorf("GET %s is marked as outside the contract but was reported:\n%s", path, got)
		}
	}
	for _, path := range []string{"/internal", "/v1/exactly-this/too", "/v1/exactly-thi", "/healthz"} {
		if got := failuresOf(t, func(tb testing.TB) { h.GET(tb, path) }); got == "" {
			t.Errorf("GET %s is not marked, yet its wrong response was not reported", path)
		}
	}
	// One request can be exempted by itself.
	if got := failuresOf(t, func(tb testing.TB) { h.GET(tb, "/healthz", NoContract()) }); got != "" {
		t.Errorf("a request sent with NoContract was reported:\n%s", got)
	}
}
