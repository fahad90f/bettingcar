package mail

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Job kinds for delivering queued messages, with their payloads. The code that
// queues a message enqueues the job in the same transaction; the worker's
// handler calls DeliverEmail or DeliverSMS.
const (
	JobDeliverEmail = "mail.deliver_email"
	JobDeliverSMS   = "mail.deliver_sms"
)

// DeliverEmailJob is the payload of a JobDeliverEmail job.
type DeliverEmailJob struct {
	MessageID uuid.UUID `json:"message_id"`
}

// DeliverSMSJob is the payload of a JobDeliverSMS job.
type DeliverSMSJob struct {
	MessageID uuid.UUID `json:"message_id"`
}

// Status is the delivery state of an outbox row.
type Status string

const (
	// StatusQueued: stored, not yet attempted.
	StatusQueued Status = "queued"
	// StatusSent: a provider accepted the message.
	StatusSent Status = "sent"
	// StatusCaptured: the capture driver kept the message; it went nowhere.
	StatusCaptured Status = "captured"
	// StatusFailed: the last attempt failed; the row says why. For email this
	// also covers a missing provider.
	StatusFailed Status = "failed"
	// StatusSuppressed (email only): deliberately not sent.
	StatusSuppressed Status = "suppressed"
	// StatusUnavailable (SMS only): no SMS provider is configured.
	StatusUnavailable Status = "unavailable"
)

const (
	// sendTimeout caps one attempt by a driver. The message's row is held locked
	// in an open transaction meanwhile, and the database ends transactions that
	// sit idle for a minute: past that the outcome could no longer be recorded.
	sendTimeout = 45 * time.Second
	// recordTimeout bounds writing a delivery outcome after the send returned.
	recordTimeout  = 10 * time.Second
	maxErrorLength = 1000
)

// DB is the part of pgx that a pool and a transaction share.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// TxBeginner starts a transaction; *pgxpool.Pool is the usual implementation.
type TxBeginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Outbox stores outgoing email and SMS in email_messages and sms_messages and
// delivers them through the configured drivers. It is safe for concurrent use.
type Outbox struct {
	email Sender
	sms   SMSSender
}

// NewOutbox returns an outbox that delivers through the given drivers. A nil
// driver means the channel has no provider.
func NewOutbox(email Sender, sms SMSSender) *Outbox {
	if email == nil {
		email = None{}
	}
	if sms == nil {
		sms = SMSNone{}
	}
	return &Outbox{email: email, sms: sms}
}

// QueueEmail stores m as a queued message and returns its id. Use the caller's
// transaction, so the message exists only if the change that caused it commits.
// When m.DedupeKey matches a stored message nothing is inserted and that
// message's id is returned.
func (o *Outbox) QueueEmail(ctx context.Context, db DB, m Message) (uuid.UUID, error) {
	to, err := m.validate()
	if err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	err = db.QueryRow(ctx, `
		INSERT INTO email_messages (user_id, to_address, template, subject, body_text, body_html, dedupe_key)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (dedupe_key) DO NOTHING
		RETURNING id`,
		m.UserID, to.Address, m.Template, m.Subject, m.Text, nullIfEmpty(m.HTML), nullIfEmpty(m.DedupeKey)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) && m.DedupeKey != "" {
		err = db.QueryRow(ctx, `SELECT id FROM email_messages WHERE dedupe_key = $1`, m.DedupeKey).Scan(&id)
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("mail: queueing email: %w", err)
	}
	return id, nil
}

// QueueSMS stores m as a queued message and returns its id. Use the caller's
// transaction.
func (o *Outbox) QueueSMS(ctx context.Context, db DB, m SMS) (uuid.UUID, error) {
	if err := m.validate(); err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	err := db.QueryRow(ctx, `
		INSERT INTO sms_messages (user_id, to_phone, template, body) VALUES ($1, $2, $3, $4) RETURNING id`,
		m.UserID, m.To, m.Template, m.Body).Scan(&id)
	if err != nil {
		return uuid.Nil, fmt.Errorf("mail: queueing SMS: %w", err)
	}
	return id, nil
}

// DeliverEmail sends the stored message through the email driver and records
// the outcome: "sent" with the provider's id, "captured", or "failed" with the
// error. It returns nil when the message is delivered or captured, and also
// when it already was (or is suppressed), so a repeated job does nothing. A
// failed attempt returns the driver's error, wrapped; calling again retries.
//
// The row stays locked while the driver works, so concurrent calls for the same
// message never send it twice. A driver gets 45 seconds per attempt.
func (o *Outbox) DeliverEmail(ctx context.Context, db TxBeginner, id uuid.UUID) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("mail: delivering email %s: %w", id, err)
	}
	defer rollback(ctx, tx)

	var m Message
	var status Status
	err = tx.QueryRow(ctx, `
		SELECT user_id, to_address, template, subject, body_text, COALESCE(body_html, ''), status
		FROM email_messages WHERE id = $1 FOR UPDATE`, id).
		Scan(&m.UserID, &m.To, &m.Template, &m.Subject, &m.Text, &m.HTML, &status)
	if err != nil {
		return fmt.Errorf("mail: delivering email %s: %w", id, notFound(err))
	}
	if status != StatusQueued && status != StatusFailed {
		return nil
	}

	sendCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	providerID, sendErr := o.email.Send(sendCtx, m)
	cancel()
	// email_messages has no status of its own for a missing provider.
	status = outcome(o.email, sendErr, StatusFailed)

	err = settle(ctx, tx, `
		UPDATE email_messages
		SET status = $2, driver = $3, provider_message_id = $4, error = $5, attempts = attempts + 1,
		    sent_at = CASE WHEN $2 = 'sent' THEN now() ELSE sent_at END
		WHERE id = $1`,
		id, string(status), o.email.Name(), nullIfEmpty(providerID), errorText(sendErr))
	if err != nil {
		return fmt.Errorf("mail: recording the delivery of email %s: %w", id, err)
	}
	if sendErr != nil {
		return fmt.Errorf("mail: email %s was not delivered: %w", id, sendErr)
	}
	return nil
}

// DeliverSMS sends the stored message through the SMS driver and records the
// outcome: "sent", "captured", "unavailable" when no provider is configured, or
// "failed" with the error. Its return value and locking follow DeliverEmail.
func (o *Outbox) DeliverSMS(ctx context.Context, db TxBeginner, id uuid.UUID) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("mail: delivering SMS %s: %w", id, err)
	}
	defer rollback(ctx, tx)

	var m SMS
	var status Status
	err = tx.QueryRow(ctx, `
		SELECT user_id, to_phone, template, body, status FROM sms_messages WHERE id = $1 FOR UPDATE`, id).
		Scan(&m.UserID, &m.To, &m.Template, &m.Body, &status)
	if err != nil {
		return fmt.Errorf("mail: delivering SMS %s: %w", id, notFound(err))
	}
	if status == StatusSent || status == StatusCaptured {
		return nil
	}

	sendCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	_, sendErr := o.sms.Send(sendCtx, m)
	cancel()
	status = outcome(o.sms, sendErr, StatusUnavailable)

	err = settle(ctx, tx, `
		UPDATE sms_messages
		SET status = $2, driver = $3, error = $4,
		    sent_at = CASE WHEN $2 = 'sent' THEN now() ELSE sent_at END
		WHERE id = $1`,
		id, string(status), o.sms.Name(), errorText(sendErr))
	if err != nil {
		return fmt.Errorf("mail: recording the delivery of SMS %s: %w", id, err)
	}
	if sendErr != nil {
		return fmt.Errorf("mail: SMS %s was not delivered: %w", id, sendErr)
	}
	return nil
}

// settle records a delivery outcome and commits. It deliberately ignores the
// cancellation of ctx: if the deadline passed while the driver was sending, an
// accepted message must still be recorded, or the retry would send it again.
func settle(ctx context.Context, tx pgx.Tx, sql string, args ...any) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func rollback(ctx context.Context, tx pgx.Tx) {
	// A no-op after a successful commit.
	_ = tx.Rollback(context.WithoutCancel(ctx))
}

// outcome maps the result of a send to the status the outbox records. Success is
// claimed only for a nil error, and "sent" only for a driver that delivers.
func outcome(driver any, sendErr error, whenUnavailable Status) Status {
	local, isLocal := driver.(LocalOnly)
	switch {
	case errors.Is(sendErr, ErrUnavailable):
		return whenUnavailable
	case sendErr != nil:
		return StatusFailed
	case isLocal && local.LocalOnly():
		return StatusCaptured
	}
	return StatusSent
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// errorText renders a delivery error for the outbox: bounded, and free of the
// bytes PostgreSQL text cannot hold. It returns nil for no error.
func errorText(err error) *string {
	if err == nil {
		return nil
	}
	text := strings.ToValidUTF8(strings.ReplaceAll(err.Error(), "\x00", ""), "?")
	if len(text) > maxErrorLength {
		text = strings.ToValidUTF8(text[:maxErrorLength], "") + "…"
	}
	return &text
}

func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
