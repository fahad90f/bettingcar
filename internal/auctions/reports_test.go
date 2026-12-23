package auctions_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

func reportPath(l lot) string { return "/v1/auctions/" + l.Auction.ID.String() + "/reports" }

const reportDetails = "The gallery shows alloy wheels, but the description says the car is on steel wheels."

func TestReportAuction(t *testing.T) {
	t.Parallel()
	d := newDesk(t)

	type stored struct {
		Reporter *uuid.UUID
		Email    *string
		Reason   string
		Details  string
		CaseID   uuid.UUID
		Number   int
		Type     string
		Status   string
		Priority string
		Title    string
		Summary  string
		Auction  uuid.UUID
		Listing  uuid.UUID
		Subject  *uuid.UUID
		OpenedBy *uuid.UUID
		Kind     string
	}
	read := func(id any) stored {
		t.Helper()
		var s stored
		err := d.Pool.QueryRow(d.ctx, `
			SELECT r.reporter_user_id, r.reporter_email::text, r.reason_code, r.details, c.id, c.case_number, c.type, c.status,
			       c.priority, c.title, c.summary, c.auction_id, c.listing_id, c.subject_user_id, c.opened_by_user_id, c.opened_by_kind
			FROM listing_reports r JOIN cases c ON c.id = r.case_id
			WHERE r.id = $1`, id).Scan(&s.Reporter, &s.Email, &s.Reason, &s.Details, &s.CaseID, &s.Number, &s.Type, &s.Status,
			&s.Priority, &s.Title, &s.Summary, &s.Auction, &s.Listing, &s.Subject, &s.OpenedBy, &s.Kind)
		if err != nil {
			t.Fatalf("reading report %v: %v", id, err)
		}
		return s
	}

	// A visitor reports and leaves an address for the reply.
	response := d.visitor.POST(t, reportPath(d.lot), map[string]any{
		"reason_code": "misleading_photos", "details": "  " + reportDetails + "  ", "reporter_email": "visitor@example.com",
	}).RequireStatus(t, http.StatusCreated)
	receipt := object(t, response)
	report := read(receipt["id"])
	if number(t, receipt["case_number"]) != report.Number || report.Number < 1001 {
		t.Errorf("the receipt names case %v, the case is %d", receipt["case_number"], report.Number)
	}
	if _, err := time.Parse(time.RFC3339Nano, fmt.Sprint(receipt["created_at"])); err != nil {
		t.Errorf("created_at = %v", receipt["created_at"])
	}
	wantTitle := fmt.Sprintf("Report on Lot %03d: misleading photos", d.lot.Auction.LotNumber)
	if report.Reporter != nil || report.Email == nil || *report.Email != "visitor@example.com" || report.Reason != "misleading_photos" ||
		report.Details != reportDetails || report.Type != "report" || report.Status != "open" || report.Priority != "normal" ||
		report.Title != wantTitle || report.Summary != reportDetails || report.Auction != d.lot.Auction.ID ||
		report.Listing != d.lot.Listing.ID || report.OpenedBy != nil || report.Kind != "user" {
		t.Errorf("the stored report and case = %+v", report)
	}
	// The case does not point at the seller as its subject, and the seller hears
	// nothing: not by notification, and not in any list of their own.
	if report.Subject != nil {
		t.Errorf("the case names %v as its subject", report.Subject)
	}
	if queued := scalar[int](t, d.world, `SELECT count(*)::int FROM jobs WHERE kind = $1`, notify.JobKind); queued != 0 {
		t.Errorf("%d notifications were enqueued by a report", queued)
	}
	for _, path := range []string{sellerQuestionsPath(d.lot), sellerViewingsPath(d.lot), fmt.Sprintf("/v1/lots/%d", d.lot.Auction.LotNumber)} {
		body := string(d.sellerC.GET(t, path).RequireStatus(t, http.StatusOK).Body)
		if strings.Contains(body, "visitor@example.com") || strings.Contains(body, "alloy wheels") || strings.Contains(body, "misleading") {
			t.Errorf("GET %s tells the seller about the report: %s", path, body)
		}
	}

	// A signed-in reporter is linked to the report by account. The address they
	// typed is ignored: the account's own is used.
	signedIn := d.askerC.POST(t, reportPath(d.lot), map[string]any{
		"reason_code": "suspected_fraud", "details": reportDetails, "reporter_email": "someone.else@example.com",
	}).RequireStatus(t, http.StatusCreated)
	linked := read(object(t, signedIn)["id"])
	if linked.Reporter == nil || *linked.Reporter != d.asker.ID || linked.Email != nil ||
		linked.OpenedBy == nil || *linked.OpenedBy != d.asker.ID || linked.Kind != "user" {
		t.Errorf("the signed-in report = %+v", linked)
	}
	// A report that doubts the lot itself is looked at first.
	if linked.Priority != "high" || linked.CaseID == report.CaseID || linked.Number == report.Number {
		t.Errorf("the fraud report has priority %s and case %d (the first was %d)", linked.Priority, linked.Number, report.Number)
	}
	d.askerC.POST(t, reportPath(d.lot), map[string]any{"reason_code": "other", "details": reportDetails}).RequireStatus(t, http.StatusCreated)
	requireProblem(t, d.askerC.POST(t, reportPath(d.lot), map[string]any{"reason_code": "other", "details": reportDetails}, testkit.WithoutCSRF()),
		http.StatusForbidden, "csrf_invalid")
	// Even the seller may report their own lot; they still learn nothing of others' reports.
	d.sellerC.POST(t, reportPath(d.lot), map[string]any{"reason_code": "other", "details": reportDetails}).RequireStatus(t, http.StatusCreated)

	// Any published lot can be reported, whatever its state. A draft cannot.
	for _, l := range []lot{
		d.world.lot(t, d.seller, ended(spec{Close: true})),
		d.world.lot(t, d.seller, spec{StartsIn: time.Hour, EndsIn: 25 * time.Hour, Cancel: true}),
	} {
		d.visitor.POST(t, reportPath(l), map[string]any{"reason_code": "ownership_concern", "details": reportDetails, "reporter_email": "v@example.com"}).
			RequireStatus(t, http.StatusCreated)
	}
	draft := d.world.lot(t, d.seller, spec{Draft: true})
	valid := map[string]any{"reason_code": "other", "details": reportDetails, "reporter_email": "v@example.com"}
	requireProblem(t, d.visitor.POST(t, reportPath(draft), valid), http.StatusNotFound, "not_found")
	requireProblem(t, d.visitor.POST(t, "/v1/auctions/"+uuid.NewString()+"/reports", valid), http.StatusNotFound, "not_found")
	requireInvalid(t, d.visitor.POST(t, "/v1/auctions/24/reports", valid), "auction_id")

	// What a report must say.
	before := scalar[int](t, d.world, `SELECT count(*)::int FROM listing_reports`)
	cases := scalar[int](t, d.world, `SELECT count(*)::int FROM cases`)
	for _, tc := range []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{"details": reportDetails, "reporter_email": "v@example.com"}, "reason_code"},
		{map[string]any{"reason_code": "spam", "details": reportDetails, "reporter_email": "v@example.com"}, "reason_code"},
		{map[string]any{"reason_code": "other", "reporter_email": "v@example.com"}, "details"},
		{map[string]any{"reason_code": "other", "details": "too short", "reporter_email": "v@example.com"}, "details"},
		{map[string]any{"reason_code": "other", "details": "   short    ", "reporter_email": "v@example.com"}, "details"},
		{map[string]any{"reason_code": "other", "details": strings.Repeat("d", 2001), "reporter_email": "v@example.com"}, "details"},
		// Without a session an address is required, and it must be one.
		{map[string]any{"reason_code": "other", "details": reportDetails}, "reporter_email"},
		{map[string]any{"reason_code": "other", "details": reportDetails, "reporter_email": "not an address"}, "reporter_email"},
		{map[string]any{"reason_code": "other", "details": reportDetails, "reporter_email": "Name <v@example.com>"}, "reporter_email"},
		{map[string]any{"reason_code": "other", "details": reportDetails, "reporter_email": "v@localhost"}, "reporter_email"},
		{map[string]any{"reason_code": "other", "details": reportDetails, "reporter_email": "v@example.com", "seller": "x"}, "seller"},
	} {
		requireInvalid(t, d.visitor.POST(t, reportPath(d.lot), tc.body), tc.field)
	}
	if after := scalar[int](t, d.world, `SELECT count(*)::int FROM listing_reports`); after != before {
		t.Errorf("%d refused reports were stored", after-before)
	}
	if after := scalar[int](t, d.world, `SELECT count(*)::int FROM cases`); after != cases {
		t.Errorf("%d cases were opened for refused reports", after-cases)
	}
}

func TestReportsAreRateLimitedPerClientAddress(t *testing.T) {
	t.Parallel()
	d := newDesk(t, testkit.WithRealRateLimits())
	body := map[string]any{"reason_code": "other", "details": reportDetails, "reporter_email": "visitor@example.com"}

	one := d.NewClient()
	for range 5 {
		one.POST(t, reportPath(d.lot), body).RequireStatus(t, http.StatusCreated)
	}
	refused := one.POST(t, reportPath(d.lot), body)
	requireProblem(t, refused, http.StatusTooManyRequests, "rate_limited")
	if refused.Header.Get("Retry-After") == "" {
		t.Error("the refusal does not say when to try again")
	}
	if stored := scalar[int](t, d.world, `SELECT count(*)::int FROM listing_reports`); stored != 5 {
		t.Errorf("%d reports were stored, want the five that were allowed", stored)
	}
	// Another address is another visitor.
	d.NewClient().POST(t, reportPath(d.lot), body).RequireStatus(t, http.StatusCreated)
}
