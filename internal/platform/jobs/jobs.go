package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	// NotifyChannel is the NOTIFY channel that wakes idle workers. The payload is
	// the kind of the job that became ready.
	NotifyChannel = "jobs"

	// DefaultMaxAttempts mirrors the column default of jobs.max_attempts.
	DefaultMaxAttempts = 8
)

// DB is the part of pgx that a pool, a connection and a transaction share. Pass
// the transaction that makes the state change so the job commits with it.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Job is what a handler receives.
type Job struct {
	ID      int64
	Kind    string
	Payload json.RawMessage
	// Attempt counts executions of this job, starting at 1.
	Attempt     int
	MaxAttempts int
	DedupeKey   string
	RunAt       time.Time
	CreatedAt   time.Time
}

// Decode unmarshals the payload into v. A payload that does not decode will not
// decode on a later attempt either, so the error is already marked [Permanent].
func (j Job) Decode(v any) error {
	if err := json.Unmarshal(j.Payload, v); err != nil {
		return Permanent(fmt.Errorf("jobs: decoding the %s payload: %w", j.Kind, err))
	}
	return nil
}

// Option adjusts one Enqueue call.
type Option func(*enqueueOptions)

type enqueueOptions struct {
	runAt       time.Time
	dedupeKey   string
	maxAttempts int
}

// RunAt delays the job until t. Without it the job is ready immediately.
func RunAt(t time.Time) Option {
	return func(o *enqueueOptions) { o.runAt = t }
}

// DedupeKey makes the enqueue idempotent: if a job with this key already exists,
// in any state, nothing is inserted and Enqueue returns the existing job's id.
func DedupeKey(key string) Option {
	return func(o *enqueueOptions) { o.dedupeKey = key }
}

// MaxAttempts sets how many times the job may be tried before it is marked dead.
func MaxAttempts(n int) Option {
	return func(o *enqueueOptions) { o.maxAttempts = n }
}

// The CASE wakes listening workers only when a row was really inserted and is
// ready now. NOTIFY is transactional, so workers hear it when the caller commits.
const enqueueSQL = `
WITH inserted AS (
  INSERT INTO jobs (kind, payload, run_at, max_attempts, dedupe_key)
  VALUES ($1, $2::jsonb, COALESCE($3::timestamptz, now()), $4, $5)
  ON CONFLICT (dedupe_key) DO NOTHING
  RETURNING id, run_at
)
SELECT id, CASE WHEN run_at <= now() THEN pg_notify('` + NotifyChannel + `', $1) END
FROM inserted`

// Enqueue inserts a job and returns its id. payload is marshalled with
// encoding/json; nil becomes an empty object. Run it on the caller's transaction:
// the job then exists if and only if that transaction commits.
func Enqueue(ctx context.Context, db DB, kind string, payload any, opts ...Option) (int64, error) {
	if kind == "" {
		return 0, errors.New("jobs: a job needs a kind")
	}
	o := enqueueOptions{maxAttempts: DefaultMaxAttempts}
	for _, opt := range opts {
		opt(&o)
	}
	if o.maxAttempts < 1 {
		return 0, fmt.Errorf("jobs: max attempts must be positive, got %d", o.maxAttempts)
	}
	body, err := encodePayload(payload)
	if err != nil {
		return 0, fmt.Errorf("jobs: encoding the %s payload: %w", kind, err)
	}
	var runAt *time.Time
	if !o.runAt.IsZero() {
		runAt = &o.runAt
	}
	var dedupeKey *string
	if o.dedupeKey != "" {
		dedupeKey = &o.dedupeKey
	}

	var id int64
	err = db.QueryRow(ctx, enqueueSQL, kind, body, runAt, o.maxAttempts, dedupeKey).Scan(&id, nil)
	if errors.Is(err, pgx.ErrNoRows) && dedupeKey != nil {
		// The key is taken. A second statement sees the row even when it was
		// committed by a concurrent transaction after this one's insert began.
		err = db.QueryRow(ctx, `SELECT id FROM jobs WHERE dedupe_key = $1`, *dedupeKey).Scan(&id)
	}
	if err != nil {
		return 0, fmt.Errorf("jobs: enqueueing %s: %w", kind, err)
	}
	return id, nil
}

// Prune deletes jobs that finished successfully more than olderThan ago and
// reports how many. Dead jobs are kept: they are there to be looked at.
//
// Nothing prunes on its own. A deployment that wants a bounded table registers a
// periodic task that calls Prune, bearing in mind that pruning a job also frees
// its dedupe key for reuse.
func Prune(ctx context.Context, db DB, olderThan time.Duration) (int64, error) {
	if olderThan < 0 {
		return 0, fmt.Errorf("jobs: cannot prune jobs newer than now (%s)", olderThan)
	}
	tag, err := db.Exec(ctx,
		`DELETE FROM jobs WHERE status = 'done' AND finished_at < now() - make_interval(secs => $1::float8)`,
		olderThan.Seconds())
	if err != nil {
		return 0, fmt.Errorf("jobs: pruning finished jobs: %w", err)
	}
	return tag.RowsAffected(), nil
}

func encodePayload(payload any) (string, error) {
	if payload == nil {
		return "{}", nil
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

type permanentError struct{ err error }

func (e *permanentError) Error() string { return e.err.Error() }
func (e *permanentError) Unwrap() error { return e.err }

// Permanent marks err as not worth retrying: the job is marked dead at once
// instead of being attempted again. It returns nil for a nil err.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return &permanentError{err: err}
}

// IsPermanent reports whether err, or an error it wraps, was marked by Permanent.
func IsPermanent(err error) bool {
	var p *permanentError
	return errors.As(err, &p)
}
