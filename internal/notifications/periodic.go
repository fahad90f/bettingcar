package notifications

import (
	"context"
	"fmt"

	"github.com/fahad90f/bettingcar/internal/notifications/store"
)

const (
	// retentionMonths is how long a notification is kept once it has been read:
	// "notifications 12 months" in docs/policies/data-retention.md.
	retentionMonths = 12
	// pruneBatch bounds one DELETE, so that the daily prune never holds a long
	// lock on the table people's inboxes are read from.
	pruneBatch = 5000

	// abandonedAfterMinutes is how long a notification email may sit "queued"
	// without a delivery job before it is recorded as failed. A delivery job uses
	// up all its attempts in well under half an hour.
	abandonedAfterMinutes = 60
	// followUpWindowDays bounds how far back the follow-up looks. It runs every
	// few minutes, so anything older has been followed up already, short of the
	// workers being down for days.
	followUpWindowDays = 3
)

// pruneRead deletes read notifications that are older than the retention period.
func (m *Module) pruneRead(ctx context.Context) error {
	queries := store.New(m.deps.Pool)
	var deleted int64
	for {
		n, err := queries.PruneReadNotifications(ctx, store.PruneReadNotificationsParams{
			RetentionMonths: retentionMonths, BatchSize: pruneBatch,
		})
		if err != nil {
			return fmt.Errorf("notifications: pruning read notifications: %w", err)
		}
		deleted += n
		if n < pruneBatch {
			break
		}
	}
	if deleted > 0 {
		m.deps.Logger.Info("read notifications past their retention period were deleted", "count", deleted)
	}
	return nil
}

// followUpDeliveries keeps the record of notification emails truthful once
// delivery has stopped trying.
//
// The outbox already records every attempt: an email is "sent" only when a
// provider accepted it and "failed", with the reason, otherwise. Two things are
// left to this task. An email that is still "queued" although no job is left to
// deliver it would look as if it were on its way for ever, so it is marked failed.
// And an email that has failed for good is written on the notification it belongs
// to, so that the inbox record itself says the email copy never arrived.
func (m *Module) followUpDeliveries(ctx context.Context) error {
	queries := store.New(m.deps.Pool)
	abandoned, err := queries.FailAbandonedNotificationEmails(ctx, store.FailAbandonedNotificationEmailsParams{
		GraceMinutes: abandonedAfterMinutes, WindowDays: followUpWindowDays,
	})
	if err != nil {
		return fmt.Errorf("notifications: marking abandoned emails: %w", err)
	}
	failed, err := queries.RecordFailedNotificationEmails(ctx, followUpWindowDays)
	if err != nil {
		return fmt.Errorf("notifications: recording failed emails: %w", err)
	}
	if abandoned > 0 || failed > 0 {
		m.deps.Logger.Warn("notification emails were not delivered", "abandoned", abandoned, "failed_for_good", failed)
	}
	return nil
}
