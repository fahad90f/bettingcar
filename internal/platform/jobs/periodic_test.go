package jobs

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fahad90f/bettingcar/internal/platform/jobs/scratchdb"
)

// advisoryLocksHere selects this database's advisory locks. pg_locks covers the
// whole server, where other test binaries may be holding locks of their own.
const advisoryLocksHere = `pg_locks WHERE locktype = 'advisory'
	AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`

// tickCounter is a periodic task that counts its runs and notices overlap with
// any other task sharing the same `active` gauge.
type tickCounter struct {
	runs    atomic.Int32
	active  *atomic.Int32
	overlap *atomic.Bool
}

func (c *tickCounter) run(context.Context) error {
	if c.active.Add(1) > 1 {
		c.overlap.Store(true)
	}
	defer c.active.Add(-1)
	time.Sleep(2 * time.Millisecond)
	c.runs.Add(1)
	return nil
}

func TestPeriodicTaskRunsOnExactlyOneWorkerAndFailsOver(t *testing.T) {
	db := scratchdb.New(t)
	var active atomic.Int32
	var overlap atomic.Bool
	first := &tickCounter{active: &active, overlap: &overlap}
	second := &tickCounter{active: &active, overlap: &overlap}

	startWorker := func(c *tickCounter) (stop func() error) {
		reg := NewRegistry()
		reg.Periodic("close-auctions", 10*time.Millisecond, c.run)
		return startRunner(t, &Runner{Pool: db.Pool, Registry: reg})
	}

	stopFirst := startWorker(first)
	eventually(t, "the first worker to lead", func() bool { return first.runs.Load() >= 3 })

	startWorker(second)
	// Twenty more runs by the leader take at least 200ms, in which the standby
	// asks for the lock several times over.
	sinceStandby := first.runs.Load()
	eventually(t, "the leader to keep running beside a standby", func() bool {
		return first.runs.Load() >= sinceStandby+20
	})
	if n := second.runs.Load(); n != 0 {
		t.Fatalf("the standby ran the task %d times while the leader was alive", n)
	}

	if err := stopFirst(); err != nil {
		t.Fatalf("stopping the leader: %v", err)
	}
	ranBeforeFailover := first.runs.Load()
	eventually(t, "the standby to take over", func() bool { return second.runs.Load() >= 3 })
	if first.runs.Load() != ranBeforeFailover {
		t.Fatal("the stopped worker kept running the task")
	}
	if overlap.Load() {
		t.Fatal("two workers ran the task at the same time")
	}
}

func TestPeriodicTaskSurvivesErrorsPanicsAndALostConnection(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	var runs atomic.Int32
	reg := NewRegistry()
	reg.Periodic("moody", 5*time.Millisecond, func(context.Context) error {
		switch runs.Add(1) {
		case 1:
			return errors.New("transient")
		case 2:
			panic("boom")
		}
		return nil
	})
	startRunner(t, &Runner{Pool: db.Pool, Registry: reg})
	eventually(t, "runs after an error and a panic", func() bool { return runs.Load() >= 5 })

	// Kill the session that holds the advisory lock: the worker must notice,
	// reconnect and lead again.
	var killed int
	err := db.Pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE pg_terminate_backend(pid))
		FROM `+advisoryLocksHere+` AND granted`).Scan(&killed)
	if err != nil || killed != 1 {
		t.Fatalf("terminating the leader's connection: killed %d, err %v", killed, err)
	}
	afterLoss := runs.Load()
	eventually(t, "the task to resume on a new connection", func() bool { return runs.Load() >= afterLoss+5 })
}

func TestPeriodicRunIsBoundedByTheJobTimeout(t *testing.T) {
	db := scratchdb.New(t)
	var timedOut atomic.Int32
	reg := NewRegistry()
	reg.Periodic("hangs", 5*time.Millisecond, func(ctx context.Context) error {
		<-ctx.Done()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			timedOut.Add(1)
		}
		return ctx.Err()
	})
	startRunner(t, &Runner{Pool: db.Pool, Registry: reg, JobTimeout: 30 * time.Millisecond, VisibilityTimeout: time.Minute})
	eventually(t, "two runs to be cut off at the timeout", func() bool { return timedOut.Load() >= 2 })
}

func TestWorkerWithOnlyPeriodicTasksOpensNoJobListener(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	var runs atomic.Int32
	reg := NewRegistry()
	reg.Periodic("only", 5*time.Millisecond, func(context.Context) error {
		runs.Add(1)
		return nil
	})
	stop := startRunner(t, &Runner{Pool: db.Pool, Registry: reg})
	eventually(t, "the task to run", func() bool { return runs.Load() >= 3 })

	var listeners int
	if err := db.Pool.QueryRow(ctx, `
		SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND query = 'LISTEN "jobs"'`).Scan(&listeners); err != nil {
		t.Fatal(err)
	}
	if listeners != 0 {
		t.Fatalf("%d LISTEN connections for a worker without job handlers", listeners)
	}
	if err := stop(); err != nil {
		t.Fatalf("Run = %v", err)
	}
	// Stopping closed the lock-holding connection. The server frees the locks as
	// it processes the disconnect, a moment after the client is done.
	eventually(t, "the advisory lock to be released", func() bool {
		var held int
		if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM `+advisoryLocksHere).Scan(&held); err != nil {
			t.Fatal(err)
		}
		return held == 0
	})
}
