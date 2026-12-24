package httpx

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
)

type bidRequest struct {
	QuoteID string `json:"quote_id"`
	Amount  string `json:"amount"`
	Notify  bool   `json:"notify"`
	Limit   int    `json:"limit"`
	Contact struct {
		Phone string `json:"phone"`
	} `json:"contact"`
	Findings []struct {
		Area     string `json:"area"`
		Severity int    `json:"severity"`
	} `json:"findings"`
}

// decode runs DecodeJSON for a body and content type.
func decode(body, contentType string, limit int64) (bidRequest, error) {
	r := httptest.NewRequest("POST", "/v1/auctions/x/bids", strings.NewReader(body))
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	var dst bidRequest
	err := DecodeJSON(httptest.NewRecorder(), r, &dst, limit)
	return dst, err
}

func TestDecodeJSONAcceptsAWellFormedBody(t *testing.T) {
	body := `{"quote_id":"q-1","amount":"8475000","notify":true,"limit":3,
		"contact":{"phone":"+923001234567"},"findings":[{"area":"Front bumper","severity":1}]}`
	for _, contentType := range []string{"application/json", "application/json; charset=utf-8", "Application/JSON"} {
		got, err := decode(body, contentType, DefaultJSONLimit)
		if err != nil {
			t.Fatalf("%s: %v", contentType, err)
		}
		if got.QuoteID != "q-1" || got.Amount != "8475000" || !got.Notify || got.Limit != 3 ||
			got.Contact.Phone != "+923001234567" || len(got.Findings) != 1 || got.Findings[0].Area != "Front bumper" {
			t.Errorf("%s: decoded %+v", contentType, got)
		}
	}
}

func TestDecodeJSONRejections(t *testing.T) {
	const valid = `{"amount":"1"}`
	tests := []struct {
		name        string
		body        string
		contentType string
		status      int
		code        string
		field       string // expected errors[0].field, when a field is named
		fieldCode   string
	}{
		{"no content type", valid, "", 415, "unsupported_media_type", "", ""},
		{"form content type", "amount=1", "application/x-www-form-urlencoded", 415, "unsupported_media_type", "", ""},
		{"plain text", valid, "text/plain", 415, "unsupported_media_type", "", ""},
		{"json-like subtype", valid, "application/merge-patch+json", 415, "unsupported_media_type", "", ""},
		{"malformed content type", valid, "application/json; charset", 415, "unsupported_media_type", "", ""},

		{"empty body", "", "application/json", 400, "invalid_json", "", ""},
		{"whitespace only", "  \n\t ", "application/json", 400, "invalid_json", "", ""},
		{"null", "null", "application/json", 400, "invalid_json", "", ""},
		{"array instead of object", `[{"amount":"1"}]`, "application/json", 400, "invalid_json", "", ""},
		{"string instead of object", `"amount"`, "application/json", 400, "invalid_json", "", ""},
		{"syntax error", `{"amount":"1",}`, "application/json", 400, "invalid_json", "", ""},
		{"truncated", `{"amount":"1"`, "application/json", 400, "invalid_json", "", ""},
		{"not json at all", `amount=1`, "application/json", 400, "invalid_json", "", ""},
		{"second object", `{"amount":"1"} {"amount":"2"}`, "application/json", 400, "invalid_json", "", ""},
		{"trailing garbage", `{"amount":"1"} trailing`, "application/json", 400, "invalid_json", "", ""},
		{"trailing bracket", `{"amount":"1"}]`, "application/json", 400, "invalid_json", "", ""},

		{"unknown field", `{"amount":"1","reserve":"5"}`, "application/json", 400, "validation_failed", "reserve", "unknown_field"},
		{"unknown nested field", `{"contact":{"email":"a@b.c"}}`, "application/json", 400, "validation_failed", "email", "unknown_field"},
		{"number for a string", `{"amount":8475000}`, "application/json", 400, "validation_failed", "amount", "invalid_type"},
		{"string for a boolean", `{"notify":"yes"}`, "application/json", 400, "validation_failed", "notify", "invalid_type"},
		{"fraction for an integer", `{"limit":1.5}`, "application/json", 400, "validation_failed", "limit", "invalid_type"},
		{"integer too large", `{"limit":99999999999999999999}`, "application/json", 400, "validation_failed", "limit", "invalid_type"},
		{"wrong type in a nested object", `{"contact":{"phone":923001234567}}`, "application/json", 400, "validation_failed", "contact.phone", "invalid_type"},
		{"wrong type in a list item", `{"findings":[{"area":"a","severity":1},{"area":"b","severity":"high"}]}`, "application/json", 400, "validation_failed", "findings.1.severity", "invalid_type"},
		{"object for a list", `{"findings":{"area":"a"}}`, "application/json", 400, "validation_failed", "findings", "invalid_type"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := decode(tt.body, tt.contentType, DefaultJSONLimit)
			appErr, ok := apperr.As(err)
			if !ok {
				t.Fatalf("error = %v, want an *apperr.Error", err)
			}
			if appErr.Status != tt.status || appErr.Code != tt.code {
				t.Fatalf("got %d %s (%s), want %d %s", appErr.Status, appErr.Code, appErr.Message, tt.status, tt.code)
			}
			if tt.field == "" {
				return
			}
			if len(appErr.Fields) != 1 || appErr.Fields[0].Field != tt.field || appErr.Fields[0].Code != tt.fieldCode {
				t.Errorf("field errors = %+v, want %s %s", appErr.Fields, tt.field, tt.fieldCode)
			}
		})
	}
}

func TestDecodeJSONFieldMessagesNameTheExpectedType(t *testing.T) {
	tests := map[string]string{
		`{"amount":1}`:                `Must be a string.`,
		`{"notify":1}`:                `Must be true or false.`,
		`{"limit":"3"}`:               `Must be a whole number.`,
		`{"findings":"none"}`:         `Must be a list.`,
		`{"contact":"+923001234567"}`: `Must be an object.`,
	}
	for body, want := range tests {
		_, err := decode(body, "application/json", DefaultJSONLimit)
		appErr, ok := apperr.As(err)
		if !ok || len(appErr.Fields) != 1 || appErr.Fields[0].Message != want {
			t.Errorf("%s: %v, want message %q", body, err, want)
		}
	}
}

func TestDecodeJSONEnforcesTheByteLimit(t *testing.T) {
	body := `{"amount":"` + strings.Repeat("9", 100) + `"}`
	size := int64(len(body))

	if _, err := decode(body, "application/json", size); err != nil {
		t.Errorf("a body exactly at the limit was refused: %v", err)
	}
	_, err := decode(body, "application/json", size-1)
	appErr, ok := apperr.As(err)
	if !ok || appErr.Status != http.StatusRequestEntityTooLarge || appErr.Code != "payload_too_large" {
		t.Errorf("a body one byte over the limit: %v, want 413 payload_too_large", err)
	}

	// A body of unknown length (chunked) is cut off at the limit all the same.
	r := httptest.NewRequest("POST", "/", io.NopCloser(strings.NewReader(body)))
	r.ContentLength = -1
	r.Header.Set("Content-Type", "application/json")
	var dst bidRequest
	err = DecodeJSON(httptest.NewRecorder(), r, &dst, 16)
	if appErr, ok := apperr.As(err); !ok || appErr.Code != "payload_too_large" {
		t.Errorf("chunked body over the limit: %v, want payload_too_large", err)
	}
}

func TestDecodeJSONThroughTheRouter(t *testing.T) {
	r, _ := newRouter()
	r.Handle("POST /bids", func(w http.ResponseWriter, req *http.Request) error {
		var in bidRequest
		if err := DecodeJSON(w, req, &in, DefaultJSONLimit); err != nil {
			return err
		}
		return JSON(w, http.StatusCreated, in.Amount)
	})

	if rec := serve(r, "POST", "/bids", `{"amount":"8475000"}`, jsonBody()); rec.Code != 201 {
		t.Errorf("valid request: %d %s", rec.Code, rec.Body.String())
	}
	doc := wantProblem(t, serve(r, "POST", "/bids", `{"amount":"1","max_bid":"9"}`, jsonBody()), 400, "validation_failed")
	errs, _ := doc["errors"].([]any)
	if len(errs) != 1 || errs[0].(map[string]any)["field"] != "max_bid" {
		t.Errorf("errors = %v, want the unknown field named", doc["errors"])
	}
	wantProblem(t, serve(r, "POST", "/bids", `{"amount":"1"}`), 415, "unsupported_media_type")
}
