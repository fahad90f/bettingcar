package dualcontrol

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const columns = `id, action, target_type, target_id, payload, reason, requested_by, requested_at, status,
	decided_by, decided_at, COALESCE(decision_reason, ''), executed_at, expires_at`

// ExpireDue marks every pending request whose time has run out as expired and
// returns them, so the caller can tell the requesters. Run it periodically.
func (s *Service) ExpireDue(ctx context.Context, db DB) ([]Approval, error) {
	rows, err := db.Query(ctx, `
		UPDATE dual_approvals SET status = 'expired'
		WHERE status = 'pending' AND expires_at <= clock_timestamp()
		RETURNING `+columns)
	if err != nil {
		return nil, fmt.Errorf("dualcontrol: expiring requests: %w", err)
	}
	expired, err := pgx.CollectRows(rows, scanApproval)
	if err != nil {
		return nil, fmt.Errorf("dualcontrol: expiring requests: %w", err)
	}
	return expired, nil
}

// Get returns one approval, or ErrNotFound.
func (s *Service) Get(ctx context.Context, db DB, id uuid.UUID) (Approval, error) {
	rows, err := db.Query(ctx, `SELECT `+columns+` FROM dual_approvals WHERE id = $1`, id)
	if err != nil {
		return Approval{}, fmt.Errorf("dualcontrol: loading %s: %w", id, err)
	}
	approval, err := pgx.CollectExactlyOneRow(rows, scanApproval)
	if errors.Is(err, pgx.ErrNoRows) {
		return Approval{}, ErrNotFound
	}
	if err != nil {
		return Approval{}, fmt.Errorf("dualcontrol: loading %s: %w", id, err)
	}
	return approval, nil
}

// List returns approvals matching f, newest request first unless f.OldestFirst.
func (s *Service) List(ctx context.Context, db DB, f Filter) ([]Approval, error) {
	var (
		conditions []string
		args       []any
	)
	where := func(condition string, arg any) {
		args = append(args, arg)
		conditions = append(conditions, fmt.Sprintf(condition, len(args)))
	}
	if f.Status != "" {
		where("status = $%d", string(f.Status))
	}
	if f.Action != "" {
		where("action = $%d", string(f.Action))
	}
	if f.TargetID != nil {
		where("target_id = $%d", *f.TargetID)
	}
	if f.RequestedBy != nil {
		where("requested_by = $%d", *f.RequestedBy)
	}

	query := `SELECT ` + columns + ` FROM dual_approvals`
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	order := "DESC"
	if f.OldestFirst {
		order = "ASC"
	}
	limit := f.Limit
	switch {
	case limit <= 0:
		limit = DefaultListLimit
	case limit > MaxListLimit:
		limit = MaxListLimit
	}
	args = append(args, limit, max(f.Offset, 0))
	query += fmt.Sprintf(" ORDER BY requested_at %s, id %s LIMIT $%d OFFSET $%d", order, order, len(args)-1, len(args))

	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("dualcontrol: listing approvals: %w", err)
	}
	approvals, err := pgx.CollectRows(rows, scanApproval)
	if err != nil {
		return nil, fmt.Errorf("dualcontrol: listing approvals: %w", err)
	}
	return approvals, nil
}

func requireStaff(ctx context.Context, db DB, userID uuid.UUID) error {
	var staff bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_roles WHERE user_id = $1)`, userID).Scan(&staff)
	if err != nil {
		return fmt.Errorf("dualcontrol: checking staff roles: %w", err)
	}
	if !staff {
		return ErrNotStaff
	}
	return nil
}

func updateOne(ctx context.Context, db DB, sql string, args ...any) (Approval, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return Approval{}, err
	}
	return pgx.CollectExactlyOneRow(rows, scanApproval)
}

func scanApproval(row pgx.CollectableRow) (Approval, error) {
	return scanApprovalAnd(row)
}

// scanApprovalAnd scans the approval columns followed by any extra columns.
func scanApprovalAnd(row pgx.CollectableRow, extra ...any) (Approval, error) {
	var a Approval
	dest := append([]any{
		&a.ID, &a.Action, &a.TargetType, &a.TargetID, &a.Payload, &a.Reason, &a.RequestedBy, &a.RequestedAt,
		&a.Status, &a.DecidedBy, &a.DecidedAt, &a.DecisionReason, &a.ExecutedAt, &a.ExpiresAt,
	}, extra...)
	err := row.Scan(dest...)
	return a, err
}

// encodePayload marshals a request payload, which must be a JSON object. No
// payload at all, including a nil map, is stored as {}.
func encodePayload(payload any) (string, error) {
	if payload == nil {
		return "{}", nil
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	switch {
	case string(raw) == "null":
		return "{}", nil
	case raw[0] != '{':
		return "", errors.New("it must marshal to a JSON object")
	}
	return string(raw), nil
}
