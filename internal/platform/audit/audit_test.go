package audit

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fahad90f/bettingcar/internal/platform/jobs/scratchdb"
)

func TestMain(m *testing.M) { scratchdb.Main(m) }

func mustRecord(t *testing.T, db DB, e Entry) {
	t.Helper()
	if err := Record(context.Background(), db, e); err != nil {
		t.Fatalf("Record(%s): %v", e.Action, err)
	}
}

func mustList(t *testing.T, db DB, f Filter) []LogEntry {
	t.Helper()
	entries, err := List(context.Background(), db, f)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	return entries
}

func TestRecordStoresARedactedEntry(t *testing.T) {
	db := scratchdb.New(t)
	staff := db.Staff(t, "reviewer")
	listing := uuid.New()

	mustRecord(t, db.Pool, Entry{
		ActorUserID: &staff,
		ActorKind:   ActorStaff,
		ActorRoles:  []string{"reviewer", "compliance"},
		Action:      ActionListingRejected,
		TargetType:  TargetListing,
		TargetID:    listing.String(),
		Reason:      "  Ownership document does not match the seller.  ",
		Metadata: map[string]any{
			"revision":        2,
			"reserve_minor":   int64(850000000),
			"registration_no": "LEA-1234",
			"vin_last6":       "012345",
		},
		RequestID: "req-123",
		IP:        netip.MustParseAddr("::ffff:203.0.113.7"),
	})

	entries := mustList(t, db.Pool, Filter{})
	if len(entries) != 1 {
		t.Fatalf("%d entries, want 1", len(entries))
	}
	e := entries[0]
	if e.ID == 0 || time.Since(e.OccurredAt) > time.Minute || time.Since(e.OccurredAt) < -time.Minute {
		t.Errorf("id %d, occurred_at %s", e.ID, e.OccurredAt)
	}
	if e.ActorUserID == nil || *e.ActorUserID != staff || e.ActorKind != ActorStaff {
		t.Errorf("actor = %v (%s)", e.ActorUserID, e.ActorKind)
	}
	if len(e.ActorRoles) != 2 || e.ActorRoles[0] != "reviewer" || e.ActorRoles[1] != "compliance" {
		t.Errorf("roles = %v", e.ActorRoles)
	}
	if e.Action != "listing.rejected" || e.TargetType != "listing" || e.TargetID != listing.String() {
		t.Errorf("action/target = %s %s %s", e.Action, e.TargetType, e.TargetID)
	}
	if e.Reason != "Ownership document does not match the seller." {
		t.Errorf("reason = %q", e.Reason)
	}
	if e.RequestID != "req-123" || e.IP != netip.MustParseAddr("203.0.113.7") {
		t.Errorf("request id %q, ip %s", e.RequestID, e.IP)
	}

	var metadata map[string]any
	if err := json.Unmarshal(e.Metadata, &metadata); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"revision": float64(2), "reserve_minor": Redacted, "registration_no": Redacted, "vin_last6": "012345",
	}
	if len(metadata) != len(want) {
		t.Fatalf("metadata = %s", e.Metadata)
	}
	for key, value := range want {
		if metadata[key] != value {
			t.Errorf("metadata[%s] = %v, want %v", key, metadata[key], value)
		}
	}
}

func TestRecordSystemEntryWithDefaults(t *testing.T) {
	db := scratchdb.New(t)
	mustRecord(t, db.Pool, Entry{
		ActorKind: ActorSystem, Action: ActionAuctionClosed, TargetType: TargetAuction, TargetID: "a-1",
	})

	var roles []string
	var metadata string
	var nulls int
	err := db.Pool.QueryRow(context.Background(), `
		SELECT actor_roles, metadata::text,
		       num_nulls(actor_user_id, reason, request_id, ip)
		FROM audit_log`).Scan(&roles, &metadata, &nulls)
	if err != nil {
		t.Fatal(err)
	}
	if roles == nil || len(roles) != 0 || metadata != "{}" || nulls != 4 {
		t.Fatalf("roles=%v metadata=%s nulls=%d; want an empty array, {} and four NULLs", roles, metadata, nulls)
	}
	e := mustList(t, db.Pool, Filter{})[0]
	if e.ActorUserID != nil || e.Reason != "" || e.RequestID != "" || e.IP.IsValid() || string(e.Metadata) != "{}" {
		t.Fatalf("listed entry = %+v", e)
	}
}

func TestRecordCommitsAndRollsBackWithTheCallersTransaction(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	entry := Entry{ActorKind: ActorSystem, Action: ActionAuctionStarted, TargetType: TargetAuction, TargetID: "a-1"}

	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	mustRecord(t, tx, entry)
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(mustList(t, db.Pool, Filter{})); n != 0 {
		t.Fatalf("%d entries survived a rollback", n)
	}

	tx, err = db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	mustRecord(t, tx, entry)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(mustList(t, db.Pool, Filter{})); n != 1 {
		t.Fatalf("%d entries after commit, want 1", n)
	}
}

func TestStaffActionsNeedAReason(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	staff := db.Staff(t, "compliance")
	entry := Entry{
		ActorUserID: &staff, ActorKind: ActorStaff, ActorRoles: []string{"compliance"},
		Action: ActionUserSuspended, TargetType: TargetUser, TargetID: uuid.NewString(),
	}

	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, reason := range []string{"", "   \n\t"} {
		entry.Reason = reason
		if err := Record(ctx, tx, entry); !errors.Is(err, ErrReasonRequired) {
			t.Fatalf("reason %q: err = %v, want ErrReasonRequired", reason, err)
		}
	}
	// The refusal happened before any statement, so the transaction still works.
	entry.Reason = "Chargeback fraud confirmed by the payment provider."
	mustRecord(t, tx, entry)

	// Looking at a private document changes nothing and needs no reason.
	mustRecord(t, tx, Entry{
		ActorUserID: &staff, ActorKind: ActorStaff, Action: ActionDocumentAccessed,
		TargetType: TargetMediaAsset, TargetID: uuid.NewString(),
	})
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(mustList(t, db.Pool, Filter{})); n != 2 {
		t.Fatalf("%d entries, want 2", n)
	}
}

func TestRequiresReason(t *testing.T) {
	cases := []struct {
		kind   ActorKind
		action string
		want   bool
	}{
		{ActorStaff, ActionListingApproved, true},
		{ActorStaff, ActionListingChangesRequested, true},
		{ActorStaff, ActionStaffRoleGranted, true},
		{ActorStaff, ActionApprovalApproved, true},
		{ActorStaff, "something.custom", true},
		{ActorStaff, ActionDocumentAccessed, false},
		{ActorStaff, ActionRecordViewed, false},
		{ActorStaff, ActionAuditLogExported, false},
		{ActorStaff, "user.profile_viewed", false},
		{ActorUser, ActionBidAccepted, false},
		{ActorSystem, ActionAuctionClosed, false},
		{ActorProvider, ActionPaymentSucceeded, false},
	}
	for _, c := range cases {
		if got := RequiresReason(c.kind, c.action); got != c.want {
			t.Errorf("RequiresReason(%s, %s) = %v, want %v", c.kind, c.action, got, c.want)
		}
	}
}

func TestRecordRejectsIncompleteEntries(t *testing.T) {
	db := scratchdb.New(t)
	user := uuid.New()
	valid := Entry{ActorUserID: &user, ActorKind: ActorUser, Action: ActionBidAccepted, TargetType: TargetBid, TargetID: "b-1"}
	cases := map[string]func(e *Entry){
		"no actor kind":      func(e *Entry) { e.ActorKind = "" },
		"unknown actor kind": func(e *Entry) { e.ActorKind = "robot" },
		"no action":          func(e *Entry) { e.Action = "" },
		"no target type":     func(e *Entry) { e.TargetType = "" },
		"no target id":       func(e *Entry) { e.TargetID = "" },
		"anonymous staff":    func(e *Entry) { e.ActorKind, e.ActorUserID, e.Reason = ActorStaff, nil, "because" },
	}
	for name, breakIt := range cases {
		e := valid
		breakIt(&e)
		if err := Record(context.Background(), db.Pool, e); !errors.Is(err, ErrInvalidEntry) {
			t.Errorf("%s: err = %v, want ErrInvalidEntry", name, err)
		}
	}
	if n := len(mustList(t, db.Pool, Filter{})); n != 0 {
		t.Fatalf("%d invalid entries were stored", n)
	}
	// A visitor who is not signed in can still be the actor of a user entry.
	anonymous := valid
	anonymous.ActorUserID = nil
	mustRecord(t, db.Pool, anonymous)
}

func TestListFiltersAndPagesNewestFirst(t *testing.T) {
	db := scratchdb.New(t)
	alice, bob := uuid.New(), uuid.New()
	// Ten entries, alternating actor, across two auctions.
	for i := range 10 {
		actor, auction := &alice, "auction-1"
		if i%2 == 1 {
			actor = &bob
		}
		if i >= 6 {
			auction = "auction-2"
		}
		action := ActionBidAccepted
		if i%5 == 4 {
			action = ActionBidRejected
		}
		mustRecord(t, db.Pool, Entry{
			ActorUserID: actor, ActorKind: ActorUser, Action: action,
			TargetType: TargetAuction, TargetID: auction, Metadata: map[string]any{"seq": i},
		})
	}
	seqs := func(entries []LogEntry) string {
		var out []byte
		for _, e := range entries {
			var m struct{ Seq int }
			if err := json.Unmarshal(e.Metadata, &m); err != nil {
				t.Fatal(err)
			}
			out = strconv.AppendInt(append(out, ' '), int64(m.Seq), 10)
		}
		return string(out)
	}

	for name, c := range map[string]struct {
		filter Filter
		want   string
	}{
		"everything":      {Filter{}, " 9 8 7 6 5 4 3 2 1 0"},
		"by target":       {Filter{TargetType: TargetAuction, TargetID: "auction-2"}, " 9 8 7 6"},
		"by target type":  {Filter{TargetType: "listing"}, ""},
		"by actor":        {Filter{ActorUserID: &bob}, " 9 7 5 3 1"},
		"by action":       {Filter{Action: ActionBidRejected}, " 9 4"},
		"combined":        {Filter{ActorUserID: &alice, TargetID: "auction-1", Action: ActionBidAccepted}, " 2 0"},
		"limited":         {Filter{Limit: 3}, " 9 8 7"},
		"limit below one": {Filter{Limit: -5, TargetID: "auction-2"}, " 9 8 7 6"},
	} {
		if got := seqs(mustList(t, db.Pool, c.filter)); got != c.want {
			t.Errorf("%s: got%s, want%s", name, got, c.want)
		}
	}

	// Paging with Before walks the whole log without gaps or repeats.
	var walked string
	filter := Filter{Limit: 4}
	for {
		page := mustList(t, db.Pool, filter)
		if len(page) == 0 {
			break
		}
		walked += seqs(page)
		filter.Before = page[len(page)-1].ID
	}
	if walked != " 9 8 7 6 5 4 3 2 1 0" {
		t.Fatalf("paged walk =%s", walked)
	}
}

func TestListCapsThePageSize(t *testing.T) {
	if got := pageSize(0); got != DefaultLimit {
		t.Errorf("pageSize(0) = %d", got)
	}
	if got := pageSize(MaxLimit + 1); got != MaxLimit {
		t.Errorf("pageSize(over) = %d", got)
	}
	if got := pageSize(7); got != 7 {
		t.Errorf("pageSize(7) = %d", got)
	}
}

func TestAuditLogCannotBeRewritten(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	mustRecord(t, db.Pool, Entry{ActorKind: ActorSystem, Action: ActionAuctionClosed, TargetType: TargetAuction, TargetID: "a-1"})

	for name, statement := range map[string]string{
		"update":   `UPDATE audit_log SET reason = 'rewritten'`,
		"delete":   `DELETE FROM audit_log`,
		"truncate": `TRUNCATE audit_log`,
	} {
		_, err := db.Pool.Exec(ctx, statement)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23001" {
			t.Errorf("%s: err = %v, want restrict_violation from the append-only trigger", name, err)
		}
	}
	if n := len(mustList(t, db.Pool, Filter{})); n != 1 {
		t.Fatalf("%d entries left, want 1", n)
	}
}
