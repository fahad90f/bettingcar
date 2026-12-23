package vehicles

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/money"
)

// opt is a JSON property that may be left out, sent as null or sent with a value.
// An autosave changes only what was sent and clears what was sent as null, so the
// three cases have to stay apart; a plain pointer cannot tell the first two from
// each other.
//
// A value of the wrong type is remembered instead of failing the whole decode: the
// validation that follows knows the property's full path and reports it there.
type opt[T any] struct {
	set   bool
	null  bool
	value T
	err   error
}

// UnmarshalJSON records what was sent. encoding/json calls it for null as well.
func (o *opt[T]) UnmarshalJSON(data []byte) error {
	o.set = true
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		o.null = true
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	// The outer decoder refuses unknown properties; so must the inner one, or an
	// object nested in an opt would quietly accept anything.
	dec.DisallowUnknownFields()
	if err := dec.Decode(&o.value); err != nil {
		o.err = err
	}
	return nil
}

// has reports whether a value was sent: neither left out nor null.
func (o opt[T]) has() bool { return o.set && !o.null }

// problems collects the field errors of one request, so that a client is told
// everything to correct at once.
type problems struct {
	fields []apperr.FieldError
}

func (p *problems) add(field, code, message string) {
	p.fields = append(p.fields, apperr.Field(field, code, message))
}

// err returns the validation error for what was collected, or nil.
func (p *problems) err() error {
	if len(p.fields) == 0 {
		return nil
	}
	return apperr.Validation(p.fields...)
}

func (p *problems) ok() bool { return len(p.fields) == 0 }

// invalid reports a property that could not be decoded at all.
func (p *problems) invalid(field string, err error) {
	if name, found := strings.CutPrefix(err.Error(), "json: unknown field "); found {
		if unquoted, unquoteErr := strconv.Unquote(name); unquoteErr == nil {
			name = unquoted
		}
		p.add(field+"."+name, "unknown_field", "This field is not recognised.")
		return
	}
	if typeErr, ok := errors.AsType[*json.UnmarshalTypeError](err); ok && typeErr.Field != "" {
		p.add(field+"."+typeErr.Field, "invalid_type", "Has the wrong type.")
		return
	}
	p.add(field, "invalid_type", "Has the wrong type.")
}

// usable reports whether o holds a value to validate. It records the reason when
// it does not: a decoding failure, or a null where the property cannot be cleared.
func usable[T any](p *problems, field string, o opt[T], nullable bool) bool {
	switch {
	case !o.set:
		return false
	case o.err != nil:
		p.invalid(field, o.err)
		return false
	case o.null:
		if !nullable {
			p.add(field, "required", "Cannot be null.")
		}
		return false
	}
	return true
}

// required reports a property that must be sent and was not.
func required[T any](p *problems, field string, o opt[T]) {
	if !o.set {
		p.add(field, "required", "Is required.")
	}
}

// text validates a string: surrounding space is removed, and what remains must be
// between minimum and maximum characters and free of control characters. multiline
// allows line breaks and tabs, as free text has. The result is nil for null.
func (p *problems) text(field string, o opt[string], minimum, maximum int, multiline bool) *string {
	if !usable(p, field, o, true) {
		return nil
	}
	value := strings.TrimSpace(o.value)
	length := utf8.RuneCountInString(value)
	switch {
	case !utf8.ValidString(value) || hasControl(value, multiline):
		p.add(field, "invalid_characters", "Contains characters that are not allowed.")
		return nil
	case length < minimum:
		if minimum == 1 {
			p.add(field, "too_short", "Cannot be empty. Send null to clear it.")
		} else {
			p.add(field, "too_short", fmt.Sprintf("Must be at least %d characters.", minimum))
		}
		return nil
	case length > maximum:
		p.add(field, "too_long", fmt.Sprintf("Must be at most %d characters.", maximum))
		return nil
	}
	return &value
}

func hasControl(s string, multiline bool) bool {
	for _, r := range s {
		if multiline && (r == '\n' || r == '\r' || r == '\t') {
			continue
		}
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// choice validates a value from a closed list.
func (p *problems) choice(field string, o opt[string], allowed ...string) *string {
	if !usable(p, field, o, true) {
		return nil
	}
	for _, candidate := range allowed {
		if o.value == candidate {
			return &candidate
		}
	}
	p.add(field, "invalid_value", "Must be one of: "+strings.Join(allowed, ", ")+".")
	return nil
}

// integer validates a whole number within bounds.
func (p *problems) integer(field string, o opt[int64], minimum, maximum int64) *int32 {
	if !usable(p, field, o, true) {
		return nil
	}
	if o.value < minimum || o.value > maximum {
		p.add(field, "out_of_range", fmt.Sprintf("Must be between %d and %d.", minimum, maximum))
		return nil
	}
	value := int32(o.value)
	return &value
}

// amount validates a decimal string of the market currency that is greater than
// zero, and returns it in minor units.
func (p *problems) amount(field string, o opt[string], currency string) *int64 {
	if !usable(p, field, o, true) {
		return nil
	}
	if len(o.value) > 18 {
		p.add(field, "invalid_amount", "Is not a valid amount.")
		return nil
	}
	minor, err := money.Parse(o.value, currency)
	switch {
	case errors.Is(err, money.ErrTooPrecise):
		p.add(field, "invalid_amount", "Has more decimal places than the currency allows.")
		return nil
	case err != nil:
		p.add(field, "invalid_amount", `Must be a decimal string such as "8475000" or "8475000.00".`)
		return nil
	case minor <= 0:
		p.add(field, "out_of_range", "Must be greater than zero.")
		return nil
	}
	return &minor
}

// date validates a calendar day ("2026-09-14").
func (p *problems) date(field string, o opt[string]) *time.Time {
	if !usable(p, field, o, true) {
		return nil
	}
	day, err := time.Parse(time.DateOnly, o.value)
	if err != nil || day.Year() < 1900 || day.Year() > 2100 {
		p.add(field, "invalid_date", `Must be a date such as "2026-09-14".`)
		return nil
	}
	return &day
}

// timestamp validates an RFC 3339 time.
func (p *problems) timestamp(field string, o opt[string]) *time.Time {
	if !usable(p, field, o, true) {
		return nil
	}
	at, err := time.Parse(time.RFC3339, o.value)
	if err != nil || at.Year() < 2000 || at.Year() > 2100 {
		p.add(field, "invalid_datetime", `Must be a time such as "2026-12-17T13:00:00Z".`)
		return nil
	}
	at = at.UTC()
	return &at
}

// id validates a UUID in its canonical form.
func (p *problems) id(field string, o opt[string]) *uuid.UUID {
	if !usable(p, field, o, true) {
		return nil
	}
	parsed, err := uuid.Parse(o.value)
	if err != nil || len(o.value) != 36 {
		p.add(field, "invalid_uuid", "Must be a UUID.")
		return nil
	}
	return &parsed
}

// reason validates the reason every staff change carries: at least ten characters
// once surrounding space is removed, as the audit log and the approvals table
// require.
func (p *problems) reason(o opt[string]) string {
	required(p, "reason", o)
	if !usable(p, "reason", o, false) {
		return ""
	}
	value := strings.TrimSpace(o.value)
	length := utf8.RuneCountInString(value)
	switch {
	case !utf8.ValidString(value) || hasControl(value, true):
		p.add("reason", "invalid_characters", "Contains characters that are not allowed.")
	case length < 10:
		p.add("reason", "too_short", "Give a reason of at least 10 characters.")
	case length > 1000:
		p.add("reason", "too_long", "Must be at most 1000 characters.")
	}
	return value
}

// index names an element of a list in a field path: "findings.2".
func index(field string, i int) string {
	return field + "." + strconv.Itoa(i)
}
