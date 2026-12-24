package mail

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Limits for the List functions.
const (
	DefaultListLimit = 50
	MaxListLimit     = 200
)

// EmailRecord is one row of email_messages.
type EmailRecord struct {
	ID       uuid.UUID
	UserID   *uuid.UUID
	To       string
	Template string
	Subject  string
	Text     string
	HTML     string
	Status   Status
	// Driver is the driver of the last delivery attempt.
	Driver            string
	ProviderMessageID string
	// Error is why the last attempt failed.
	Error     string
	Attempts  int
	DedupeKey string
	CreatedAt time.Time
	// SentAt is set only when a provider accepted the message.
	SentAt *time.Time
}

// SMSRecord is one row of sms_messages.
type SMSRecord struct {
	ID        uuid.UUID
	UserID    *uuid.UUID
	To        string
	Template  string
	Body      string
	Status    Status
	Driver    string
	Error     string
	CreatedAt time.Time
	SentAt    *time.Time
}

// EmailFilter narrows ListEmails. Zero-valued fields do not filter.
type EmailFilter struct {
	To       string
	UserID   *uuid.UUID
	Status   Status
	Template string
	// Limit defaults to DefaultListLimit and is capped at MaxListLimit.
	Limit  int
	Offset int
}

// SMSFilter narrows ListSMS. Zero-valued fields do not filter.
type SMSFilter struct {
	To       string
	UserID   *uuid.UUID
	Status   Status
	Template string
	Limit    int
	Offset   int
}

const emailColumns = `
SELECT id, user_id, to_address, template, subject, body_text, COALESCE(body_html, ''), status,
       COALESCE(driver, ''), COALESCE(provider_message_id, ''), COALESCE(error, ''), attempts,
       COALESCE(dedupe_key, ''), created_at, sent_at
FROM email_messages`

const smsColumns = `
SELECT id, user_id, to_phone, template, body, status, COALESCE(driver, ''), COALESCE(error, ''),
       created_at, sent_at
FROM sms_messages`

// GetEmail returns one stored email, or ErrNotFound.
func (o *Outbox) GetEmail(ctx context.Context, db DB, id uuid.UUID) (EmailRecord, error) {
	rows, err := db.Query(ctx, emailColumns+` WHERE id = $1`, id)
	if err != nil {
		return EmailRecord{}, fmt.Errorf("mail: loading email %s: %w", id, err)
	}
	record, err := pgx.CollectExactlyOneRow(rows, scanEmail)
	if err != nil {
		return EmailRecord{}, fmt.Errorf("mail: loading email %s: %w", id, notFound(err))
	}
	return record, nil
}

// ListEmails returns stored emails, newest first.
func (o *Outbox) ListEmails(ctx context.Context, db DB, f EmailFilter) ([]EmailRecord, error) {
	q := newListQuery(emailColumns)
	q.where("to_address = $%d", f.To != "", f.To)
	q.where("user_id = $%d", f.UserID != nil, f.UserID)
	q.where("status = $%d", f.Status != "", string(f.Status))
	q.where("template = $%d", f.Template != "", f.Template)
	rows, err := db.Query(ctx, q.page(f.Limit, f.Offset), q.args...)
	if err != nil {
		return nil, fmt.Errorf("mail: listing emails: %w", err)
	}
	records, err := pgx.CollectRows(rows, scanEmail)
	if err != nil {
		return nil, fmt.Errorf("mail: listing emails: %w", err)
	}
	return records, nil
}

// GetSMS returns one stored SMS, or ErrNotFound.
func (o *Outbox) GetSMS(ctx context.Context, db DB, id uuid.UUID) (SMSRecord, error) {
	rows, err := db.Query(ctx, smsColumns+` WHERE id = $1`, id)
	if err != nil {
		return SMSRecord{}, fmt.Errorf("mail: loading SMS %s: %w", id, err)
	}
	record, err := pgx.CollectExactlyOneRow(rows, scanSMS)
	if err != nil {
		return SMSRecord{}, fmt.Errorf("mail: loading SMS %s: %w", id, notFound(err))
	}
	return record, nil
}

// ListSMS returns stored SMS, newest first.
func (o *Outbox) ListSMS(ctx context.Context, db DB, f SMSFilter) ([]SMSRecord, error) {
	q := newListQuery(smsColumns)
	q.where("to_phone = $%d", f.To != "", f.To)
	q.where("user_id = $%d", f.UserID != nil, f.UserID)
	q.where("status = $%d", f.Status != "", string(f.Status))
	q.where("template = $%d", f.Template != "", f.Template)
	rows, err := db.Query(ctx, q.page(f.Limit, f.Offset), q.args...)
	if err != nil {
		return nil, fmt.Errorf("mail: listing SMS: %w", err)
	}
	records, err := pgx.CollectRows(rows, scanSMS)
	if err != nil {
		return nil, fmt.Errorf("mail: listing SMS: %w", err)
	}
	return records, nil
}

func scanEmail(row pgx.CollectableRow) (EmailRecord, error) {
	var r EmailRecord
	err := row.Scan(&r.ID, &r.UserID, &r.To, &r.Template, &r.Subject, &r.Text, &r.HTML, &r.Status,
		&r.Driver, &r.ProviderMessageID, &r.Error, &r.Attempts, &r.DedupeKey, &r.CreatedAt, &r.SentAt)
	return r, err
}

func scanSMS(row pgx.CollectableRow) (SMSRecord, error) {
	var r SMSRecord
	err := row.Scan(&r.ID, &r.UserID, &r.To, &r.Template, &r.Body, &r.Status, &r.Driver, &r.Error,
		&r.CreatedAt, &r.SentAt)
	return r, err
}

// listQuery assembles a filtered, paged SELECT. Conditions are fixed strings;
// only their values come from the caller.
type listQuery struct {
	sql        string
	conditions []string
	args       []any
}

func newListQuery(columns string) *listQuery { return &listQuery{sql: columns} }

func (q *listQuery) where(condition string, active bool, arg any) {
	if !active {
		return
	}
	q.args = append(q.args, arg)
	q.conditions = append(q.conditions, fmt.Sprintf(condition, len(q.args)))
}

func (q *listQuery) page(limit, offset int) string {
	switch {
	case limit <= 0:
		limit = DefaultListLimit
	case limit > MaxListLimit:
		limit = MaxListLimit
	}
	sql := q.sql
	if len(q.conditions) > 0 {
		sql += " WHERE " + strings.Join(q.conditions, " AND ")
	}
	q.args = append(q.args, limit, max(offset, 0))
	return sql + fmt.Sprintf(" ORDER BY created_at DESC, id DESC LIMIT $%d OFFSET $%d", len(q.args)-1, len(q.args))
}
