// Package media is the media domain: uploaded photographs and documents.
//
// It owns media_assets and the life of an upload: reservation, private quarantine,
// type detection and malware scanning, re-encoding, metadata stripping, redaction
// review, publication of public renditions and access to private originals.
// Routes:
//
//	/v1/uploads                    reserve an upload and send its file
//	/v1/media                      asset status, captions, signed access to originals
//	/v1/admin/media                redaction, rejection and staff access
//
// Files are stored through deps.Blob. The upload route takes the file as the
// request body: it must not sit behind httpx.RequireJSON, and it enforces the
// reservation's own size limit (the process-wide ceiling is app.MaxRequestBody).
//
// The package is a skeleton: the Module below is wired into internal/app and its
// methods are empty until the domain is implemented. Everything the domain needs
// lives in this directory:
//
//	module.go    the Module: construction, routes, jobs, loops
//	queries/     SQL for sqlc; `sqlc generate -f internal/media/sqlc.yaml`
//	             regenerates the store package from it
//	store/       generated query code (do not edit)
//
// Reading another domain's tables in a query is fine. Writing them is not: call
// the owner through an interface, or enqueue a job.
package media

import (
	"context"

	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
)

// Module is the media domain.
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
