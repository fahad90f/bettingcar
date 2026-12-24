package migrate_test

import (
	"context"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fahad90f/bettingcar/db"
	"github.com/fahad90f/bettingcar/internal/platform/migrate"
	"github.com/fahad90f/bettingcar/internal/platform/pg/pgtest"
)

// A few objects from the first and the last table-creating migrations: enough to
// tell a migrated schema from an empty one.
var landmarks = []string{"audit_log", "users", "fee_schedules", "listings", "auctions", "bids", "settlements", "notifications"}

func TestUpDownToZeroAndUpAgain(t *testing.T) {
	ctx := context.Background()
	url := pgtest.New(t)
	pool := pgtest.Pool(t, url)
	total := embeddedMigrations(t)

	if err := migrate.Up(ctx, url); err != nil {
		t.Fatalf("Up: %v", err)
	}
	assertApplied(t, url, total, total)
	if got := existing(t, pool, landmarks); !slices.Equal(got, sorted(landmarks)) {
		t.Fatalf("after Up, tables present = %v, want %v", got, sorted(landmarks))
	}
	assertBidLedgerIsAppendOnly(t, pool)

	if err := migrate.Down(ctx, url, migrate.All); err != nil {
		t.Fatalf("Down(All): %v", err)
	}
	assertApplied(t, url, 0, total)
	if left := applicationObjects(t, pool); len(left) > 0 {
		t.Fatalf("after rolling everything back these objects remain: %v", left)
	}

	if err := migrate.Up(ctx, url); err != nil {
		t.Fatalf("second Up: %v", err)
	}
	assertApplied(t, url, total, total)
	if got := existing(t, pool, landmarks); !slices.Equal(got, sorted(landmarks)) {
		t.Fatalf("after the second Up, tables present = %v", got)
	}
}

func TestUpIsIdempotent(t *testing.T) {
	ctx := context.Background()
	url := pgtest.New(t)
	for range 2 {
		if err := migrate.Up(ctx, url); err != nil {
			t.Fatalf("Up: %v", err)
		}
	}
	assertApplied(t, url, embeddedMigrations(t), embeddedMigrations(t))
}

func TestDownBySteps(t *testing.T) {
	ctx := context.Background()
	url := pgtest.New(t)
	total := embeddedMigrations(t)
	if err := migrate.Up(ctx, url); err != nil {
		t.Fatal(err)
	}

	if err := migrate.Down(ctx, url, 2); err != nil {
		t.Fatalf("Down(2): %v", err)
	}
	assertApplied(t, url, total-2, total)

	// Asking for more steps than there are migrations stops at an empty schema.
	if err := migrate.Down(ctx, url, total+5); err != nil {
		t.Fatalf("Down past zero: %v", err)
	}
	assertApplied(t, url, 0, total)

	for _, steps := range []int{0, -2} {
		if err := migrate.Down(ctx, url, steps); err == nil {
			t.Errorf("Down(%d) succeeded, want an error", steps)
		}
	}
}

func TestStatusOnAFreshDatabase(t *testing.T) {
	ctx := context.Background()
	url := pgtest.New(t)

	status, err := migrate.Status(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	if len(status) != embeddedMigrations(t) {
		t.Fatalf("Status lists %d migrations, want %d", len(status), embeddedMigrations(t))
	}
	previous := int64(0)
	for i, m := range status {
		if m.Applied || !m.AppliedAt.IsZero() {
			t.Errorf("%s reported as applied on an empty database", m.Name)
		}
		// Numbers are handed out before the work is merged, so one may be missing;
		// the order and the match with the file name are what the runner relies on.
		if m.Version <= previous || !strings.HasPrefix(m.Name, fmt.Sprintf("%05d_", m.Version)) {
			t.Errorf("status[%d] = %s with version %d after %d, want migrations in order", i, m.Name, m.Version, previous)
		}
		previous = m.Version
	}
	if status[0].Name != "00001_foundation.sql" {
		t.Errorf("first migration = %q", status[0].Name)
	}
}

func TestUnreachableDatabase(t *testing.T) {
	err := migrate.Up(context.Background(), "postgres://nobody:secret-password@127.0.0.1:1/none?sslmode=disable")
	if err == nil {
		t.Fatal("Up succeeded against a closed port")
	}
}

func assertApplied(t *testing.T, url string, wantApplied, wantTotal int) {
	t.Helper()
	status, err := migrate.Status(context.Background(), url)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	applied := 0
	for _, m := range status {
		if m.Applied {
			applied++
			if m.AppliedAt.IsZero() {
				t.Errorf("%s is applied but has no timestamp", m.Name)
			}
		}
	}
	if applied != wantApplied || len(status) != wantTotal {
		t.Fatalf("%d of %d migrations applied, want %d of %d", applied, len(status), wantApplied, wantTotal)
	}
}

// assertBidLedgerIsAppendOnly spot-checks that the migrated schema carries its
// guards, not just its tables.
func assertBidLedgerIsAppendOnly(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	var triggers int
	err := pool.QueryRow(context.Background(), `
		SELECT count(*) FROM pg_trigger
		WHERE tgrelid = 'bids'::regclass AND tgname IN ('bids_guard', 'bids_append_only', 'bids_no_truncate')`).Scan(&triggers)
	if err != nil {
		t.Fatal(err)
	}
	if triggers != 3 {
		t.Errorf("bids has %d of its 3 guard triggers", triggers)
	}
}

func embeddedMigrations(t *testing.T) int {
	t.Helper()
	files, err := fs.Glob(db.Migrations, "migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no embedded migrations: %v", err)
	}
	return len(files)
}

func existing(t *testing.T, pool *pgxpool.Pool, tables []string) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(),
		`SELECT tablename::text FROM pg_tables WHERE schemaname = 'public' AND tablename = ANY($1) ORDER BY 1`, tables)
	if err != nil {
		t.Fatal(err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// applicationObjects lists what the migrations left behind: tables, views,
// sequences and functions outside the extensions and goose's own table.
func applicationObjects(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT c.relname::text
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname IN ('public', 'sandbox_psp') AND c.relkind IN ('r', 'v', 'S')
		  AND c.relname NOT LIKE 'goose_db_version%'
		UNION ALL
		SELECT p.proname::text
		FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
		WHERE n.nspname = 'public'
		  AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.objid = p.oid AND d.deptype = 'e')
		ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	left, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return left
}

func sorted(s []string) []string {
	out := slices.Clone(s)
	slices.Sort(out)
	return out
}

// A row trigger does not see a TRUNCATE, so every table whose rows may only be added
// needs a second trigger. The list comes from the schema itself, so that a ledger
// added later cannot be forgotten here.
func TestEveryLedgerRefusesTruncate(t *testing.T) {
	ctx := context.Background()
	url := pgtest.New(t)
	pool := pgtest.Pool(t, url)
	if err := migrate.Up(ctx, url); err != nil {
		t.Fatalf("Up: %v", err)
	}
	rows, err := pool.Query(ctx, `
		SELECT DISTINCT tgrelid::regclass::text FROM pg_trigger
		WHERE NOT tgisinternal AND tgname LIKE '%\_append\_only' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	ledgers, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if len(ledgers) < 12 {
		t.Fatalf("found %d append-only tables, want at least the 12 of migration 00008: %v", len(ledgers), ledgers)
	}
	for _, ledger := range ledgers {
		if _, err := pool.Exec(ctx, "TRUNCATE "+pgx.Identifier{ledger}.Sanitize()+" CASCADE"); err == nil {
			t.Errorf("%s can be emptied with TRUNCATE", ledger)
		}
	}
}
