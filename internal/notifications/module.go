package notifications

import (
	"context"
	"strings"
	"time"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/ratelimit"
)

const (
	// maxStreamsPerUser caps the event streams one person may hold open at once,
	// across their tabs and devices. A page keeps one; the cap leaves room for a
	// handful of tabs, a phone and a laptop without letting one account hold the
	// server's connections.
	maxStreamsPerUser = 8

	// heartbeatEvery is how often an open stream says it is alive. The contract
	// promises 15 seconds; clients treat a longer silence as a stale connection.
	heartbeatEvery = 15 * time.Second

	taskPruneRead = "notifications.prune_read"
	pruneEvery    = 24 * time.Hour

	taskDeliveryFollowUp = "notifications.delivery_follow_up"
	deliveryFollowUpEach = 10 * time.Minute
)

// Module is the notifications domain.
type Module struct {
	deps  platform.Deps
	lots  *lotview.Reader
	style *style

	// userStreams caps open event streams per person. The platform's own limiter
	// (Deps.Streams) caps them per client address across every domain.
	userStreams *ratelimit.ConnLimiter
	// heartbeat is heartbeatEvery, except in tests that cannot wait that long.
	heartbeat time.Duration
	// textsBySMS says which types are also sent as a text message.
	textsBySMS func(notify.Type) bool
}

var (
	_ platform.Module     = (*Module)(nil)
	_ platform.LiveFeeder = (*Module)(nil)
)

// New builds the domain from the platform dependencies.
func New(deps platform.Deps) *Module {
	return &Module{
		deps:        deps,
		lots:        lotview.New(deps),
		style:       newStyle(deps),
		userStreams: ratelimit.NewConnLimiter(maxStreamsPerUser),
		heartbeat:   streamHeartbeat(),
		textsBySMS:  func(t notify.Type) bool { return types[t].SMS },
	}
}

// newStyle reads how this deployment words and formats a message from the market
// configuration and the process configuration.
func newStyle(deps platform.Deps) *style {
	brand, mkt := deps.Market.Brand, deps.Market.Market
	steps := make(map[string]string, len(deps.Market.Settlement.HandoverSteps))
	for _, step := range deps.Market.Settlement.HandoverSteps {
		steps[step.Code] = step.Label
	}
	return &style{
		brand:        brand.Name,
		shortName:    brand.ShortName,
		supportEmail: brand.SupportEmail,
		privacyEmail: brand.PrivacyEmail,
		language:     mkt.Language,
		currency:     mkt.Currency,
		location:     deps.Market.Location(),
		zoneLabel:    mkt.TimeZoneLabel,
		origin:       strings.TrimRight(deps.Config.PublicWebOrigin, "/"),
		demo:         deps.Config.DemoEnabled(),
		steps:        steps,
	}
}

// Register adds the domain's routes. Every one of them needs a session and
// answers for that session's account alone: no route takes a user id.
func (m *Module) Register(r *httpx.Router) {
	// The stream counts against the connection budget of the client's address
	// before anything else, so that reconnect loops are turned away cheaply.
	r.Handle("GET /v1/me/events", m.streamMyEvents,
		httpx.RateLimit(m.deps.Limiter, ratelimit.SSEConnect, httpx.KeyByIP),
		authn.RequireUser)

	me := r.Group(authn.RequireUser, httpx.NoStore)
	me.Handle("GET /v1/me/notifications", m.listNotifications)
	me.Handle("GET /v1/me/notification-preferences", m.getPreferences)

	// A person's own writes are also bounded per account, so that a session
	// cannot be used to hammer the tables from many addresses.
	writes := me.Group(httpx.RateLimit(m.deps.Limiter, ratelimit.APIDefault, httpx.KeyByUser))
	writes.Handle("POST /v1/me/notifications/read-all", m.markAllRead)
	writes.Handle("POST /v1/me/notifications/{id}/read", m.markRead)
	writes.Handle("PUT /v1/me/notification-preferences", m.savePreferences, httpx.RequireJSON)
}

// RegisterJobs adds the domain's job handlers and periodic tasks.
func (m *Module) RegisterJobs(reg *jobs.Registry) {
	reg.Register(notify.JobKind, m.handleDispatch)
	reg.Periodic(taskPruneRead, pruneEvery, m.pruneRead)
	reg.Periodic(taskDeliveryFollowUp, deliveryFollowUpEach, m.followUpDeliveries)
}

// Background returns the loops the worker process runs for this domain. There are
// none: its work is jobs and periodic tasks, which the job runner drives.
func (m *Module) Background() []func(ctx context.Context) error {
	return nil
}

// LiveFeeds returns the loops every API process runs to keep the user event
// streams (/v1/me/events) current.
func (m *Module) LiveFeeds() []func(ctx context.Context) error {
	return []func(ctx context.Context) error{m.bridgeUserEvents}
}
