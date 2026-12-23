package testkit

import (
	"context"
	"regexp"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestParallelTestsGetIsolatedDatabases(t *testing.T) {
	// Each subtest writes the same email address, which is unique within a
	// database: the inserts can only all succeed if no two subtests share one.
	names := make(chan string, 4)
	t.Run("group", func(t *testing.T) {
		for range cap(names) {
			t.Run("database", func(t *testing.T) {
				t.Parallel()
				db := NewDB(t)
				ctx := context.Background()
				if _, err := db.Pool.Exec(ctx,
					`INSERT INTO users (email, display_name) VALUES ('same@test.alder.example', 'Same address')`); err != nil {
					t.Fatalf("inserting into a fresh database: %v", err)
				}
				var name string
				var users int
				if err := db.Pool.QueryRow(ctx, `SELECT current_database(), (SELECT count(*) FROM users)`).Scan(&name, &users); err != nil {
					t.Fatal(err)
				}
				if users != 1 {
					t.Errorf("%s holds %d users, want only this test's one", name, users)
				}
				names <- name
			})
		}
	})
	close(names)

	seen := make(map[string]bool)
	for name := range names {
		if seen[name] {
			t.Errorf("two tests were given the database %s", name)
		}
		seen[name] = true
		if !testName.MatchString(name) {
			t.Errorf("database name %q does not match the pattern the clean-up recognises", name)
		}
		// The subtests have finished, so their clean-up has run.
		if databaseExists(t, name) {
			t.Errorf("%s was not dropped when its test ended", name)
		}
	}
	if len(seen) != cap(names) {
		t.Errorf("got %d databases, want %d", len(seen), cap(names))
	}
}

func TestNewDBIsMigratedAndBootstrapped(t *testing.T) {
	t.Parallel()
	db := NewDB(t)
	ctx := context.Background()

	var migrations, schedules, terms int
	err := db.Pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM goose_db_version WHERE is_applied AND version_id > 0),
		       (SELECT count(*) FROM fee_schedules WHERE status = 'published'),
		       (SELECT count(*) FROM terms_versions WHERE status = 'published')`).Scan(&migrations, &schedules, &terms)
	if err != nil {
		t.Fatal(err)
	}
	if migrations == 0 {
		t.Error("no migration is recorded as applied")
	}
	if want := len(db.Market.FeeSchedules); schedules != want {
		t.Errorf("published fee schedules = %d, want the %d of config/market.json", schedules, want)
	}
	if want := len(db.Market.LegalDocuments); terms != want {
		t.Errorf("published legal documents = %d, want the %d of config/market.json", terms, want)
	}

	// Nothing but reference data: every test starts from the same empty state.
	var users, auctions, jobs int
	if err := db.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM users), (SELECT count(*) FROM auctions),
		(SELECT count(*) FROM jobs)`).Scan(&users, &auctions, &jobs); err != nil {
		t.Fatal(err)
	}
	if users+auctions+jobs != 0 {
		t.Errorf("a fresh database holds %d users, %d auctions and %d jobs, want none", users, auctions, jobs)
	}
}

func TestTemplateNameFollowsTheSchema(t *testing.T) {
	name, err := currentTemplateName()
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^alder_testkit_tpl_[0-9a-f]{16}$`).MatchString(name) {
		t.Errorf("template name = %q", name)
	}
	again, _ := currentTemplateName()
	if again != name {
		t.Errorf("the template name is not stable: %q then %q", name, again)
	}
	if !templateName.MatchString(name) || !templateName.MatchString(name+buildingSuffix) {
		t.Errorf("the clean-up would not recognise %q as a template", name)
	}
	if testName.MatchString(name) {
		t.Errorf("the clean-up would mistake the template %q for a test database", name)
	}
}

// connectTo opens a connection that is closed when the test ends.
func connectTo(t *testing.T, databaseURL string) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeConn(conn) })
	return conn
}

func databaseExists(t *testing.T, name string) bool {
	t.Helper()
	ctx := context.Background()
	admin, err := adminConnect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer closeConn(admin)
	var exists bool
	if err := admin.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	return exists
}
