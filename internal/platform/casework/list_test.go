package casework

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/jobs/scratchdb"
)

// queueFixture is a small, varied set of cases. Titles are single letters so
// that results read as words.
type queueFixture struct {
	db           *scratchdb.DB
	svc          *Service
	agent, other uuid.UUID
	subject      uuid.UUID
	listing      uuid.UUID
}

func newQueueFixture(t *testing.T) *queueFixture {
	t.Helper()
	db := scratchdb.New(t)
	f := &queueFixture{db: db, svc: New(), agent: db.Staff(t, "support"), other: db.Staff(t, "compliance"), subject: db.User(t)}
	if err := db.Pool.QueryRow(ctx,
		`INSERT INTO listings (seller_user_id) VALUES ($1) RETURNING id`, f.subject).Scan(&f.listing); err != nil {
		t.Fatal(err)
	}

	for _, spec := range []struct {
		title    string
		typ      Type
		priority Priority
		status   Status
		assignee *uuid.UUID
		subject  *uuid.UUID
		listing  *uuid.UUID
	}{
		{"A", TypeReport, PriorityNormal, StatusOpen, nil, &f.subject, &f.listing},
		{"B", TypeReport, PriorityUrgent, StatusInReview, &f.agent, nil, nil},
		{"C", TypeSupportRequest, PriorityLow, StatusOpen, &f.agent, &f.subject, nil},
		{"D", TypeReport, PriorityHigh, StatusAwaitingApproval, &f.other, nil, nil},
		{"E", TypeSupportRequest, PriorityUrgent, StatusOpen, nil, nil, nil},
		{"F", TypeReport, PriorityNormal, StatusResolved, &f.agent, nil, nil},
		{"G", TypeReport, PriorityHigh, StatusDismissed, nil, nil, nil},
	} {
		c := open(t, f.svc, db, OpenInput{
			Type: spec.typ, Title: spec.title, Priority: spec.priority, SubjectUserID: spec.subject, ListingID: spec.listing,
		})
		err := inTx(db, func(tx pgx.Tx) error {
			if spec.assignee != nil {
				if _, err := f.svc.Assign(ctx, tx, c.ID, AssignInput{Assignee: spec.assignee}); err != nil {
					return err
				}
			}
			switch spec.status {
			case StatusOpen:
				return nil
			case StatusResolved, StatusDismissed:
				_, err := f.svc.Resolve(ctx, tx, c.ID, ResolveInput{
					By: f.agent, Reason: "Handled.", Dismiss: spec.status == StatusDismissed,
				})
				return err
			}
			_, err := f.svc.SetStatus(ctx, tx, c.ID, StatusInput{Status: spec.status})
			return err
		})
		if err != nil {
			t.Fatalf("preparing case %s: %v", spec.title, err)
		}
	}
	return f
}

func (f *queueFixture) list(t *testing.T, filter Filter) (titles string, total int) {
	t.Helper()
	cases, total, err := f.svc.List(ctx, f.db.Pool, filter)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	var b strings.Builder
	for _, c := range cases {
		b.WriteString(c.Title)
	}
	return b.String(), total
}

func TestListFiltersSortsAndPages(t *testing.T) {
	f := newQueueFixture(t)
	missing := uuid.New()

	for name, c := range map[string]struct {
		filter Filter
		titles string
		total  int
	}{
		// The queue: urgent first, then high, normal, low; oldest first within each.
		"everything as a queue":  {Filter{}, "BEDGAFC", 7},
		"newest first":           {Filter{Sort: SortNewest}, "GFEDCBA", 7},
		"active":                 {Filter{Statuses: ActiveStatuses()}, "BEDAC", 5},
		"one status":             {Filter{Statuses: []Status{StatusOpen}}, "EAC", 3},
		"closed":                 {Filter{Statuses: []Status{StatusResolved, StatusDismissed}, Sort: SortNewest}, "GF", 2},
		"by type":                {Filter{Type: TypeSupportRequest}, "EC", 2},
		"type and active":        {Filter{Type: TypeReport, Statuses: ActiveStatuses()}, "BDA", 3},
		"by assignee":            {Filter{AssignedTo: &f.agent}, "BFC", 3},
		"my active cases":        {Filter{AssignedTo: &f.agent, Statuses: ActiveStatuses()}, "BC", 2},
		"unassigned and active":  {Filter{Unassigned: true, Statuses: ActiveStatuses()}, "EA", 2},
		"about a user":           {Filter{SubjectUserID: &f.subject}, "AC", 2},
		"about a listing":        {Filter{ListingID: &f.listing}, "A", 1},
		"about an auction":       {Filter{AuctionID: &missing}, "", 0},
		"about a settlement":     {Filter{SettlementID: &missing}, "", 0},
		"first page":             {Filter{PageSize: 3}, "BED", 7},
		"second page":            {Filter{PageSize: 3, Page: 2}, "GAF", 7},
		"last page":              {Filter{PageSize: 3, Page: 3}, "C", 7},
		"beyond the last page":   {Filter{PageSize: 3, Page: 4}, "", 7},
		"page zero is the first": {Filter{PageSize: 2, Page: 0}, "BE", 7},
	} {
		titles, total := f.list(t, c.filter)
		if titles != c.titles || total != c.total {
			t.Errorf("%s: got %q (total %d), want %q (total %d)", name, titles, total, c.titles, c.total)
		}
	}
}

func TestListCapsThePageSize(t *testing.T) {
	db := scratchdb.New(t)
	svc := New()
	for range MaxPageSize + 5 {
		open(t, svc, db, OpenInput{})
	}
	for size, want := range map[int]int{0: DefaultPageSize, -1: DefaultPageSize, 10: 10, MaxPageSize + 50: MaxPageSize} {
		cases, total, err := svc.List(ctx, db.Pool, Filter{PageSize: size})
		if err != nil || len(cases) != want || total != MaxPageSize+5 {
			t.Errorf("page size %d: %d cases of %d (err %v), want %d", size, len(cases), total, err, want)
		}
	}
}

func TestCountsByType(t *testing.T) {
	f := newQueueFixture(t)
	counts, err := f.svc.CountsByType(ctx, f.db.Pool)
	if err != nil {
		t.Fatalf("CountsByType: %v", err)
	}
	if len(counts) != len(Types()) {
		t.Fatalf("%d types counted, want all %d", len(counts), len(Types()))
	}
	// Reports: A open and unassigned, B in review and urgent, D awaiting
	// approval; F and G are closed and do not count.
	if got, want := counts[TypeReport], (Counts{Open: 1, InReview: 1, AwaitingApproval: 1, Unassigned: 1, Urgent: 1}); got != want {
		t.Errorf("reports = %+v, want %+v", got, want)
	}
	if got := counts[TypeReport].Active(); got != 3 {
		t.Errorf("active reports = %d, want 3", got)
	}
	// Support requests: C open, E open, urgent and unassigned.
	if got, want := counts[TypeSupportRequest], (Counts{Open: 2, Unassigned: 1, Urgent: 1}); got != want {
		t.Errorf("support requests = %+v, want %+v", got, want)
	}
	for _, quiet := range []Type{TypeDispute, TypeDefaultReview, TypeSettlementException, TypeSuspiciousBidding} {
		if got, present := counts[quiet]; !present || got != (Counts{}) {
			t.Errorf("%s = %+v (present %v), want zero counts", quiet, got, present)
		}
	}
}
