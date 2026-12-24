package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
)

// withPath returns a request whose path wildcard name has the given value.
func withPath(name, value string) *http.Request {
	r := httptest.NewRequest("GET", "/", nil)
	r.SetPathValue(name, value)
	return r
}

func withQuery(rawQuery string) *http.Request {
	return httptest.NewRequest("GET", "/v1/auctions?"+rawQuery, nil)
}

// fieldError returns the single field error carried by err.
func fieldError(t *testing.T, err error) apperr.FieldError {
	t.Helper()
	appErr, ok := apperr.As(err)
	if !ok || appErr.Status != http.StatusBadRequest || appErr.Code != apperr.CodeValidationFailed || len(appErr.Fields) != 1 {
		t.Fatalf("error = %v, want a validation error with one field", err)
	}
	return appErr.Fields[0]
}

func TestPathUUID(t *testing.T) {
	want := uuid.MustParse("3f6c1f0e-8d1b-4b2a-9d5e-0c5f1a2b3c4d")
	got, err := PathUUID(withPath("auction_id", "3f6c1f0e-8d1b-4b2a-9d5e-0c5f1a2b3c4d"), "auction_id")
	if err != nil || got != want {
		t.Fatalf("PathUUID = %v, %v", got, err)
	}
	if got, err := PathUUID(withPath("auction_id", "3F6C1F0E-8D1B-4B2A-9D5E-0C5F1A2B3C4D"), "auction_id"); err != nil || got != want {
		t.Errorf("upper case: %v, %v", got, err)
	}

	invalid := []string{
		"", "024", "not-a-uuid",
		"3f6c1f0e8d1b4b2a9d5e0c5f1a2b3c4d",              // no dashes
		"{3f6c1f0e-8d1b-4b2a-9d5e-0c5f1a2b3c4d}",        // braces
		"urn:uuid:3f6c1f0e-8d1b-4b2a-9d5e-0c5f1a2b3c4d", // URN
		"3f6c1f0e-8d1b-4b2a-9d5e-0c5f1a2b3c4",           // one short
		"3f6c1f0e-8d1b-4b2a-9d5e-0c5f1a2b3c4dd",         // one long
		"3f6c1f0e-8d1b-4b2a-9d5e-0c5f1a2b3c4g",          // not hex
	}
	for _, value := range invalid {
		_, err := PathUUID(withPath("auction_id", value), "auction_id")
		if fe := fieldError(t, err); fe.Field != "auction_id" || fe.Code != "invalid_uuid" {
			t.Errorf("%q: field error = %+v", value, fe)
		}
	}
}

func TestPathInt(t *testing.T) {
	if got, err := PathInt[int32](withPath("lot_number", "024"), "lot_number"); err != nil || got != 24 {
		t.Errorf("PathInt[int32](024) = %d, %v", got, err)
	}
	if got, err := PathInt[int64](withPath("id", "9223372036854775807"), "id"); err != nil || got != 9223372036854775807 {
		t.Errorf("PathInt[int64](max) = %d, %v", got, err)
	}
	if got, err := PathInt[int](withPath("n", "-5"), "n"); err != nil || got != -5 {
		t.Errorf("PathInt[int](-5) = %d, %v", got, err)
	}

	tests := []struct {
		value string
		code  string
	}{
		{"", "invalid_integer"},
		{"abc", "invalid_integer"},
		{"12abc", "invalid_integer"},
		{"1.5", "invalid_integer"},
		{"+5", "invalid_integer"},
		{" 5", "invalid_integer"},
		{"0x10", "invalid_integer"},
		{"1_000", "invalid_integer"},
		{"-", "invalid_integer"},
		{"٢٤", "invalid_integer"},
		// One past the largest int32: must be refused, never wrapped to another lot.
		{"2147483648", "out_of_range"},
		{"4294967297", "out_of_range"},
		{"-2147483649", "out_of_range"},
		{"99999999999999999999", "out_of_range"},
	}
	for _, tt := range tests {
		_, err := PathInt[int32](withPath("lot_number", tt.value), "lot_number")
		if fe := fieldError(t, err); fe.Field != "lot_number" || fe.Code != tt.code {
			t.Errorf("%q: field error = %+v, want %s", tt.value, fe, tt.code)
		}
	}
}

func TestQueryString(t *testing.T) {
	r := withQuery("q=" + url.QueryEscape("  honda civic ") + "&empty=&q=second")
	if got := QueryString(r, "q"); got != "honda civic" {
		t.Errorf("q = %q, want the first value, trimmed", got)
	}
	if got := QueryString(r, "empty"); got != "" {
		t.Errorf("empty = %q", got)
	}
	if got := QueryString(r, "missing"); got != "" {
		t.Errorf("missing = %q", got)
	}
}

func TestQueryInt(t *testing.T) {
	r := withQuery("year_min=2018&mileage_max=&bad=old&huge=3000000000&neg=-1")

	if v, present, err := QueryInt[int32](r, "year_min"); err != nil || !present || v != 2018 {
		t.Errorf("year_min = %d, %v, %v", v, present, err)
	}
	if v, present, err := QueryInt[int32](r, "mileage_max"); err != nil || present || v != 0 {
		t.Errorf("an empty parameter should be absent: %d, %v, %v", v, present, err)
	}
	if v, present, err := QueryInt[int32](r, "missing"); err != nil || present || v != 0 {
		t.Errorf("a missing parameter should be absent: %d, %v, %v", v, present, err)
	}
	if v, present, err := QueryInt[int32](r, "neg"); err != nil || !present || v != -1 {
		t.Errorf("neg = %d, %v, %v", v, present, err)
	}
	if v, present, err := QueryInt[int64](r, "huge"); err != nil || !present || v != 3000000000 {
		t.Errorf("huge as int64 = %d, %v, %v", v, present, err)
	}

	_, present, err := QueryInt[int32](r, "bad")
	if fe := fieldError(t, err); present || fe.Field != "bad" || fe.Code != "invalid_integer" {
		t.Errorf("bad: present=%v field error=%+v", present, fe)
	}
	_, _, err = QueryInt[int32](r, "huge")
	if fe := fieldError(t, err); fe.Field != "huge" || fe.Code != "out_of_range" {
		t.Errorf("huge as int32: field error = %+v", fe)
	}
}

func TestQueryCSV(t *testing.T) {
	tests := []struct {
		query string
		want  []string
	}{
		{"make=honda,toyota", []string{"honda", "toyota"}},
		{"make=honda&make=toyota", []string{"honda", "toyota"}},
		{"make=honda,toyota&make=suzuki", []string{"honda", "toyota", "suzuki"}},
		{"make=" + url.QueryEscape(" honda , ,toyota,"), []string{"honda", "toyota"}},
		{"make=" + url.QueryEscape("mercedes-benz"), []string{"mercedes-benz"}},
		{"make=", nil},
		{"make=,,", nil},
		{"other=1", nil},
		{"", nil},
	}
	for _, tt := range tests {
		if got := QueryCSV(withQuery(tt.query), "make"); !slices.Equal(got, tt.want) {
			t.Errorf("QueryCSV(%q) = %q, want %q", tt.query, got, tt.want)
		}
	}
}

func TestParsePage(t *testing.T) {
	tests := []struct {
		query string
		want  Page
	}{
		{"", Page{Number: 1, Size: 24}},
		{"page=3", Page{Number: 3, Size: 24}},
		{"page_size=60", Page{Number: 1, Size: 60}},
		{"page=2&page_size=1", Page{Number: 2, Size: 1}},
		{"page=&page_size=", Page{Number: 1, Size: 24}},
	}
	for _, tt := range tests {
		got, err := ParsePage(withQuery(tt.query), 24, 60)
		if err != nil || got != tt.want {
			t.Errorf("ParsePage(%q) = %+v, %v; want %+v", tt.query, got, err, tt.want)
		}
	}
}

func TestParsePageRejectsValuesOutsideTheContract(t *testing.T) {
	tests := []struct {
		query  string
		fields []string
	}{
		{"page=0", []string{"page"}},
		{"page=-1", []string{"page"}},
		{"page=two", []string{"page"}},
		{"page_size=0", []string{"page_size"}},
		{"page_size=61", []string{"page_size"}},
		{"page_size=all", []string{"page_size"}},
		{"page=0&page_size=1000", []string{"page", "page_size"}},
		{"page=99999999999999999999", []string{"page"}},
		// A page whose offset no longer fits the query parameter.
		{"page=2147483647&page_size=60", []string{"page"}},
		{"page=9223372036854775807&page_size=60", []string{"page"}},
	}
	for _, tt := range tests {
		_, err := ParsePage(withQuery(tt.query), 24, 60)
		appErr, ok := apperr.As(err)
		if !ok || appErr.Code != apperr.CodeValidationFailed {
			t.Errorf("ParsePage(%q): error = %v, want a validation error", tt.query, err)
			continue
		}
		var fields []string
		for _, fe := range appErr.Fields {
			fields = append(fields, fe.Field)
			if fe.Code != "out_of_range" {
				t.Errorf("ParsePage(%q): code = %q", tt.query, fe.Code)
			}
		}
		if !slices.Equal(fields, tt.fields) {
			t.Errorf("ParsePage(%q): fields = %v, want %v", tt.query, fields, tt.fields)
		}
	}
	_, err := ParsePage(withQuery("page_size=61"), 24, 60)
	if fe := fieldError(t, err); fe.Message != "Must be between 1 and 60." {
		t.Errorf("message = %q", fe.Message)
	}
}

func TestPageLimitOffsetAndInfo(t *testing.T) {
	tests := []struct {
		page   Page
		total  int64
		limit  int32
		offset int32
		pages  int64
	}{
		{Page{1, 24}, 0, 24, 0, 0},
		{Page{1, 24}, 1, 24, 0, 1},
		{Page{1, 24}, 24, 24, 0, 1},
		{Page{2, 24}, 25, 24, 24, 2},
		{Page{5, 10}, 41, 10, 40, 5},
		{Page{3, 60}, 1000, 60, 120, 17},
		{Page{35791395, 60}, 0, 60, 2147483640, 0}, // the last page ParsePage admits at this size
	}
	for _, tt := range tests {
		if tt.page.Limit() != tt.limit || tt.page.Offset() != tt.offset {
			t.Errorf("%+v: limit=%d offset=%d, want %d %d", tt.page, tt.page.Limit(), tt.page.Offset(), tt.limit, tt.offset)
		}
		info := tt.page.Info(tt.total)
		want := PageInfo{Page: tt.page.Number, PageSize: tt.page.Size, Total: tt.total, TotalPages: tt.pages}
		if info != want {
			t.Errorf("%+v.Info(%d) = %+v, want %+v", tt.page, tt.total, info, want)
		}
	}
	if got := (Page{}).Info(10); got.TotalPages != 0 {
		t.Errorf("a zero Page must not divide by zero: %+v", got)
	}
}

func TestListEnvelopeMatchesTheContract(t *testing.T) {
	type lot struct {
		Number int `json:"number"`
	}
	page := Page{Number: 2, Size: 2}

	got, err := json.Marshal(NewList([]lot{{3}, {4}}, page.Info(5)))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"items":[{"number":3},{"number":4}],"page":{"page":2,"page_size":2,"total":5,"total_pages":3}}`
	if string(got) != want {
		t.Errorf("list = %s\nwant   %s", got, want)
	}

	empty, _ := json.Marshal(NewList[lot](nil, Page{Number: 1, Size: 24}.Info(0)))
	if want := `{"items":[],"page":{"page":1,"page_size":24,"total":0,"total_pages":0}}`; string(empty) != want {
		t.Errorf("empty list = %s\nwant         %s", empty, want)
	}
}

func TestPageInfoMatchesTheContractSchema(t *testing.T) {
	schema := contractSchema(t, "PageInfo")
	raw, _ := json.Marshal(Page{Number: 2, Size: 24}.Info(100))
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	if err := schema.VisitJSON(value); err != nil {
		t.Errorf("PageInfo does not satisfy the contract: %v (%s)", err, raw)
	}
}
