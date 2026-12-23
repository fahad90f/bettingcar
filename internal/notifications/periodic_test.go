package notifications_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/notifications"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/mail"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// The domain's job handler and both periodic tasks are registered with the
// application's job registry, under the names the worker's logs show.
func TestJobsAreRegistered(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)

	kinds := h.Deps.Jobs.Kinds()
	found := false
	for _, kind := range kinds {
		found = found || kind == notify.JobKind
	}
	if !found {
		t.Errorf("no handler for %q among %v", notify.JobKind, kinds)
	}
	// The registry refuses a name that is taken, which is how a test can tell
	// that a periodic task is there without waiting a day for it.
	for _, task := range []string{"notifications.prune_read", "notifications.delivery_follow_up"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("periodic task %q is not registered", task)
				}
			}()
			h.Deps.Jobs.Periodic(task, time.Hour, func(context.Context) error { return nil })
		}()
	}
}

// The daily prune deletes notifications that were read and are older than the
// retention period of the policy, and nothing else.
func TestPruneReadNotifications(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user, other := h.VerifiedUser(t), h.VerifiedUser(t)
	const day = 24 * time.Hour
	// Twelve months are at most 366 days.
	past := 367 * day
	within := 330 * day

	insertNotification(t, h, user.ID, "read long ago", past, true)
	insertNotification(t, h, other.ID, "read long ago, somebody else's", past+30*day, true)
	insertNotification(t, h, user.ID, "read, still within the period", within, true)
	insertNotification(t, h, user.ID, "old but never read", past, false)
	insertNotification(t, h, user.ID, "new and unread", time.Hour, false)
	insertNotification(t, h, user.ID, "new and read", time.Hour, true)

	m := notifications.New(h.Deps)
	for range 2 { // the second run finds nothing left to do
		if err := m.PruneRead(context.Background()); err != nil {
			t.Fatalf("pruning: %v", err)
		}
	}

	var kept []string
	for _, n := range notificationsOf(t, h, user.ID) {
		kept = append(kept, n.Title)
	}
	want := "old but never read|read, still within the period|new and unread|new and read"
	if got := strings.Join(kept, "|"); got != want {
		t.Errorf("kept:\n  %s\nwant:\n  %s", got, want)
	}
	if got := len(notificationsOf(t, h, other.ID)); got != 0 {
		t.Errorf("%d of the other person's expired notifications were kept", got)
	}
}

// queuedEmail dispatches a notification without running the delivery, and returns
// the notification's owner and the id of its email.
func queuedEmail(t *testing.T, h *testkit.Harness, m *notifications.Module, key string) (testkit.User, uuid.UUID) {
	t.Helper()
	user := h.VerifiedUser(t)
	if err := m.Dispatch(context.Background(), decoded(t, outbidNotice(user.ID, key))); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	emails := emailsOf(t, h, user.ID)
	if len(emails) != 1 || emails[0].Status != mail.StatusQueued {
		t.Fatalf("after the dispatch the outbox has %+v", emails)
	}
	return user, emails[0].ID
}

// An email that is still "queued" with no job left to deliver it is recorded as
// failed, once it has had every chance. An email that is on its way is left alone.
func TestFollowUpMarksAbandonedEmailsFailed(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	m := notifications.New(h.Deps)
	ctx := context.Background()
	age := func(id uuid.UUID, by time.Duration) {
		t.Helper()
		exec(t, h, `UPDATE email_messages SET created_at = now() - make_interval(secs => $2::float8) WHERE id = $1`, id, by.Seconds())
	}
	bury := func(id uuid.UUID) {
		t.Helper()
		exec(t, h, `UPDATE jobs SET status = 'dead', finished_at = now() WHERE kind = $1 AND payload ->> 'message_id' = $2`,
			mail.JobDeliverEmail, id.String())
	}

	abandonedUser, abandoned := queuedEmail(t, h, m, "abandoned")
	age(abandoned, notifications.AbandonedAfter+time.Minute)
	bury(abandoned)

	_, jobless := queuedEmail(t, h, m, "its job was deleted")
	age(jobless, notifications.AbandonedAfter+time.Minute)
	exec(t, h, `DELETE FROM jobs WHERE kind = $1 AND payload ->> 'message_id' = $2`, mail.JobDeliverEmail, jobless.String())

	_, waiting := queuedEmail(t, h, m, "old, but its job is still due")
	age(waiting, notifications.AbandonedAfter+time.Minute)

	_, recent := queuedEmail(t, h, m, "its job died a moment ago")
	bury(recent)

	// An email of another kind is not this domain's to judge.
	var foreign uuid.UUID
	if err := h.Pool.QueryRow(ctx, `
		INSERT INTO email_messages (to_address, template, subject, body_text, created_at)
		VALUES ('someone@test.alder.example', 'email_verify', 'Confirm your email address', 'Hello', now() - interval '3 hours')
		RETURNING id`).Scan(&foreign); err != nil {
		t.Fatal(err)
	}

	if err := m.FollowUpDeliveries(ctx); err != nil {
		t.Fatalf("follow-up: %v", err)
	}
	status := func(id uuid.UUID) mail.EmailRecord {
		t.Helper()
		record, err := h.Deps.Mail.GetEmail(ctx, h.Pool, id)
		if err != nil {
			t.Fatal(err)
		}
		return record
	}
	for name, id := range map[string]uuid.UUID{"with a dead job": abandoned, "without a job": jobless} {
		if got := status(id); got.Status != mail.StatusFailed || !strings.Contains(got.Error, "abandoned") || got.SentAt != nil {
			t.Errorf("an old queued email %s is %q (%q), want failed", name, got.Status, got.Error)
		}
	}
	for name, id := range map[string]uuid.UUID{"whose job is due": waiting, "that is recent": recent, "of another kind": foreign} {
		if got := status(id); got.Status != mail.StatusQueued {
			t.Errorf("a queued email %s became %q", name, got.Status)
		}
	}
	// The notification the abandoned email belonged to says so too.
	if stored := notificationsOf(t, h, abandonedUser.ID); len(stored) != 1 || stored[0].emailState() != notifications.ChannelFailed {
		t.Errorf("the notification of the abandoned email: %+v", stored)
	}
}

// An email that failed for good is written on its notification, and only then:
// while delivery is still being retried nothing is final.
func TestFollowUpRecordsEmailsThatFailedForGood(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t, testkit.WithConfig(func(cfg *config.Config) { cfg.MailDriver = config.MailNone }))
	m := notifications.New(h.Deps)
	ctx := context.Background()
	user, bystander := h.VerifiedUser(t), h.VerifiedUser(t)

	enqueue(t, h, outbidNotice(user.ID, "k"))
	enqueue(t, h, outbidNotice(bystander.ID, "k"))
	h.RunJobs(t)
	email := emailsOf(t, h, user.ID)[0]
	if email.Status != mail.StatusFailed {
		t.Fatalf("without a sender the email is %q", email.Status)
	}

	// The delivery job waits for its next attempt: the failure is not final yet.
	if err := m.FollowUpDeliveries(ctx); err != nil {
		t.Fatal(err)
	}
	if got := notificationsOf(t, h, user.ID)[0].emailState(); got != "queued" {
		t.Errorf("while delivery is being retried the notification says %q", got)
	}

	// The job has used up its attempts.
	exec(t, h, `UPDATE jobs SET status = 'dead', finished_at = now() WHERE kind = $1 AND payload ->> 'message_id' = $2`,
		mail.JobDeliverEmail, email.ID.String())
	for range 2 {
		if err := m.FollowUpDeliveries(ctx); err != nil {
			t.Fatal(err)
		}
	}
	stored := notificationsOf(t, h, user.ID)[0]
	if stored.emailState() != notifications.ChannelFailed {
		t.Errorf("the notification says %q about an email that failed for good", stored.emailState())
	}
	if id, _ := stored.Data["email"].(map[string]any)["message_id"].(string); id != email.ID.String() {
		t.Errorf("the notification points at email %q, want %s", id, email.ID)
	}
	// It is still in the inbox, unread, and the outbox never says "sent".
	if stored.ReadAt != nil || stored.Title == "" {
		t.Errorf("the notification changed: %+v", stored)
	}
	if got := emailsOf(t, h, user.ID)[0]; got.Status != mail.StatusFailed || got.SentAt != nil {
		t.Errorf("the email is %q, sent_at %v", got.Status, got.SentAt)
	}
	// Somebody else's notification, whose delivery is still being retried, is not touched.
	if got := notificationsOf(t, h, bystander.ID)[0].emailState(); got != "queued" {
		t.Errorf("another person's notification says %q", got)
	}
}
