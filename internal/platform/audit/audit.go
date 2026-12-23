package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ActorKind says what kind of party performed an action.
type ActorKind string

const (
	// ActorUser is a buyer or seller acting on their own account.
	ActorUser ActorKind = "user"
	// ActorStaff is a member of staff using their staff permissions.
	ActorStaff ActorKind = "staff"
	// ActorSystem is the platform itself: a worker, a scheduled task, a migration.
	ActorSystem ActorKind = "system"
	// ActorProvider is an external provider reporting an event, such as a payment
	// webhook.
	ActorProvider ActorKind = "provider"
)

// List limits.
const (
	DefaultLimit = 50
	MaxLimit     = 200
)

var (
	// ErrInvalidEntry is returned for an entry that lacks an action, a target or
	// a valid actor kind, or a staff entry that names nobody.
	ErrInvalidEntry = errors.New("audit: invalid entry")
	// ErrReasonRequired is returned for a staff entry without a reason; see
	// RequiresReason.
	ErrReasonRequired = errors.New("audit: a reason is required")
)

// DB is the part of pgx that a pool and a transaction share. Record should be
// given the transaction that performs the audited change.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Entry describes one action to record.
type Entry struct {
	// ActorUserID is the account that acted. It is nil for system and provider
	// actors and for visitors who are not signed in; staff entries require it.
	ActorUserID *uuid.UUID
	ActorKind   ActorKind
	// ActorRoles are the staff roles held at the time, for staff actors.
	ActorRoles []string
	// Action is what happened, for example ActionListingRejected.
	Action string
	// TargetType and TargetID identify the record acted upon.
	TargetType string
	TargetID   string
	// Reason is the actor's stated reason. Staff entries need one unless the
	// action is read-only (see RequiresReason).
	Reason string
	// Metadata holds further facts about the action. It is passed through Redact
	// before being stored.
	Metadata map[string]any
	// RequestID links the entry to the request's log lines.
	RequestID string
	// IP is the client address; the zero value stores none.
	IP netip.Addr
}

// LogEntry is one stored audit_log row.
type LogEntry struct {
	ID          int64
	OccurredAt  time.Time
	ActorUserID *uuid.UUID
	ActorKind   ActorKind
	ActorRoles  []string
	Action      string
	TargetType  string
	TargetID    string
	Reason      string
	// Metadata is the stored (already redacted) JSON object.
	Metadata  json.RawMessage
	RequestID string
	IP        netip.Addr
}

// Filter narrows List. Zero-valued fields do not filter.
type Filter struct {
	TargetType  string
	TargetID    string
	ActorUserID *uuid.UUID
	Action      string
	// Before pages backwards: only entries with an ID below it are returned. Pass
	// the ID of the last entry of the previous page.
	Before int64
	// Limit caps the page size; DefaultLimit when zero, at most MaxLimit.
	Limit int
}

// readOnlyVerbs end the names of actions that changed nothing.
var readOnlyVerbs = map[string]bool{
	"accessed": true, "viewed": true, "downloaded": true,
	"exported": true, "searched": true, "listed": true,
}

// RequiresReason reports whether an entry by this kind of actor for this action
// must carry a reason. Every staff action does, except read-only ones, which are
// recognised by the last word of their name (accessed, viewed, downloaded,
// exported, searched, listed).
func RequiresReason(kind ActorKind, action string) bool {
	if kind != ActorStaff {
		return false
	}
	verb := action[strings.LastIndexAny(action, "._")+1:]
	return !readOnlyVerbs[verb]
}

const recordSQL = `
INSERT INTO audit_log
  (actor_user_id, actor_kind, actor_roles, action, target_type, target_id, reason, metadata, request_id, ip)
VALUES ($1, $2, $3::text[], $4, $5, $6, $7, $8::jsonb, $9, $10::inet)`

// Record appends an entry using db, which should be the transaction of the
// change being audited so that both commit or neither does. The entry time is
// the database clock.
//
// It returns ErrInvalidEntry or ErrReasonRequired, before touching the database,
// when the entry is unacceptable; the caller's transaction stays usable.
func Record(ctx context.Context, db DB, e Entry) error {
	reason := strings.TrimSpace(e.Reason)
	if err := e.validate(reason); err != nil {
		return err
	}
	metadata, err := json.Marshal(Redact(e.Metadata))
	if err != nil {
		return fmt.Errorf("audit: encoding metadata for %s: %w", e.Action, err)
	}
	roles := e.ActorRoles
	if roles == nil {
		roles = []string{}
	}
	var ip *string
	if e.IP.IsValid() {
		// Store 203.0.113.7 rather than ::ffff:203.0.113.7, and drop the zone,
		// which means nothing to the database and which inet rejects.
		addr := e.IP.Unmap().WithZone("").String()
		ip = &addr
	}

	_, err = db.Exec(ctx, recordSQL,
		e.ActorUserID, string(e.ActorKind), roles, e.Action, e.TargetType, e.TargetID,
		nullIfEmpty(reason), string(metadata), nullIfEmpty(e.RequestID), ip)
	if err != nil {
		return fmt.Errorf("audit: recording %s: %w", e.Action, err)
	}
	return nil
}

func (e Entry) validate(reason string) error {
	switch e.ActorKind {
	case ActorUser, ActorStaff, ActorSystem, ActorProvider:
	default:
		return fmt.Errorf("%w: unknown actor kind %q", ErrInvalidEntry, e.ActorKind)
	}
	if e.Action == "" || e.TargetType == "" || e.TargetID == "" {
		return fmt.Errorf("%w: action, target type and target id are all required", ErrInvalidEntry)
	}
	if e.ActorKind == ActorStaff && e.ActorUserID == nil {
		return fmt.Errorf("%w: a staff entry must name the member of staff", ErrInvalidEntry)
	}
	if reason == "" && RequiresReason(e.ActorKind, e.Action) {
		return fmt.Errorf("%w for staff action %s", ErrReasonRequired, e.Action)
	}
	return nil
}

const listColumns = `
SELECT id, occurred_at, actor_user_id, actor_kind, actor_roles, action, target_type, target_id,
       COALESCE(reason, ''), metadata, COALESCE(request_id, ''), COALESCE(host(ip), '')
FROM audit_log`

// List returns entries newest first. Paging by entry ID is exact, and stable
// while new entries are being written.
func List(ctx context.Context, db DB, f Filter) ([]LogEntry, error) {
	var (
		conditions []string
		args       []any
	)
	where := func(condition string, arg any) {
		args = append(args, arg)
		conditions = append(conditions, fmt.Sprintf(condition, len(args)))
	}
	if f.TargetType != "" {
		where("target_type = $%d", f.TargetType)
	}
	if f.TargetID != "" {
		where("target_id = $%d", f.TargetID)
	}
	if f.ActorUserID != nil {
		where("actor_user_id = $%d", *f.ActorUserID)
	}
	if f.Action != "" {
		where("action = $%d", f.Action)
	}
	if f.Before > 0 {
		where("id < $%d", f.Before)
	}

	query := listColumns
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	args = append(args, pageSize(f.Limit))
	query += fmt.Sprintf(" ORDER BY id DESC LIMIT $%d", len(args))

	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("audit: listing entries: %w", err)
	}
	entries, err := pgx.CollectRows(rows, scanLogEntry)
	if err != nil {
		return nil, fmt.Errorf("audit: listing entries: %w", err)
	}
	return entries, nil
}

func scanLogEntry(row pgx.CollectableRow) (LogEntry, error) {
	var (
		e    LogEntry
		kind string
		ip   string
	)
	err := row.Scan(&e.ID, &e.OccurredAt, &e.ActorUserID, &kind, &e.ActorRoles, &e.Action,
		&e.TargetType, &e.TargetID, &e.Reason, &e.Metadata, &e.RequestID, &ip)
	if err != nil {
		return LogEntry{}, err
	}
	e.ActorKind = ActorKind(kind)
	if ip != "" {
		if e.IP, err = netip.ParseAddr(ip); err != nil {
			return LogEntry{}, fmt.Errorf("stored address %q: %w", ip, err)
		}
	}
	return e, nil
}

func pageSize(limit int) int {
	switch {
	case limit <= 0:
		return DefaultLimit
	case limit > MaxLimit:
		return MaxLimit
	}
	return limit
}

func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
