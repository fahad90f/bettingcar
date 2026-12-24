package app

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/mail"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// Periodic tasks that belong to the platform rather than to a domain.
const (
	taskExpireApprovals  = "dualcontrol.expire_due"
	expireApprovalsEvery = time.Minute

	taskPruneJobs  = "jobs.prune"
	pruneJobsEvery = time.Hour
	// finishedJobRetention is how long a finished job, and with it its dedupe key,
	// is kept. Anything that must not repeat after that needs a durable key of its
	// own, as notifications have.
	finishedJobRetention = 30 * 24 * time.Hour
)

// registerPlatformJobs adds the jobs every domain relies on but none owns: the
// delivery of queued email and SMS, the expiry of approval requests nobody
// decided, and the pruning of finished jobs.
func registerPlatformJobs(deps platform.Deps) {
	deps.Jobs.Register(mail.JobDeliverEmail, func(ctx context.Context, job jobs.Job) error {
		var payload mail.DeliverEmailJob
		if err := job.Decode(&payload); err != nil {
			return err
		}
		return deliveryOutcome(deps.Mail.DeliverEmail(ctx, deps.Pool, payload.MessageID))
	})
	deps.Jobs.Register(mail.JobDeliverSMS, func(ctx context.Context, job jobs.Job) error {
		var payload mail.DeliverSMSJob
		if err := job.Decode(&payload); err != nil {
			return err
		}
		return deliveryOutcome(deps.Mail.DeliverSMS(ctx, deps.Pool, payload.MessageID))
	})
	deps.Jobs.Periodic(taskExpireApprovals, expireApprovalsEvery, expireApprovals(deps))
	deps.Jobs.Periodic(taskPruneJobs, pruneJobsEvery, func(ctx context.Context) error {
		_, err := jobs.Prune(ctx, deps.Pool, finishedJobRetention)
		return err
	})
}

// deliveryOutcome stops the retries of a delivery that can never succeed: the
// message is gone, or it is invalid, or the provider refused it for good.
func deliveryOutcome(err error) error {
	if errors.Is(err, mail.ErrNotFound) || mail.IsPermanent(err) {
		return jobs.Permanent(err)
	}
	return err
}

// expireApprovals closes the approval requests whose time ran out and records
// each in the audit log, in one transaction.
func expireApprovals(deps platform.Deps) func(context.Context) error {
	return func(ctx context.Context) error {
		return pg.InTx(ctx, deps.Pool, func(tx pgx.Tx) error {
			expired, err := deps.Approvals.ExpireDue(ctx, tx)
			if err != nil {
				return err
			}
			for _, approval := range expired {
				err := audit.Record(ctx, tx, audit.Entry{
					ActorKind:  audit.ActorSystem,
					Action:     audit.ActionApprovalExpired,
					TargetType: audit.TargetApproval,
					TargetID:   approval.ID.String(),
					Metadata: map[string]any{
						"action":       string(approval.Action),
						"target_type":  approval.TargetType,
						"target_id":    approval.TargetID.String(),
						"requested_by": approval.RequestedBy.String(),
					},
				})
				if err != nil {
					return err
				}
			}
			return nil
		})
	}
}
