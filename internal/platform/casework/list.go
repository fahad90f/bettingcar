package casework

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// List returns one page of the cases matching f and the total number of matches.
func (s *Service) List(ctx context.Context, db DB, f Filter) (cases []Case, total int, err error) {
	where, args := f.conditions()

	if err := db.QueryRow(ctx, `SELECT count(*) FROM cases`+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("casework: counting cases: %w", err)
	}
	if total == 0 {
		return nil, 0, nil
	}

	// The queue shows what needs attention first: by priority, then by age.
	order := ` ORDER BY array_position(ARRAY['urgent','high','normal','low'], priority), created_at, case_number`
	if f.Sort == SortNewest {
		order = ` ORDER BY created_at DESC, case_number DESC`
	}
	size := f.PageSize
	switch {
	case size <= 0:
		size = DefaultPageSize
	case size > MaxPageSize:
		size = MaxPageSize
	}
	args = append(args, size, (max(f.Page, 1)-1)*size)
	page := fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)-1, len(args))

	rows, err := db.Query(ctx, `SELECT `+caseColumns+` FROM cases`+where+order+page, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("casework: listing cases: %w", err)
	}
	if cases, err = pgx.CollectRows(rows, scanCase); err != nil {
		return nil, 0, fmt.Errorf("casework: listing cases: %w", err)
	}
	return cases, total, nil
}

// conditions renders the filter as a WHERE clause (or nothing) with its
// arguments. Conditions are fixed strings; only values come from the caller.
func (f Filter) conditions() (string, []any) {
	var (
		conditions []string
		args       []any
	)
	where := func(condition string, arg any) {
		args = append(args, arg)
		conditions = append(conditions, fmt.Sprintf(condition, len(args)))
	}
	if f.Type != "" {
		where("type = $%d", string(f.Type))
	}
	if len(f.Statuses) > 0 {
		statuses := make([]string, len(f.Statuses))
		for i, status := range f.Statuses {
			statuses[i] = string(status)
		}
		where("status = ANY($%d::text[])", statuses)
	}
	if f.AssignedTo != nil {
		where("assigned_to = $%d", *f.AssignedTo)
	}
	if f.Unassigned {
		conditions = append(conditions, "assigned_to IS NULL")
	}
	if f.SubjectUserID != nil {
		where("subject_user_id = $%d", *f.SubjectUserID)
	}
	if f.AuctionID != nil {
		where("auction_id = $%d", *f.AuctionID)
	}
	if f.ListingID != nil {
		where("listing_id = $%d", *f.ListingID)
	}
	if f.SettlementID != nil {
		where("settlement_id = $%d", *f.SettlementID)
	}
	if len(conditions) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conditions, " AND "), args
}

// CountsByType summarises the active cases of every type for the overview.
// Types without active cases are present with zero counts.
func (s *Service) CountsByType(ctx context.Context, db DB) (map[Type]Counts, error) {
	rows, err := db.Query(ctx, `
		SELECT type,
		       count(*) FILTER (WHERE status = 'open'),
		       count(*) FILTER (WHERE status = 'in_review'),
		       count(*) FILTER (WHERE status = 'awaiting_approval'),
		       count(*) FILTER (WHERE assigned_to IS NULL),
		       count(*) FILTER (WHERE priority = 'urgent')
		FROM cases
		WHERE status IN ('open', 'in_review', 'awaiting_approval')
		GROUP BY type`)
	if err != nil {
		return nil, fmt.Errorf("casework: counting cases by type: %w", err)
	}
	counts := make(map[Type]Counts, len(Types()))
	for _, t := range Types() {
		counts[t] = Counts{}
	}
	var (
		t Type
		c Counts
	)
	_, err = pgx.ForEachRow(rows, []any{&t, &c.Open, &c.InReview, &c.AwaitingApproval, &c.Unassigned, &c.Urgent},
		func() error {
			counts[t] = c
			return nil
		})
	if err != nil {
		return nil, fmt.Errorf("casework: counting cases by type: %w", err)
	}
	return counts, nil
}
