package config

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// The demo seed marks its database with the system_settings row
// environment_kind = "demo" (a JSON string).
const (
	environmentKindKey  = "environment_kind"
	EnvironmentKindDemo = "demo"
)

// ErrDemoDatabase is wrapped by the error CheckDatabase returns when it refuses a
// database, so that a caller can tell the refusal from a failure to read the marker.
var ErrDemoDatabase = errors.New("this database is marked as a demo database")

// RowQuerier is satisfied by a pgx pool, connection or transaction.
type RowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// DatabaseKind returns the environment marker stored in the database, or "" when
// there is none. A database that has not been migrated yet has no marker.
func DatabaseKind(ctx context.Context, db RowQuerier) (string, error) {
	var kind string
	err := db.QueryRow(ctx, `SELECT value #>> '{}' FROM system_settings WHERE key = $1`, environmentKindKey).Scan(&kind)
	if errors.Is(err, pgx.ErrNoRows) || isUndefinedTable(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("config: reading the database environment marker: %w", err)
	}
	return kind, nil
}

// CheckDatabase refuses to run a staging or production process against a database
// that holds demo data. Call it at start-up, after connecting.
func (c Config) CheckDatabase(ctx context.Context, db RowQuerier) error {
	kind, err := DatabaseKind(ctx, db)
	if err != nil {
		return err
	}
	if c.deployed() && kind == EnvironmentKindDemo {
		return fmt.Errorf("config: %w (system_settings %s = %q); APP_ENV=%s refuses to start against it",
			ErrDemoDatabase, environmentKindKey, kind, c.Env)
	}
	return nil
}

// MarkDemoDatabase records that the database holds demo data. The demo seed calls it
// in its transaction; it fails unless demo facilities are enabled.
func (c Config) MarkDemoDatabase(ctx context.Context, db RowQuerier) error {
	if !c.DemoEnabled() {
		return fmt.Errorf("config: a database can only be marked as demo when demo mode is enabled (APP_ENV=%s, DEMO_MODE=%t)", c.Env, c.DemoMode)
	}
	var key string
	err := db.QueryRow(ctx, `
		INSERT INTO system_settings (key, value) VALUES ($1, to_jsonb($2::text))
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()
		RETURNING key`, environmentKindKey, EnvironmentKindDemo).Scan(&key)
	if err != nil {
		return fmt.Errorf("config: marking the database as demo: %w", err)
	}
	return nil
}

func isUndefinedTable(err error) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	return ok && pgErr.Code == "42P01"
}
