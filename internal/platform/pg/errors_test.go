package pg_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/pg/pgtest"
)

func TestErrorClassification(t *testing.T) {
	pgErr := func(code, constraint string) error {
		return fmt.Errorf("inserting: %w", &pgconn.PgError{Code: code, ConstraintName: constraint})
	}
	type verdict struct{ unique, check, foreignKey, restrict, retryable bool }
	tests := []struct {
		name string
		err  error
		want verdict
	}{
		{"nil", nil, verdict{}},
		{"not a database error", errors.New("boom"), verdict{}},
		{"no rows", pgx.ErrNoRows, verdict{}},
		{"unique", pgErr("23505", "users_email_key"), verdict{unique: true}},
		{"check", pgErr("23514", "auctions_times"), verdict{check: true}},
		{"foreign key", pgErr("23503", "bids_auction_id_fkey"), verdict{foreignKey: true}},
		{"restrict", pgErr("23001", ""), verdict{restrict: true}},
		{"serialization failure", pgErr("40001", ""), verdict{retryable: true}},
		{"deadlock", pgErr("40P01", ""), verdict{retryable: true}},
		{"not null", pgErr("23502", ""), verdict{}},
		{"undefined table", pgErr("42P01", ""), verdict{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := verdict{
				unique:     pg.IsUniqueViolation(tt.err),
				check:      pg.IsCheckViolation(tt.err),
				foreignKey: pg.IsForeignKeyViolation(tt.err),
				restrict:   pg.IsRestrictViolation(tt.err),
				retryable:  pg.IsSerializationOrDeadlock(tt.err),
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestViolationsCanBeNarrowedToConstraints(t *testing.T) {
	err := fmt.Errorf("signing up: %w", &pgconn.PgError{Code: "23505", ConstraintName: "users_email_key"})
	tests := []struct {
		name        string
		constraints []string
		want        bool
	}{
		{"any constraint", nil, true},
		{"the constraint", []string{"users_email_key"}, true},
		{"one of several", []string{"users_verified_phone_key", "users_email_key"}, true},
		{"another constraint", []string{"users_verified_phone_key"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := pg.IsUniqueViolation(err, tt.constraints...); got != tt.want {
				t.Errorf("IsUniqueViolation(%v) = %v, want %v", tt.constraints, got, tt.want)
			}
		})
	}
	if pg.IsCheckViolation(err, "users_email_key") {
		t.Error("a unique violation is not a check violation, whatever the constraint name")
	}
	if got := pg.ConstraintName(err); got != "users_email_key" {
		t.Errorf("ConstraintName = %q", got)
	}
	if got := pg.ConstraintName(errors.New("boom")); got != "" {
		t.Errorf("ConstraintName of a plain error = %q, want empty", got)
	}
}

// TestErrorsRaisedByPostgres checks the helpers against what the server really
// sends, including the codes the schema's guard triggers raise.
func TestErrorsRaisedByPostgres(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Pool(t, pgtest.New(t))
	mustExec(t, pool, `
		CREATE TABLE owners (id int PRIMARY KEY);
		CREATE TABLE things (
			id       int PRIMARY KEY,
			owner_id int NOT NULL CONSTRAINT things_owner_fk REFERENCES owners(id),
			code     text NOT NULL CONSTRAINT things_code_key UNIQUE,
			amount   int NOT NULL CONSTRAINT things_amount_positive CHECK (amount > 0)
		);
		CREATE FUNCTION forbid_mutation() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			RAISE EXCEPTION '% is append-only', TG_TABLE_NAME USING ERRCODE = 'restrict_violation';
		END $$;
		CREATE TRIGGER things_append_only BEFORE UPDATE OR DELETE ON things
			FOR EACH ROW EXECUTE FUNCTION forbid_mutation();
		INSERT INTO owners VALUES (1);
		INSERT INTO things VALUES (1, 1, 'a', 10);`)

	tests := []struct {
		name       string
		sql        string
		is         func(error) bool
		constraint string
	}{
		{"unique", `INSERT INTO things VALUES (2, 1, 'a', 10)`,
			func(err error) bool { return pg.IsUniqueViolation(err, "things_code_key") }, "things_code_key"},
		{"check", `INSERT INTO things VALUES (2, 1, 'b', 0)`,
			func(err error) bool { return pg.IsCheckViolation(err, "things_amount_positive") }, "things_amount_positive"},
		{"foreign key", `INSERT INTO things VALUES (2, 99, 'b', 10)`,
			func(err error) bool { return pg.IsForeignKeyViolation(err, "things_owner_fk") }, "things_owner_fk"},
		{"restrict raised by a trigger", `UPDATE things SET amount = 11 WHERE id = 1`,
			pg.IsRestrictViolation, ""},
		{"check raised by a trigger", `DO $$ BEGIN RAISE EXCEPTION 'no' USING ERRCODE = 'check_violation'; END $$`,
			func(err error) bool {
				return pg.IsCheckViolation(err) && !pg.IsCheckViolation(err, "things_amount_positive")
			}, ""},
		{"deadlock", `DO $$ BEGIN RAISE EXCEPTION 'no' USING ERRCODE = 'deadlock_detected'; END $$`,
			pg.IsSerializationOrDeadlock, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := pool.Exec(ctx, tt.sql)
			if err == nil {
				t.Fatal("statement succeeded; expected the database to reject it")
			}
			if !tt.is(err) {
				t.Errorf("error not recognised: %v", err)
			}
			if got := pg.ConstraintName(err); got != tt.constraint {
				t.Errorf("ConstraintName = %q, want %q", got, tt.constraint)
			}
		})
	}
}

func TestSerializationFailureIsRetryable(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Pool(t, pgtest.New(t))
	mustExec(t, pool, `CREATE TABLE counters (id int PRIMARY KEY, n int NOT NULL); INSERT INTO counters VALUES (1, 0);`)

	begin := func() pgx.Tx {
		tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = tx.Rollback(ctx) })
		var n int
		if err := tx.QueryRow(ctx, `SELECT n FROM counters WHERE id = 1`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return tx
	}
	first, second := begin(), begin()

	if _, err := first.Exec(ctx, `UPDATE counters SET n = n + 1 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if err := first.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	_, err := second.Exec(ctx, `UPDATE counters SET n = n + 1 WHERE id = 1`)
	if !pg.IsSerializationOrDeadlock(err) {
		t.Errorf("second writer: error = %v, want a serialization failure", err)
	}
}

func mustExec(t *testing.T, db pg.DBTX, sql string) {
	t.Helper()
	if _, err := db.Exec(context.Background(), sql); err != nil {
		t.Fatalf("setup: %v", err)
	}
}
