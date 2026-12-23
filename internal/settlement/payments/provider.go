// Package payments is the boundary between the marketplace and a payment provider.
//
// The settlement domain talks to a provider only through [Provider]: it asks for a
// hosted checkout, reads a payment back by its reference, asks for a refund and
// hands over a webhook delivery to be verified and parsed. Collection happens on
// the provider's own page. Nothing on this side of the interface ever sees a card
// number or a security code, and none of its types has a field for one.
//
// Two drivers exist. [None] is the honest answer when no provider is enabled:
// every call fails with [ErrUnavailable]. [Sandbox] is a complete local provider
// for development and demonstration, with its own ledger in the schema
// sandbox_psp, a hosted page that chooses how a payment ends, and signed webhook
// events delivered over HTTP. It moves no money.
//
// A real provider is added as a third implementation of Provider that verifies
// that provider's own signature scheme and maps its events onto [Event]. Live
// money movement stays disabled until PAYMENTS_LIVE_ENABLED is accepted by the
// configuration, which it is not yet: see [Usable].
package payments

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/config"
)

// Status is the state of a payment at the provider, in the vocabulary of this
// package. The provider's own word for it travels beside it as ProviderStatus.
type Status string

const (
	// StatusCreated: the payment exists and the buyer has not acted on it.
	StatusCreated Status = "created"
	// StatusPending: the buyer has started paying and the provider is waiting for
	// the money.
	StatusPending Status = "pending"
	// StatusSucceeded: the full amount was received.
	StatusSucceeded Status = "succeeded"
	// StatusFailed: the attempt ended without payment.
	StatusFailed Status = "failed"
	// StatusPartiallyRefunded and StatusRefunded: money was returned.
	StatusPartiallyRefunded Status = "partially_refunded"
	StatusRefunded          Status = "refunded"
)

// Received reports whether the status means the provider holds, or held, the
// buyer's money: the payment succeeded, whatever was returned afterwards.
func (s Status) Received() bool {
	return s == StatusSucceeded || s == StatusPartiallyRefunded || s == StatusRefunded
}

// Payment is the provider's own record of one payment.
type Payment struct {
	// Ref is the provider's reference for the payment.
	Ref string
	// MerchantOrder is our reference, given when the checkout was created: the id
	// of the payment order.
	MerchantOrder uuid.UUID
	AmountMinor   int64
	Currency      string
	Status        Status
	// ProviderStatus is the status in the provider's own words.
	ProviderStatus string
	// RefundedMinor is everything returned so far.
	RefundedMinor int64
	// UpdatedAt is when the provider last changed the payment.
	UpdatedAt time.Time
}

// CheckoutRequest asks the provider to collect an amount for one payment order.
type CheckoutRequest struct {
	// MerchantOrder is the id of the payment order. Asking twice for the same
	// order returns the same checkout.
	MerchantOrder uuid.UUID
	AmountMinor   int64
	Currency      string
	// Description is shown to the buyer on the provider's page.
	Description string
	// ReturnURL is where the provider sends the buyer afterwards. Arriving there
	// proves nothing about the payment.
	ReturnURL string
}

// Checkout is a payment the provider is ready to collect.
type Checkout struct {
	// ProviderRef is the provider's reference for the payment.
	ProviderRef string
	// RedirectURL is the provider's hosted payment page.
	RedirectURL string
}

// RefundRequest asks the provider to return part or all of a payment.
type RefundRequest struct {
	ProviderRef string
	AmountMinor int64
	Currency    string
	// IdempotencyKey names the request: the provider carries out one refund per
	// key however often it is sent.
	IdempotencyKey string
}

// EventType says what happened to a payment.
type EventType string

const (
	EventPaymentSucceeded EventType = "payment_succeeded"
	EventPaymentFailed    EventType = "payment_failed"
	EventPaymentPending   EventType = "payment_pending"
	EventPaymentRefunded  EventType = "payment_refunded"
)

// Event is a verified provider event about one payment.
type Event struct {
	// ID is the provider's identifier of the event, the same on every delivery.
	ID   string
	Type EventType
	// Created is when the provider created the event. It decides the order in
	// which events are applied.
	Created       time.Time
	PaymentRef    string
	MerchantOrder uuid.UUID
	Currency      string
	// AmountMinor and RefundedMinor are the event's amounts in minor units of
	// Currency. AmountsKnown is false when they cannot be expressed that way (a
	// currency this deployment does not handle, or more decimal places than the
	// currency has); such an event can only be recorded as a mismatch.
	AmountMinor   int64
	RefundedMinor int64
	AmountsKnown  bool
	// Amount is the amount as the event stated it, for the record.
	Amount string
}

// WebhookRequest is one delivery to the webhook endpoint.
type WebhookRequest struct {
	Header http.Header
	// Body is the raw request body. The signature covers these bytes.
	Body []byte
	// Now is the server clock the timestamp is judged against.
	Now time.Time
}

// Provider is a payment provider.
type Provider interface {
	// Key is the provider's name in configuration, in payment_orders.provider and
	// in the webhook path.
	Key() string
	// Sandbox reports whether the provider is the local sandbox, which moves no
	// money.
	Sandbox() bool
	// CreateCheckout opens a hosted payment for an order. It is idempotent per
	// merchant order.
	CreateCheckout(ctx context.Context, req CheckoutRequest) (Checkout, error)
	// FetchPayment reads the provider's own record of a payment by the provider's
	// reference. It returns ErrPaymentNotFound when the provider has none.
	FetchPayment(ctx context.Context, ref string) (Payment, error)
	// Refund asks for money to be returned and reports the payment as the
	// provider then holds it. A refusal wraps ErrRefundRefused.
	Refund(ctx context.Context, req RefundRequest) (Payment, error)
	// ParseWebhook verifies a delivery and returns the event it carries. It
	// returns ErrSignatureInvalid, ErrTimestampStale or a *MalformedEventError,
	// and never an event from a delivery that failed verification.
	ParseWebhook(ctx context.Context, req WebhookRequest) (Event, error)
}

var (
	// ErrUnavailable means no payment provider is enabled in this deployment.
	ErrUnavailable = errors.New("payments: no payment provider is enabled")
	// ErrPaymentNotFound means the provider has no payment under the reference.
	ErrPaymentNotFound = errors.New("payments: the provider has no such payment")
	// ErrSignatureInvalid means a webhook delivery carries no valid signature.
	ErrSignatureInvalid = errors.New("payments: the webhook signature is missing, malformed or wrong")
	// ErrTimestampStale means a correctly signed delivery is outside the
	// freshness window.
	ErrTimestampStale = errors.New("payments: the webhook timestamp is outside the freshness window")
	// ErrRefundRefused means the provider would not carry out a refund.
	ErrRefundRefused = errors.New("payments: the provider refused the refund")
)

// FieldProblem names one thing wrong with a webhook body.
type FieldProblem struct {
	Field   string
	Code    string
	Message string
}

// MalformedEventError means a correctly signed delivery does not carry an event:
// its body is not JSON (NotJSON) or does not have the event's shape (Fields).
type MalformedEventError struct {
	NotJSON bool
	Fields  []FieldProblem
}

func (e *MalformedEventError) Error() string {
	if e.NotJSON {
		return "payments: the webhook body is not valid JSON"
	}
	return "payments: the webhook body is not a payment event"
}

// Usable reports whether payments can be taken through p under cfg. The sandbox
// is usable wherever it may be built; any other provider moves real money and
// stays off until live payments are enabled, which the configuration refuses for
// now.
func Usable(p Provider, cfg config.Config) bool {
	if p == nil || p.Key() == config.PaymentsNone {
		return false
	}
	return p.Sandbox() || cfg.PaymentsLiveEnabled
}

// None is the provider of a deployment that takes no online payments. Every call
// says so.
type None struct{}

var _ Provider = None{}

// Key implements Provider.
func (None) Key() string { return config.PaymentsNone }

// Sandbox implements Provider.
func (None) Sandbox() bool { return false }

// CreateCheckout implements Provider.
func (None) CreateCheckout(context.Context, CheckoutRequest) (Checkout, error) {
	return Checkout{}, ErrUnavailable
}

// FetchPayment implements Provider.
func (None) FetchPayment(context.Context, string) (Payment, error) {
	return Payment{}, ErrUnavailable
}

// Refund implements Provider.
func (None) Refund(context.Context, RefundRequest) (Payment, error) {
	return Payment{}, ErrUnavailable
}

// ParseWebhook implements Provider.
func (None) ParseWebhook(context.Context, WebhookRequest) (Event, error) {
	return Event{}, ErrUnavailable
}
