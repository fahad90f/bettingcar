package seed

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// The audit log and the inboxes hold what happened in the order it happened.
// The history of the demo is written lot by lot, so its audit entries and notices
// are collected first and written together, oldest first, once all of it exists.

// pastEntry is an audit entry with the time of the action it records.
type pastEntry struct {
	at    time.Time
	entry audit.Entry
}

// pastNotice is a notification with the time it was sent.
type pastNotice struct {
	at     time.Time
	notice notify.Notice
	// queued marks a notice a domain has already enqueued itself; only its time
	// is the seed's business.
	queued bool
}

func (s *seeder) audit(at time.Time, entry audit.Entry) {
	s.entries = append(s.entries, pastEntry{at: at, entry: entry})
}

func (s *seeder) notice(at time.Time, notice notify.Notice) {
	s.notices = append(s.notices, pastNotice{at: at, notice: notice})
}

// noticeQueued notes the time of a notice that a domain enqueued during the seed.
func (s *seeder) noticeQueued(at time.Time, userID uuid.UUID, kind notify.Type, dedupeKey string) {
	s.notices = append(s.notices, pastNotice{at: at, queued: true,
		notice: notify.Notice{UserID: userID, Type: kind, DedupeKey: dedupeKey}})
}

// byUser and byStaff start the audit entry of something an account did.
func byUser(actor *account, action, targetType, targetID string, metadata map[string]any) audit.Entry {
	return audit.Entry{
		ActorUserID: &actor.id, ActorKind: audit.ActorUser,
		Action: action, TargetType: targetType, TargetID: targetID, Metadata: metadata,
	}
}

func byStaff(actor *account, action, targetType, targetID, reason string, metadata map[string]any) audit.Entry {
	return audit.Entry{
		ActorUserID: &actor.id, ActorKind: audit.ActorStaff, ActorRoles: actor.roles,
		Action: action, TargetType: targetType, TargetID: targetID, Reason: reason, Metadata: metadata,
	}
}

func bySystem(action, targetType, targetID string, metadata map[string]any) audit.Entry {
	return audit.Entry{ActorKind: audit.ActorSystem, Action: action, TargetType: targetType, TargetID: targetID, Metadata: metadata}
}

// writeAudit appends the collected entries to the audit log. audit.Record always
// stamps the present, which is right for everything but a replayed past; the rules
// it applies to an entry are applied here as well.
func (s *seeder) writeAudit(ctx context.Context) error {
	slices.SortStableFunc(s.entries, func(a, b pastEntry) int { return a.at.Compare(b.at) })
	err := pg.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		batch := &pgx.Batch{}
		for _, past := range s.entries {
			e := past.entry
			if e.Reason == "" && audit.RequiresReason(e.ActorKind, e.Action) {
				return fmt.Errorf("%w for staff action %s", audit.ErrReasonRequired, e.Action)
			}
			metadata, err := json.Marshal(audit.Redact(e.Metadata))
			if err != nil {
				return fmt.Errorf("encoding the metadata of %s: %w", e.Action, err)
			}
			roles := e.ActorRoles
			if roles == nil {
				roles = []string{}
			}
			batch.Queue(`
				INSERT INTO audit_log (occurred_at, actor_user_id, actor_kind, actor_roles, action,
				                       target_type, target_id, reason, metadata)
				VALUES ($1, $2, $3, $4::text[], $5, $6, $7, nullif($8, ''), $9::jsonb)`,
				past.at, e.ActorUserID, string(e.ActorKind), roles, e.Action, e.TargetType, e.TargetID, e.Reason, string(metadata))
		}
		return tx.SendBatch(ctx, batch).Close()
	})
	if err != nil {
		return fmt.Errorf("seed: writing the audit log: %w", err)
	}
	s.entries = nil
	return nil
}

// queueNotices enqueues the collected notices, oldest first, for the worker to
// deliver in the ordinary way.
func (s *seeder) queueNotices(ctx context.Context) error {
	slices.SortStableFunc(s.notices, func(a, b pastNotice) int {
		return cmp.Or(a.at.Compare(b.at), cmp.Compare(a.notice.Key(), b.notice.Key()))
	})
	err := pg.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		for _, past := range s.notices {
			if past.queued {
				continue
			}
			if err := notify.Enqueue(ctx, tx, past.notice); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("seed: queueing the notifications: %w", err)
	}
	return nil
}

// readAfter is how old a notification is when its recipient has read it.
const readAfter = 36 * time.Hour

// dateNotices gives the delivered notifications, and the emails beside them, the
// time of what they tell about. The older ones have been read.
func (s *seeder) dateNotices(ctx context.Context) error {
	err := pg.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		batch := &pgx.Batch{}
		for _, past := range s.notices {
			var readAt *time.Time
			if s.now.Sub(past.at) > readAfter {
				at := past.at.Add(3 * time.Hour)
				readAt = &at
			}
			batch.Queue(`UPDATE notifications SET created_at = $3, read_at = $4 WHERE user_id = $1 AND dedupe_key = $2`,
				past.notice.UserID, past.notice.Key(), past.at, readAt)
			batch.Queue(`
				UPDATE email_messages
				SET created_at = $2, sent_at = CASE WHEN sent_at IS NOT NULL THEN $2::timestamptz + interval '1 second' END
				WHERE dedupe_key = $1`,
				"notify:"+past.notice.UserID.String()+":"+past.notice.Key(), past.at)
		}
		return tx.SendBatch(ctx, batch).Close()
	})
	if err != nil {
		return fmt.Errorf("seed: dating the notifications: %w", err)
	}
	return nil
}

// workerTimeout bounds the one pass of the worker the seed makes.
const workerTimeout = 45 * time.Second

// runWorker runs the application's own worker until no job is waiting and done
// reports that what the periodic tasks were to do has happened. It is the pass a
// freshly started `alder worker` makes: the notifications are delivered, and the
// sale whose payment is overdue gets its default review.
func (s *seeder) runWorker(ctx context.Context, done func(context.Context) (bool, error)) error {
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	runner := &jobs.Runner{
		Pool: s.deps.Pool, Registry: s.deps.Jobs, Logger: s.deps.Logger, PollInterval: 50 * time.Millisecond,
	}
	finished := make(chan error, 1)
	go func() { finished <- runner.Run(runCtx) }()

	deadline := time.NewTimer(workerTimeout)
	defer deadline.Stop()
	for {
		waiting, err := s.waitingJobs(ctx)
		if err == nil && waiting == 0 {
			var ready bool
			if ready, err = done(ctx); err == nil && ready {
				stop()
				if err := <-finished; err != nil {
					return fmt.Errorf("seed: the worker did not stop cleanly: %w", err)
				}
				return s.failedJobs(ctx)
			}
		}
		if err != nil {
			stop()
			return errors.Join(err, <-finished)
		}
		select {
		case <-time.After(25 * time.Millisecond):
		case err := <-finished:
			return fmt.Errorf("seed: the worker stopped early: %w", errors.Join(err, ctx.Err()))
		case <-deadline.C:
			stop()
			return errors.Join(fmt.Errorf("seed: the worker still had %d jobs after %s", waiting, workerTimeout), <-finished)
		}
	}
}

func (s *seeder) waitingJobs(ctx context.Context) (int, error) {
	var waiting int
	err := s.deps.Pool.QueryRow(ctx, `
		SELECT count(*) FROM jobs
		WHERE status = 'running' OR (status = 'queued' AND run_at <= clock_timestamp())`).Scan(&waiting)
	if err != nil {
		return 0, fmt.Errorf("seed: counting the waiting jobs: %w", err)
	}
	return waiting, nil
}

// failedJobs fails the seed when a job did: a demo that starts with a failure in
// its queue is not one to show.
func (s *seeder) failedJobs(ctx context.Context) error {
	rows, err := s.deps.Pool.Query(ctx, `
		SELECT kind || ': ' || coalesce(last_error, 'no error recorded') FROM jobs
		WHERE status IN ('failed', 'dead') ORDER BY id LIMIT 5`)
	if err != nil {
		return fmt.Errorf("seed: looking for failed jobs: %w", err)
	}
	failed, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("seed: looking for failed jobs: %w", err)
	}
	if len(failed) > 0 {
		return fmt.Errorf("seed: jobs failed: %q", failed)
	}
	return nil
}
