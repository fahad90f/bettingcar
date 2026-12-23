// Package bidding is the bidding domain: the auction engine.
//
// It owns the live state of auctions, bid quotes, bids, bid commands, auction
// events, outcomes, the lifecycle (publish, start, close, cancel) and
// suspicious-bidding flags. Routes:
//
//	/v1/auctions/{auction_id}/bid-quotes   review quotes
//	/v1/auctions/{auction_id}/bids         placing a bid
//	/v1/auctions/{auction_id}/state        polling fallback
//	/v1/auctions/{auction_id}/events       the event stream
//	/v1/auctions/{auction_id}/me           the caller's standing on a lot
//	/v1/me/bid-commands/{idempotency_key}  the stored outcome of a bid action
//	/v1/admin/auctions                     drafting, publishing, cancelling
//
// PostgreSQL owns the outcome: a bid is accepted only inside the transaction
// described in docs/ARCHITECTURE.md section 5, and time comes from the database.
//
// Seams. When a lot sells, the closing transaction opens its settlement through
// SettlementOpener, which the settlement domain implements. The domain owns the
// two-person action dualcontrol.ActionCancelLiveAuction and the case type
// casework.TypeSuspiciousBidding.
//
// The package is a skeleton: the Module below is wired into internal/app and its
// methods are empty until the domain is implemented. Everything the domain needs
// lives in this directory:
//
//	module.go    the Module: construction, routes, jobs, loops
//	queries/     SQL for sqlc; `sqlc generate -f internal/bidding/sqlc.yaml`
//	             regenerates the store package from it
//	store/       generated query code (do not edit)
//
// Reading another domain's tables in a query is fine. Writing them is not: call
// the owner through an interface, or enqueue a job.
package bidding

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
)

// SettlementOpener opens the settlement for a lot that has just sold. It is called
// inside the closing transaction, after the outcome is recorded, so the sale and
// its settlement commit together or not at all. The settlement domain implements
// it; internal/app connects the two.
type SettlementOpener interface {
	OpenForSoldAuction(ctx context.Context, tx pgx.Tx, auctionID uuid.UUID, closedAt time.Time) error
}

// Module is the bidding domain.
type Module struct {
	deps platform.Deps

	settlements SettlementOpener
}

var (
	_ platform.Module            = (*Module)(nil)
	_ platform.LiveFeeder        = (*Module)(nil)
	_ platform.ApprovalExecutors = (*Module)(nil)
	_ platform.CaseResolvers     = (*Module)(nil)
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

// SetSettlementOpener connects the settlement domain. internal/app calls it once,
// before any route or loop runs.
func (m *Module) SetSettlementOpener(settlements SettlementOpener) {
	m.settlements = settlements
}

// LiveFeeds returns the loops every API process runs to keep its event streams
// current: the LISTEN bridge on the auction_events channel and the fallback poll
// of subscribed auctions (docs/ARCHITECTURE.md section 5.4).
func (m *Module) LiveFeeds() []func(ctx context.Context) error {
	return nil
}

// ApprovalExecutors returns the two-person actions this domain carries out;
// internal/app registers them with dualcontrol. The domain owns
// dualcontrol.ActionCancelLiveAuction: until its executor is returned here,
// requests to cancel a live auction are refused with dualcontrol.ErrNoExecutor.
func (m *Module) ApprovalExecutors() map[dualcontrol.Action]dualcontrol.Executor {
	return nil
}

// CaseResolvers returns the resolvers of the case types this domain owns;
// internal/app registers them with casework. The domain owns
// casework.TypeSuspiciousBidding: until its resolver is returned here, such cases
// cannot be resolved (casework.ErrNoResolver).
func (m *Module) CaseResolvers() map[casework.Type]casework.Resolver {
	return nil
}
