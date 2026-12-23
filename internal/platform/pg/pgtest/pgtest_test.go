package pgtest

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/config"
)

func admin(t *testing.T) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), config.TestDatabaseURL())
	if err != nil {
		t.Fatalf("TEST_DATABASE_URL: %v", err)
	}
	t.Cleanup(func() { closeQuietly(context.Background(), conn) })
	return conn
}

func exists(t *testing.T, conn *pgx.Conn, name string) bool {
	t.Helper()
	var found bool
	if err := conn.QueryRow(context.Background(), `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&found); err != nil {
		t.Fatal(err)
	}
	return found
}

func nameOf(t *testing.T, databaseURL string) string {
	t.Helper()
	u, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimPrefix(u.Path, "/")
}

func TestStaleDatabasesAreRemoved(t *testing.T) {
	ctx := context.Background()
	conn := admin(t)
	old := time.Now().Add(-3 * staleAfter).Unix()
	recent := time.Now().Add(-staleAfter / 2).Unix()

	// A random part keeps two runs of this test on one server out of each other's way.
	run := strings.ToLower(rand.Text()[:8])
	stale := fmt.Sprintf("%s%d_%s", namePrefix, old, run)
	stillRunning := fmt.Sprintf("%s%d_%s", namePrefix, recent, run)
	foreign := fmt.Sprintf("alder_other_%d_%s", old, run)
	for _, name := range []string{stale, stillRunning, foreign} {
		if _, err := conn.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { dropDatabase(name) })
	}

	removeStale(ctx, conn)

	if exists(t, conn, stale) {
		t.Error("a database left behind by a killed run was not removed")
	}
	if !exists(t, conn, stillRunning) {
		t.Error("a recent database, possibly of a test run in progress, was removed")
	}
	if !exists(t, conn, foreign) {
		t.Error("a database that this package did not create was removed")
	}
}

func TestDatabasesLiveAsLongAsTheirTest(t *testing.T) {
	conn := admin(t)
	var empty, migrated string

	t.Run("inside the test", func(t *testing.T) {
		emptyURL, migratedURL := New(t), NewMigrated(t)
		empty, migrated = nameOf(t, emptyURL), nameOf(t, migratedURL)
		if !strings.HasPrefix(empty, namePrefix) || empty == migrated {
			t.Fatalf("database names %q and %q", empty, migrated)
		}

		var tables int
		if err := Pool(t, emptyURL).QueryRow(context.Background(), `SELECT count(*) FROM pg_tables WHERE schemaname = 'public'`).Scan(&tables); err != nil || tables != 0 {
			t.Errorf("New: %d tables, %v; want an empty database", tables, err)
		}
		var users bool
		if err := Pool(t, migratedURL).QueryRow(context.Background(), `SELECT to_regclass('public.users') IS NOT NULL`).Scan(&users); err != nil || !users {
			t.Errorf("NewMigrated: users table present = %v, %v", users, err)
		}
	})

	// The subtest has finished: its pools are closed and its databases dropped.
	for _, name := range []string{empty, migrated} {
		if exists(t, conn, name) {
			t.Errorf("database %s outlived its test", name)
		}
	}
}

func TestDropIsSafeToRepeat(t *testing.T) {
	url, drop, err := Create(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	drop()
	drop()
	if exists(t, admin(t), nameOf(t, url)) {
		t.Error("the database still exists after drop")
	}
}
