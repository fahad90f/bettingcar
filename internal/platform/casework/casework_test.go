package casework

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fahad90f/bettingcar/internal/platform/jobs/scratchdb"
)

func TestMain(m *testing.M) { scratchdb.Main(m) }

var ctx = context.Background()

// inTx runs fn in a transaction that commits when fn returns nil and rolls back
// otherwise, as a request handler would.
func inTx(db *scratchdb.DB, fn func(tx pgx.Tx) error) error {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

func open(t *testing.T, svc *Service, db *scratchdb.DB, in OpenInput) Case {
	t.Helper()
	if in.Type == "" {
		in.Type = TypeReport
	}
	if in.Title == "" {
		in.Title = "Photos do not match the description"
	}
	c, _, err := svc.Open(ctx, db.Pool, in)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return c
}

func get(t *testing.T, svc *Service, db *scratchdb.DB, id uuid.UUID) Case {
	t.Helper()
	c, err := svc.Get(ctx, db.Pool, id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	return c
}

func timeline(c Case) string {
	kinds := make([]string, len(c.Events))
	for i, e := range c.Events {
		kinds[i] = string(e.Kind)
	}
	return strings.Join(kinds, ",")
}

func metadata(t *testing.T, e Event) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(e.Metadata, &m); err != nil {
		t.Fatalf("event metadata %s: %v", e.Metadata, err)
	}
	return m
}

func TestOpenCreatesACaseWithItsFirstEvent(t *testing.T) {
	db := scratchdb.New(t)
	svc := New()
	reporter, subject := db.User(t), db.User(t)
	var listing uuid.UUID
	if err := db.Pool.QueryRow(ctx,
		`INSERT INTO listings (seller_user_id) VALUES ($1) RETURNING id`, subject).Scan(&listing); err != nil {
		t.Fatal(err)
	}

	c, created, err := svc.Open(ctx, db.Pool, OpenInput{
		Type:           TypeReport,
		Title:          "  Photos do not match the description  ",
		Summary:        "Reporter says the odometer photo shows another car.",
		Details:        map[string]any{"reason_code": "misleading_photos", "photo_slot": "odometer"},
		Priority:       PriorityHigh,
		SubjectUserID:  &subject,
		ListingID:      &listing,
		OpenedByUserID: &reporter,
		DedupeKey:      "report:42",
	})
	if err != nil || !created {
		t.Fatalf("Open: created=%v err=%v", created, err)
	}
	if c.ID == uuid.Nil || c.Number < 1001 || c.Type != TypeReport || c.Status != StatusOpen || c.Priority != PriorityHigh {
		t.Fatalf("case = %+v", c)
	}
	if c.Title != "Photos do not match the description" || c.Summary == "" || c.DedupeKey != "report:42" {
		t.Fatalf("texts: %+v", c)
	}
	if c.SubjectUserID == nil || *c.SubjectUserID != subject || c.ListingID == nil || *c.ListingID != listing ||
		c.AuctionID != nil || c.SettlementID != nil {
		t.Fatalf("links: %+v", c)
	}
	// A named opener without an explicit kind is an ordinary user.
	if c.OpenedByUserID == nil || *c.OpenedByUserID != reporter || c.OpenedByKind != ActorUser {
		t.Fatalf("opener: %v (%s)", c.OpenedByUserID, c.OpenedByKind)
	}
	if c.Closed() || c.AssignedTo != nil || c.ResolvedAt != nil || time.Since(c.CreatedAt) > time.Minute {
		t.Fatalf("a new case must be open and untouched: %+v", c)
	}
	var details struct {
		ReasonCode string `json:"reason_code"`
	}
	if err := c.DecodeDetails(&details); err != nil || details.ReasonCode != "misleading_photos" {
		t.Fatalf("details = %s (%v)", c.Details, err)
	}

	stored := get(t, svc, db, c.ID)
	if len(stored.Events) != 1 {
		t.Fatalf("timeline has %d entries, want the opening one", len(stored.Events))
	}
	first := stored.Events[0]
	if first.Kind != EventOpened || first.ActorKind != ActorUser || first.ActorUserID == nil || *first.ActorUserID != reporter ||
		first.Body != c.Summary || first.VisibleToParties || first.CaseID != c.ID {
		t.Fatalf("opening event = %+v", first)
	}

	next := open(t, svc, db, OpenInput{})
	if next.Number != c.Number+1 || next.Priority != PriorityNormal || next.OpenedByKind != ActorSystem ||
		string(next.Details) != "{}" || next.Summary != "" || next.DedupeKey != "" {
		t.Fatalf("defaults: %+v", next)
	}
}

func TestOpenWithAKnownDedupeKeyReturnsTheExistingCase(t *testing.T) {
	db := scratchdb.New(t)
	svc := New()
	first := open(t, svc, db, OpenInput{Type: TypeDefaultReview, Title: "Buyer missed the payment deadline", DedupeKey: "default:s1"})

	again, created, err := svc.Open(ctx, db.Pool, OpenInput{
		Type: TypeDefaultReview, Title: "A later scan found the same settlement", Priority: PriorityUrgent, DedupeKey: "default:s1",
	})
	if err != nil || created {
		t.Fatalf("second Open: created=%v err=%v", created, err)
	}
	if again.ID != first.ID || again.Title != first.Title || again.Priority != PriorityNormal {
		t.Fatalf("the existing case was not returned untouched: %+v", again)
	}
	if got := timeline(get(t, svc, db, first.ID)); got != "opened" {
		t.Fatalf("timeline after a duplicate Open = %s", got)
	}

	// Many workers noticing the same thing at once still make one case.
	const workers = 12
	ids := make([]uuid.UUID, workers)
	var createdCount atomic.Int32
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			err := inTx(db, func(tx pgx.Tx) error {
				c, created, err := svc.Open(ctx, tx, OpenInput{Type: TypeSuspiciousBidding, Title: "Alternating leaders", DedupeKey: "sb:lot24"})
				if created {
					createdCount.Add(1)
				}
				ids[i] = c.ID
				return err
			})
			if err != nil {
				t.Errorf("worker %d: %v", i, err)
			}
		})
	}
	wg.Wait()
	for i := range ids {
		if ids[i] != ids[0] || ids[i] == uuid.Nil {
			t.Fatalf("worker %d got case %s, worker 0 got %s", i, ids[i], ids[0])
		}
	}
	if createdCount.Load() != 1 {
		t.Fatalf("%d workers believe they created the case", createdCount.Load())
	}
	_, total, err := svc.List(ctx, db.Pool, Filter{Type: TypeSuspiciousBidding})
	if err != nil || total != 1 {
		t.Fatalf("%d suspicious-bidding cases (err %v), want 1", total, err)
	}
}

func TestOpenRejectsMalformedInputAndFollowsTheTransaction(t *testing.T) {
	db := scratchdb.New(t)
	svc := New()
	staff := db.Staff(t)
	for name, in := range map[string]OpenInput{
		"unknown type":      {Type: "complaint", Title: "x"},
		"no type":           {Title: "x"},
		"no title":          {Type: TypeReport, Title: "   "},
		"endless title":     {Type: TypeReport, Title: strings.Repeat("x", 201)},
		"unknown priority":  {Type: TypeReport, Title: "x", Priority: "asap"},
		"unknown kind":      {Type: TypeReport, Title: "x", OpenedByKind: "robot"},
		"anonymous staff":   {Type: TypeReport, Title: "x", OpenedByKind: ActorStaff},
		"unencodable field": {Type: TypeReport, Title: "x", Details: map[string]any{"f": func() {}}},
	} {
		if _, _, err := svc.Open(ctx, db.Pool, in); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}

	err := inTx(db, func(tx pgx.Tx) error {
		if _, _, err := svc.Open(ctx, tx, OpenInput{Type: TypeReport, Title: "x", OpenedByUserID: &staff, OpenedByKind: ActorStaff}); err != nil {
			return err
		}
		return errors.New("the request failed for another reason")
	})
	if err == nil {
		t.Fatal("inTx swallowed the error")
	}
	var cases, events int
	if err := db.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM cases), (SELECT count(*) FROM case_events)`).
		Scan(&cases, &events); err != nil {
		t.Fatal(err)
	}
	if cases != 0 || events != 0 {
		t.Fatalf("%d cases and %d events exist; want none", cases, events)
	}
}

func TestAddEventAppendsToTheTimeline(t *testing.T) {
	db := scratchdb.New(t)
	svc := New()
	staff, buyer := db.Staff(t, "support"), db.User(t)
	c := open(t, svc, db, OpenInput{Type: TypeDispute, Title: "Vehicle not as described"})

	// Three entries in one transaction keep the order they were written in.
	err := inTx(db, func(tx pgx.Tx) error {
		for _, in := range []EventInput{
			{ActorUserID: &staff, ActorKind: ActorStaff, Kind: EventNote, Body: "Called the seller; no answer."},
			{ActorUserID: &buyer, Kind: EventMessage, Body: "The gearbox failed on the way home.", VisibleToParties: true},
			{Kind: EventEvidence, Body: "Workshop report uploaded.", VisibleToParties: true,
				Metadata: map[string]any{"media_asset_id": "3f0e"}},
		} {
			if _, err := svc.AddEvent(ctx, tx, c.ID, in); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("AddEvent: %v", err)
	}

	got := get(t, svc, db, c.ID)
	if timeline(got) != "opened,note,message,evidence" {
		t.Fatalf("timeline = %s", timeline(got))
	}
	note, message, evidence := got.Events[1], got.Events[2], got.Events[3]
	if note.ActorKind != ActorStaff || note.VisibleToParties || note.Body != "Called the seller; no answer." {
		t.Fatalf("note = %+v", note)
	}
	if message.ActorKind != ActorUser || message.ActorUserID == nil || *message.ActorUserID != buyer || !message.VisibleToParties {
		t.Fatalf("message = %+v", message)
	}
	if evidence.ActorKind != ActorSystem || evidence.ActorUserID != nil || metadata(t, evidence)["media_asset_id"] != "3f0e" {
		t.Fatalf("evidence = %+v", evidence)
	}
	// Parties see only what was marked for them.
	visible := got.PartyEvents()
	if len(visible) != 2 || visible[0].Kind != EventMessage || visible[1].Kind != EventEvidence {
		t.Fatalf("PartyEvents = %+v", visible)
	}
}

func TestAddEventRefusesWhatItShouldNotWrite(t *testing.T) {
	db := scratchdb.New(t)
	svc := New()
	c := open(t, svc, db, OpenInput{})
	note := EventInput{Kind: EventNote, Body: "A note."}

	for _, kind := range []EventKind{EventOpened, EventAssignment, EventStatusChange, EventDecision, "gossip", ""} {
		if _, err := svc.AddEvent(ctx, db.Pool, c.ID, EventInput{Kind: kind, Body: "x"}); !errors.Is(err, ErrInvalid) {
			t.Errorf("kind %q: err = %v, want ErrInvalid", kind, err)
		}
	}
	if _, err := svc.AddEvent(ctx, db.Pool, c.ID, EventInput{Kind: EventNote, Body: "  "}); !errors.Is(err, ErrInvalid) {
		t.Errorf("empty body: err = %v, want ErrInvalid", err)
	}
	if _, err := svc.AddEvent(ctx, db.Pool, c.ID, EventInput{Kind: EventNote, Body: "x", ActorKind: ActorStaff}); !errors.Is(err, ErrInvalid) {
		t.Errorf("anonymous staff: err = %v, want ErrInvalid", err)
	}

	// A missing case is a typed error, and one that leaves the transaction alive.
	err := inTx(db, func(tx pgx.Tx) error {
		if _, err := svc.AddEvent(ctx, tx, uuid.New(), note); !errors.Is(err, ErrNotFound) {
			t.Errorf("unknown case: err = %v, want ErrNotFound", err)
		}
		_, err := svc.AddEvent(ctx, tx, c.ID, note)
		return err
	})
	if err != nil {
		t.Fatalf("the transaction did not survive ErrNotFound: %v", err)
	}

	// The timeline is append-only in the database itself.
	_, err = db.Pool.Exec(ctx, `UPDATE case_events SET body = 'rewritten' WHERE case_id = $1`, c.ID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23001" {
		t.Fatalf("a timeline entry was rewritten: %v", err)
	}
	if got := timeline(get(t, svc, db, c.ID)); got != "opened,note" {
		t.Fatalf("timeline = %s", got)
	}
}

func TestAssign(t *testing.T) {
	db := scratchdb.New(t)
	svc := New()
	lead, agent, outsider := db.Staff(t, "compliance"), db.Staff(t, "support"), db.User(t)
	c := open(t, svc, db, OpenInput{})

	assign := func(assignee *uuid.UUID) (Case, error) {
		var got Case
		err := inTx(db, func(tx pgx.Tx) (err error) {
			got, err = svc.Assign(ctx, tx, c.ID, AssignInput{
				Assignee: assignee, ActorUserID: &lead, ActorKind: ActorStaff, Note: "Balancing the queue.",
			})
			return err
		})
		return got, err
	}

	got, err := assign(&agent)
	if err != nil || got.AssignedTo == nil || *got.AssignedTo != agent {
		t.Fatalf("Assign: %+v, %v", got, err)
	}
	if _, err := assign(&agent); err != nil { // already theirs: nothing to record
		t.Fatalf("repeated Assign: %v", err)
	}
	if _, err := assign(&outsider); !errors.Is(err, ErrNotStaff) {
		t.Fatalf("Assign to a non-staff account: err = %v, want ErrNotStaff", err)
	}
	if got, err := assign(nil); err != nil || got.AssignedTo != nil {
		t.Fatalf("unassign: %+v, %v", got, err)
	}

	stored := get(t, svc, db, c.ID)
	if timeline(stored) != "opened,assignment,assignment" {
		t.Fatalf("timeline = %s", timeline(stored))
	}
	first, second := stored.Events[1], stored.Events[2]
	if first.ActorKind != ActorStaff || *first.ActorUserID != lead || first.Body != "Balancing the queue." {
		t.Fatalf("assignment event = %+v", first)
	}
	if m := metadata(t, first); m["from"] != nil || m["to"] != agent.String() {
		t.Fatalf("first assignment metadata = %v", m)
	}
	if m := metadata(t, second); m["from"] != agent.String() || m["to"] != nil {
		t.Fatalf("unassignment metadata = %v", m)
	}

	if err := inTx(db, func(tx pgx.Tx) error {
		_, err := svc.Assign(ctx, tx, uuid.New(), AssignInput{Assignee: &agent})
		return err
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Assign of an unknown case: err = %v, want ErrNotFound", err)
	}
}

func TestSetStatus(t *testing.T) {
	db := scratchdb.New(t)
	svc := New()
	staff := db.Staff(t)
	c := open(t, svc, db, OpenInput{})

	set := func(status Status) (Case, error) {
		var got Case
		err := inTx(db, func(tx pgx.Tx) (err error) {
			got, err = svc.SetStatus(ctx, tx, c.ID, StatusInput{
				Status: status, ActorUserID: &staff, ActorKind: ActorStaff, Note: "Waiting for finance.",
			})
			return err
		})
		return got, err
	}

	for _, status := range []Status{StatusInReview, StatusAwaitingApproval, StatusAwaitingApproval, StatusOpen} {
		got, err := set(status)
		if err != nil || got.Status != status {
			t.Fatalf("SetStatus(%s): %+v, %v", status, got, err)
		}
	}
	for _, final := range []Status{StatusResolved, StatusDismissed, "paused", ""} {
		if _, err := set(final); !errors.Is(err, ErrInvalid) {
			t.Errorf("SetStatus(%q): err = %v, want ErrInvalid", final, err)
		}
	}

	stored := get(t, svc, db, c.ID)
	// Setting the status it already had recorded nothing.
	if timeline(stored) != "opened,status_change,status_change,status_change" {
		t.Fatalf("timeline = %s", timeline(stored))
	}
	if m := metadata(t, stored.Events[1]); m["from"] != "open" || m["to"] != "in_review" {
		t.Fatalf("status change metadata = %v", m)
	}
	if stored.UpdatedAt.Before(stored.CreatedAt) {
		t.Fatalf("updated_at %s precedes created_at %s", stored.UpdatedAt, stored.CreatedAt)
	}
}

func TestResolveRunsTheResolverAndRecordsTheDecision(t *testing.T) {
	db := scratchdb.New(t)
	svc := New()
	staff := db.Staff(t, "compliance")
	var seen struct {
		c  Case
		in ResolveInput
	}
	svc.RegisterResolver(TypeDispute, func(ctx context.Context, tx pgx.Tx, c Case, in ResolveInput) error {
		seen.c, seen.in = c, in
		// The consequence in the owning domain, in the same transaction.
		_, err := tx.Exec(ctx, `INSERT INTO system_settings (key, value) VALUES ($1, '"released"')`, "hold:"+c.ID.String())
		return err
	})
	c := open(t, svc, db, OpenInput{Type: TypeDispute, Title: "Vehicle not as described"})

	var resolved Case
	err := inTx(db, func(tx pgx.Tx) (err error) {
		resolved, err = svc.Resolve(ctx, tx, c.ID, ResolveInput{
			By: staff, Code: " refund_buyer ", Reason: "  Workshop report confirms an undisclosed gearbox fault.  ",
		})
		return err
	})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if resolved.Status != StatusResolved || !resolved.Closed() || resolved.ResolutionCode != "refund_buyer" ||
		resolved.ResolutionReason != "Workshop report confirms an undisclosed gearbox fault." ||
		resolved.ResolvedBy == nil || *resolved.ResolvedBy != staff || resolved.ResolvedAt == nil {
		t.Fatalf("resolved case = %+v", resolved)
	}
	// The resolver saw the case before it was closed, and the cleaned-up decision.
	if seen.c.ID != c.ID || seen.c.Status != StatusOpen || seen.in.Code != "refund_buyer" || seen.in.By != staff ||
		seen.in.Dismiss || seen.in.Reason != resolved.ResolutionReason {
		t.Fatalf("resolver saw case %+v and input %+v", seen.c, seen.in)
	}
	var released int
	if err := db.Pool.QueryRow(ctx,
		`SELECT count(*) FROM system_settings WHERE key = $1`, "hold:"+c.ID.String()).Scan(&released); err != nil || released != 1 {
		t.Fatalf("the resolver's work was not committed (%d, %v)", released, err)
	}

	stored := get(t, svc, db, c.ID)
	if timeline(stored) != "opened,decision" {
		t.Fatalf("timeline = %s", timeline(stored))
	}
	decision := stored.Events[1]
	if decision.ActorKind != ActorStaff || *decision.ActorUserID != staff || decision.Body != resolved.ResolutionReason || decision.VisibleToParties {
		t.Fatalf("decision event = %+v", decision)
	}
	if m := metadata(t, decision); m["outcome"] != "resolved" || m["code"] != "refund_buyer" {
		t.Fatalf("decision metadata = %v", m)
	}

	// A closed case stays closed.
	closedErrs := map[string]error{
		"Resolve": inTx(db, func(tx pgx.Tx) error {
			_, err := svc.Resolve(ctx, tx, c.ID, ResolveInput{By: staff, Reason: "Again."})
			return err
		}),
		"SetStatus": inTx(db, func(tx pgx.Tx) error {
			_, err := svc.SetStatus(ctx, tx, c.ID, StatusInput{Status: StatusOpen})
			return err
		}),
		"Assign": inTx(db, func(tx pgx.Tx) error {
			_, err := svc.Assign(ctx, tx, c.ID, AssignInput{Assignee: &staff})
			return err
		}),
	}
	for name, err := range closedErrs {
		if !errors.Is(err, ErrClosed) {
			t.Errorf("%s on a closed case: err = %v, want ErrClosed", name, err)
		}
	}
	// A follow-up note is still part of the record.
	if _, err := svc.AddEvent(ctx, db.Pool, c.ID, EventInput{Kind: EventNote, Body: "Refund confirmed by finance."}); err != nil {
		t.Fatalf("AddEvent on a closed case: %v", err)
	}
}

func TestResolveCanDismissAndWorksWithoutAResolverWhereNoneIsNeeded(t *testing.T) {
	db := scratchdb.New(t)
	svc := New()
	staff, reporter := db.Staff(t), db.User(t)

	report := open(t, svc, db, OpenInput{Type: TypeReport})
	var dismissed Case
	if err := inTx(db, func(tx pgx.Tx) (err error) {
		dismissed, err = svc.Resolve(ctx, tx, report.ID, ResolveInput{By: staff, Reason: "Photos checked; they match.", Dismiss: true})
		return err
	}); err != nil {
		t.Fatalf("dismissing a report: %v", err)
	}
	if dismissed.Status != StatusDismissed || dismissed.ResolutionCode != "" || !dismissed.Closed() {
		t.Fatalf("dismissed case = %+v", dismissed)
	}
	if m := metadata(t, get(t, svc, db, report.ID).Events[1]); m["outcome"] != "dismissed" {
		t.Fatalf("decision metadata = %v", m)
	}

	// The person who raised a support request may close it themselves; the
	// timeline then shows a user, not staff.
	request := open(t, svc, db, OpenInput{Type: TypeSupportRequest, OpenedByUserID: &reporter})
	if err := inTx(db, func(tx pgx.Tx) error {
		_, err := svc.Resolve(ctx, tx, request.ID, ResolveInput{By: reporter, Reason: "Found the answer in the help pages."})
		return err
	}); err != nil {
		t.Fatalf("resolving a support request: %v", err)
	}
	if decision := get(t, svc, db, request.ID).Events[1]; decision.ActorKind != ActorUser {
		t.Fatalf("decision actor kind = %s, want user", decision.ActorKind)
	}
}

func TestResolveRefusals(t *testing.T) {
	db := scratchdb.New(t)
	svc := New()
	staff := db.Staff(t)
	report := open(t, svc, db, OpenInput{Type: TypeReport})

	resolve := func(svc *Service, id uuid.UUID, in ResolveInput) error {
		return inTx(db, func(tx pgx.Tx) error {
			_, err := svc.Resolve(ctx, tx, id, in)
			return err
		})
	}
	if err := resolve(svc, report.ID, ResolveInput{By: staff, Reason: " \n "}); !errors.Is(err, ErrReasonRequired) {
		t.Errorf("no reason: err = %v, want ErrReasonRequired", err)
	}
	if err := resolve(svc, report.ID, ResolveInput{Reason: "Nobody decided this."}); !errors.Is(err, ErrInvalid) {
		t.Errorf("no decider: err = %v, want ErrInvalid", err)
	}
	if err := resolve(svc, uuid.New(), ResolveInput{By: staff, Reason: "No such case."}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown case: err = %v, want ErrNotFound", err)
	}
	// The types whose resolution reaches into another domain wait for that
	// domain to be wired in.
	for _, typ := range []Type{TypeDispute, TypeDefaultReview, TypeSettlementException, TypeSuspiciousBidding} {
		c := open(t, svc, db, OpenInput{Type: typ})
		if err := resolve(svc, c.ID, ResolveInput{By: staff, Reason: "Decided."}); !errors.Is(err, ErrNoResolver) {
			t.Errorf("%s without a resolver: err = %v, want ErrNoResolver", typ, err)
		}
		if got := get(t, svc, db, c.ID); got.Closed() || len(got.Events) != 1 {
			t.Errorf("%s case changed despite the refusal: %+v", typ, got)
		}
	}
	if got := get(t, svc, db, report.ID); got.Closed() {
		t.Fatal("a refused resolution closed the case")
	}
}

func TestResolverFailureLeavesTheCaseUntouched(t *testing.T) {
	db := scratchdb.New(t)
	staff := db.Staff(t)
	refusal := errors.New("the settlement has an open payment order")

	for name, breakTx := range map[string]bool{"resolver returns an error": false, "resolver hits a database error": true} {
		t.Run(name, func(t *testing.T) {
			svc := New()
			svc.RegisterResolver(TypeSettlementException, func(ctx context.Context, tx pgx.Tx, c Case, _ ResolveInput) error {
				if _, err := tx.Exec(ctx, `INSERT INTO system_settings (key, value) VALUES ($1, 'true')`, "resolver:"+c.ID.String()); err != nil {
					return err
				}
				if _, err := svc.AddEvent(ctx, tx, c.ID, EventInput{Kind: EventNote, Body: "Resolver started."}); err != nil {
					return err
				}
				if breakTx {
					// A constraint violation, which aborts the transaction.
					_, err := tx.Exec(ctx, `UPDATE cases SET priority = 'whenever' WHERE id = $1`, c.ID)
					return err
				}
				return refusal
			})
			c := open(t, svc, db, OpenInput{Type: TypeSettlementException, Title: "Payment and order disagree"})

			err := inTx(db, func(tx pgx.Tx) error {
				_, err := svc.Resolve(ctx, tx, c.ID, ResolveInput{By: staff, Reason: "Write off the difference."})
				if err == nil {
					t.Fatal("Resolve succeeded although the resolver failed")
				}
				if !breakTx && !errors.Is(err, refusal) {
					t.Errorf("Resolve error = %v, want it to wrap the resolver's", err)
				}
				// The caller records what happened and commits.
				_, err = svc.AddEvent(ctx, tx, c.ID, EventInput{Kind: EventNote, Body: "Resolution refused; escalated."})
				return err
			})
			if err != nil {
				t.Fatalf("the caller's transaction did not survive the resolver failure: %v", err)
			}

			got := get(t, svc, db, c.ID)
			if got.Closed() || got.ResolvedBy != nil || got.ResolutionReason != "" {
				t.Fatalf("the case was changed: %+v", got)
			}
			if timeline(got) != "opened,note" || got.Events[1].Body != "Resolution refused; escalated." {
				t.Fatalf("timeline = %s; the resolver's entry must be gone and the caller's kept", timeline(got))
			}
			var leftovers int
			if err := db.Pool.QueryRow(ctx,
				`SELECT count(*) FROM system_settings WHERE key = $1`, "resolver:"+c.ID.String()).Scan(&leftovers); err != nil || leftovers != 0 {
				t.Fatalf("the resolver's writes survived (%d, %v)", leftovers, err)
			}
		})
	}
}

func TestConcurrentResolutionsDecideOnce(t *testing.T) {
	db := scratchdb.New(t)
	svc := New()
	var resolverRuns atomic.Int32
	svc.RegisterResolver(TypeDispute, func(context.Context, pgx.Tx, Case, ResolveInput) error {
		resolverRuns.Add(1)
		return nil
	})
	c := open(t, svc, db, OpenInput{Type: TypeDispute})

	const deciders = 5
	errs := make([]error, deciders)
	var wg sync.WaitGroup
	for i := range deciders {
		staff := db.Staff(t)
		wg.Go(func() {
			errs[i] = inTx(db, func(tx pgx.Tx) error {
				_, err := svc.Resolve(ctx, tx, c.ID, ResolveInput{By: staff, Reason: fmt.Sprintf("Decision %d.", i)})
				return err
			})
		})
	}
	wg.Wait()
	var succeeded int
	for i, err := range errs {
		switch {
		case err == nil:
			succeeded++
		case !errors.Is(err, ErrClosed):
			t.Errorf("decider %d: err = %v, want nil or ErrClosed", i, err)
		}
	}
	if succeeded != 1 || resolverRuns.Load() != 1 {
		t.Fatalf("%d resolutions succeeded and the resolver ran %d times; want one of each", succeeded, resolverRuns.Load())
	}
	if got := timeline(get(t, svc, db, c.ID)); got != "opened,decision" {
		t.Fatalf("timeline = %s", got)
	}
}

func TestRegisterResolverPanicsOnWiringMistakes(t *testing.T) {
	noop := func(context.Context, pgx.Tx, Case, ResolveInput) error { return nil }
	for name, misuse := range map[string]func(s *Service){
		"unknown type": func(s *Service) { s.RegisterResolver("complaint", noop) },
		"nil resolver": func(s *Service) { s.RegisterResolver(TypeDispute, nil) },
		"registered twice": func(s *Service) {
			s.RegisterResolver(TypeDispute, noop)
			s.RegisterResolver(TypeDispute, noop)
		},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: no panic", name)
				}
			}()
			misuse(New())
		}()
	}
}
