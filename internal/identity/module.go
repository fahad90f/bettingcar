// Package identity is the identity domain: accounts and how they prove who they are.
//
// It owns users, sessions, passkeys, TOTP factors and recovery codes, single-use
// tokens, authentication events, bidder profiles and staff roles, and these
// routes:
//
//	/v1/auth/...                   sign-up, sign-in, second factor, verification, recovery
//	/v1/session                    the session and its CSRF token
//	/v1/me/...                     profile and security settings, bidder profile
//	/v1/admin/users                account records, suspension
//	/v1/admin/bidder-profiles      bidder approval
//	/v1/admin/staff                staff roles
//	/v1/dev/...                    local mailbox and demo sign-in; registered only when
//	                               deps.Config.DemoEnabled()
//
// Sessions are created and read through deps.Auth (deps.Auth.Sessions,
// deps.Auth.Cookies).
//
// The package is a skeleton: the Module below is wired into internal/app and its
// methods are empty until the domain is implemented. Everything the domain needs
// lives in this directory:
//
//	module.go    the Module: construction, routes, jobs, loops
//	queries/     SQL for sqlc; `sqlc generate -f internal/identity/sqlc.yaml`
//	             regenerates the store package from it
//	store/       generated query code (do not edit)
//
// Reading another domain's tables in a query is fine. Writing them is not: call
// the owner through an interface, or enqueue a job.
package identity

import (
	"context"

	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
)

// Module is the identity domain.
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
