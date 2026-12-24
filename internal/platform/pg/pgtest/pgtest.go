package pgtest

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/migrate"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

const (
	// namePrefix is specific to this package, so its clean-up never touches
	// databases created by another test helper on the same server.
	namePrefix = "alder_pgtest_"
	// staleAfter is how old a scratch database must be before another run assumes
	// its owner was killed and removes it.
	staleAfter   = 2 * time.Hour
	setupTimeout = time.Minute
)

// Create makes an empty database and returns its URL and a function that drops it.
func Create(ctx context.Context) (databaseURL string, drop func(), err error) {
	admin, err := pgx.Connect(ctx, config.TestDatabaseURL())
	if err != nil {
		return "", nil, fmt.Errorf("pgtest: connecting to TEST_DATABASE_URL: %w", err)
	}
	defer closeQuietly(ctx, admin)
	dropStale(ctx, admin)

	name := fmt.Sprintf("%s%d_%s", namePrefix, time.Now().Unix(), strings.ToLower(rand.Text()[:10]))
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		return "", nil, fmt.Errorf("pgtest: creating %s: %w", name, err)
	}
	databaseURL, err = urlFor(name)
	if err != nil {
		return "", nil, err
	}
	return databaseURL, func() { dropDatabase(name) }, nil
}

// CreateMigrated makes a database with every migration applied.
func CreateMigrated(ctx context.Context) (databaseURL string, drop func(), err error) {
	databaseURL, drop, err = Create(ctx)
	if err != nil {
		return "", nil, err
	}
	if err := migrate.Up(ctx, databaseURL); err != nil {
		drop()
		return "", nil, fmt.Errorf("pgtest: %w", err)
	}
	return databaseURL, drop, nil
}

// New returns the URL of an empty database that lives as long as the test.
func New(t testing.TB) string {
	t.Helper()
	return forTest(t, Create)
}

// NewMigrated returns the URL of a migrated database that lives as long as the test.
func NewMigrated(t testing.TB) string {
	t.Helper()
	return forTest(t, CreateMigrated)
}

// Pool opens a pool on databaseURL and closes it when the test ends.
func Pool(t testing.TB, databaseURL string) *pgxpool.Pool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), setupTimeout)
	defer cancel()
	pool, err := pg.Connect(ctx, databaseURL)
	if err != nil {
		t.Fatalf("pgtest: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func forTest(t testing.TB, create func(context.Context) (string, func(), error)) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), setupTimeout)
	defer cancel()
	databaseURL, drop, err := create(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(drop)
	return databaseURL
}

// urlFor returns TEST_DATABASE_URL pointed at another database.
func urlFor(name string) (string, error) {
	u, err := url.Parse(config.TestDatabaseURL())
	if err != nil {
		return "", fmt.Errorf("pgtest: TEST_DATABASE_URL must be a URL: %w", err)
	}
	u.Path = "/" + name
	return u.String(), nil
}

func dropDatabase(name string) {
	ctx, cancel := context.WithTimeout(context.Background(), setupTimeout)
	defer cancel()
	admin, err := pgx.Connect(ctx, config.TestDatabaseURL())
	if err != nil {
		return // the server is gone; there is nothing left to tidy
	}
	defer closeQuietly(ctx, admin)
	// FORCE ends sessions a failed test may have left open.
	_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
}

// closeQuietly closes a maintenance connection whose work is already done.
func closeQuietly(ctx context.Context, conn *pgx.Conn) {
	_ = conn.Close(ctx)
}

var (
	staleOnce sync.Once
	staleName = regexp.MustCompile(`^` + namePrefix + `(\d+)_[a-z0-9]+$`)
)

// dropStale removes, once per test binary, the scratch databases that earlier runs
// left behind.
func dropStale(ctx context.Context, admin *pgx.Conn) {
	staleOnce.Do(func() { removeStale(ctx, admin) })
}

// removeStale drops scratch databases old enough that their test run must have been
// killed before its clean-up. It is best effort and never fails a test.
func removeStale(ctx context.Context, admin *pgx.Conn) {
	rows, err := admin.Query(ctx, "SELECT datname FROM pg_database WHERE datname LIKE $1", namePrefix+"%")
	if err != nil {
		return
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-staleAfter).Unix()
	for _, name := range names {
		m := staleName.FindStringSubmatch(name)
		if m == nil {
			continue
		}
		if created, err := strconv.ParseInt(m[1], 10, 64); err == nil && created < cutoff {
			_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
		}
	}
}
