// Package admin is the admin domain: the staff console's cross-cutting views.
//
// It owns the overview counts, the case queue, the approvals queue, search across
// records, the audit log viewer and support requests. Routes:
//
//	/v1/admin/overview             counts for the console's landing page
//	/v1/admin/cases                review cases (through deps.Cases)
//	/v1/admin/approvals            two-person approvals (through deps.Approvals)
//	/v1/admin/search               records search
//	/v1/admin/audit-log            the audit viewer (audit.List)
//	/v1/support/requests           the public support form
//
// Each domain keeps its own /v1/admin/... endpoints for the records it owns; this
// package holds only what spans them. Every staff route requires
// authn.RequireStaff(permission), which includes a second factor, and every
// state-changing staff action records an audit entry with a reason in the same
// transaction.
//
// Expired approval requests are swept by internal/app's housekeeping
// ("dualcontrol.expire_due"); do not schedule that here.
//
// The package is a skeleton: the Module below is wired into internal/app and its
// methods are empty until the domain is implemented. Everything the domain needs
// lives in this directory:
//
//	module.go    the Module: construction, routes, jobs, loops
//	queries/     SQL for sqlc; `sqlc generate -f internal/admin/sqlc.yaml`
//	             regenerates the store package from it
//	store/       generated query code (do not edit)
//
// Reading another domain's tables in a query is fine. Writing them is not: call
// the owner through an interface, or enqueue a job.
package admin

import (
	"context"

	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
)

// Module is the admin domain.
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
