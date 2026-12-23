package httpx

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
)

// Integer is the set of integer types path and query values are parsed into: the
// types of the integer and bigint columns they are usually compared with.
type Integer interface {
	~int | ~int32 | ~int64
}

// PathUUID returns the path wildcard name as a UUID. Only the canonical 36-character
// form is accepted; anything else is a validation error naming the parameter.
func PathUUID(r *http.Request, name string) (uuid.UUID, error) {
	raw := r.PathValue(name)
	id, err := uuid.Parse(raw)
	if err != nil || len(raw) != 36 {
		return uuid.Nil, apperr.Validation(apperr.Field(name, "invalid_uuid", "Must be a UUID."))
	}
	return id, nil
}

// PathInt returns the path wildcard name as an integer of type T. A value that is
// not a decimal number, or does not fit in T, is a validation error; it is never
// truncated.
//
//	number, err := httpx.PathInt[int32](r, "lot_number")
func PathInt[T Integer](r *http.Request, name string) (T, error) {
	return parseInt[T](name, r.PathValue(name))
}

// QueryString returns the query parameter name with surrounding space removed, or ""
// when it is absent.
func QueryString(r *http.Request, name string) string {
	return strings.TrimSpace(r.URL.Query().Get(name))
}

// QueryInt returns the query parameter name as an integer of type T. present is
// false, and the value zero, when the parameter is absent or empty.
func QueryInt[T Integer](r *http.Request, name string) (value T, present bool, err error) {
	raw := QueryString(r, name)
	if raw == "" {
		return 0, false, nil
	}
	value, err = parseInt[T](name, raw)
	return value, err == nil, err
}

// QueryCSV returns the values of a list parameter. Values may be separated by
// commas, repeated (?make=honda&make=toyota), or both; empty items are dropped. It
// returns nil when there are none.
func QueryCSV(r *http.Request, name string) []string {
	var values []string
	for _, raw := range r.URL.Query()[name] {
		for item := range strings.SplitSeq(raw, ",") {
			if item = strings.TrimSpace(item); item != "" {
				values = append(values, item)
			}
		}
	}
	return values
}

func parseInt[T Integer](name, raw string) (T, error) {
	if !isDecimal(raw) {
		return 0, apperr.Validation(apperr.Field(name, "invalid_integer", "Must be a whole number."))
	}
	wide, err := strconv.ParseInt(raw, 10, 64)
	// The round trip through T catches values that parse but do not fit.
	if err != nil || int64(T(wide)) != wide {
		return 0, apperr.Validation(apperr.Field(name, "out_of_range", "Is out of range."))
	}
	return T(wide), nil
}

// isDecimal reports whether s is an optional minus sign followed by digits. It is
// stricter than strconv, which also accepts a plus sign.
func isDecimal(s string) bool {
	s = strings.TrimPrefix(s, "-")
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
