package testkit

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/jobs"
)

// jobsTimeout is how long RunJobs waits for the queue to empty.
const jobsTimeout = 20 * time.Second

// RunJobs runs a worker on the application's job registry until no job is due,
// then stops it. Use it after a request whose effect is carried out by a job (an
// email, a notification) and before asserting on that effect.
//
// A job that failed and waits for its retry is not due, so RunJobs returns; look
// at the jobs table to assert on a failure. The worker also gives every periodic
// task its first run, as a freshly started worker does, so periodic tasks must be
// harmless to run at any time (they have to be in production too).
func (h *Harness) RunJobs(t testing.TB) {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	runner := &jobs.Runner{
		Pool:         h.Pool,
		Registry:     h.Deps.Jobs,
		PollInterval: 20 * time.Millisecond,
		Logger:       h.Deps.Logger,
	}
	finished := make(chan error, 1)
	go func() { finished <- runner.Run(ctx) }()
	defer func() {
		stop()
		if err := <-finished; err != nil {
			t.Errorf("testkit: RunJobs: the worker did not stop cleanly: %v", err)
		}
	}()

	deadline := time.Now().Add(jobsTimeout)
	for {
		pending, err := h.pendingJobs(ctx)
		if err != nil {
			t.Fatalf("testkit: RunJobs: %v", err)
		}
		if len(pending) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("testkit: RunJobs: jobs were still waiting or running after %s: %v", jobsTimeout, pending)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// pendingJobs lists the jobs a worker still has to finish now: those running, and
// those due that it has a handler for.
func (h *Harness) pendingJobs(ctx context.Context) ([]string, error) {
	rows, err := h.Pool.Query(ctx, `
		SELECT kind || ' #' || id || ' (' || status || ')'
		FROM jobs
		WHERE status = 'running'
		   OR (status IN ('queued', 'failed') AND run_at <= now() AND kind = ANY($1::text[]))
		ORDER BY id`, h.Deps.Jobs.Kinds())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
