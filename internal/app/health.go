package app

import (
	"context"
	"fmt"
	"io/fs"
	"net/http"
	"time"

	"github.com/pressly/goose/v3"

	"github.com/fahad90f/bettingcar/db"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
)

// readinessTimeout bounds the readiness checks, so that a stalled database makes
// the probe fail instead of hang.
const readinessTimeout = 3 * time.Second

// Values of the probe documents; see HealthStatus and ReadinessStatus in the
// contract.
const (
	statusOK       = "ok"
	statusFailed   = "failed"
	statusReady    = "ready"
	statusNotReady = "not_ready"

	checkDatabase   = "database"
	checkMigrations = "migrations"
)

type healthStatus struct {
	Status string `json:"status"`
}

type readinessStatus struct {
	Status string           `json:"status"`
	Checks []readinessCheck `json:"checks"`
}

type readinessCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

// health is the liveness probe: the process serves HTTP. It checks no dependency,
// so that a database outage does not get healthy processes restarted.
func (a *App) health(w http.ResponseWriter, _ *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, healthStatus{Status: statusOK})
}

// ready is the readiness probe: the database answers and has every migration this
// build was compiled with. The body names the checks without detail; the reason
// for a failure goes to the log.
func (a *App) ready(w http.ResponseWriter, r *http.Request) error {
	ctx, cancel := context.WithTimeout(r.Context(), readinessTimeout)
	defer cancel()

	database, migrations := statusOK, statusOK
	if err := a.deps.Pool.Ping(ctx); err != nil {
		// Without the database the schema cannot be vouched for either.
		database, migrations = statusFailed, statusFailed
		httpx.LoggerFrom(ctx).Warn("readiness: the database does not answer", "error", err.Error())
	} else if err := a.checkMigrations(ctx); err != nil {
		migrations = statusFailed
		httpx.LoggerFrom(ctx).Warn("readiness: the schema is not current", "error", err.Error())
	}

	body := readinessStatus{
		Status: statusReady,
		Checks: []readinessCheck{
			{Name: checkDatabase, Status: database},
			{Name: checkMigrations, Status: migrations},
		},
	}
	status := http.StatusOK
	if database != statusOK || migrations != statusOK {
		body.Status, status = statusNotReady, http.StatusServiceUnavailable
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, status, body)
}

// checkMigrations reports an error unless every migration embedded in this build
// is applied. A database that is ahead, because a newer release has already
// migrated it, is current as far as this build can tell: migrations are written so
// that the previous release keeps working until it is replaced.
func (a *App) checkMigrations(ctx context.Context) error {
	var applied int
	// Asked through a function because the runtime role may not read the history
	// itself (migration 00012).
	err := a.deps.Pool.QueryRow(ctx,
		`SELECT count(*) FROM alder_applied_migrations() AS version WHERE version = ANY($1::bigint[])`,
		a.migrations).Scan(&applied)
	if err != nil {
		return fmt.Errorf("reading the migration history (has `alder migrate up` been run?): %w", err)
	}
	if pending := len(a.migrations) - applied; pending > 0 {
		return fmt.Errorf("%d of %d migrations are pending; run `alder migrate up`", pending, len(a.migrations))
	}
	return nil
}

// embeddedMigrations returns the versions of the migrations compiled into this
// build.
func embeddedMigrations() ([]int64, error) {
	files, err := fs.Glob(db.Migrations, "migrations/*.sql")
	if err != nil {
		return nil, fmt.Errorf("app: listing embedded migrations: %w", err)
	}
	versions := make([]int64, 0, len(files))
	for _, file := range files {
		version, err := goose.NumericComponent(file)
		if err != nil {
			return nil, fmt.Errorf("app: embedded migration %s: %w", file, err)
		}
		versions = append(versions, version)
	}
	if len(versions) == 0 {
		return nil, fmt.Errorf("app: no migrations are embedded in this build")
	}
	return versions, nil
}
