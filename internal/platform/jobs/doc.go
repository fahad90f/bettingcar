// Package jobs is the durable job queue on the jobs table.
//
// A job is the promise of a side effect: an email, a notification, an image to
// re-encode. The caller enqueues it inside the transaction that changes state, so
// the job exists exactly when the change commits, and a worker runs it afterwards.
//
//	if _, err := jobs.Enqueue(ctx, tx, "media.process", payload,
//		jobs.DedupeKey("media.process:"+assetID.String())); err != nil {
//		return err
//	}
//
// # Delivery guarantees
//
// Jobs run at least once. A worker claims a job with FOR UPDATE SKIP LOCKED, so no
// two workers hold it at the same time, but a job whose worker dies, or whose
// handler ignores cancellation past the visibility timeout, is handed to another
// worker. Handlers must therefore be idempotent, usually by keying their effect on
// something in the payload.
//
// A failed attempt is retried with exponential backoff and jitter until the job's
// max attempts are used up; then it is marked dead and kept for inspection. A
// handler that knows retrying is pointless returns [Permanent].
//
// # Dedupe keys
//
// A dedupe key is an idempotency key for the enqueue itself: while a row with that
// key exists, enqueueing it again changes nothing and returns the existing id. Keys
// stay taken after the job has finished, until [Prune] removes the row. Nothing
// prunes by itself: finished jobs are kept until a deployment schedules it.
//
// # Workers
//
// A [Runner] executes the handlers and periodic tasks collected in a [Registry].
// Every domain registers into the same registry at start-up; the worker process
// (or the API process when workers run in-process) then calls Run once:
//
//	reg := jobs.NewRegistry()
//	reg.Register("media.process", media.ProcessJob)
//	reg.Periodic("settlement.reminders", time.Minute, settlement.SendReminders)
//
//	runner := &jobs.Runner{Pool: pool, Registry: reg}
//	err := runner.Run(ctx) // returns after ctx is cancelled and work has drained
//
// Workers poll, and are woken early by NOTIFY on the "jobs" channel when a
// dedicated LISTEN connection is available. A periodic task runs on exactly one
// worker at a time: workers compete for a PostgreSQL advisory lock per task, and
// the others stand by to take over if the holder disappears.
//
// Besides the pool, a worker holds up to two connections of its own, opened with
// the pool's connection settings: one that listens, and one that holds the
// advisory locks. Both need a direct, session-level connection to PostgreSQL; a
// transaction-pooling proxy in between supports neither.
package jobs
