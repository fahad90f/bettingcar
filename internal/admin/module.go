// Package admin is the admin domain: the staff console's cross-cutting views.
//
// It owns the overview counts, the case queue, the approvals queue, search across
// records, the audit log viewer and support requests. Routes:
//
//	/v1/admin/overview             queue sizes and health signals
//	/v1/admin/cases                review cases (through deps.Cases)
//	/v1/admin/approvals            two-person approvals (through deps.Approvals)
//	/v1/admin/search               records search
//	/v1/admin/audit-log            the audit viewer (audit.List)
//	/v1/support/requests           the public support form
//
// Each domain keeps its own /v1/admin/... endpoints for the records it owns; this
// package holds only what spans them. Every staff route requires a session whose
// roles grant the permission the contract names and which has passed a second
// factor, and every state-changing staff action records an audit entry with its
// reason in the same transaction.
//
// # What this package reads and what it writes
//
// The overview, the search and the references in a case or an approval read other
// domains' tables; nothing here writes them. A case is changed only through
// deps.Cases and an approval only through deps.Approvals, so the consequences of a
// decision stay with the domain that registered the resolver or the executor:
//
//   - An executor refuses an approved action by returning an *apperr.Error (or by
//     running into one of the schema's guards). The request then stays pending and
//     the caller is told `approval_not_executable` with the executor's own words.
//   - A resolver refuses an outcome the same way, and the caller is told
//     `resolution_blocked`. The new payment deadline of `extend_deadline` reaches
//     the resolver in casework.ResolveInput.PaymentDueAt.
//
// Email is the only way this package reaches anyone: the acknowledgement of a
// support request, a staff message to whoever sent a report or a support request,
// and the decision on a two-person request to the member of staff who made it.
// Each is stored in the outbox inside the transaction that causes it, and none is
// queued when the deployment has no email sender: the response says so instead.
//
// Expired approval requests are swept by internal/app's housekeeping
// ("dualcontrol.expire_due"); this package only marks the one it was asked to
// decide. Its own periodic task, "admin.health_watch", writes the overview's
// health signals to the log.
//
//	module.go     the Module: construction, routes, jobs
//	access.go     who may do what: permissions per case type and per approval seat
//	overview.go   queue counts, health signals, the health watch
//	cases.go      the case queue and a case's history
//	casechange.go notes, assignment, status and resolution
//	approvals.go  the two-person queue and its decisions
//	search.go     one query box over users, listings, auctions, settlements, cases
//	auditlog.go   the audit log viewer
//	support.go    the public support form
//	outbox.go     the three emails
//	queries/      SQL for sqlc; `sqlc generate -f internal/admin/sqlc.yaml`
//	store/        generated query code (do not edit)
package admin

import (
	"context"
	"sync"
	"time"

	"github.com/fahad90f/bettingcar/internal/admin/store"
	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/ratelimit"
)

// Module is the admin domain.
type Module struct {
	deps platform.Deps
	// queries runs on the pool; a handler that needs a transaction uses
	// queries.WithTx.
	queries *store.Queries

	watch struct {
		mu       sync.Mutex
		last     healthSignals
		loggedAt time.Time
	}
}

var _ platform.Module = (*Module)(nil)

// New builds the domain from the platform dependencies.
func New(deps platform.Deps) *Module {
	return &Module{deps: deps, queries: store.New(deps.Pool)}
}

// Register adds the domain's routes.
func (m *Module) Register(r *httpx.Router) {
	// Everything the console reads or changes is private to the session.
	console := r.Group(httpx.NoStore)

	console.Handle("GET /v1/admin/overview", m.getOverview, requireStaffRole)

	cases := console.Group(requireAny(anyCasePermission...))
	cases.Handle("GET /v1/admin/cases", m.listCases)
	cases.Handle("GET /v1/admin/cases/{id}", m.getCase)
	cases.Handle("POST /v1/admin/cases/{id}/events", m.addCaseEvent)
	cases.Handle("POST /v1/admin/cases/{id}/assign", m.assignCase)
	cases.Handle("POST /v1/admin/cases/{id}/status", m.setCaseStatus)
	cases.Handle("POST /v1/admin/cases/{id}/resolve", m.resolveCase)

	console.Handle("GET /v1/admin/approvals", m.listApprovals, requireAny(anyApprovalPermission...))
	console.Handle("GET /v1/admin/approvals/{id}", m.getApproval, requireAny(anyApprovalPermission...))
	// Approving carries the action out, so it also needs proof that the approver
	// is at the keyboard now.
	console.Handle("POST /v1/admin/approvals/{id}/approve", m.approveApproval,
		requireAny(anyApprovePermission...), authn.RequireFreshAuth(freshVerification))
	console.Handle("POST /v1/admin/approvals/{id}/reject", m.rejectApproval, requireAny(anyApprovePermission...))
	console.Handle("POST /v1/admin/approvals/{id}/withdraw", m.withdrawApproval, requireAny(anyRequestPermission...))

	console.Handle("GET /v1/admin/search", m.searchRecords, authn.RequireStaff(authz.ViewRecords))
	console.Handle("GET /v1/admin/audit-log", m.listAuditLog, authn.RequireStaff(authz.ViewAuditLog))

	// The one public route: anybody may write to support, a few times an hour.
	r.Handle("POST /v1/support/requests", m.createSupportRequest,
		httpx.RateLimit(m.deps.Limiter, ratelimit.SupportForm, httpx.KeyByIP))
}

// RegisterJobs adds the domain's periodic task. The emails this package queues are
// delivered by the platform's mail jobs, and expired approvals are swept by
// internal/app.
func (m *Module) RegisterJobs(reg *jobs.Registry) {
	reg.Periodic(taskHealthWatch, healthWatchEvery, m.watchHealth)
}

// Background returns the loops the worker process runs for this domain: none.
func (m *Module) Background() []func(ctx context.Context) error {
	return nil
}
