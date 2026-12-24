package scratchdb

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestMain(m *testing.M) { Main(m) }

func TestNewGivesEachTestAMigratedDatabaseAndDropsIt(t *testing.T) {
	ctx := context.Background()
	var name string

	t.Run("inside a test", func(t *testing.T) {
		db := New(t)
		other := New(t)

		if err := db.Pool.QueryRow(ctx, `SELECT current_database()`).Scan(&name); err != nil {
			t.Fatal(err)
		}
		if !namePattern.MatchString(name) {
			t.Fatalf("database name %q does not follow the scratch pattern", name)
		}
		// The schema is the checked-in one: the last migration's function exists
		// and goose recorded every version.
		var migrations int
		var hasGrantsFunction bool
		if err := db.Pool.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM goose_db_version WHERE version_id > 0),
			       to_regprocedure('alder_apply_app_grants()') IS NOT NULL`).Scan(&migrations, &hasGrantsFunction); err != nil {
			t.Fatal(err)
		}
		if migrations < 8 || !hasGrantsFunction {
			t.Fatalf("%d migrations applied, grants function present: %v", migrations, hasGrantsFunction)
		}

		// Fixtures, and isolation between two databases of the same test run.
		user, staff := db.User(t), db.Staff(t, "finance", "compliance")
		var users, roles, usersElsewhere int
		if err := db.Pool.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM users WHERE id IN ($1, $2)),
			       (SELECT count(*) FROM staff_roles WHERE user_id = $2)`, user, staff).Scan(&users, &roles); err != nil {
			t.Fatal(err)
		}
		if err := other.Pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&usersElsewhere); err != nil {
			t.Fatal(err)
		}
		if users != 2 || roles != 2 || usersElsewhere != 0 {
			t.Fatalf("users %d, staff roles %d, users in the other database %d", users, roles, usersElsewhere)
		}

		// The URL reaches the same database on a connection of its own.
		conn, err := pgx.Connect(ctx, db.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close(ctx) }()
		var viaURL string
		if err := conn.QueryRow(ctx, `SELECT current_database()`).Scan(&viaURL); err != nil || viaURL != name {
			t.Fatalf("URL leads to %q (err %v), want %q", viaURL, err, name)
		}
	})

	// The subtest is over, so its cleanup has run.
	admin, err := pgx.Connect(ctx, adminURL())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(ctx) }()
	var left int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM pg_database WHERE datname = $1`, name).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Fatalf("database %s was not dropped when its test ended", name)
	}
}
