package testkit

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/secrets"
)

const (
	// Every database the kit creates starts with this, so that its clean-up never
	// touches anything else on the server.
	namePrefix = "alder_testkit_"
	// A test database is alder_testkit_<unix seconds>_<8 hex digits>; the creation
	// time lets a later run recognise what a killed run left behind.
	testNameFormat = namePrefix + "%d_%s"

	setupTimeout = 2 * time.Minute
	dropAttempts = 3
)

// DB is one test's private database: migrated, bootstrapped with the fee schedules
// and legal documents of config/market.json, and otherwise empty. The fixtures are
// its methods.
type DB struct {
	// URL connects to the database, for code that needs a connection of its own.
	URL string
	// Pool is closed when the test ends.
	Pool *pgxpool.Pool
	// Keyring holds the fixed test keys of config.ForTest, the same keys an
	// application built by NewApp uses, so values the fixtures encrypt can be read
	// by the code under test.
	Keyring *secrets.Keyring
	// Market is the embedded market configuration.
	Market *market.Config

	mu    sync.Mutex
	staff map[string]User // one supporting member of staff per role, made on demand
}

// NewDB creates a database for t by cloning the template database, and drops it
// when t ends. Tests may run in parallel: each has its own.
//
// The server is TEST_DATABASE_URL (default: the local development server); its role
// must be allowed to create databases.
func NewDB(t testing.TB) *DB {
	t.Helper()
	db := createDatabase(t)
	ctx, cancel := context.WithTimeout(context.Background(), setupTimeout)
	defer cancel()
	pool, err := pg.Connect(ctx, pooledURL(db.URL), pg.WithApplicationName("alder-testkit"))
	if err != nil {
		t.Fatalf("testkit: %v", err)
	}
	t.Cleanup(pool.Close)
	db.Pool = pool
	return db
}

// pooledURL is the address for a connection pool. Packages and tests run side by side,
// each with a pool of its own, and a server admits 100 connections by default: a pool
// gives back what it does not use within seconds, not after the service's half hour.
func pooledURL(databaseURL string) string {
	separator := "?"
	if strings.Contains(databaseURL, "?") {
		separator = "&"
	}
	return databaseURL + separator + "pool_max_conn_idle_time=1s&pool_health_check_period=1s"
}

// createDatabase clones the template and registers the drop. The caller supplies
// the pool.
func createDatabase(t testing.TB) *DB {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), setupTimeout)
	defer cancel()

	template, err := ensureTemplate(ctx)
	if err != nil {
		t.Fatalf("testkit: preparing the template database: %v", err)
	}
	name := fmt.Sprintf(testNameFormat, time.Now().Unix(), randomHex(4))
	if err := adminExec(ctx, "CREATE DATABASE "+quote(name)+" TEMPLATE "+quote(template)); err != nil {
		t.Fatalf("testkit: creating %s from %s: %v", name, template, err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), setupTimeout)
		defer cancel()
		if err := dropDatabase(ctx, name); err != nil {
			t.Errorf("testkit: dropping %s: %v", name, err)
		}
	})

	databaseURL, err := urlFor(name)
	if err != nil {
		t.Fatalf("testkit: %v", err)
	}
	keyring, err := secrets.NewKeyring(config.ForTest())
	if err != nil {
		t.Fatalf("testkit: %v", err)
	}
	marketConfig, err := market.Load()
	if err != nil {
		t.Fatalf("testkit: %v", err)
	}
	return &DB{URL: databaseURL, Keyring: keyring, Market: marketConfig, staff: make(map[string]User)}
}

// adminConnect opens a connection to the maintenance database named by
// TEST_DATABASE_URL.
func adminConnect(ctx context.Context) (*pgx.Conn, error) {
	conn, err := pgx.Connect(ctx, config.TestDatabaseURL())
	if err != nil {
		return nil, fmt.Errorf("connecting to the test server (TEST_DATABASE_URL): %w", err)
	}
	return conn, nil
}

func adminExec(ctx context.Context, sql string) error {
	conn, err := adminConnect(ctx)
	if err != nil {
		return err
	}
	defer closeConn(conn)
	_, err = conn.Exec(ctx, sql)
	return err
}

// closeConn closes a maintenance connection whose work is done. It must succeed
// even when the context that did the work has expired.
func closeConn(conn *pgx.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = conn.Close(ctx)
}

// dropDatabase removes a database whoever is still connected to it. FORCE ends a
// test's leftover sessions, but an ordinary role may not use it while an autovacuum
// worker is busy in the database; a plain DROP stops that worker and gives up on
// ordinary sessions. Between them, and a retry, the database goes.
func dropDatabase(ctx context.Context, name string) error {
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

// urlFor returns TEST_DATABASE_URL pointed at another database on the same server.
func urlFor(database string) (string, error) {
	u, err := url.Parse(config.TestDatabaseURL())
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("TEST_DATABASE_URL must be a postgres:// URL")
	}
	u.Path = "/" + database
	return u.String(), nil
}

func quote(name string) string { return pgx.Identifier{name}.Sanitize() }

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	rand.Read(b) // never fails; see crypto/rand
	return hex.EncodeToString(b)
}

// uniqueDigits returns n random decimal digits, for phone numbers and identity
// numbers that must not collide within a database.
func uniqueDigits(n int) string {
	b := make([]byte, 8)
	rand.Read(b)
	var v uint64
	for _, c := range b {
		v = v<<8 | uint64(c)
	}
	digits := strconv.FormatUint(v, 10)
	for len(digits) < n {
		digits = "0" + digits
	}
	return digits[len(digits)-n:]
}
