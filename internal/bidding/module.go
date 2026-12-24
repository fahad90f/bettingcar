// Package bidding is the bidding domain: the auction engine.
//
// It owns the live state of auctions, bid quotes, bids, bid commands, auction
// events, outcomes, the lifecycle (publish, start, close, cancel) and
// suspicious-bidding flags. Bids are direct and ascending: the amount submitted
// is the amount offered, and there is no proxy bidding.
//
// PostgreSQL owns the outcome. A bid is accepted only inside the transaction of
// docs/ARCHITECTURE.md section 5.2, under the auction's row lock and against the
// database clock, and the triggers of the schema check every rule again. What the
// package adds is the order of things and the explanations: which rule refused a
// bid, in the contract's words, and what the buyer can do about it.
//
// Files:
//
//	module.go         the Module: construction, routes, jobs, loops, seams
//	decide.go         the rules of a bid as pure functions (Decide, Quotable)
//	engine.go         the bid transaction and the idempotent command store
//	rejection.go      rejection codes as problem documents
//	quotes.go         review quotes, the caller's standing, stored outcomes,
//	                  the public state and bid history
//	stream.go         the event stream and the feed that keeps it current
//	lifecycle.go      starting, closing, cancelling; the periodic sweep
//	admin_view.go     what staff see of an auction
//	admin_actions.go  drafting, publishing, cancelling, the featured rank
//	flags.go          suspicious-bidding checks, flags and their cases
//	account.go        the caller's bids and the account home's counts
//	queries/          SQL for sqlc; `sqlc generate -f internal/bidding/sqlc.yaml`
//	store/            generated query code (do not edit)
//
// What does not exist, on purpose: no function, job or route edits or deletes a
// bid, places one for somebody else, moves the deadline of a published lot other
// than by accepting a bid, or names a winner. The outcome is OutcomeOf applied to
// the ledger, and the database refuses anything else.
//
// Seams. When a lot sells, the closing transaction opens its settlement through
// SettlementOpener, which the settlement domain implements. Suspending accounts
// as the outcome of a case goes through AccountSuspender, which the identity
// domain implements. The domain owns the two-person action
// dualcontrol.ActionCancelLiveAuction and the case type
// casework.TypeSuspiciousBidding.
package bidding

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/ratelimit"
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
	lots *lotview.Reader

	settlements SettlementOpener
	suspender   AccountSuspender

	// Fee schedules and terms versions an auction was published with. Both are
	// immutable once published, so each is read once per process.
	schedules sync.Map
	terms     sync.Map

	// batch is lifecycleBatch; the tests make it small.
	batch int32

	feed *liveFeed
}

var (
	_ platform.Module            = (*Module)(nil)
	_ platform.LiveFeeder        = (*Module)(nil)
	_ platform.ApprovalExecutors = (*Module)(nil)
	_ platform.CaseResolvers     = (*Module)(nil)
)

// New builds the domain from the platform dependencies.
func New(deps platform.Deps) *Module {
	m := &Module{deps: deps, lots: lotview.New(deps), batch: lifecycleBatch}
	m.feed = newLiveFeed(m)
	return m
}

// route is one operation of the domain: its ServeMux pattern, its handler and
// the middleware that guards it.
type route struct {
	pattern string
	handler httpx.HandlerFunc
	guards  []httpx.Middleware
}

// routes lists every operation the contract tags "bidding". It is the whole
// surface of the domain: there is no route that changes a bid, a deadline or a
// winner, and a test walks this table and the contract to keep it so.
func (m *Module) routes() []route {
	limiter := m.deps.Limiter
	user := authn.RequireUser
	bidLimit := httpx.RateLimit(limiter, ratelimit.Bid, httpx.KeyByUser)
	quoteLimit := httpx.RateLimit(limiter, ratelimit.Quote, httpx.KeyByUser)
	streamLimit := httpx.RateLimit(limiter, ratelimit.SSEConnect, httpx.KeyByIP)
	manage := authn.RequireStaff(authz.ManageAuctions)
	review := authn.RequireStaff(authz.ReviewSuspiciousBidding)
	readAuctions := requireAnyStaff(authz.ManageAuctions, authz.ReviewSuspiciousBidding, authz.ViewRecords)

	return []route{
		// Public: the state, the history and the stream of a published auction.
		{"GET /v1/auctions/{auction_id}/state", m.getAuctionState, nil},
		{"GET /v1/auctions/{auction_id}/bids", m.listAuctionBids, nil},
		{"GET /v1/auctions/{auction_id}/events", m.streamAuctionEvents, []httpx.Middleware{streamLimit}},

		// The signed-in caller: standing, quotes, bids and their stored outcomes.
		{"GET /v1/auctions/{auction_id}/me", m.getMyAuctionStatus, []httpx.Middleware{user}},
		{"POST /v1/auctions/{auction_id}/bid-quotes", m.createBidQuote, []httpx.Middleware{user, quoteLimit}},
		{"POST /v1/auctions/{auction_id}/bids", m.placeBid, []httpx.Middleware{user, bidLimit}},
		{"GET /v1/me/bid-commands/{idempotency_key}", m.getBidCommand, []httpx.Middleware{user}},
		{"GET /v1/me/bids", m.listMyBids, []httpx.Middleware{user}},
		{"GET /v1/me/overview", m.getAccountOverview, []httpx.Middleware{user}},

		// Staff: the lifecycle of an auction. Cancelling checks its permission
		// itself, because which one it needs depends on whether bidding has opened.
		{"GET /v1/admin/auctions", m.listAdminAuctions, []httpx.Middleware{readAuctions}},
		{"POST /v1/admin/auctions", m.createAdminAuction, []httpx.Middleware{manage}},
		{"GET /v1/admin/auctions/{auction_id}", m.getAdminAuction, []httpx.Middleware{readAuctions}},
		{"PATCH /v1/admin/auctions/{auction_id}", m.updateAdminAuction, []httpx.Middleware{manage}},
		{"POST /v1/admin/auctions/{auction_id}/publish", m.publishAdminAuction, []httpx.Middleware{manage}},
		{"POST /v1/admin/auctions/{auction_id}/cancel", m.cancelAdminAuction, nil},
		{"PUT /v1/admin/auctions/{auction_id}/featured", m.setAdminAuctionFeatured, []httpx.Middleware{manage}},

		// Staff: suspicious-bidding flags.
		{"GET /v1/admin/bidding-flags", m.listAdminBiddingFlags, []httpx.Middleware{review}},
		{"GET /v1/admin/bidding-flags/{id}", m.getAdminBiddingFlag, []httpx.Middleware{review}},
	}
}

// Register adds the domain's routes.
func (m *Module) Register(r *httpx.Router) {
	for _, route := range m.routes() {
		r.Handle(route.pattern, route.handler, route.guards...)
	}
}

// RegisterJobs adds the domain's job handler and its periodic task: the check of
// an accepted bid for suspicious patterns, and the sweep that starts and closes
// auctions should the loops of Background have stopped.
func (m *Module) RegisterJobs(reg *jobs.Registry) {
	reg.Register(jobAnalyseBid, m.analyseBid)
	reg.Periodic(taskSweep, sweepInterval, m.sweep)
}

// Background returns the loops the worker process runs for this domain: one
// starts auctions whose start time has come, the other closes auctions whose
// deadline has passed. Both find their work in the table on every pass, so any
// number of workers may run them and a restarted worker recovers what is overdue.
func (m *Module) Background() []func(ctx context.Context) error {
	return []func(ctx context.Context) error{
		func(ctx context.Context) error { return m.runEvery(ctx, "start", m.StartDue) },
		func(ctx context.Context) error { return m.runEvery(ctx, "closing", m.CloseDue) },
	}
}

// SetSettlementOpener connects the settlement domain. internal/app calls it once,
// before any route or loop runs.
func (m *Module) SetSettlementOpener(settlements SettlementOpener) {
	m.settlements = settlements
}

// SetAccountSuspender connects the identity domain's account suspension. Until it
// is connected, resolving a case with suspend_accounts is refused with
// resolution_blocked instead of pretending.
func (m *Module) SetAccountSuspender(suspender AccountSuspender) {
	m.suspender = suspender
}

// LiveFeeds returns the loops every API process runs to keep its event streams
// current: the LISTEN bridge on the auction_events channel, and the dispatcher
// that delivers what it heard and polls the auctions being followed as a
// fallback (docs/ARCHITECTURE.md section 5.4).
func (m *Module) LiveFeeds() []func(ctx context.Context) error {
	return []func(ctx context.Context) error{m.feed.listen, m.feed.dispatch}
}

// ApprovalExecutors returns the two-person action this domain carries out:
// cancelling a lot whose bidding has opened.
func (m *Module) ApprovalExecutors() map[dualcontrol.Action]dualcontrol.Executor {
	return map[dualcontrol.Action]dualcontrol.Executor{
		dualcontrol.ActionCancelLiveAuction: m.executeLiveCancellation,
	}
}

// CaseResolvers returns the resolver of the case type this domain owns.
func (m *Module) CaseResolvers() map[casework.Type]casework.Resolver {
	return map[casework.Type]casework.Resolver{
		casework.TypeSuspiciousBidding: m.resolveSuspiciousBidding,
	}
}
