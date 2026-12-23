package jobs

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	leaderConnectTimeout = 10 * time.Second
	leaderQueryTimeout   = 5 * time.Second
)

// lead keeps this worker in the running for the periodic tasks. A task belongs to
// whichever worker holds its session-level advisory lock, and those locks live
// exactly as long as one dedicated connection: when it ends, for any reason,
// PostgreSQL frees them and a standby worker picks the tasks up.
func (w *worker) lead(ctx context.Context) {
	for ctx.Err() == nil {
		err := w.leadOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		w.log.Warn("periodic task connection lost; its tasks are paused until it is back", "error", err)
		select {
		case <-ctx.Done():
		case <-time.After(w.leaderRetry):
		}
	}
}

// leadOnce runs one lock-holding connection until it fails or ctx ends.
func (w *worker) leadOnce(ctx context.Context) error {
	connectCtx, cancel := context.WithTimeout(ctx, leaderConnectTimeout)
	conn, err := pgx.ConnectConfig(connectCtx, w.pool.Config().ConnConfig)
	cancel()
	if err != nil {
		return fmt.Errorf("connecting: %w", err)
	}
	// Deferred calls run last-in first-out: tasks are stopped before the
	// connection is closed, so the locks are released only once nothing runs.
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), leaderQueryTimeout)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()
	shortenKeepalive(ctx, conn)

	tasksCtx, stopTasks := context.WithCancel(ctx)
	var running sync.WaitGroup
	defer func() {
		stopTasks()
		w.waitForTasks(&running)
	}()

	held := make(map[string]bool, len(w.periodic))
	retry := time.NewTicker(w.leaderRetry)
	defer retry.Stop()
	for {
		for _, task := range w.periodic {
			if held[task.name] {
				continue
			}
			acquired, err := tryLock(ctx, conn, task.lockKey)
			if err != nil {
				return err
			}
			if acquired {
				held[task.name] = true
				w.log.Info("leading periodic task", "task", task.name, "interval", task.interval)
				running.Go(func() { w.runEvery(tasksCtx, task) })
			}
		}
		// The lock attempts above double as a liveness check of the connection.
		// With every lock held there are none, so check explicitly: a leader
		// that cannot reach the database must stop before a standby takes over.
		if len(held) == len(w.periodic) {
			if err := ping(ctx, conn); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-retry.C:
		}
	}
}

// runEvery runs the task now and then at every tick, never concurrently with
// itself, until ctx ends.
func (w *worker) runEvery(ctx context.Context, task periodicTask) {
	ticker := time.NewTicker(task.interval)
	defer ticker.Stop()
	for {
		w.runTask(ctx, task)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (w *worker) runTask(ctx context.Context, task periodicTask) {
	ctx, cancel := context.WithTimeout(ctx, w.jobTimeout)
	defer cancel()
	defer func() {
		if r := recover(); r != nil {
			w.log.Error("periodic task panicked", "task", task.name,
				"panic", fmt.Sprint(r), "stack", string(debug.Stack()))
		}
	}()

	started := time.Now()
	// An error while the worker is stopping is just the cancellation surfacing.
	if err := task.fn(ctx); err != nil && !errors.Is(ctx.Err(), context.Canceled) {
		w.log.Error("periodic task failed", "task", task.name, "duration", time.Since(started), "error", err)
	}
}

// waitForTasks gives stopped tasks the shutdown grace period to return.
func (w *worker) waitForTasks(running *sync.WaitGroup) {
	finished := make(chan struct{})
	go func() {
		running.Wait()
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(w.shutdown):
		w.log.Error("periodic tasks ignored cancellation; releasing their locks anyway")
	}
}

func tryLock(ctx context.Context, conn *pgx.Conn, key int64) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, leaderQueryTimeout)
	defer cancel()
	var acquired bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&acquired); err != nil {
		return false, fmt.Errorf("requesting an advisory lock: %w", err)
	}
	return acquired, nil
}

func ping(ctx context.Context, conn *pgx.Conn) error {
	ctx, cancel := context.WithTimeout(ctx, leaderQueryTimeout)
	defer cancel()
	if err := conn.Ping(ctx); err != nil {
		return fmt.Errorf("health check: %w", err)
	}
	return nil
}

// shortenKeepalive asks the server to notice quickly when this client vanishes
// without closing its socket (a host or network failure). Left at operating
// system defaults that can take hours, and for all that time the dead leader's
// locks would keep every standby from running the periodic tasks. It is best
// effort: the settings do not apply to Unix-socket connections.
func shortenKeepalive(ctx context.Context, conn *pgx.Conn) {
	ctx, cancel := context.WithTimeout(ctx, leaderQueryTimeout)
	defer cancel()
	for _, setting := range [][2]string{
		{"tcp_keepalives_idle", "15"},
		{"tcp_keepalives_interval", "5"},
		{"tcp_keepalives_count", "3"},
	} {
		_, _ = conn.Exec(ctx, `SELECT set_config($1, $2, false)`, setting[0], setting[1])
	}
}
