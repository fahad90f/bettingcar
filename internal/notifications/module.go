// Package notifications is the notifications domain: telling users what happened.
//
// It owns notifications, notification preferences, the email and SMS records made
// from them, and reminders. Routes:
//
//	/v1/me/notifications                   the in-app list, read state
//	/v1/me/notification-preferences        what a user wants to hear about
//	/v1/me/events                          the user's event stream
//
// Other domains never write notifications themselves: they call notify.Enqueue in
// their transaction, and this domain owns the resulting job, notify.JobKind
// ("notification.dispatch"), which turns a notice into an in-app notification and,
// subject to the user's preferences, an email queued with deps.Mail.
//
// The jobs that deliver queued email and SMS (mail.JobDeliverEmail,
// mail.JobDeliverSMS) are registered by internal/app for every domain; do not
// register them here.
//
// The package is a skeleton: the Module below is wired into internal/app and its
// methods are empty until the domain is implemented. Everything the domain needs
// lives in this directory:
//
//	module.go    the Module: construction, routes, jobs, loops
//	queries/     SQL for sqlc; `sqlc generate -f internal/notifications/sqlc.yaml`
//	             regenerates the store package from it
//	store/       generated query code (do not edit)
//
// Reading another domain's tables in a query is fine. Writing them is not: call
// the owner through an interface, or enqueue a job.
package notifications

import (
	"context"

	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
)

// Module is the notifications domain.
type Module struct {
	deps platform.Deps
}

var (
	_ platform.Module     = (*Module)(nil)
	_ platform.LiveFeeder = (*Module)(nil)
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

// LiveFeeds returns the loops every API process runs to keep the user event
// streams (/v1/me/events) current.
func (m *Module) LiveFeeds() []func(ctx context.Context) error {
	return nil
}
