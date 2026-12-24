package apperr

import (
	"errors"
	"maps"
	"math"
	"net/http"
	"slices"
	"time"
	"unicode"
	"unicode/utf8"
)

// Codes produced by the constructors in this package. Domain-specific codes are
// declared by the domain that owns the rule.
const (
	CodeValidationFailed = "validation_failed"
	CodeNotFound         = "not_found"
	CodeUnauthenticated  = "unauthenticated"
	CodeForbidden        = "forbidden"
	CodeRateLimited      = "rate_limited"
	CodeInternal         = "internal_error"
)

// ExtraRetryAfterSeconds is the Extra key set by TooManyRequests. It is part of the
// problem document in the API contract.
const ExtraRetryAfterSeconds = "retry_after_seconds"

// FieldError describes one invalid input. Field is the path of the offending value
// as the client sent it, for example "amount" or "findings.2.area".
type FieldError struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Field builds a FieldError.
func Field(field, code, message string) FieldError {
	return FieldError{Field: field, Code: code, Message: message}
}

// Error is an error with a contract code, an HTTP status and a message that is safe
// to show. The zero value is not useful; use the constructors.
type Error struct {
	Code    string
	Status  int
	Message string
	Fields  []FieldError
	// Extra members are added to the top level of the problem document.
	Extra map[string]any

	cause error
}

// New returns an Error with the given code, HTTP status and safe message.
func New(code string, status int, message string) *Error {
	return &Error{Code: code, Status: status, Message: message}
}

// Validation reports invalid input (400). Each field error names what to correct.
func Validation(fields ...FieldError) *Error {
	e := New(CodeValidationFailed, http.StatusBadRequest, "Some of the information provided is not valid.")
	e.Fields = slices.Clone(fields)
	return e
}

// NotFound reports that what does not exist or is not visible to the caller (404).
// It is also the right answer when revealing existence would leak information.
func NotFound(what string) *Error {
	message := "Not found."
	if what != "" {
		message = upperFirst(what) + " not found."
	}
	return New(CodeNotFound, http.StatusNotFound, message)
}

// Unauthenticated reports a missing or invalid session (401).
func Unauthenticated() *Error {
	return New(CodeUnauthenticated, http.StatusUnauthorized, "Sign in to continue.")
}

// Forbidden reports that the session may not perform the action (403).
func Forbidden(code, message string) *Error {
	return New(code, http.StatusForbidden, message)
}

// Conflict reports that the request conflicts with the current state (409).
func Conflict(code, message string) *Error {
	return New(code, http.StatusConflict, message)
}

// Unprocessable reports a well-formed request rejected by a business rule (422).
func Unprocessable(code, message string) *Error {
	return New(code, http.StatusUnprocessableEntity, message)
}

// TooManyRequests reports a rate limit (429). retryAfter is rounded up to whole
// seconds, with a minimum of one, and travels in Extra.
func TooManyRequests(retryAfter time.Duration, message string) *Error {
	seconds := max(int(math.Ceil(retryAfter.Seconds())), 1)
	return New(CodeRateLimited, http.StatusTooManyRequests, message).
		WithExtra(ExtraRetryAfterSeconds, seconds)
}

// Internal wraps an unexpected failure (500). The cause is logged, never shown.
func Internal(cause error) *Error {
	e := New(CodeInternal, http.StatusInternalServerError, "Something went wrong on our side. Please try again.")
	e.cause = cause
	return e
}

// WithExtra returns a copy of e with key set in Extra.
func (e *Error) WithExtra(key string, value any) *Error {
	c := e.clone()
	if c.Extra == nil {
		c.Extra = make(map[string]any, 1)
	}
	c.Extra[key] = value
	return c
}

// Wrap returns a copy of e that records cause for logs and for errors.Is / errors.As.
func (e *Error) Wrap(cause error) *Error {
	c := e.clone()
	c.cause = cause
	return c
}

// RetryAfter returns the delay set by TooManyRequests.
func (e *Error) RetryAfter() (time.Duration, bool) {
	seconds, ok := e.Extra[ExtraRetryAfterSeconds].(int)
	if !ok {
		return 0, false
	}
	return time.Duration(seconds) * time.Second, true
}

// Error describes the error for logs. Only Message is meant for people using the product.
func (e *Error) Error() string {
	if e.cause != nil {
		return e.Code + ": " + e.Message + ": " + e.cause.Error()
	}
	return e.Code + ": " + e.Message
}

// Unwrap returns the cause recorded by Wrap or Internal.
func (e *Error) Unwrap() error { return e.cause }

// Is makes errors.Is match any Error with the same code, so a copy made by WithExtra
// or Wrap still matches the value it was derived from.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

// As returns the first Error in err's tree.
func As(err error) (*Error, bool) {
	return errors.AsType[*Error](err)
}

func (e *Error) clone() *Error {
	c := *e
	c.Fields = slices.Clone(e.Fields)
	c.Extra = maps.Clone(e.Extra)
	return &c
}

func upperFirst(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[size:]
}
