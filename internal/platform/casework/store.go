package casework

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const caseColumns = `id, case_number, type, status, priority, title, COALESCE(summary, ''), details,
	subject_user_id, auction_id, listing_id, settlement_id, opened_by_user_id, opened_by_kind, assigned_to,
	COALESCE(resolution_code, ''), COALESCE(resolution_reason, ''), resolved_by, resolved_at,
	COALESCE(dedupe_key, ''), created_at, updated_at`

const eventColumns = `id, case_id, actor_user_id, actor_kind, kind, COALESCE(body, ''), visible_to_parties,
	metadata, created_at`

// Timeline entries are stamped with clock_timestamp() rather than the default
// now(): several entries written in one transaction then keep their order.
const insertEvent = `
INSERT INTO case_events (case_id, actor_user_id, actor_kind, kind, body, visible_to_parties, metadata, created_at)`

// lockActive locks the case row and makes sure the case can still change.
func lockActive(ctx context.Context, tx pgx.Tx, caseID uuid.UUID) (Case, error) {
	rows, err := tx.Query(ctx, `SELECT `+caseColumns+` FROM cases WHERE id = $1 FOR UPDATE`, caseID)
	if err != nil {
		return Case{}, fmt.Errorf("casework: locking case %s: %w", caseID, err)
	}
	c, err := pgx.CollectExactlyOneRow(rows, scanCase)
	if errors.Is(err, pgx.ErrNoRows) {
		return Case{}, ErrNotFound
	}
	if err != nil {
		return Case{}, fmt.Errorf("casework: locking case %s: %w", caseID, err)
	}
	if c.Closed() {
		return Case{}, fmt.Errorf("%w: case %d is %s", ErrClosed, c.Number, c.Status)
	}
	return c, nil
}

// updateCase runs an UPDATE of one case and returns the row as it then is.
func updateCase(ctx context.Context, db DB, update string, args ...any) (Case, error) {
	rows, err := db.Query(ctx, update+` RETURNING `+caseColumns, args...)
	if err != nil {
		return Case{}, err
	}
	return pgx.CollectExactlyOneRow(rows, scanCase)
}

func logEvent(ctx context.Context, db DB, caseID uuid.UUID, actor *uuid.UUID, actorKind ActorKind,
	kind EventKind, body string, metadata map[string]any) error {
	encoded, err := encodeObject(metadata)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, insertEvent+` VALUES ($1, $2, $3, $4, $5, false, $6::jsonb, clock_timestamp())`,
		caseID, actor, string(actorKind), string(kind), nullIfEmpty(strings.TrimSpace(body)), encoded)
	return err
}

func scanCase(row pgx.CollectableRow) (Case, error) {
	var c Case
	err := row.Scan(&c.ID, &c.Number, &c.Type, &c.Status, &c.Priority, &c.Title, &c.Summary, &c.Details,
		&c.SubjectUserID, &c.AuctionID, &c.ListingID, &c.SettlementID, &c.OpenedByUserID, &c.OpenedByKind,
		&c.AssignedTo, &c.ResolutionCode, &c.ResolutionReason, &c.ResolvedBy, &c.ResolvedAt,
		&c.DedupeKey, &c.CreatedAt, &c.UpdatedAt)
	return c, err
}

func scanEvent(row pgx.CollectableRow) (Event, error) {
	var e Event
	err := row.Scan(&e.ID, &e.CaseID, &e.ActorUserID, &e.ActorKind, &e.Kind, &e.Body, &e.VisibleToParties,
		&e.Metadata, &e.CreatedAt)
	return e, err
}

// encodeObject marshals m as a JSON object; nil becomes {}.
func encodeObject(m map[string]any) (string, error) {
	if len(m) == 0 {
		return "{}", nil
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
