package pg_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/pg/pgtest"
)

// The query interface must accept everything a query can run on.
var (
	_ pg.DBTX = (*pgxpool.Pool)(nil)
	_ pg.DBTX = (*pgx.Conn)(nil)
	_ pg.DBTX = pgx.Tx(nil)

	_ pg.TxBeginner = (*pgxpool.Pool)(nil)
	_ pg.TxBeginner = (*pgx.Conn)(nil)
)

func TestConnectAppliesSessionSettings(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Pool(t, pgtest.New(t))

	settings := map[string]string{
		"TimeZone":                            "UTC",
		"application_name":                    "alder",
		"idle_in_transaction_session_timeout": "1min",
		"default_transaction_isolation":       "read committed",
	}
	for name, want := range settings {
		var got string
		if err := pool.QueryRow(ctx, "SELECT current_setting($1)", name).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if got := pool.Config().MaxConns; got != 20 {
		t.Errorf("MaxConns = %d, want the default of 20", got)
	}
	if got := pool.Config().MaxConnIdleTime; got != 5*time.Minute {
		t.Errorf("MaxConnIdleTime = %v, want 5m", got)
	}
}

func TestConnectHonoursTheURLAndOptions(t *testing.T) {
	ctx := context.Background()
	url := pgtest.New(t) + "&pool_max_conns=3&application_name=from-url"

	pool, err := pg.Connect(ctx, url, pg.WithApplicationName("alder-worker"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if got := pool.Config().MaxConns; got != 3 {
		t.Errorf("MaxConns = %d, want 3 from the URL", got)
	}
	var name string
	if err := pool.QueryRow(ctx, "SELECT current_setting('application_name')").Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name != "from-url" {
		t.Errorf("application_name = %q, want the URL to win over the option", name)
	}

	named, err := pg.Connect(ctx, pgtest.New(t), pg.WithApplicationName("alder-worker"))
	if err != nil {
		t.Fatal(err)
	}
	defer named.Close()
	if err := named.QueryRow(ctx, "SELECT current_setting('application_name')").Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name != "alder-worker" {
		t.Errorf("application_name = %q, want alder-worker", name)
	}
}

func TestConnectFailsFast(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	tests := []struct {
		name string
		url  string
	}{
		{"not a URL", "postgres://user:secret-password@host:notaport/db"},
		// Port 1 on loopback refuses connections immediately.
		{"nothing listening", "postgres://user:secret-password@127.0.0.1:1/db?sslmode=disable"},
		{"database does not exist", strings.Replace(pgtest.New(t), "alder_pgtest_", "alder_missing_", 1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool, err := pg.Connect(ctx, tt.url)
			if err == nil {
				pool.Close()
				t.Fatal("Connect succeeded")
			}
			if strings.Contains(err.Error(), "secret-password") {
				t.Errorf("the error exposes the password: %v", err)
			}
		})
	}
}

func TestTimestampsAreScannedInUTC(t *testing.T) {
	// Pretend the host runs in the market's time zone.
	saved := time.Local
	time.Local = time.FixedZone("PKT", 5*60*60)
	t.Cleanup(func() { time.Local = saved })

	ctx := context.Background()
	pool := pgtest.Pool(t, pgtest.New(t))

	var single time.Time
	var several []time.Time
	err := pool.QueryRow(ctx, `SELECT '2026-12-24 18:00:00+05'::timestamptz, ARRAY['2026-12-24 18:00:00+05'::timestamptz]`).
		Scan(&single, &several)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 24, 13, 0, 0, 0, time.UTC)
	for _, got := range append(several, single) {
		if got.Location() != time.UTC || !got.Equal(want) {
			t.Errorf("scanned %v (%s), want %v in UTC", got, got.Location(), want)
		}
	}
	if got := single.Format(time.RFC3339); got != "2026-12-24T13:00:00Z" {
		t.Errorf("RFC 3339 form = %q, want the Z suffix", got)
	}
}

func TestInTxCommits(t *testing.T) {
	ctx := context.Background()
	pool := newCounterPool(t)

	err := pg.InTx(ctx, pool, func(tx pgx.Tx) error {
		var level string
		if err := tx.QueryRow(ctx, "SHOW transaction_isolation").Scan(&level); err != nil {
			return err
		}
		if level != "read committed" {
			t.Errorf("isolation = %q, want read committed", level)
		}
		_, err := tx.Exec(ctx, `UPDATE counters SET n = n + 1`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := counter(t, pool); got != 1 {
		t.Errorf("counter = %d, want the update committed", got)
	}
}

func TestInTxRollsBackOnError(t *testing.T) {
	ctx := context.Background()
	pool := newCounterPool(t)
	errRejected := errors.New("rejected by a business rule")

	err := pg.InTx(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE counters SET n = n + 1`); err != nil {
			return err
		}
		return errRejected
	})
	if err != errRejected {
		t.Errorf("error = %v, want the function's error returned unchanged", err)
	}
	if got := counter(t, pool); got != 0 {
		t.Errorf("counter = %d, want the update rolled back", got)
	}
}

func TestInTxRollsBackOnPanic(t *testing.T) {
	ctx := context.Background()
	pool := newCounterPool(t)

	func() {
		defer func() {
			if got := recover(); got != "handler bug" {
				t.Errorf("recovered %v, want the original panic to propagate", got)
			}
		}()
		_ = pg.InTx(ctx, pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE counters SET n = n + 1`); err != nil {
				t.Error(err)
			}
			panic("handler bug")
		})
	}()

	if got := counter(t, pool); got != 0 {
		t.Errorf("counter = %d, want the update rolled back", got)
	}
	if got := pool.Stat().AcquiredConns(); got != 0 {
		t.Errorf("%d connections still checked out after the panic", got)
	}
}

func TestInTxRollsBackWhenTheRequestIsCancelled(t *testing.T) {
	pool := newCounterPool(t)
	ctx, cancel := context.WithCancel(context.Background())

	err := pg.InTx(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE counters SET n = n + 1`); err != nil {
			return err
		}
		cancel()
		return ctx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
	if got := counter(t, pool); got != 0 {
		t.Errorf("counter = %d, want the update rolled back", got)
	}
	// The row lock must be gone: a rollback that never reached the server would
	// leave it held until the idle-in-transaction timeout.
	lockCtx, cancelLock := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelLock()
	if _, err := pool.Exec(lockCtx, `UPDATE counters SET n = n + 0`); err != nil {
		t.Errorf("the row is still locked after the rollback: %v", err)
	}
}

func TestInTxReportsBeginAndCommitFailures(t *testing.T) {
	pool := newCounterPool(t)

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	err := pg.InTx(cancelled, pool, func(pgx.Tx) error { called = true; return nil })
	if err == nil || called {
		t.Errorf("begin with a cancelled context: err = %v, function called = %v", err, called)
	}

	// A deferred constraint fails at commit time, after the function returned nil.
	ctx := context.Background()
	mustExec(t, pool, `
		CREATE TABLE parents (id int PRIMARY KEY);
		CREATE TABLE children (parent_id int REFERENCES parents(id) DEFERRABLE INITIALLY DEFERRED);`)
	err = pg.InTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO children VALUES (42)`)
		return err
	})
	if !pg.IsForeignKeyViolation(err) {
		t.Errorf("commit error = %v, want the deferred foreign key violation", err)
	}
}

func TestClockNowIsTheDatabaseClock(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Pool(t, pgtest.New(t))

	now, err := pg.ClockNow(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if drift := time.Since(now).Abs(); drift > time.Minute {
		t.Errorf("database clock is %v away from the test clock", drift)
	}
	if now.Location() != time.UTC {
		t.Errorf("location = %s, want UTC", now.Location())
	}

	// Inside a transaction now() stands still; the decision clock must not.
	err = pg.InTx(ctx, pool, func(tx pgx.Tx) error {
		first, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}
		time.Sleep(20 * time.Millisecond)
		second, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}
		if !second.After(first) {
			t.Errorf("clock did not advance inside a transaction: %v then %v", first, second)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func newCounterPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := pgtest.Pool(t, pgtest.New(t))
	mustExec(t, pool, `CREATE TABLE counters (n int NOT NULL); INSERT INTO counters VALUES (0);`)
	return pool
}

func counter(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT n FROM counters`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
