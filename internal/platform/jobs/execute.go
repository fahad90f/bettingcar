package jobs

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Jobs are taken in run_at order. SKIP LOCKED lets concurrent workers pass over
// rows another worker is claiming instead of queueing behind it.
const claimSQL = `
WITH due AS (
  SELECT id FROM jobs
  WHERE status IN ('queued','failed') AND run_at <= now() AND kind = ANY($1::text[])
  ORDER BY run_at, id
  LIMIT $2
  FOR UPDATE SKIP LOCKED
)
UPDATE jobs j
SET status = 'running', attempts = j.attempts + 1, locked_at = now(), locked_by = $3
FROM due
WHERE j.id = due.id
RETURNING j.id, j.kind, j.payload, j.attempts, j.max_attempts, j.run_at, j.created_at, COALESCE(j.dedupe_key, '')`

// A "running" job whose lock is older than the visibility timeout has lost its
// worker. The attempt it was on counts, so a job that keeps killing its worker
// still ends up dead instead of looping for ever.
const rescueSQL = `
UPDATE jobs
SET status      = CASE WHEN attempts >= max_attempts THEN 'dead' ELSE 'failed' END,
    finished_at = CASE WHEN attempts >= max_attempts THEN now() END,
    run_at      = CASE WHEN attempts >= max_attempts THEN run_at ELSE now() END,
    last_error  = 'abandoned by ' || COALESCE(locked_by, 'an unknown worker')
                  || ': no result within the visibility timeout',
    locked_at   = NULL,
    locked_by   = NULL
WHERE status = 'running' AND locked_at < now() - make_interval(secs => $1::float8)
RETURNING id, kind, status`

// Every settling statement is fenced by worker id and attempt number: a worker
// that was presumed dead and replaced cannot overwrite its successor's result.
const (
	ownedByThisAttempt = ` WHERE id = $1 AND status = 'running' AND locked_by = $2 AND attempts = $3`

	completeSQL = `UPDATE jobs SET status = 'done', finished_at = now(), locked_at = NULL, locked_by = NULL` +
		ownedByThisAttempt
	retrySQL = `UPDATE jobs SET status = 'failed', run_at = now() + make_interval(secs => $4::float8),
		last_error = $5, locked_at = NULL, locked_by = NULL` + ownedByThisAttempt
	deadSQL = `UPDATE jobs SET status = 'dead', finished_at = now(), last_error = $4,
		locked_at = NULL, locked_by = NULL` + ownedByThisAttempt
	// An interrupted attempt is handed back as if it had never started.
	releaseSQL = `UPDATE jobs SET status = CASE WHEN attempts > 1 THEN 'failed' ELSE 'queued' END,
		attempts = attempts - 1, locked_at = NULL, locked_by = NULL` + ownedByThisAttempt
)

const (
	maxErrorLength = 2000
	settleTries    = 3
)

func (w *worker) claim(ctx context.Context, n int) ([]Job, error) {
	// Detached from shutdown: a claim cancelled half-way may or may not have
	// committed, which would strand jobs in "running" until they are rescued.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bookkeepingTimeout)
	defer cancel()

	rows, err := w.pool.Query(ctx, claimSQL, w.kinds, n, w.id)
	if err != nil {
		return nil, err
	}
	claimed, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Job, error) {
		var j Job
		err := row.Scan(&j.ID, &j.Kind, &j.Payload, &j.Attempt, &j.MaxAttempts, &j.RunAt, &j.CreatedAt, &j.DedupeKey)
		return j, err
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(claimed, func(a, b Job) int {
		return cmp.Or(a.RunAt.Compare(b.RunAt), cmp.Compare(a.ID, b.ID))
	})
	return claimed, nil
}

// rescue reports whether any abandoned job went back into the queue.
func (w *worker) rescue(ctx context.Context) (requeued bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, bookkeepingTimeout)
	defer cancel()

	rows, err := w.pool.Query(ctx, rescueSQL, w.visibility.Seconds())
	if err != nil {
		return false, err
	}
	var id int64
	var kind, status string
	_, err = pgx.ForEachRow(rows, []any{&id, &kind, &status}, func() error {
		if status == "dead" {
			w.log.Error("abandoned job is out of attempts; marked dead", "job_id", id, "kind", kind)
			return nil
		}
		requeued = true
		w.log.Warn("abandoned job returned to the queue", "job_id", id, "kind", kind)
		return nil
	})
	return requeued, err
}

// execute runs one claimed job and records how it went.
func (w *worker) execute(job Job) {
	ctx, cancel := context.WithTimeout(w.jobsCtx, w.jobTimeout)
	defer cancel()
	log := w.log.With("job_id", job.ID, "kind", job.Kind, "attempt", job.Attempt)

	started := time.Now()
	err := w.invoke(ctx, job)
	elapsed := time.Since(started)

	switch {
	case err == nil:
		w.settle(job, "completing", completeSQL)
		log.Debug("job done", "duration", elapsed)

	case w.jobsCtx.Err() != nil:
		// The worker is shutting down and cut the handler short: not the job's
		// fault, so it does not cost an attempt.
		w.settle(job, "releasing", releaseSQL)
		log.Info("job interrupted by shutdown; released", "duration", elapsed)

	case IsPermanent(err) || job.Attempt >= job.MaxAttempts:
		w.settle(job, "burying", deadSQL, describe(ctx, err, w.jobTimeout))
		log.Error("job failed for good; marked dead", "duration", elapsed, "error", err)

	default:
		delay := w.backoff(job.Attempt)
		w.settle(job, "rescheduling", retrySQL, delay.Seconds(), describe(ctx, err, w.jobTimeout))
		log.Warn("job failed; will retry", "duration", elapsed, "retry_in", delay, "error", err)
	}
}

// invoke calls the handler and turns a panic into an ordinary failure, so one
// bad job cannot take the worker (or an API process hosting it) down.
func (w *worker) invoke(ctx context.Context, job Job) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("handler panicked: %v", r)
			w.log.Error("job handler panicked", "job_id", job.ID, "kind", job.Kind,
				"panic", fmt.Sprint(r), "stack", string(debug.Stack()))
		}
	}()
	return w.handlers[job.Kind](ctx, job)
}

// settle writes a job's outcome. It uses its own context because the outcome
// must be recorded even when the handler's context is already over, and it
// retries because an unrecorded success would run the job a second time.
func (w *worker) settle(job Job, action, sql string, extra ...any) {
	args := append([]any{job.ID, w.id, job.Attempt}, extra...)
	var err error
	for try := range settleTries {
		if try > 0 {
			time.Sleep(time.Duration(try) * 200 * time.Millisecond)
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(w.jobsCtx), bookkeepingTimeout)
		tag, execErr := w.pool.Exec(ctx, sql, args...)
		cancel()
		if execErr == nil {
			if tag.RowsAffected() == 0 {
				w.log.Warn("job was taken over by another worker before its result could be recorded",
					"job_id", job.ID, "kind", job.Kind, "attempt", job.Attempt)
			}
			return
		}
		err = execErr
	}
	w.log.Error(action+" job failed; it will be retried after the visibility timeout",
		"job_id", job.ID, "kind", job.Kind, "attempt", job.Attempt, "error", err)
}

// describe renders a handler error for jobs.last_error: bounded, valid UTF-8
// without NUL bytes (which PostgreSQL text cannot hold), and explicit about
// timeouts.
func describe(ctx context.Context, err error, timeout time.Duration) string {
	msg := err.Error()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		msg = fmt.Sprintf("timed out after %s: %s", timeout, msg)
	}
	msg = strings.ToValidUTF8(strings.ReplaceAll(msg, "\x00", ""), "?")
	if len(msg) > maxErrorLength {
		msg = strings.ToValidUTF8(msg[:maxErrorLength], "") + "…"
	}
	return msg
}
