package pg

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DBTX is the query interface shared by *pgxpool.Pool, *pgx.Conn and pgx.Tx. It is
// identical to the interface sqlc generates for pgx/v5, so generated stores and
// hand-written helpers accept the same values.
type DBTX interface {
	Exec(context.Context, string, ...interface{}) (pgconn.CommandTag, error)
	Query(context.Context, string, ...interface{}) (pgx.Rows, error)
	QueryRow(context.Context, string, ...interface{}) pgx.Row
}

// Pool defaults. Each can be overridden with the matching pool_* parameter in the
// database URL.
const (
	defaultMaxConns        = 20
	defaultMaxConnLifetime = 30 * time.Minute
	defaultLifetimeJitter  = 5 * time.Minute
	defaultMaxConnIdleTime = 5 * time.Minute
	defaultHealthCheck     = 30 * time.Second
	defaultConnectTimeout  = 5 * time.Second

	// A transaction left open without activity keeps its row locks. Bids queue
	// behind the auction row lock, so the server ends such a session.
	idleInTransactionTimeout = "60s"
)

type options struct {
	applicationName string
}

// Option adjusts Connect.
type Option func(*options)

// WithApplicationName sets the name shown in pg_stat_activity (default "alder"), so
// that API and worker connections can be told apart.
func WithApplicationName(name string) Option {
	return func(o *options) { o.applicationName = name }
}

// Connect opens a connection pool and checks that the database answers.
func Connect(ctx context.Context, url string, opts ...Option) (*pgxpool.Pool, error) {
	o := options{applicationName: "alder"}
	for _, opt := range opts {
		opt(&o)
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("pg: invalid database URL: %w", err)
	}
	applyDefaults(cfg, url, o)

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("pg: opening the pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("pg: connecting to the database: %w", err)
	}
	return pool, nil
}

func applyDefaults(cfg *pgxpool.Config, url string, o options) {
	// pgx has already applied the URL; a parameter that appears there wins.
	given := func(param string) bool { return strings.Contains(url, param+"=") }

	if !given("pool_max_conns") {
		cfg.MaxConns = defaultMaxConns
	}
	if !given("pool_max_conn_lifetime") {
		cfg.MaxConnLifetime = defaultMaxConnLifetime
	}
	if !given("pool_max_conn_lifetime_jitter") {
		cfg.MaxConnLifetimeJitter = defaultLifetimeJitter
	}
	if !given("pool_max_conn_idle_time") {
		cfg.MaxConnIdleTime = defaultMaxConnIdleTime
	}
	if !given("pool_health_check_period") {
		cfg.HealthCheckPeriod = defaultHealthCheck
	}
	if !given("connect_timeout") {
		cfg.ConnConfig.ConnectTimeout = defaultConnectTimeout
	}

	params := cfg.ConnConfig.RuntimeParams
	if params["application_name"] == "" {
		params["application_name"] = o.applicationName
	}
	if params["idle_in_transaction_session_timeout"] == "" {
		params["idle_in_transaction_session_timeout"] = idleInTransactionTimeout
	}
	params["timezone"] = "UTC"

	cfg.AfterConnect = func(_ context.Context, conn *pgx.Conn) error {
		registerUTCTimestamps(conn.TypeMap())
		return nil
	}
}

// registerUTCTimestamps makes timestamptz values scan as UTC. pgx returns them in
// the process's local zone by default; the API contract is UTC whatever TZ the host
// happens to have.
func registerUTCTimestamps(types *pgtype.Map) {
	timestamptz := &pgtype.Type{
		Name:  "timestamptz",
		OID:   pgtype.TimestamptzOID,
		Codec: &pgtype.TimestamptzCodec{ScanLocation: time.UTC},
	}
	types.RegisterType(timestamptz)
	types.RegisterType(&pgtype.Type{
		Name:  "_timestamptz",
		OID:   pgtype.TimestamptzArrayOID,
		Codec: &pgtype.ArrayCodec{ElementType: timestamptz},
	})
}

// ClockNow returns the database's current time (clock_timestamp()). Decisions that
// depend on time, such as whether a bid arrived before the deadline, use this clock
// after taking their locks; the application clock is never consulted.
func ClockNow(ctx context.Context, q DBTX) (time.Time, error) {
	var now time.Time
	if err := q.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
		return time.Time{}, fmt.Errorf("pg: reading the database clock: %w", err)
	}
	return now.UTC(), nil
}
