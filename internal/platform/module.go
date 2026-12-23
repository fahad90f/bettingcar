package platform

import (
	"context"

	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
)

// Module is the shape every domain package gives its Module type. internal/app
// builds each domain with its New(Deps) and then calls these methods, so a domain
// gains routes, jobs and loops without any change outside its own package.
type Module interface {
	// Register adds the domain's routes. The router already applies the
	// process-wide middleware (see internal/app); the domain adds what its routes
	// need on top with Group, With and per-route middleware.
	Register(r *httpx.Router)
	// RegisterJobs adds the domain's job handlers and periodic tasks.
	RegisterJobs(reg *jobs.Registry)
	// Background returns the domain's long-running loops for the worker process.
	// Each runs until its context is cancelled and then returns nil; a non-nil
	// error stops the worker. Several workers may run at once, so a loop must be
	// safe to run more than once at the same time.
	Background() []func(ctx context.Context) error
}

// The interfaces below are optional. A domain's Module implements one to connect
// to a seam, and internal/app does the wiring when it finds the method; nothing is
// registered for a seam whose owner does not provide it yet.

// LiveFeeder is implemented by a domain that feeds event streams. Its loops run in
// every process that serves HTTP, not in the worker: each API process keeps its own
// subscribers up to date, typically by bridging a PostgreSQL LISTEN channel to
// Deps.Events and polling as a fallback.
type LiveFeeder interface {
	LiveFeeds() []func(ctx context.Context) error
}

// ApprovalExecutors is implemented by a domain that carries out two-person actions.
// Until the owner of an action returns its executor, dualcontrol refuses requests
// for that action with ErrNoExecutor.
type ApprovalExecutors interface {
	ApprovalExecutors() map[dualcontrol.Action]dualcontrol.Executor
}

// CaseResolvers is implemented by a domain that owns case types whose resolution
// has consequences in its tables. Until the owner of such a type returns its
// resolver, casework refuses to resolve cases of that type with ErrNoResolver.
type CaseResolvers interface {
	CaseResolvers() map[casework.Type]casework.Resolver
}
