// Package settlement is the settlement domain: what happens after a lot sells.
//
// It owns settlements and their statement lines, invoices, payment orders and
// provider events, the handover checklist and the pickup arrangement, disputes and
// defaults, reconciliation with the payment provider, and the provider interface
// with its local sandbox (package payments). Routes:
//
//	/v1/me/wins, /v1/seller/sales          the buyer's and the seller's sales
//	/v1/me/settlements/{id}...             the settlement both parties share
//	/v1/me/invoices/{id}                   the frozen documents
//	/v1/webhooks/payments/{provider}       provider events
//	/v1/admin/settlements, /v1/admin/payments   payouts, refunds, reconciliation
//	/v1/dev/sandbox-payments/{token}...    the sandbox's hosted page (demo only)
//
// # What decides what
//
// Winning, paying and handing over are separate records. The statement is computed
// once, by internal/fees from the fee schedule frozen on the auction, when the
// settlement is opened, and never again. A payment counts as received only when a
// verified provider event or a read of the provider's own record says so: nothing
// a browser or a member of staff sends marks anything paid. No decision on a case
// moves money, a default charges nobody, and no payment order is ever created for
// anyone but the recorded winner.
//
// # Seams
//
// The Module implements bidding.SettlementOpener (OpenForSoldAuction) and returns
// the resolvers of the case types dispute, default_review and settlement_exception.
//
// Files:
//
//	module.go      construction, routes, jobs
//	open.go        OpenForSoldAuction: statement, documents, checklist
//	statement.go   the statement and the two documents as the contract shapes them
//	party.go       what a buyer or seller reads; party_actions.go what they do
//	checkout.go    the hosted checkout
//	webhook.go     verified provider events
//	payment.go     the one place a payment order and its settlement change state
//	reconcile.go   comparing orders with the provider's record
//	holds.go       disputes, defaults, reminders and the case resolvers
//	admin.go       the staff operations
//	sandbox.go     the sandbox's hosted page
//	payments/      the provider interface, the sandbox and the "none" driver
//	queries/       SQL for sqlc; store/ is generated from it
package settlement

import (
	"context"
	"time"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/ratelimit"
	"github.com/fahad90f/bettingcar/internal/settlement/payments"
)

// WebhookPath is where a payment provider delivers its events; the provider's key
// follows it.
const WebhookPath = "/v1/webhooks/payments/"

// SandboxPagePath is the path of the sandbox's hosted payment page in the web
// application; the checkout token follows it. The page reads and completes the
// payment through /v1/dev/sandbox-payments.
const SandboxPagePath = "/dev/sandbox-payments"

// freshAuthWindow is how recently a member of staff must have proved who they are
// before recording a payout or asking for a refund.
const freshAuthWindow = 10 * time.Minute

// Rate limits of this domain's forms, per account. They are generous for a person
// and tight for a script.
var (
	limitCheckout = ratelimit.Policy{Name: "settlement_checkout", Limit: 20, Window: 10 * time.Minute}
	limitHandover = ratelimit.Policy{Name: "settlement_handover", Limit: 60, Window: 10 * time.Minute}
	limitDispute  = ratelimit.Policy{Name: "settlement_dispute", Limit: 5, Window: time.Hour}
	limitMessage  = ratelimit.Policy{Name: "settlement_message", Limit: 20, Window: 10 * time.Minute}
	// limitWebhook is per sending address. A provider retries in bursts.
	limitWebhook = ratelimit.Policy{Name: "payment_webhook", Limit: 300, Window: time.Minute}
	// limitSandboxPage is per client address: the page is public to whoever holds a
	// checkout token.
	limitSandboxPage = ratelimit.Policy{Name: "sandbox_page", Limit: 60, Window: time.Minute}
)

// Module is the settlement domain.
type Module struct {
	deps platform.Deps
	lots *lotview.Reader
	// provider is the payment provider of this deployment; payments.None when
	// there is none.
	provider payments.Provider
	// sandbox is the local provider, set only when it is the configured provider
	// and demo facilities are enabled.
	sandbox *payments.Sandbox
}

var (
	_ platform.Module        = (*Module)(nil)
	_ platform.CaseResolvers = (*Module)(nil)
)

// New builds the domain from the platform dependencies.
func New(deps platform.Deps) *Module {
	m := &Module{deps: deps, lots: lotview.New(deps), provider: payments.None{}}
	cfg := deps.Config
	// The sandbox needs its hosted page, which exists only with the demo
	// facilities. Without them a deployment configured for the sandbox takes no
	// payments, and says so.
	if cfg.PaymentsProvider == config.PaymentsSandbox && cfg.DemoEnabled() {
		merchant := ""
		if deps.Market != nil {
			merchant = deps.Market.Brand.Name
		}
		m.sandbox = payments.NewSandbox(deps.Pool, payments.SandboxConfig{
			WebhookURL:    trimSlash(cfg.APIPublicURL) + WebhookPath + config.PaymentsSandbox,
			WebhookSecret: cfg.SandboxWebhookSecret,
			HostedPageURL: trimSlash(cfg.PublicWebOrigin) + SandboxPagePath,
			MerchantName:  merchant,
			Logger:        deps.Logger,
		})
		m.provider = m.sandbox
	}
	return m
}

// paymentsUsable reports whether this deployment can take a payment.
func (m *Module) paymentsUsable() bool {
	return payments.Usable(m.provider, m.deps.Config)
}

// Register adds the domain's routes.
func (m *Module) Register(r *httpx.Router) {
	limiter := m.deps.Limiter
	perUser := func(policy ratelimit.Policy) httpx.Middleware {
		return httpx.RateLimit(limiter, policy, httpx.KeyByUser)
	}

	// A buyer or seller. Who may see which settlement is decided in each query: a
	// settlement the caller is no party to does not exist for them.
	party := r.Group(authn.RequireUser, httpx.NoStore)
	party.Handle("GET /v1/me/wins", m.listMyWins)
	party.Handle("GET /v1/seller/sales", m.listSellerSales)
	party.Handle("GET /v1/me/settlements/{id}", m.getSettlement)
	party.Handle("GET /v1/me/settlements/{id}/payment", m.getSettlementPayment)
	party.Handle("GET /v1/me/invoices/{id}", m.getInvoice)
	party.Handle("POST /v1/me/settlements/{id}/checkout", m.createSettlementCheckout, perUser(limitCheckout))
	party.Handle("PUT /v1/me/settlements/{id}/pickup", m.setSettlementPickup, httpx.RequireJSON, perUser(limitHandover))
	party.Handle("POST /v1/me/settlements/{id}/steps/{code}/confirm", m.confirmSettlementStep, httpx.RequireJSON, perUser(limitHandover))
	party.Handle("POST /v1/me/settlements/{id}/disputes", m.openSettlementDispute, httpx.RequireJSON, perUser(limitDispute))
	party.Handle("POST /v1/me/settlements/{id}/messages", m.sendSettlementMessage, httpx.RequireJSON, perUser(limitMessage))

	// The payment provider. No session: the caller proves itself with a signature.
	r.Handle("POST "+WebhookPath+"{provider}", m.receivePaymentWebhook,
		httpx.RequireJSON, httpx.RateLimit(limiter, limitWebhook, httpx.KeyByIP))

	// Staff.
	readers := r.Group(requireAnyPermission(authz.ManageSettlements, authz.HandleDisputes, authz.ViewRecords), httpx.NoStore)
	readers.Handle("GET /v1/admin/settlements", m.listAdminSettlements)
	readers.Handle("GET /v1/admin/settlements/{id}", m.getAdminSettlement)

	finance := r.Group(httpx.NoStore)
	finance.Handle("GET /v1/admin/payments/reconciliation", m.listAdminPaymentDiscrepancies,
		authn.RequireStaff(authz.ManageSettlements))
	finance.Handle("POST /v1/admin/settlements/{id}/reconcile", m.reconcileAdminSettlement,
		authn.RequireStaff(authz.ManageSettlements), httpx.RequireJSON)
	finance.Handle("POST /v1/admin/settlements/{id}/payout", m.decideAdminSettlementPayout,
		authn.RequireStaff(authz.ReleasePayouts), authn.RequireFreshAuth(freshAuthWindow), httpx.RequireJSON)
	finance.Handle("POST /v1/admin/settlements/{id}/refund", m.refundAdminSettlement,
		authn.RequireStaff(authz.IssueRefunds), authn.RequireFreshAuth(freshAuthWindow), httpx.RequireJSON)

	// The sandbox's hosted page exists only beside the sandbox itself; anywhere
	// else these paths are simply not there.
	if m.sandbox != nil {
		page := r.Group(httpx.NoStore, httpx.RateLimit(limiter, limitSandboxPage, httpx.KeyByIP))
		page.Handle("GET /v1/dev/sandbox-payments/{token}", m.getDevSandboxPayment)
		page.Handle("POST /v1/dev/sandbox-payments/{token}/outcome", m.decideDevSandboxPayment, httpx.RequireJSON)
	}
}

// Job kinds and periodic tasks of this domain.
const (
	// kindReconcileOrder reads one payment order from the provider and applies
	// what it reports. Payload: {"order_id": "..."}.
	kindReconcileOrder = "settlement.reconcile_order"

	taskDefaults  = "settlement.defaults"
	taskReconcile = "settlement.reconcile"
	taskReminders = "settlement.payment_reminders"
)

// RegisterJobs adds the domain's job handlers and periodic tasks.
func (m *Module) RegisterJobs(reg *jobs.Registry) {
	reg.Register(kindReconcileOrder, m.reconcileOrderJob)
	reg.Periodic(taskDefaults, time.Minute, m.reviewOverduePayments)
	reg.Periodic(taskReconcile, 2*time.Minute, m.reconcileDueOrders)
	reg.Periodic(taskReminders, 10*time.Minute, m.sendPaymentReminders)
	if m.sandbox != nil {
		m.sandbox.RegisterJobs(reg)
	}
}

// Background returns the loops the worker process runs for this domain. Everything
// it does on a schedule is a periodic task, so there are none.
func (m *Module) Background() []func(ctx context.Context) error {
	return nil
}

// CaseResolvers returns the resolvers of the case types this domain owns;
// internal/app registers them with casework.
func (m *Module) CaseResolvers() map[casework.Type]casework.Resolver {
	return map[casework.Type]casework.Resolver{
		casework.TypeDispute:             m.resolveDispute,
		casework.TypeDefaultReview:       m.resolveDefaultReview,
		casework.TypeSettlementException: m.resolveSettlementException,
	}
}

func trimSlash(s string) string {
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}
