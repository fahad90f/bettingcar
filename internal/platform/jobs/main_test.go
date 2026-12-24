package jobs

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fahad90f/bettingcar/internal/platform/jobs/scratchdb"
)

func TestMain(m *testing.M) { scratchdb.Main(m) }

// startRunner runs r in the background with settings suited to tests and stops
// it when the test ends. The returned function stops it earlier and reports what
// Run returned.
func startRunner(t *testing.T, r *Runner) (stop func() error) {
	t.Helper()
	if r.PollInterval == 0 {
		r.PollInterval = 20 * time.Millisecond
	}
	if r.Backoff == nil {
		r.Backoff = func(int) time.Duration { return 5 * time.Millisecond }
	}
	if r.Logger == nil {
		r.Logger = slog.New(slog.DiscardHandler)
	}
	if r.leaderRetry == 0 {
		r.leaderRetry = 25 * time.Millisecond
	}

	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- r.Run(ctx) }()

	var stopped bool
	var runErr error
	stop = func() error {
		if stopped {
			return runErr
		}
		stopped = true
		cancel()
		select {
		case runErr = <-result:
		case <-time.After(30 * time.Second):
			t.Error("Runner.Run did not return after its context was cancelled")
		}
		return runErr
	}
	t.Cleanup(func() { _ = stop() })
	return stop
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// jobRow is the stored state of one job.
type jobRow struct {
	Status      string
	Attempts    int
	MaxAttempts int
	LastError   string
	LockedBy    string
	Locked      bool
	Finished    bool
	DueIn       time.Duration
}

func loadJob(t *testing.T, pool *pgxpool.Pool, id int64) jobRow {
	t.Helper()
	var row jobRow
	var dueInSeconds float64
	err := pool.QueryRow(context.Background(), `
		SELECT status, attempts, max_attempts, COALESCE(last_error, ''), COALESCE(locked_by, ''),
		       locked_at IS NOT NULL, finished_at IS NOT NULL, extract(epoch FROM run_at - now())::float8
		FROM jobs WHERE id = $1`, id).
		Scan(&row.Status, &row.Attempts, &row.MaxAttempts, &row.LastError, &row.LockedBy,
			&row.Locked, &row.Finished, &dueInSeconds)
	if err != nil {
		t.Fatalf("loading job %d: %v", id, err)
	}
	row.DueIn = time.Duration(dueInSeconds * float64(time.Second))
	return row
}

func jobStatus(t *testing.T, pool *pgxpool.Pool, id int64) string {
	t.Helper()
	return loadJob(t, pool, id).Status
}

func mustEnqueue(t *testing.T, db DB, kind string, payload any, opts ...Option) int64 {
	t.Helper()
	id, err := Enqueue(context.Background(), db, kind, payload, opts...)
	if err != nil {
		t.Fatalf("Enqueue(%s): %v", kind, err)
	}
	return id
}
