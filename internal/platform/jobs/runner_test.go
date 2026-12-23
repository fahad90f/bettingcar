package jobs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fahad90f/bettingcar/internal/platform/jobs/scratchdb"
)

func TestSeveralRunnersExecuteEveryJobExactlyOnce(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	const total, runners, concurrency = 300, 3, 4

	var mu sync.Mutex
	runs := make(map[int64]int)
	workers := make(map[int]int) // jobs executed per runner
	var busy [runners]atomic.Int32
	var overLimit atomic.Bool

	for range total {
		mustEnqueue(t, db.Pool, "count", nil)
	}
	for r := range runners {
		reg := NewRegistry()
		reg.Register("count", func(_ context.Context, job Job) error {
			if busy[r].Add(1) > concurrency {
				overLimit.Store(true)
			}
			defer busy[r].Add(-1)
			time.Sleep(2 * time.Millisecond) // long enough for the runners to overlap
			mu.Lock()
			defer mu.Unlock()
			runs[job.ID]++
			workers[r]++
			return nil
		})
		startRunner(t, &Runner{Pool: db.Pool, Registry: reg, Concurrency: concurrency})
	}

	eventually(t, "every job to finish", func() bool {
		var done int
		if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE status = 'done'`).Scan(&done); err != nil {
			t.Fatal(err)
		}
		return done == total
	})

	mu.Lock()
	defer mu.Unlock()
	if len(runs) != total {
		t.Fatalf("%d distinct jobs ran, want %d", len(runs), total)
	}
	for id, n := range runs {
		if n != 1 {
			t.Fatalf("job %d ran %d times", id, n)
		}
	}
	if overLimit.Load() {
		t.Fatalf("a runner exceeded its concurrency of %d", concurrency)
	}
	if len(workers) < 2 {
		t.Fatalf("only %d of %d runners did any work: %v", len(workers), runners, workers)
	}
	var wrong int
	if err := db.Pool.QueryRow(ctx,
		`SELECT count(*) FROM jobs WHERE attempts <> 1 OR locked_by IS NOT NULL OR finished_at IS NULL`).Scan(&wrong); err != nil || wrong != 0 {
		t.Fatalf("%d jobs were not settled cleanly (err %v)", wrong, err)
	}
}

func TestFailedJobIsRetriedUntilItSucceeds(t *testing.T) {
	db := scratchdb.New(t)
	var attempts []int
	var mu sync.Mutex
	reg := NewRegistry()
	reg.Register("flaky", func(_ context.Context, job Job) error {
		mu.Lock()
		defer mu.Unlock()
		attempts = append(attempts, job.Attempt)
		if job.Attempt < 3 {
			return fmt.Errorf("attempt %d failed", job.Attempt)
		}
		return nil
	})
	id := mustEnqueue(t, db.Pool, "flaky", nil)
	startRunner(t, &Runner{Pool: db.Pool, Registry: reg})

	eventually(t, "the job to succeed", func() bool { return jobStatus(t, db.Pool, id) == "done" })
	row := loadJob(t, db.Pool, id)
	if row.Attempts != 3 || !row.Finished || row.Locked {
		t.Fatalf("row after success: %+v", row)
	}
	if row.LastError != "attempt 2 failed" {
		t.Fatalf("last_error = %q, want the error of the last failed attempt", row.LastError)
	}
	mu.Lock()
	defer mu.Unlock()
	if fmt.Sprint(attempts) != "[1 2 3]" {
		t.Fatalf("handler saw attempts %v, want [1 2 3]", attempts)
	}
}

func TestFailedJobWaitsForItsBackoff(t *testing.T) {
	db := scratchdb.New(t)
	var calls atomic.Int32
	reg := NewRegistry()
	reg.Register("flaky", func(context.Context, Job) error {
		calls.Add(1)
		return errors.New("smtp: connection refused")
	})
	id := mustEnqueue(t, db.Pool, "flaky", nil)
	startRunner(t, &Runner{
		Pool: db.Pool, Registry: reg,
		Backoff: func(attempt int) time.Duration { return time.Duration(attempt) * time.Hour },
	})

	eventually(t, "the first failure to be recorded", func() bool { return jobStatus(t, db.Pool, id) == "failed" })
	time.Sleep(150 * time.Millisecond) // several polls
	row := loadJob(t, db.Pool, id)
	if calls.Load() != 1 || row.Attempts != 1 {
		t.Fatalf("job ran %d times (attempts %d) before its backoff elapsed", calls.Load(), row.Attempts)
	}
	if row.DueIn < 59*time.Minute || row.DueIn > 61*time.Minute {
		t.Fatalf("retry is due in %s, want about an hour", row.DueIn)
	}
	if row.LastError != "smtp: connection refused" || row.Locked || row.Finished {
		t.Fatalf("row after a failed attempt: %+v", row)
	}
}

func TestJobIsMarkedDeadAfterMaxAttempts(t *testing.T) {
	db := scratchdb.New(t)
	var calls atomic.Int32
	reg := NewRegistry()
	reg.Register("doomed", func(context.Context, Job) error {
		return fmt.Errorf("failure %d", calls.Add(1))
	})
	id := mustEnqueue(t, db.Pool, "doomed", nil, MaxAttempts(3))
	startRunner(t, &Runner{Pool: db.Pool, Registry: reg})

	eventually(t, "the job to be marked dead", func() bool { return jobStatus(t, db.Pool, id) == "dead" })
	time.Sleep(100 * time.Millisecond) // a dead job must not be picked up again
	row := loadJob(t, db.Pool, id)
	if calls.Load() != 3 || row.Attempts != 3 {
		t.Fatalf("handler ran %d times, attempts = %d; want 3 and 3", calls.Load(), row.Attempts)
	}
	if row.LastError != "failure 3" || !row.Finished || row.Locked {
		t.Fatalf("dead row: %+v", row)
	}
}

func TestPermanentFailureSkipsTheRetries(t *testing.T) {
	db := scratchdb.New(t)
	var calls atomic.Int32
	reg := NewRegistry()
	reg.Register("strict", func(_ context.Context, job Job) error {
		calls.Add(1)
		var p struct{ N int }
		return job.Decode(&p) // the payload is a string, so this can never work
	})
	id := mustEnqueue(t, db.Pool, "strict", "not an object")
	startRunner(t, &Runner{Pool: db.Pool, Registry: reg})

	eventually(t, "the job to be marked dead", func() bool { return jobStatus(t, db.Pool, id) == "dead" })
	row := loadJob(t, db.Pool, id)
	if calls.Load() != 1 || row.Attempts != 1 {
		t.Fatalf("a permanent failure was tried %d times (attempts %d)", calls.Load(), row.Attempts)
	}
	if !strings.Contains(row.LastError, "decoding the strict payload") {
		t.Fatalf("last_error = %q", row.LastError)
	}
}

func TestPanickingHandlerFailsOnlyItsOwnJob(t *testing.T) {
	db := scratchdb.New(t)
	reg := NewRegistry()
	reg.Register("explode", func(context.Context, Job) error { panic("boom") })
	reg.Register("fine", func(context.Context, Job) error { return nil })
	bad := mustEnqueue(t, db.Pool, "explode", nil, MaxAttempts(1))
	good := mustEnqueue(t, db.Pool, "fine", nil)
	startRunner(t, &Runner{Pool: db.Pool, Registry: reg, Concurrency: 1})

	eventually(t, "both jobs to settle", func() bool {
		return jobStatus(t, db.Pool, bad) == "dead" && jobStatus(t, db.Pool, good) == "done"
	})
	if got := loadJob(t, db.Pool, bad).LastError; got != "handler panicked: boom" {
		t.Fatalf("last_error = %q", got)
	}
}

func TestHandlerIsCancelledAtTheJobTimeout(t *testing.T) {
	db := scratchdb.New(t)
	reg := NewRegistry()
	reg.Register("slow", func(ctx context.Context, _ Job) error {
		<-ctx.Done()
		return ctx.Err()
	})
	id := mustEnqueue(t, db.Pool, "slow", nil, MaxAttempts(1))
	startRunner(t, &Runner{Pool: db.Pool, Registry: reg, JobTimeout: 50 * time.Millisecond, VisibilityTimeout: time.Minute})

	eventually(t, "the job to time out", func() bool { return jobStatus(t, db.Pool, id) == "dead" })
	if got := loadJob(t, db.Pool, id).LastError; got != "timed out after 50ms: context deadline exceeded" {
		t.Fatalf("last_error = %q", got)
	}
}

func TestErrorTextIsMadeStorable(t *testing.T) {
	db := scratchdb.New(t)
	reg := NewRegistry()
	reg.Register("noisy", func(context.Context, Job) error {
		return errors.New("bad\x00byte \xff then " + strings.Repeat("é", 3000))
	})
	id := mustEnqueue(t, db.Pool, "noisy", nil, MaxAttempts(1))
	startRunner(t, &Runner{Pool: db.Pool, Registry: reg})

	eventually(t, "the failure to be recorded", func() bool { return jobStatus(t, db.Pool, id) == "dead" })
	got := loadJob(t, db.Pool, id).LastError
	if !strings.HasPrefix(got, "badbyte ? then ééé") || !strings.HasSuffix(got, "é…") {
		t.Fatalf("last_error was not sanitised: %.40q … %q", got, got[len(got)-8:])
	}
	if len(got) > maxErrorLength+len("…") {
		t.Fatalf("last_error is %d bytes, limit %d", len(got), maxErrorLength)
	}
}

func TestStuckJobsAreRecoveredAfterTheVisibilityTimeout(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	insertRunning := func(lockedAgo string, attempts, maxAttempts int, worker string) int64 {
		t.Helper()
		var id int64
		err := db.Pool.QueryRow(ctx, `
			INSERT INTO jobs (kind, status, attempts, max_attempts, locked_at, locked_by)
			VALUES ('rescue', 'running', $1, $2, now() - $3::interval, $4) RETURNING id`,
			attempts, maxAttempts, lockedAgo, worker).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	// A worker that was restarted an hour ago left these behind ...
	abandoned := insertRunning("1 hour", 1, 8, "worker-that-died")
	exhausted := insertRunning("1 hour", 3, 3, "worker-that-died")
	// ... while this one is being worked on by a live worker right now.
	inProgress := insertRunning("1 second", 1, 8, "worker-still-alive")

	var mu sync.Mutex
	ran := make(map[int64]int)
	reg := NewRegistry()
	reg.Register("rescue", func(_ context.Context, job Job) error {
		mu.Lock()
		defer mu.Unlock()
		ran[job.ID] = job.Attempt
		return nil
	})
	startRunner(t, &Runner{Pool: db.Pool, Registry: reg, JobTimeout: 10 * time.Second, VisibilityTimeout: time.Minute})

	eventually(t, "the abandoned job to run again", func() bool { return jobStatus(t, db.Pool, abandoned) == "done" })
	eventually(t, "the exhausted job to be buried", func() bool { return jobStatus(t, db.Pool, exhausted) == "dead" })

	mu.Lock()
	defer mu.Unlock()
	if ran[abandoned] != 2 {
		t.Fatalf("recovered job ran as attempt %d, want 2", ran[abandoned])
	}
	if _, executed := ran[exhausted]; executed {
		t.Fatal("a job that had used all its attempts was executed again")
	}
	if got := loadJob(t, db.Pool, exhausted); !got.Finished || got.Locked ||
		got.LastError != "abandoned by worker-that-died: no result within the visibility timeout" {
		t.Fatalf("exhausted job: %+v", got)
	}
	if got := loadJob(t, db.Pool, inProgress); got.Status != "running" || got.LockedBy != "worker-still-alive" || got.Attempts != 1 {
		t.Fatalf("a job inside its visibility timeout was touched: %+v", got)
	}
	if _, executed := ran[inProgress]; executed {
		t.Fatal("a job another worker is running was executed here too")
	}
}

func TestReplacedWorkerCannotOverwriteItsSuccessor(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	started, release := make(chan struct{}), make(chan struct{})
	reg := NewRegistry()
	reg.Register("slow", func(context.Context, Job) error {
		close(started)
		<-release
		return nil
	})
	id := mustEnqueue(t, db.Pool, "slow", nil)
	startRunner(t, &Runner{Pool: db.Pool, Registry: reg, WorkerID: "first"})
	<-started

	// While the handler is still running, the job is taken over (as the rescue
	// would do after the visibility timeout) and is now another worker's attempt.
	if _, err := db.Pool.Exec(ctx,
		`UPDATE jobs SET attempts = 2, locked_by = 'second', locked_at = now() WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	close(release)
	time.Sleep(150 * time.Millisecond)

	if got := loadJob(t, db.Pool, id); got.Status != "running" || got.LockedBy != "second" || got.Attempts != 2 {
		t.Fatalf("the first worker settled a job it no longer owned: %+v", got)
	}
}

func TestScheduledJobWaitsUntilItIsDue(t *testing.T) {
	db := scratchdb.New(t)
	ran := make(chan time.Time, 1)
	reg := NewRegistry()
	reg.Register("later", func(context.Context, Job) error {
		ran <- time.Now()
		return nil
	})
	due := time.Now().Add(400 * time.Millisecond)
	mustEnqueue(t, db.Pool, "later", nil, RunAt(due))
	startRunner(t, &Runner{Pool: db.Pool, Registry: reg})

	select {
	case at := <-ran:
		// The database decides when a job is due; allow for a little clock skew
		// between it and this process.
		if at.Before(due.Add(-50 * time.Millisecond)) {
			t.Fatalf("job ran %s before it was due", due.Sub(at))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the scheduled job never ran")
	}
}

func TestJobsOfUnknownKindsAreLeftForAnotherWorker(t *testing.T) {
	db := scratchdb.New(t)
	reg := NewRegistry()
	reg.Register("known", func(context.Context, Job) error { return nil })
	foreign := mustEnqueue(t, db.Pool, "introduced-by-a-newer-release", nil)
	known := mustEnqueue(t, db.Pool, "known", nil)
	startRunner(t, &Runner{Pool: db.Pool, Registry: reg})

	eventually(t, "the known job to finish", func() bool { return jobStatus(t, db.Pool, known) == "done" })
	time.Sleep(100 * time.Millisecond)
	if got := loadJob(t, db.Pool, foreign); got.Status != "queued" || got.Attempts != 0 {
		t.Fatalf("a job of an unregistered kind was claimed: %+v", got)
	}
}

func TestNotifyWakesAnIdleRunner(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	reg := NewRegistry()
	reg.Register("ping", func(context.Context, Job) error { return nil })
	// With a one-minute poll interval only a notification can explain a job
	// finishing within the test's patience.
	startRunner(t, &Runner{Pool: db.Pool, Registry: reg, PollInterval: time.Minute})

	eventually(t, "the worker to LISTEN", func() bool {
		var listening int
		err := db.Pool.QueryRow(ctx, `
			SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND query = 'LISTEN "jobs"'`).Scan(&listening)
		if err != nil {
			t.Fatal(err)
		}
		return listening == 1
	})
	time.Sleep(200 * time.Millisecond) // let the poll that follows subscribing finish

	started := time.Now()
	id := mustEnqueue(t, db.Pool, "ping", nil)
	eventually(t, "the notified job to finish", func() bool { return jobStatus(t, db.Pool, id) == "done" })
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("job finished after %s; the notification did not wake the worker", elapsed)
	}

	// A delayed job sends no notification and is not run early.
	delayed := mustEnqueue(t, db.Pool, "ping", nil, RunAt(time.Now().Add(time.Hour)))
	time.Sleep(100 * time.Millisecond)
	if got := jobStatus(t, db.Pool, delayed); got != "queued" {
		t.Fatalf("delayed job is %s", got)
	}
}

func TestShutdownWaitsForRunningJobsAndClaimsNoMore(t *testing.T) {
	db := scratchdb.New(t)
	started, release := make(chan struct{}), make(chan struct{})
	reg := NewRegistry()
	reg.Register("slow", func(context.Context, Job) error {
		close(started)
		<-release
		return nil
	})
	reg.Register("late", func(context.Context, Job) error { return nil })
	running := mustEnqueue(t, db.Pool, "slow", nil)
	stop := startRunner(t, &Runner{Pool: db.Pool, Registry: reg})
	<-started

	stopped := make(chan error, 1)
	go func() { stopped <- stop() }()
	time.Sleep(100 * time.Millisecond)
	late := mustEnqueue(t, db.Pool, "late", nil)
	select {
	case err := <-stopped:
		t.Fatalf("Run returned (%v) while a handler was still running", err)
	case <-time.After(150 * time.Millisecond):
	}

	close(release)
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatalf("Run = %v, want nil after a clean shutdown", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return after the handler finished")
	}
	if got := jobStatus(t, db.Pool, running); got != "done" {
		t.Fatalf("the in-flight job is %s, want done", got)
	}
	if got := loadJob(t, db.Pool, late); got.Status != "queued" || got.Attempts != 0 {
		t.Fatalf("a job was claimed during shutdown: %+v", got)
	}
}

func TestShutdownReleasesJobsThatOutliveTheGracePeriod(t *testing.T) {
	db := scratchdb.New(t)
	started := make(chan struct{})
	reg := NewRegistry()
	reg.Register("slow", func(ctx context.Context, _ Job) error {
		close(started)
		<-ctx.Done() // a well-behaved handler stops when asked
		return ctx.Err()
	})
	id := mustEnqueue(t, db.Pool, "slow", nil)
	stop := startRunner(t, &Runner{Pool: db.Pool, Registry: reg, ShutdownTimeout: 50 * time.Millisecond})
	<-started

	if err := stop(); err != nil {
		t.Fatalf("Run = %v, want nil", err)
	}
	// The interrupted attempt is handed back unused, ready for another worker.
	if got := loadJob(t, db.Pool, id); got.Status != "queued" || got.Attempts != 0 || got.Locked || got.LastError != "" {
		t.Fatalf("released job: %+v", got)
	}
}

func TestShutdownReportsHandlersThatIgnoreCancellation(t *testing.T) {
	db := scratchdb.New(t)
	started, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	reg := NewRegistry()
	reg.Register("stubborn", func(context.Context, Job) error {
		close(started)
		<-release
		return nil
	})
	id := mustEnqueue(t, db.Pool, "stubborn", nil)
	stop := startRunner(t, &Runner{
		Pool: db.Pool, Registry: reg,
		ShutdownTimeout: 30 * time.Millisecond, abandonAfter: 30 * time.Millisecond,
	})
	<-started

	if err := stop(); !errors.Is(err, ErrShutdownTimeout) {
		t.Fatalf("Run = %v, want ErrShutdownTimeout", err)
	}
	// Still locked: the visibility timeout will hand it to another worker.
	if got := loadJob(t, db.Pool, id); got.Status != "running" || got.Attempts != 1 {
		t.Fatalf("abandoned job: %+v", got)
	}
}

func TestRunRejectsAnUnusableRunner(t *testing.T) {
	db := scratchdb.New(t)
	reg := NewRegistry()
	reg.Register("k", func(context.Context, Job) error { return nil })
	cases := map[string]*Runner{
		"no pool":        {Registry: reg},
		"no registry":    {Pool: db.Pool},
		"empty registry": {Pool: db.Pool, Registry: NewRegistry()},
		"visibility not beyond the job timeout": {
			Pool: db.Pool, Registry: reg, JobTimeout: time.Minute, VisibilityTimeout: time.Minute},
	}
	for name, r := range cases {
		if err := r.Run(context.Background()); err == nil {
			t.Errorf("%s: Run returned nil", name)
		}
	}
}

func TestRegistryPanicsOnWiringMistakes(t *testing.T) {
	handler := func(context.Context, Job) error { return nil }
	task := func(context.Context) error { return nil }
	cases := map[string]func(r *Registry){
		"empty kind":        func(r *Registry) { r.Register("", handler) },
		"nil handler":       func(r *Registry) { r.Register("k", nil) },
		"duplicate kind":    func(r *Registry) { r.Register("k", handler); r.Register("k", handler) },
		"empty task name":   func(r *Registry) { r.Periodic("", time.Second, task) },
		"zero interval":     func(r *Registry) { r.Periodic("t", 0, task) },
		"nil task":          func(r *Registry) { r.Periodic("t", time.Second, nil) },
		"duplicate task":    func(r *Registry) { r.Periodic("t", time.Second, task); r.Periodic("t", time.Minute, task) },
		"zero-value usable": nil,
	}
	for name, misuse := range cases {
		if misuse == nil {
			var r Registry
			r.Register("b", handler)
			r.Register("a", handler)
			r.Periodic("t", time.Second, task)
			if got := fmt.Sprint(r.Kinds()); got != "[a b]" {
				t.Errorf("Kinds = %s", got)
			}
			continue
		}
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: no panic", name)
				}
			}()
			misuse(NewRegistry())
		}()
	}
}

func TestDefaultBackoffGrowsAndIsCapped(t *testing.T) {
	for attempt, want := range map[int]time.Duration{
		0: 10 * time.Second, 1: 10 * time.Second, 2: 20 * time.Second, 4: 80 * time.Second,
		8: 15 * time.Minute, 40: 15 * time.Minute, 1 << 40: 15 * time.Minute,
	} {
		for range 50 {
			got := DefaultBackoff(attempt)
			if got > want || got < want-want/4 {
				t.Fatalf("DefaultBackoff(%d) = %s, want within a quarter below %s", attempt, got, want)
			}
		}
	}
}
