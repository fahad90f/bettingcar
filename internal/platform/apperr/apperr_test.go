package apperr

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestConstructors(t *testing.T) {
	cause := errors.New("connection reset")
	tests := []struct {
		name        string
		err         *Error
		wantCode    string
		wantStatus  int
		wantMessage string
	}{
		{"new", New("quote_stale", http.StatusConflict, "The price changed."), "quote_stale", 409, "The price changed."},
		{"validation", Validation(Field("amount", "required", "Enter an amount.")), "validation_failed", 400, "Some of the information provided is not valid."},
		{"not found", NotFound("lot"), "not_found", 404, "Lot not found."},
		{"not found, nothing named", NotFound(""), "not_found", 404, "Not found."},
		{"unauthenticated", Unauthenticated(), "unauthenticated", 401, "Sign in to continue."},
		{"forbidden", Forbidden("mfa_required", "Confirm it is you."), "mfa_required", 403, "Confirm it is you."},
		{"conflict", Conflict("already_leading", "You already lead."), "already_leading", 409, "You already lead."},
		{"unprocessable", Unprocessable("bid_too_low", "Bid more."), "bid_too_low", 422, "Bid more."},
		{"too many requests", TooManyRequests(time.Second, "Slow down."), "rate_limited", 429, "Slow down."},
		{"internal", Internal(cause), "internal_error", 500, "Something went wrong on our side. Please try again."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.err.Code != tt.wantCode || tt.err.Status != tt.wantStatus || tt.err.Message != tt.wantMessage {
				t.Errorf("got (%q, %d, %q), want (%q, %d, %q)",
					tt.err.Code, tt.err.Status, tt.err.Message, tt.wantCode, tt.wantStatus, tt.wantMessage)
			}
		})
	}
}

func TestValidationKeepsItsOwnCopyOfFields(t *testing.T) {
	fields := []FieldError{Field("email", "invalid", "Enter a valid email address.")}
	err := Validation(fields...)
	fields[0].Field = "changed"
	if got := err.Fields[0].Field; got != "email" {
		t.Errorf("field = %q, want it unaffected by the caller's slice", got)
	}
}

func TestTooManyRequestsRoundsUpToWholeSeconds(t *testing.T) {
	tests := []struct {
		in   time.Duration
		want int
	}{
		{0, 1},
		{-time.Second, 1},
		{200 * time.Millisecond, 1},
		{time.Second, 1},
		{1001 * time.Millisecond, 2},
		{90 * time.Second, 90},
	}
	for _, tt := range tests {
		err := TooManyRequests(tt.in, "Slow down.")
		if got := err.Extra[ExtraRetryAfterSeconds]; got != tt.want {
			t.Errorf("TooManyRequests(%v): retry_after_seconds = %v, want %d", tt.in, got, tt.want)
		}
		retry, ok := err.RetryAfter()
		if !ok || retry != time.Duration(tt.want)*time.Second {
			t.Errorf("TooManyRequests(%v).RetryAfter() = %v, %v", tt.in, retry, ok)
		}
	}
	if _, ok := NotFound("lot").RetryAfter(); ok {
		t.Error("RetryAfter reported a delay for an error that has none")
	}
}

func TestWithExtraAndWrapLeaveTheOriginalUntouched(t *testing.T) {
	base := Unprocessable("bid_too_low", "Bid more.")
	cause := errors.New("stale row")

	withExtra := base.WithExtra("min_next_bid", "8475000.00")
	wrapped := withExtra.Wrap(cause)
	second := withExtra.WithExtra("other", 1)

	if base.Extra != nil || base.Unwrap() != nil {
		t.Errorf("base was modified: extra=%v cause=%v", base.Extra, base.Unwrap())
	}
	if _, leaked := withExtra.Extra["other"]; leaked {
		t.Error("WithExtra on a copy wrote into the map of the value it was copied from")
	}
	if withExtra.Unwrap() != nil {
		t.Error("Wrap modified its receiver")
	}
	if wrapped.Extra["min_next_bid"] != "8475000.00" || !errors.Is(wrapped, cause) {
		t.Errorf("wrapped lost data: extra=%v", wrapped.Extra)
	}
	if second.Extra["min_next_bid"] != "8475000.00" || second.Extra["other"] != 1 {
		t.Errorf("second = %v, want both keys", second.Extra)
	}
}

func TestErrorsIsMatchesByCode(t *testing.T) {
	errBidTooLow := Unprocessable("bid_too_low", "Bid more.")
	derived := fmt.Errorf("placing bid: %w", errBidTooLow.WithExtra("min_next_bid", "1.00"))

	if !errors.Is(derived, errBidTooLow) {
		t.Error("a copy with extra detail should still match the value it came from")
	}
	if errors.Is(derived, Unprocessable("quote_stale", "Bid more.")) {
		t.Error("errors with different codes must not match")
	}
	if errors.Is(errors.New("bid_too_low"), errBidTooLow) {
		t.Error("a plain error must not match an Error")
	}
}

func TestAsFindsTheErrorThroughWrapping(t *testing.T) {
	cause := errors.New("duplicate key")
	original := Conflict("email_taken", "That address is already registered.").Wrap(cause)

	got, ok := As(fmt.Errorf("signing up: %w", original))
	if !ok || got != original {
		t.Fatalf("As = %v, %v; want the original error", got, ok)
	}
	var target *Error
	if !errors.As(fmt.Errorf("again: %w", original), &target) || target.Code != "email_taken" {
		t.Errorf("errors.As target = %v", target)
	}
	if _, ok := As(cause); ok {
		t.Error("As reported an Error for a plain error")
	}
	if _, ok := As(nil); ok {
		t.Error("As reported an Error for nil")
	}
}

func TestErrorStringIsForLogs(t *testing.T) {
	cause := errors.New("dial tcp: timeout")
	tests := []struct {
		err  *Error
		want string
	}{
		{NotFound("auction"), "not_found: Auction not found."},
		{Internal(cause), "internal_error: Something went wrong on our side. Please try again.: dial tcp: timeout"},
	}
	for _, tt := range tests {
		if got := tt.err.Error(); got != tt.want {
			t.Errorf("Error() = %q, want %q", got, tt.want)
		}
	}
	if Internal(cause).Message == Internal(cause).Error() {
		t.Error("the safe message must not include the cause")
	}
}
