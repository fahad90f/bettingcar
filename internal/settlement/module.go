// Package settlement is the settlement domain: what happens after a lot sells.
//
// It owns settlements and their statement lines, invoices, payment orders and
// provider events, deposit holds, the handover checklist and arrangements,
// disputes and defaults, and the payment provider interface with its local
// sandbox. Routes:
//
//	/v1/me/wins, /v1/me/settlements        the buyer's and seller's view of a sale
//	/v1/me/invoices                        issued documents
//	/v1/webhooks/payments/{provider}       provider events
//	/v1/admin/settlements, /v1/admin/payments   payouts, refunds, reconciliation
//
// Payment state changes only through verified provider events and reconciliation,
// and every amount comes from internal/fees using the auction's frozen fee
// schedule. The sandbox provider is registered only outside staging and
// production.
//
// Seams. The Module implements bidding.SettlementOpener. The domain owns the case
// types casework.TypeDispute, casework.TypeDefaultReview and
// casework.TypeSettlementException.
//
// The package is a skeleton: the Module below is wired into internal/app and its
// methods are empty until the domain is implemented. Everything the domain needs
// lives in this directory:
//
//	module.go    the Module: construction, routes, jobs, loops
//	queries/     SQL for sqlc; `sqlc generate -f internal/settlement/sqlc.yaml`
//	             regenerates the store package from it
//	store/       generated query code (do not edit)
//
// Reading another domain's tables in a query is fine. Writing them is not: call
// the owner through an interface, or enqueue a job.
package settlement

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
)

// ErrNotImplemented is returned by OpenForSoldAuction until the domain is built.
var ErrNotImplemented = errors.New("settlement: opening a settlement is not implemented yet")

// Module is the settlement domain.
type Module struct {
	deps platform.Deps
}

var (
	_ platform.Module        = (*Module)(nil)
	_ platform.CaseResolvers = (*Module)(nil)
)

// New builds the domain from the platform dependencies.
func New(deps platform.Deps) *Module {
	return &Module{deps: deps}
}

// Register adds the domain's routes.
func (m *Module) Register(r *httpx.Router) {}

// RegisterJobs adds the domain's job handlers and periodic tasks.
func (m *Module) RegisterJobs(reg *jobs.Registry) {}

// Background returns the loops the worker process runs for this domain.
func (m *Module) Background() []func(ctx context.Context) error {
	return nil
}

// OpenForSoldAuction opens the settlement of a lot that has just sold. The bidding
// domain calls it inside the closing transaction (bidding.SettlementOpener), so an
// error here leaves the auction open to be closed again later.
//
// It is not implemented yet and says so: a sale is never closed without its
// settlement.
func (m *Module) OpenForSoldAuction(ctx context.Context, tx pgx.Tx, auctionID uuid.UUID, closedAt time.Time) error {
	return ErrNotImplemented
}

// CaseResolvers returns the resolvers of the case types this domain owns;
// internal/app registers them with casework. The domain owns casework.TypeDispute,
// casework.TypeDefaultReview and casework.TypeSettlementException: until a type's
// resolver is returned here, its cases cannot be resolved (casework.ErrNoResolver).
func (m *Module) CaseResolvers() map[casework.Type]casework.Resolver {
	return nil
}
