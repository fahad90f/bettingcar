// Package scratchdb gives tests a private, fully migrated PostgreSQL database.
//
// The platform infrastructure packages (jobs, mail, notify, audit, dualcontrol,
// casework, events) are tested against real PostgreSQL. A test binary migrates one
// template database with the embedded goose migrations; every test then receives its
// own clone, so tests may run in parallel and never see each other's rows. All of it
// is dropped again when the binary exits.
//
//	func TestMain(m *testing.M) { scratchdb.Main(m) }
//
//	func TestSomething(t *testing.T) {
//		db := scratchdb.New(t)
//		// use db.Pool, or db.URL for a dedicated connection
//	}
//
// The server comes from TEST_DATABASE_URL (any database on a server where the role
// may CREATE DATABASE) and defaults to the local development server.
package scratchdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	schema "github.com/fahad90f/bettingcar/db"
)

const (
	defaultAdminURL = "postgres://alder:alder_local_only@127.0.0.1:5432/postgres?sslmode=disable"
	namePrefix      = "alder_t_"
	templateSuffix  = "_tpl"

	// Databases left behind by a killed test run are removed by a later run once
	// they are this old, which is far longer than any test binary lives.
	staleAfter = time.Hour

	setupTimeout = 60 * time.Second
	dropAttempts = 3
)

// A scratch database name carries its creation time so that stale ones can be
// recognised: alder_t_<unix seconds>_<8 hex digits>[_tpl].
var namePattern = regexp.MustCompile(`^alder_t_([0-9]{10})_[0-9a-f]{8}(_tpl)?$`)

var (
	mainCalled atomic.Bool
	tpl        struct {
		once sync.Once
		name string
		err  error
	}
)

// DB is one test's database.
type DB struct {
	// Pool is closed automatically when the test ends.
	Pool *pgxpool.Pool
	// URL connects to the same database, for code that needs its own connection.
	URL string
}

// Main runs the tests of a package and then drops the template database. Call it
// from TestMain; it does not return.
func Main(m *testing.M) {
	mainCalled.Store(true)
	code := m.Run()
	if err := dropTemplate(); err != nil {
		fmt.Fprintln(os.Stderr, "scratchdb:", err)
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}

// New creates a migrated database for t and drops it when t finishes.
func New(t testing.TB) *DB {
	t.Helper()
	if !mainCalled.Load() {
		t.Fatal("scratchdb: the package needs `func TestMain(m *testing.M) { scratchdb.Main(m) }` so its template database is dropped afterwards")
	}
	ctx, cancel := context.WithTimeout(context.Background(), setupTimeout)
	defer cancel()

	template, err := templateName(ctx)
	if err != nil {
		t.Fatalf("scratchdb: preparing the template database: %v", err)
	}
	name := newName()
	if err := adminExec(ctx, "CREATE DATABASE "+quote(name)+" TEMPLATE "+quote(template)); err != nil {
		t.Fatalf("scratchdb: creating %s: %v", name, err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), setupTimeout)
		defer cancel()
		if err := drop(ctx, name); err != nil {
			t.Errorf("scratchdb: dropping %s: %v", name, err)
		}
	})

	dbURL, err := urlFor(name)
	if err != nil {
		t.Fatalf("scratchdb: %v", err)
	}
	cfg, err := pgxpool.ParseConfig(dbURL)
	if err != nil {
		t.Fatalf("scratchdb: %v", err)
	}
	cfg.MaxConns = 12
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("scratchdb: connecting to %s: %v", name, err)
	}
	t.Cleanup(pool.Close)
	return &DB{Pool: pool, URL: dbURL}
}

// User inserts an ordinary account and returns its id.
func (d *DB) User(t testing.TB) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	tag := randomHex(6)
	err := d.Pool.QueryRow(context.Background(),
		`INSERT INTO users (email, display_name, is_demo) VALUES ($1, $2, true) RETURNING id`,
		"user-"+tag+"@demo.alder.example", "Test user "+tag).Scan(&id)
	if err != nil {
		t.Fatalf("scratchdb: inserting a user: %v", err)
	}
	return id
}

// Staff inserts an account holding the given staff roles ("reviewer" when none is
// named) and returns its id.
func (d *DB) Staff(t testing.TB, roles ...string) uuid.UUID {
	t.Helper()
	if len(roles) == 0 {
		roles = []string{"reviewer"}
	}
	id := d.User(t)
	for _, role := range roles {
		if _, err := d.Pool.Exec(context.Background(),
			`INSERT INTO staff_roles (user_id, role) VALUES ($1, $2)`, id, role); err != nil {
			t.Fatalf("scratchdb: granting %s: %v", role, err)
		}
	}
	return id
}

func templateName(ctx context.Context) (string, error) {
	tpl.once.Do(func() { tpl.name, tpl.err = buildTemplate(ctx) })
	return tpl.name, tpl.err
}

func buildTemplate(ctx context.Context) (string, error) {
	sweepStale(ctx)
	name := newName() + templateSuffix
	if err := adminExec(ctx, "CREATE DATABASE "+quote(name)); err != nil {
		return "", err
	}
	if err := migrate(ctx, name); err != nil {
		// A half-migrated template is useless; do not leave it behind.
		_ = drop(context.WithoutCancel(ctx), name)
		return "", err
	}
	return name, nil
}

// migrate applies the embedded migrations. Every connection is closed before it
// returns because PostgreSQL only clones a template nobody is connected to.
func migrate(ctx context.Context, name string) error {
	dbURL, err := urlFor(name)
	if err != nil {
		return err
	}
	cfg, err := pgx.ParseConfig(dbURL)
	if err != nil {
		return err
	}
	sqlDB := stdlib.OpenDB(*cfg)
	defer func() { _ = sqlDB.Close() }()

	migrations, err := fs.Sub(schema.Migrations, "migrations")
	if err != nil {
		return err
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations)
	if err != nil {
		return err
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("applying migrations: %w", err)
	}
	return nil
}

func dropTemplate() error {
	if tpl.name == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), setupTimeout)
	defer cancel()
	return drop(ctx, tpl.name)
}

// drop removes a database whoever is still connected to it. Two kinds of
// session can be in the way and each needs its own statement: FORCE ends a
// test's leftover connections but, run by an ordinary role, is refused outright
// while an autovacuum worker is busy in the database; a plain DROP makes
// PostgreSQL stop that worker itself but gives up on ordinary sessions.
func drop(ctx context.Context, name string) error {
	statement := "DROP DATABASE IF EXISTS " + quote(name)
	var err error
	for attempt := range dropAttempts {
		if attempt > 0 {
			time.Sleep(200 * time.Millisecond)
		}
		if err = adminExec(ctx, statement+" WITH (FORCE)"); err == nil {
			return nil
		}
		if err = adminExec(ctx, statement); err == nil {
			return nil
		}
	}
	return err
}

// sweepStale removes scratch databases that an interrupted run could not drop. It
// is best effort: failing to tidy up must never fail a test run.
func sweepStale(ctx context.Context) {
	conn, err := pgx.Connect(ctx, adminURL())
	if err != nil {
		return
	}
	defer func() { _ = conn.Close(ctx) }()

	rows, err := conn.Query(ctx, `SELECT datname FROM pg_database WHERE datname LIKE $1`, namePrefix+"%")
	if err != nil {
		return
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return
	}
	for _, name := range names {
		m := namePattern.FindStringSubmatch(name)
		if m == nil {
			continue
		}
		created, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil || time.Since(time.Unix(created, 0)) < staleAfter {
			continue
		}
		_ = drop(ctx, name)
	}
}

func adminExec(ctx context.Context, sql string) error {
	conn, err := pgx.Connect(ctx, adminURL())
	if err != nil {
		return fmt.Errorf("connecting to the test server (set TEST_DATABASE_URL to change it): %w", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	_, err = conn.Exec(ctx, sql)
	return err
}

func adminURL() string {
	if v := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL")); v != "" {
		return v
	}
	return defaultAdminURL
}

// urlFor points the admin connection string at another database on the same
// server. Both URL and keyword/value connection strings are understood.
func urlFor(database string) (string, error) {
	admin := adminURL()
	if !strings.HasPrefix(admin, "postgres://") && !strings.HasPrefix(admin, "postgresql://") {
		return admin + " dbname=" + database, nil
	}
	u, err := url.Parse(admin)
	if err != nil {
		return "", fmt.Errorf("TEST_DATABASE_URL is not a valid URL: %w", err)
	}
	u.Path = "/" + database
	return u.String(), nil
}

func newName() string {
	return namePrefix + strconv.FormatInt(time.Now().Unix(), 10) + "_" + randomHex(4)
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return hex.EncodeToString(b)
}

func quote(name string) string { return pgx.Identifier{name}.Sanitize() }
