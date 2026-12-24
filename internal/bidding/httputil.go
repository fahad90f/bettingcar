package bidding

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/money"
)

const (
	// maxBodyBytes bounds the JSON bodies of this domain, none of which is more
	// than a few fields.
	maxBodyBytes = 8 << 10

	// Reasons given by staff: the contract's AdminReason.
	minReasonLength = 10
	maxReasonLength = 1000

	// Idempotency keys: the contract's IdempotencyKey parameter, which is also the
	// CHECK on bid_commands.idempotency_key.
	minKeyLength = 16
	maxKeyLength = 128

	// maxAmountDigits is the longest whole part the contract's MoneyInput allows.
	maxAmountDigits = 15

	headerIdempotencyKey = "Idempotency-Key"
)

// Page sizes of the collections of this domain: the contract's Page and PageSize.
const (
	defaultPageSize = 24
	maxPageSize     = 60
)

// The refusals every staff route can give. The codes and wording are the
// platform's (package authn); they are repeated here for the routes that accept
// any one of several permissions, which authn.RequireStaff cannot express.
var (
	errForbidden = apperr.Forbidden(apperr.CodeForbidden, "You do not have permission to do this.")
	errOwnLot    = apperr.Forbidden(apperr.CodeForbidden, "You sell this lot, act for its seller or have bid on it. Two other members of staff have to decide.")
	// The same code as authn's guard for sensitive changes, so that clients handle both alike.
	errHighBidNeedsVerification = apperr.Forbidden("reauth_required", "For a bid of this size we check again that it is you. Confirm it, then review your bid.")
	errMFARequired              = apperr.Forbidden("mfa_required", "Verify your second factor to use the staff console.")
)

// requireAnyStaff admits staff whose roles grant at least one of the permissions
// and whose session has passed a second factor.
func requireAnyStaff(permissions ...authz.Permission) httpx.Middleware {
	return func(next httpx.HandlerFunc) httpx.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) error {
			if _, err := staffWithAny(r, permissions...); err != nil {
				return err
			}
			return next(w, r)
		}
	}
}

// staffWithAny returns the principal when it is staff with one of the permissions
// and a verified second factor, and the refusal otherwise.
func staffWithAny(r *http.Request, permissions ...authz.Permission) (authn.Principal, error) {
	p, ok := authn.PrincipalFrom(r.Context())
	if !ok {
		return authn.Principal{}, apperr.Unauthenticated()
	}
	granted := false
	for _, permission := range permissions {
		granted = granted || p.Can(permission)
	}
	switch {
	case !granted:
		return authn.Principal{}, errForbidden
	case !p.MFAVerified():
		return authn.Principal{}, errMFARequired
	}
	return p, nil
}

// principal returns the signed-in user of a route guarded by authn.RequireUser.
func principal(r *http.Request) (authn.Principal, error) {
	p, ok := authn.PrincipalFrom(r.Context())
	if !ok {
		return authn.Principal{}, apperr.Unauthenticated()
	}
	return p, nil
}

// writeNoStore answers with JSON that no cache may keep: everything this domain
// returns is either private or carries a price and a deadline.
func writeNoStore(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, status, v)
}

// optional is a JSON property that may be absent, null or a value: a PATCH and a
// nullable required property both need to tell the three apart.
type optional[T any] struct {
	Set   bool
	Null  bool
	Value T
}

func (o *optional[T]) UnmarshalJSON(data []byte) error {
	o.Set = true
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		o.Null = true
		return nil
	}
	return json.Unmarshal(data, &o.Value)
}

// fieldErrors collects the problems of one request's input.
type fieldErrors []apperr.FieldError

func (f *fieldErrors) add(field, code, message string) {
	*f = append(*f, apperr.Field(field, code, message))
}

func (f fieldErrors) err() error {
	if len(f) == 0 {
		return nil
	}
	return apperr.Validation(f...)
}

// storable reports whether PostgreSQL can hold a text: valid UTF-8 without a NUL
// character. JSON and a query string can carry one; the database refuses it.
func storable(text string) bool {
	return utf8.ValidString(text) && !strings.ContainsRune(text, 0)
}

// reason checks a staff reason against the contract and returns it trimmed.
func (f *fieldErrors) reason(raw string) string {
	reason := strings.TrimSpace(raw)
	switch n := utf8.RuneCountInString(reason); {
	case !storable(reason):
		f.add("reason", "invalid_characters", "The reason contains a character that cannot be stored.")
	case n == 0:
		f.add("reason", "required", "Give the reason for this action.")
	case n < minReasonLength:
		f.add("reason", "too_short", "The reason must be at least 10 characters.")
	case n > maxReasonLength:
		f.add("reason", "too_long", "The reason must be at most 1000 characters.")
	}
	return reason
}

// amount parses a MoneyInput: a decimal string in major units, greater than zero.
func (f *fieldErrors) amount(field, raw, currency string) int64 {
	whole, _, _ := strings.Cut(raw, ".")
	if raw == "" {
		f.add(field, "required", "Enter an amount.")
		return 0
	}
	if len(whole) > maxAmountDigits {
		f.add(field, "invalid_amount", "The amount is too large.")
		return 0
	}
	minor, err := money.Parse(raw, currency)
	switch {
	case errors.Is(err, money.ErrTooPrecise):
		f.add(field, "invalid_amount", "The amount has too many decimal places.")
	case err != nil:
		f.add(field, "invalid_amount", "Enter the amount as a plain number, for example 8475000.")
	case minor <= 0:
		f.add(field, "invalid_amount", "The amount must be greater than zero.")
	default:
		return minor
	}
	return 0
}

// timestamp parses an RFC 3339 date-time, to the microsecond: the database keeps
// no more, so two times it cannot tell apart must not pass for different ones here.
func (f *fieldErrors) timestamp(field, raw string) time.Time {
	if raw == "" {
		f.add(field, "required", "Enter a date and time.")
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		f.add(field, "invalid_datetime", "Must be a date and time in RFC 3339 form, for example 2026-12-28T13:00:00Z.")
		return time.Time{}
	}
	return t.UTC().Truncate(time.Microsecond)
}

// uuidField parses a UUID in its canonical form.
func (f *fieldErrors) uuidField(field, raw string) uuid.UUID {
	if raw == "" {
		f.add(field, "required", "This field is required.")
		return uuid.Nil
	}
	id, err := uuid.Parse(raw)
	if err != nil || len(raw) != 36 {
		f.add(field, "invalid_uuid", "Must be a UUID.")
		return uuid.Nil
	}
	return id
}

// idempotencyKey reads the key that identifies one confirmed action.
func idempotencyKey(r *http.Request) (string, error) {
	key := r.Header.Get(headerIdempotencyKey)
	if err := validKey(headerIdempotencyKey, key); err != nil {
		return "", err
	}
	return key, nil
}

// validKey checks an idempotency key: 16 to 128 visible ASCII characters, which is
// what a header can carry unchanged and what the table stores.
func validKey(field, key string) error {
	if key == "" {
		return apperr.Validation(apperr.Field(field, "required", "Send the idempotency key of this confirmation."))
	}
	if len(key) < minKeyLength || len(key) > maxKeyLength {
		return apperr.Validation(apperr.Field(field, "invalid_length", "The idempotency key must be 16 to 128 characters."))
	}
	for i := range len(key) {
		if key[i] <= ' ' || key[i] > '~' {
			return apperr.Validation(apperr.Field(field, "invalid_characters", "The idempotency key may hold visible ASCII characters only."))
		}
	}
	return nil
}

// enumQuery reads an optional query parameter that must be one of the allowed
// values. It returns nil when the parameter is absent.
func enumQuery(r *http.Request, name string, allowed ...string) (*string, error) {
	value := httpx.QueryString(r, name)
	if value == "" {
		return nil, nil
	}
	for _, candidate := range allowed {
		if value == candidate {
			return &value, nil
		}
	}
	return nil, apperr.Validation(apperr.Field(name, "invalid_value", "Must be one of: "+strings.Join(allowed, ", ")+"."))
}

// uuidQuery reads an optional UUID query parameter.
func uuidQuery(r *http.Request, name string) (*uuid.UUID, error) {
	raw := httpx.QueryString(r, name)
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil || len(raw) != 36 {
		return nil, apperr.Validation(apperr.Field(name, "invalid_uuid", "Must be a UUID."))
	}
	return &id, nil
}
