// Package vehicles is the vehicles domain: sellers and the vehicles they submit.
//
// It owns seller profiles, seller teams, payout destinations, listings and their
// evidence (condition findings, service records, disclosures, inspections),
// listing reviews and verification labels. Routes:
//
//	/v1/seller/...                 seller profile, team, payout destination, listings
//	/v1/admin/seller-profiles      seller verification
//	/v1/admin/listings             listing review, verifications, inspections
//
// A payout destination becomes active only through a two-person approval. This
// domain owns the action dualcontrol.ActionChangePayoutDestination and returns its
// executor from ApprovalExecutors.
//
// The package is a skeleton: the Module below is wired into internal/app and its
// methods are empty until the domain is implemented. Everything the domain needs
// lives in this directory:
//
//	module.go    the Module: construction, routes, jobs, loops
//	queries/     SQL for sqlc; `sqlc generate -f internal/vehicles/sqlc.yaml`
//	             regenerates the store package from it
//	store/       generated query code (do not edit)
//
// Reading another domain's tables in a query is fine. Writing them is not: call
// the owner through an interface, or enqueue a job.
package vehicles

import (
	"context"

	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
)

// Module is the vehicles domain.
type Module struct {
	deps platform.Deps
}

var (
	_ platform.Module            = (*Module)(nil)
	_ platform.ApprovalExecutors = (*Module)(nil)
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

// ApprovalExecutors returns the two-person actions this domain carries out;
// internal/app registers them with dualcontrol. The domain owns
// dualcontrol.ActionChangePayoutDestination: until its executor is returned here,
// requests to change a payout destination are refused with dualcontrol.ErrNoExecutor.
func (m *Module) ApprovalExecutors() map[dualcontrol.Action]dualcontrol.Executor {
	return nil
}
