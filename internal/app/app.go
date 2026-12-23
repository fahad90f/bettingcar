package app

import (
	"context"
	"errors"
	"net/http"

	"github.com/fahad90f/bettingcar/internal/admin"
	"github.com/fahad90f/bettingcar/internal/auctions"
	"github.com/fahad90f/bettingcar/internal/bidding"
	"github.com/fahad90f/bettingcar/internal/identity"
	"github.com/fahad90f/bettingcar/internal/media"
	"github.com/fahad90f/bettingcar/internal/notifications"
	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/settlement"
	"github.com/fahad90f/bettingcar/internal/vehicles"
)

// App is the assembled application.
type App struct {
	deps    platform.Deps
	domains domains
	router  *httpx.Router
	// migrations are the versions embedded in this build, which /readyz expects
	// the database to have.
	migrations []int64
}

// domains holds every domain module by name. Seams need the concrete types;
// everything else goes through all.
type domains struct {
	identity      *identity.Module
	media         *media.Module
	vehicles      *vehicles.Module
	auctions      *auctions.Module
	bidding       *bidding.Module
	settlement    *settlement.Module
	notifications *notifications.Module
	admin         *admin.Module
}

// domain pairs a module with its name, for logs and wiring errors.
type domain struct {
	name   string
	module platform.Module
}

// all lists the domains in the order their routes and jobs are registered.
func (d domains) all() []domain {
	return []domain{
		{"identity", d.identity},
		{"media", d.media},
		{"vehicles", d.vehicles},
		{"auctions", d.auctions},
		{"bidding", d.bidding},
		{"settlement", d.settlement},
		{"notifications", d.notifications},
		{"admin", d.admin},
	}
}

// New builds the application for cfg. It fails, with every problem named, when the
// configuration is not valid, and refuses to build a staging or production
// application on a database that holds demo data (both checks are made by
// platform.New, before anything is constructed). The options are passed to
// platform.New. The caller must Close the result.
func New(ctx context.Context, cfg config.Config, opts ...platform.Option) (*App, error) {
	deps, err := platform.New(ctx, cfg, opts...)
	if err != nil {
		return nil, err
	}
	a := &App{
		deps: deps,
		domains: domains{
			identity:      identity.New(deps),
			media:         media.New(deps),
			vehicles:      vehicles.New(deps),
			auctions:      auctions.New(deps),
			bidding:       bidding.New(deps),
			settlement:    settlement.New(deps),
			notifications: notifications.New(deps),
			admin:         admin.New(deps),
		},
	}
	if err := a.assemble(); err != nil {
		return nil, errors.Join(err, deps.Close())
	}
	// Not a reason to refuse: a release may be started before its migration job has
	// finished, and /readyz keeps traffic away until the schema is there.
	if err := a.checkMigrations(ctx); err != nil {
		deps.Logger.Warn("the database schema is not what this build expects; /readyz reports not ready until it is",
			"error", err.Error())
	}
	return a, nil
}

// assemble connects the domains and registers their routes and jobs.
func (a *App) assemble() (err error) {
	if a.migrations, err = embeddedMigrations(); err != nil {
		return err
	}
	if err := a.connect(); err != nil {
		return err
	}
	if a.router, err = a.newRouter(); err != nil {
		return err
	}
	registerPlatformJobs(a.deps)
	for _, d := range a.domains.all() {
		d.module.Register(a.router)
		d.module.RegisterJobs(a.deps.Jobs)
	}
	return nil
}

// Handler returns the HTTP handler of the whole API.
func (a *App) Handler() http.Handler { return a.router }

// Deps returns the dependencies the application was built from.
func (a *App) Deps() platform.Deps { return a.deps }

// EndStreams ends the event streams this process is serving. An HTTP server waits
// for open responses when it shuts down gracefully, and a stream never finishes by
// itself: register EndStreams with http.Server.RegisterOnShutdown.
func (a *App) EndStreams() { a.deps.Events.Close() }

// Close releases the pool and the other handles. Call it once the HTTP server has
// stopped and RunWorkers and RunLiveFeeds have returned.
func (a *App) Close() error { return a.deps.Close() }
