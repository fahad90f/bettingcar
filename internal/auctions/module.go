// Package auctions is the auctions domain: the public catalogue and the tools buyers use around it.
//
// It owns the public read models of lots, the watchlist, saved searches, lot
// questions, viewing requests, listing reports and the meta, terms and fee
// endpoints. Routes:
//
//	/v1/home                       the home page feed
//	/v1/auctions                   catalogue, facets (read only)
//	/v1/lots                       the lot page
//	/v1/meta, /v1/terms, /v1/fees  market metadata, legal documents, fee estimates
//	/v1/me/watchlist, ...          watchlist, saved searches, viewing requests
//	/v1/admin/questions            question moderation
//
// Public endpoints read only the public_auctions, public_listings and public_bids
// views and other explicitly public columns, and their response types are separate
// from private ones. The live state of an auction (bids, state, events) belongs to
// the bidding domain.
//
// The package is a skeleton: the Module below is wired into internal/app and its
// methods are empty until the domain is implemented. Everything the domain needs
// lives in this directory:
//
//	module.go    the Module: construction, routes, jobs, loops
//	queries/     SQL for sqlc; `sqlc generate -f internal/auctions/sqlc.yaml`
//	             regenerates the store package from it
//	store/       generated query code (do not edit)
//
// Reading another domain's tables in a query is fine. Writing them is not: call
// the owner through an interface, or enqueue a job.
package auctions

import (
	"context"

	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
)

// Module is the auctions domain.
type Module struct {
	deps platform.Deps
}

var _ platform.Module = (*Module)(nil)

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
