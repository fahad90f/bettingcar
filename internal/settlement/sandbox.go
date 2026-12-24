package settlement

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/settlement/payments"
)

// The sandbox's hosted payment page. In a real deployment this page belongs to
// the payment provider and runs on its servers; locally the web application
// renders it from these two operations. They are the provider's side of the
// fence: they read and change the sandbox's own ledger and nothing of ours. A
// payment order changes only later, when the sandbox's signed event reaches the
// webhook endpoint. The page asks for no card details and has nowhere to put any.
//
// The routes exist only when the sandbox is the configured provider and demo
// facilities are enabled (see Register).

// devSandboxPayment is the contract's DevSandboxPayment.
type devSandboxPayment struct {
	PaymentRef     string       `json:"payment_ref"`
	OrderReference uuid.UUID    `json:"order_reference"`
	MerchantName   string       `json:"merchant_name"`
	Description    *string      `json:"description"`
	Amount         money.Amount `json:"amount"`
	Status         string       `json:"status"`
	CanDecide      bool         `json:"can_decide"`
	Outcomes       []string     `json:"outcomes"`
	ReturnPath     string       `json:"return_path"`
	CreatedAt      time.Time    `json:"created_at"`
}

func sandboxPaymentView(p payments.HostedPayment) devSandboxPayment {
	outcomes := []string{}
	if p.Decidable {
		for _, outcome := range payments.Outcomes() {
			outcomes = append(outcomes, string(outcome))
		}
	}
	return devSandboxPayment{
		PaymentRef: p.Ref, OrderReference: p.MerchantOrder, MerchantName: p.MerchantName,
		Description: nullIfBlank(p.Description), Amount: money.FromMinor(p.AmountMinor, p.Currency),
		Status: p.Status, CanDecide: p.Decidable, Outcomes: outcomes,
		ReturnPath: returnPath(p.ReturnURL), CreatedAt: p.CreatedAt,
	}
}

// returnPath reduces the address the buyer is sent back to, to a path on the web
// application, so the page never navigates anywhere else. The path stays escaped:
// a browser reads a backslash as a slash and drops tabs, so "/\host" and
// "/<tab>/host" would lead to another site.
func returnPath(returnURL string) string {
	u, err := url.Parse(returnURL)
	if err != nil {
		return "/"
	}
	path := u.EscapedPath()
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.Contains(path, `\`) {
		return "/"
	}
	if u.RawQuery != "" {
		return path + "?" + u.RawQuery
	}
	return path
}

var errSandboxPaymentNotFound = apperr.NotFound("sandbox payment")

// getDevSandboxPayment answers GET /v1/dev/sandbox-payments/{token}.
func (m *Module) getDevSandboxPayment(w http.ResponseWriter, r *http.Request) error {
	payment, err := m.sandbox.HostedPayment(r.Context(), r.PathValue("token"))
	if errors.Is(err, payments.ErrPaymentNotFound) {
		return errSandboxPaymentNotFound
	}
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, sandboxPaymentView(payment))
}

type sandboxOutcomeInput struct {
	Outcome      *string `json:"outcome"`
	DelaySeconds *int    `json:"delay_seconds"`
}

// decideDevSandboxPayment answers POST /v1/dev/sandbox-payments/{token}/outcome.
// The answer is the sandbox's own view of its payment. It is not proof of payment
// for anyone: the marketplace believes only the signed event that follows.
func (m *Module) decideDevSandboxPayment(w http.ResponseWriter, r *http.Request) error {
	var in sandboxOutcomeInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	if in.Outcome == nil {
		return invalidField("outcome", "required", "Choose how the payment ends.")
	}
	outcome := payments.Outcome(*in.Outcome)
	known := false
	for _, candidate := range payments.Outcomes() {
		known = known || candidate == outcome
	}
	if !known {
		return invalidField("outcome", "invalid", "Is not an outcome the sandbox offers.")
	}
	var delay time.Duration
	if in.DelaySeconds != nil {
		if outcome != payments.OutcomeDelay {
			return invalidField("delay_seconds", "invalid", "Only the delay outcome takes a delay.")
		}
		delay = time.Duration(*in.DelaySeconds) * time.Second
		if delay < payments.MinSandboxDelay || delay > payments.MaxSandboxDelay {
			return invalidField("delay_seconds", "invalid", "The delay must be between 5 and 3600 seconds.")
		}
	}
	payment, err := m.sandbox.Decide(r.Context(), r.PathValue("token"), outcome, delay)
	switch {
	case errors.Is(err, payments.ErrPaymentNotFound):
		return errSandboxPaymentNotFound
	case errors.Is(err, payments.ErrAlreadyDecided):
		return errSandboxAlreadyDecided
	case err != nil:
		return err
	}
	return httpx.JSON(w, http.StatusOK, sandboxPaymentView(payment))
}
