package admin_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// caseNumbers lists the case numbers of a list response, in order.
func caseNumbers(t *testing.T, response *testkit.Response) []int64 {
	t.Helper()
	var numbers []int64
	for _, item := range items(t, response) {
		numbers = append(numbers, number(t, item["case_number"]))
	}
	return numbers
}

func sameNumbers(got []int64, want ...int) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != int64(want[i]) {
			return false
		}
	}
	return true
}

func TestListCases(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	admin := h.Staff(t, authz.RoleAdmin)
	console := h.SignIn(t, admin)
	supporter := h.Staff(t, authz.RoleSupport)
	sold := soldLot(t, h)

	// Opened in this order; the queue puts the urgent one first and then the oldest.
	report := reportCase(t, h, sold.Auction, "visitor@example.com")
	support := openCase(t, h, casework.OpenInput{
		Type: casework.TypeSupportRequest, Title: "Support request about payments",
		Summary: "The transfer left my bank on Monday.", SubjectUserID: &sold.Buyer.ID,
	})
	dispute := openCase(t, h, casework.OpenInput{
		Type: casework.TypeDispute, Title: "Dispute: the car is not as described", Priority: casework.PriorityUrgent,
		SettlementID: &sold.SettlementID, AuctionID: &sold.Auction.ID, SubjectUserID: &sold.Seller.ID,
	})
	flagged := openCase(t, h, casework.OpenInput{Type: casework.TypeSuspiciousBidding, Title: "Two accounts trade the lead"})
	exec(t, h, `UPDATE cases SET assigned_to = $2, status = 'in_review' WHERE id = $1`, support.ID, supporter.ID)

	t.Run("the whole queue, most urgent first and then the oldest", func(t *testing.T) {
		list := console.GET(t, "/v1/admin/cases").RequireStatus(t, http.StatusOK)
		if got := caseNumbers(t, list); !sameNumbers(got, dispute.Number, report.Number, support.Number, flagged.Number) {
			t.Fatalf("cases in the order %v, want the urgent dispute first and the rest by age", got)
		}
		page := object(t, list)["page"].(map[string]any)
		if number(t, page["total"]) != 4 || number(t, page["page"]) != 1 {
			t.Errorf("page = %v, want 4 cases on page 1", page)
		}
		first := items(t, list)[0]
		settlement, _ := first["settlement"].(map[string]any)
		auction, _ := first["auction"].(map[string]any)
		subject, _ := first["subject_user"].(map[string]any)
		if settlement["id"] != sold.SettlementID.String() || settlement["status"] != "awaiting_payment" {
			t.Errorf("the dispute's settlement = %v, want the sale's", settlement)
		}
		if auction["title"] != "2022 Honda Civic RS" || auction["status"] != "closed" || number(t, auction["lot_number"]) != int64(sold.Auction.LotNumber) {
			t.Errorf("the dispute's lot = %v, want the closed Civic", auction)
		}
		if subject["id"] != sold.Seller.ID.String() || subject["email"] != sold.Seller.Email {
			t.Errorf("the dispute's subject = %v, want the seller", subject)
		}
		if first["assigned_to"] != nil || first["resolution_code"] != nil || first["resolved_at"] != nil {
			t.Errorf("an open, unassigned case carries %v", first)
		}
	})

	t.Run("filters", func(t *testing.T) {
		tests := []struct {
			query string
			want  []int
		}{
			{"type=report", []int{report.Number}},
			{"status=in_review", []int{support.Number}},
			{"status=resolved", nil},
			{"active=true&type=support_request", []int{support.Number}}, // in review still needs work
			{"active=true", []int{dispute.Number, report.Number, support.Number, flagged.Number}},
			{"active=false", []int{dispute.Number, report.Number, support.Number, flagged.Number}},
			{"assigned_to=" + supporter.ID.String(), []int{support.Number}},
			{"assigned_to=" + admin.ID.String(), nil},
			{"unassigned=true", []int{dispute.Number, report.Number, flagged.Number}},
			{"unassigned=false", []int{dispute.Number, report.Number, support.Number, flagged.Number}},
			{fmt.Sprintf("q=%d", support.Number), []int{support.Number}},
			{"q=not+as+described", []int{dispute.Number}},
			{"q=ALLOY", []int{report.Number}},                                                  // in the summary, whatever the case
			{"q=100%25", nil},                                                                  // a wildcard is a character like any other
			{"q=%20%20", []int{dispute.Number, report.Number, support.Number, flagged.Number}}, // blank is ignored
			{"type=dispute&status=open&unassigned=true", []int{dispute.Number}},
		}
		for _, test := range tests {
			list := console.GET(t, "/v1/admin/cases?"+test.query).RequireStatus(t, http.StatusOK)
			if got := caseNumbers(t, list); !sameNumbers(got, test.want...) {
				t.Errorf("?%s lists %v, want %v", test.query, got, test.want)
			}
		}
	})

	t.Run("pages", func(t *testing.T) {
		second := console.GET(t, "/v1/admin/cases?page=2&page_size=3").RequireStatus(t, http.StatusOK)
		if got := caseNumbers(t, second); !sameNumbers(got, flagged.Number) {
			t.Errorf("page 2 of 3 holds %v, want the last case", got)
		}
		beyond := console.GET(t, "/v1/admin/cases?page=9&page_size=3").RequireStatus(t, http.StatusOK)
		page := object(t, beyond)["page"].(map[string]any)
		if len(items(t, beyond)) != 0 || number(t, page["total"]) != 4 || number(t, page["total_pages"]) != 2 {
			t.Errorf("a page past the end = %s, want no items and the true total", beyond.Body)
		}
	})

	t.Run("a session lists only the types it may work", func(t *testing.T) {
		list := h.SignIn(t, supporter).GET(t, "/v1/admin/cases").RequireStatus(t, http.StatusOK)
		if got := caseNumbers(t, list); !sameNumbers(got, report.Number, support.Number) {
			t.Errorf("support sees %v, want only the report and the support request", got)
		}
		finance := h.SignIn(t, h.Staff(t, authz.RoleFinance))
		if got := caseNumbers(t, finance.GET(t, "/v1/admin/cases").RequireStatus(t, http.StatusOK)); len(got) != 0 {
			t.Errorf("finance sees %v, want nothing: there is no settlement case", got)
		}
		requireProblem(t, finance.GET(t, "/v1/admin/cases?type=report"), http.StatusForbidden, "forbidden")
	})

	t.Run("invalid filters are refused, not guessed at", func(t *testing.T) {
		for _, query := range []string{
			"type=complaint", "status=closed", "assigned_to=someone", "unassigned=yes",
			"active=yes", "active=true&status=open",
			"unassigned=true&assigned_to=" + supporter.ID.String(),
			"q=" + strings.Repeat("x", 81), "q=report%00", "q=%ff%fe", "page=0", "page_size=61", "page_size=abc",
		} {
			requireProblem(t, console.GET(t, "/v1/admin/cases?"+query), http.StatusBadRequest, "validation_failed")
		}
	})
}

func TestGetCase(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	console := h.SignIn(t, h.Staff(t, authz.RoleAdmin))

	t.Run("a report with the lot it is about", func(t *testing.T) {
		auction := liveAuction(t, h)
		c := reportCase(t, h, auction, "visitor@example.com")
		got := object(t, console.GET(t, "/v1/admin/cases/"+c.ID.String()).RequireStatus(t, http.StatusOK))

		report, _ := got["report"].(map[string]any)
		if report["reason_code"] != "misleading_photos" || report["reporter_email"] != "visitor@example.com" || report["reporter"] != nil {
			t.Errorf("report = %v, want the visitor's report", report)
		}
		lot, _ := got["auction"].(map[string]any)
		if lot["auction_id"] != auction.ID.String() || lot["status"] != "live" || lot["slug"] != auction.Slug {
			t.Errorf("auction = %v, want the live lot %s", lot, auction.Slug)
		}
		if got["listing_id"] != auction.ListingID.String() || got["support_request"] != nil || got["resolution"] != nil {
			t.Errorf("the report case carries %v", got)
		}
		events, _ := got["events"].([]any)
		if len(events) != 1 {
			t.Fatalf("%d events, want the opening alone", len(events))
		}
		opened := events[0].(map[string]any)
		if opened["kind"] != "opened" || opened["actor"] != nil || opened["actor_kind"] != "user" {
			t.Errorf("the first event = %v, want the opening by a visitor", opened)
		}
		if flags, _ := got["flags"].([]any); len(flags) != 0 {
			t.Errorf("a report has flags: %v", flags)
		}
	})

	t.Run("a suspicious-bidding case with its flags", func(t *testing.T) {
		auction := liveAuction(t, h)
		bidder, other := h.ApprovedBidder(t), h.ApprovedBidder(t)
		h.AcceptTerms(t, bidder, auction)
		h.PlaceBidSQL(t, auction, bidder, auction.OpeningMinor)
		c := openCase(t, h, casework.OpenInput{Type: casework.TypeSuspiciousBidding, AuctionID: &auction.ID})
		exec(t, h, `
			INSERT INTO bidding_flags (auction_id, rule_code, subject_user_ids, evidence, dedupe_key, case_id)
			VALUES ($1, 'shared_device', $2::uuid[], '{"bids_from_same_device": 5}', $3, $4)`,
			auction.ID, []uuid.UUID{bidder.ID, other.ID}, "flag:"+c.ID.String(), c.ID)

		got := object(t, console.GET(t, "/v1/admin/cases/"+c.ID.String()).RequireStatus(t, http.StatusOK))
		flags, _ := got["flags"].([]any)
		if len(flags) != 1 {
			t.Fatalf("%d flags, want one: %v", len(flags), got["flags"])
		}
		flag := flags[0].(map[string]any)
		subjects, _ := flag["subjects"].([]any)
		if flag["rule_code"] != "shared_device" || flag["status"] != "open" || len(subjects) != 2 {
			t.Fatalf("flag = %v, want the open shared_device flag with two subjects", flag)
		}
		first, second := subjects[0].(map[string]any), subjects[1].(map[string]any)
		if first["alias"] != "Bidder 1" || first["user"].(map[string]any)["id"] != bidder.ID.String() {
			t.Errorf("the first subject = %v, want the bidder under its alias", first)
		}
		// The second account never bid on the lot, so it has no alias there.
		if second["alias"] != nil || second["user"].(map[string]any)["id"] != other.ID.String() {
			t.Errorf("the second subject = %v, want the other account without an alias", second)
		}
		if ref, _ := flag["case"].(map[string]any); ref["id"] != c.ID.String() {
			t.Errorf("the flag's case = %v, want this case", flag["case"])
		}
	})

	t.Run("a support request from a signed-in account", func(t *testing.T) {
		member := h.VerifiedUser(t)
		receipt := object(t, h.SignIn(t, member).POST(t, "/v1/support/requests", map[string]any{
			"name": "Bilal Ahmed", "email": "bilal@example.com", "topic": "account",
			"message": "I cannot change the phone number on my account.",
		}).RequireStatus(t, http.StatusCreated))
		id := scalar[uuid.UUID](t, h, `SELECT case_id FROM support_requests WHERE id = $1`, receipt["id"])

		got := object(t, console.GET(t, "/v1/admin/cases/"+id.String()).RequireStatus(t, http.StatusOK))
		request, _ := got["support_request"].(map[string]any)
		if request["name"] != "Bilal Ahmed" || request["email"] != "bilal@example.com" || request["topic"] != "account" ||
			request["message"] != "I cannot change the phone number on my account." {
			t.Errorf("support_request = %v, want what was sent", request)
		}
		if user, _ := request["user"].(map[string]any); user["id"] != member.ID.String() {
			t.Errorf("support_request.user = %v, want the account it was sent from", request["user"])
		}
		for _, field := range []string{"opened_by", "subject_user"} {
			if ref, _ := got[field].(map[string]any); ref["id"] != member.ID.String() {
				t.Errorf("%s = %v, want the member", field, got[field])
			}
		}
		if got["type"] != "support_request" || got["status"] != "open" || got["opened_by_kind"] != "user" {
			t.Errorf("case = %v", got)
		}
	})

	t.Run("no such case", func(t *testing.T) {
		requireProblem(t, console.GET(t, "/v1/admin/cases/"+uuid.NewString()), http.StatusNotFound, "not_found")
		requireProblem(t, console.GET(t, "/v1/admin/cases/1042"), http.StatusBadRequest, "validation_failed")
	})
}

func TestCaseNotesAndMessages(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	supporter := h.Staff(t, authz.RoleSupport)
	console := h.SignIn(t, supporter)
	admin := h.SignIn(t, h.Staff(t, authz.RoleAdmin))

	receipt := object(t, h.NewClient().POST(t, "/v1/support/requests", map[string]any{
		"name": "Ayesha Khan", "email": "ayesha.khan@example.com", "topic": "buying",
		"message": "Can I arrange my own inspector to look at the car?",
	}).RequireStatus(t, http.StatusCreated))
	caseID := scalar[uuid.UUID](t, h, `SELECT case_id FROM support_requests WHERE id = $1`, receipt["id"])
	base := "/v1/admin/cases/" + caseID.String()

	t.Run("a note stays with staff", func(t *testing.T) {
		note := "Asked the seller whether an outside inspector may come."
		event := object(t, console.POST(t, base+"/events",
			map[string]any{"body": "  " + note + "  ", "visible_to_parties": false}).RequireStatus(t, http.StatusCreated))
		if event["kind"] != "note" || event["visible_to_parties"] != false || event["body"] != note || event["actor_kind"] != "staff" {
			t.Errorf("event = %v, want an internal note", event)
		}
		if actor, _ := event["actor"].(map[string]any); actor["id"] != supporter.ID.String() {
			t.Errorf("actor = %v, want the member of staff", event["actor"])
		}
		entry := requireAudit(t, h, "case.note_added", caseID.String(), supporter, note)
		if entry.Metadata["event_id"] != event["id"] || entry.Metadata["visible_to_parties"] != false {
			t.Errorf("audit metadata = %v", entry.Metadata)
		}
		if n := scalar[int](t, h, `SELECT count(*) FROM email_messages WHERE template = 'case_message'`); n != 0 {
			t.Errorf("a note sent %d emails, want none", n)
		}
	})

	t.Run("a message is marked as visible and reaches the person by email", func(t *testing.T) {
		message := "Yes: the seller agrees to an inspection on Thursday afternoon."
		event := object(t, console.POST(t, base+"/events",
			map[string]any{"body": message, "visible_to_parties": true}).RequireStatus(t, http.StatusCreated))
		if event["kind"] != "message" || event["visible_to_parties"] != true {
			t.Errorf("event = %v, want a message the person can read", event)
		}
		requireAudit(t, h, "case.message_sent", caseID.String(), supporter, message)

		to := scalar[string](t, h, `SELECT to_address FROM email_messages WHERE template = 'case_message'`)
		body := scalar[string](t, h, `SELECT body_text FROM email_messages WHERE template = 'case_message'`)
		if to != "ayesha.khan@example.com" || !strings.Contains(body, message) {
			t.Errorf("the email went to %q with %q, want the message to the address of the request", to, body)
		}
		h.RunJobs(t)
		if status := scalar[string](t, h, `SELECT status FROM email_messages WHERE template = 'case_message'`); status != "captured" {
			t.Errorf("the email is %s after the worker ran, want it captured by the local mailbox", status)
		}

		// The history says which entries the person can read and which not.
		detail := object(t, console.GET(t, base).RequireStatus(t, http.StatusOK))
		visible := map[string]bool{}
		for _, each := range detail["events"].([]any) {
			entry := each.(map[string]any)
			visible[entry["kind"].(string)] = entry["visible_to_parties"].(bool)
		}
		if len(visible) != 3 || visible["opened"] || visible["note"] || !visible["message"] {
			t.Errorf("visible_to_parties by kind = %v, want only the message marked", visible)
		}
	})

	t.Run("a suspicious-bidding case has nobody to write to", func(t *testing.T) {
		flagged := openCase(t, h, casework.OpenInput{Type: casework.TypeSuspiciousBidding})
		path := "/v1/admin/cases/" + flagged.ID.String() + "/events"
		requireProblem(t, admin.POST(t, path, map[string]any{"body": "We are reviewing your bids.", "visible_to_parties": true}),
			http.StatusUnprocessableEntity, "message_not_allowed")
		admin.POST(t, path, map[string]any{"body": "Same device on both accounts.", "visible_to_parties": false}).
			RequireStatus(t, http.StatusCreated)
		if n := scalar[int](t, h, `SELECT count(*) FROM case_events WHERE case_id = $1 AND visible_to_parties`, flagged.ID); n != 0 {
			t.Errorf("%d party-visible events on a suspicious-bidding case, want none", n)
		}
	})

	t.Run("the parties of a settlement read a message on its page", func(t *testing.T) {
		sold := soldLot(t, h)
		dispute := openCase(t, h, casework.OpenInput{Type: casework.TypeDispute, SettlementID: &sold.SettlementID})
		before := scalar[int](t, h, `SELECT count(*) FROM email_messages`)
		event := object(t, admin.POST(t, "/v1/admin/cases/"+dispute.ID.String()+"/events",
			map[string]any{"body": "We have asked the seller for the service book.", "visible_to_parties": true}).
			RequireStatus(t, http.StatusCreated))
		if event["visible_to_parties"] != true {
			t.Errorf("event = %v, want it visible to the parties", event)
		}
		if after := scalar[int](t, h, `SELECT count(*) FROM email_messages`); after != before {
			t.Errorf("a dispute message queued %d emails, want none: the settlement page shows it", after-before)
		}
	})

	t.Run("a report without an address cannot be written to", func(t *testing.T) {
		c := openCase(t, h, casework.OpenInput{Type: casework.TypeReport})
		requireProblem(t, console.POST(t, "/v1/admin/cases/"+c.ID.String()+"/events",
			map[string]any{"body": "Thank you for the report.", "visible_to_parties": true}),
			http.StatusUnprocessableEntity, "message_not_allowed")
	})

	t.Run("what is sent is checked", func(t *testing.T) {
		for name, body := range map[string]any{
			"no body":          map[string]any{"visible_to_parties": false},
			"blank body":       map[string]any{"body": "   ", "visible_to_parties": false},
			"too long":         map[string]any{"body": strings.Repeat("x", 4001), "visible_to_parties": false},
			"no visibility":    map[string]any{"body": "A note."},
			"an unknown field": map[string]any{"body": "A note.", "visible_to_parties": false, "kind": "decision"},
			"a wrong type":     map[string]any{"body": "A note.", "visible_to_parties": "no"},
			"a NUL character":  map[string]any{"body": "A note\x00 with a hole.", "visible_to_parties": false},
		} {
			response := console.POST(t, base+"/events", body)
			if response.Status != http.StatusBadRequest {
				t.Errorf("%s: status %d, want 400\n%s", name, response.Status, response.Body)
			}
		}
		console.POST(t, base+"/events", map[string]any{"body": strings.Repeat("x", 4000), "visible_to_parties": false}).
			RequireStatus(t, http.StatusCreated)
		requireProblem(t, console.POST(t, "/v1/admin/cases/"+uuid.NewString()+"/events",
			map[string]any{"body": "A note.", "visible_to_parties": false}), http.StatusNotFound, "not_found")
	})
}

// TestCaseMessageWithoutEmail: without an email sender a message to whoever sent a
// support request could not reach them, so it is refused instead of stored as sent.
func TestCaseMessageWithoutEmail(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t, testkit.WithConfig(func(cfg *config.Config) { cfg.MailDriver = config.MailNone }))
	console := h.SignIn(t, h.Staff(t, authz.RoleSupport))
	receipt := object(t, h.NewClient().POST(t, "/v1/support/requests", map[string]any{
		"name": "Ayesha Khan", "email": "ayesha.khan@example.com", "topic": "buying",
		"message": "Can I arrange my own inspector to look at the car?",
	}).RequireStatus(t, http.StatusCreated))
	caseID := scalar[uuid.UUID](t, h, `SELECT case_id FROM support_requests WHERE id = $1`, receipt["id"])
	path := "/v1/admin/cases/" + caseID.String() + "/events"

	refused := console.POST(t, path, map[string]any{"body": "Yes, on Thursday afternoon.", "visible_to_parties": true})
	requireProblem(t, refused, http.StatusUnprocessableEntity, "message_not_allowed")
	if detail, _ := object(t, refused)["detail"].(string); !strings.Contains(detail, "no email sender") {
		t.Errorf("detail = %q, want it to say that there is no email sender", detail)
	}
	if n := scalar[int](t, h, `SELECT count(*) FROM case_events WHERE case_id = $1 AND kind = 'message'`, caseID); n != 0 {
		t.Errorf("the refused message was stored %d times", n)
	}
	console.POST(t, path, map[string]any{"body": "Could not write back: no email here.", "visible_to_parties": false}).
		RequireStatus(t, http.StatusCreated)
}

func TestAssignCase(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	lead := h.Staff(t, authz.RoleSupport)
	console := h.SignIn(t, lead)
	colleague := h.Staff(t, authz.RoleSupport)
	c := reportCase(t, h, liveAuction(t, h), "visitor@example.com")
	path := "/v1/admin/cases/" + c.ID.String() + "/assign"
	assign := func(to any) *testkit.Response {
		return console.POST(t, path, map[string]any{"assignee_id": to, "reason": reason})
	}

	t.Run("to a colleague who can work the case", func(t *testing.T) {
		got := object(t, assign(colleague.ID).RequireStatus(t, http.StatusOK))
		assignee, _ := got["assigned_to"].(map[string]any)
		if assignee["id"] != colleague.ID.String() || assignee["display_name"] != colleague.DisplayName {
			t.Errorf("assigned_to = %v, want the colleague", got["assigned_to"])
		}
		if _, hasEmail := assignee["email"]; hasEmail {
			t.Errorf("assigned_to carries an email address: %v", assignee)
		}
		events := got["events"].([]any)
		last := events[len(events)-1].(map[string]any)
		if last["kind"] != "assignment" || last["body"] != reason || last["visible_to_parties"] != false {
			t.Errorf("the last event = %v, want the assignment with its reason, for staff only", last)
		}
		entry := requireAudit(t, h, "case.assigned", c.ID.String(), lead, reason)
		if entry.Metadata["to"] != colleague.ID.String() || entry.Metadata["from"] != nil {
			t.Errorf("audit metadata = %v, want from nobody to the colleague", entry.Metadata)
		}
	})

	t.Run("assigning the same person again changes and records nothing", func(t *testing.T) {
		assign(colleague.ID).RequireStatus(t, http.StatusOK)
		if n := len(auditEntries(t, h, "case.assigned", c.ID.String())); n != 1 {
			t.Errorf("%d audit entries after a repeated assignment, want still one", n)
		}
	})

	t.Run("only to someone whose role covers the case", func(t *testing.T) {
		suspended := h.Staff(t, authz.RoleSupport)
		exec(t, h, `UPDATE users SET status = 'suspended' WHERE id = $1`, suspended.ID)
		for name, assignee := range map[string]uuid.UUID{
			"a reviewer, who cannot handle reports":  h.Staff(t, authz.RoleReviewer).ID,
			"a finance officer":                      h.Staff(t, authz.RoleFinance).ID,
			"a member who is not staff":              h.VerifiedUser(t).ID,
			"a suspended member of the support team": suspended.ID,
			"an account that does not exist":         uuid.New(),
		} {
			response := assign(assignee)
			if response.Status != http.StatusUnprocessableEntity || response.Code() != "assignee_not_eligible" {
				t.Errorf("%s: got %d %q, want 422 assignee_not_eligible", name, response.Status, response.Code())
			}
		}
		if got := scalar[uuid.UUID](t, h, `SELECT assigned_to FROM cases WHERE id = $1`, c.ID); got != colleague.ID {
			t.Errorf("the case went to %s after refused assignments, want it still with the colleague", got)
		}
	})

	t.Run("back to nobody", func(t *testing.T) {
		got := object(t, assign(nil).RequireStatus(t, http.StatusOK))
		if got["assigned_to"] != nil {
			t.Errorf("assigned_to = %v, want null", got["assigned_to"])
		}
		entries := auditEntries(t, h, "case.assigned", c.ID.String())
		if len(entries) != 2 || entries[1].Metadata["from"] != colleague.ID.String() || entries[1].Metadata["to"] != nil {
			t.Errorf("audit entries = %+v, want a second one from the colleague to nobody", entries)
		}
	})

	t.Run("what is sent is checked", func(t *testing.T) {
		for name, body := range map[string]any{
			"no assignee_id at all": map[string]any{"reason": reason},
			"not a UUID":            map[string]any{"assignee_id": "the-team-lead", "reason": reason},
			"a number":              map[string]any{"assignee_id": 7, "reason": reason},
			"no reason":             map[string]any{"assignee_id": nil},
			"a short reason":        map[string]any{"assignee_id": nil, "reason": "mine"},
			"a reason of spaces":    map[string]any{"assignee_id": nil, "reason": strings.Repeat(" ", 40)},
			"a reason too long":     map[string]any{"assignee_id": nil, "reason": strings.Repeat("x", 1001)},
			"a reason with a NUL":   map[string]any{"assignee_id": nil, "reason": "Taking this over\x00 for the week."},
		} {
			requireStatus(t, name, console.POST(t, path, body), http.StatusBadRequest)
		}
		requireProblem(t, console.POST(t, "/v1/admin/cases/"+uuid.NewString()+"/assign",
			map[string]any{"assignee_id": nil, "reason": reason}), http.StatusNotFound, "not_found")
	})
}

func requireStatus(t *testing.T, name string, response *testkit.Response, want int) {
	t.Helper()
	if response.Status != want {
		t.Errorf("%s: status %d (%s), want %d\n%s", name, response.Status, response.Code(), want, response.Body)
	}
}

func TestSetCaseStatus(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	supporter := h.Staff(t, authz.RoleSupport)
	console := h.SignIn(t, supporter)
	c := reportCase(t, h, liveAuction(t, h), "visitor@example.com")
	path := "/v1/admin/cases/" + c.ID.String() + "/status"
	set := func(status string) *testkit.Response {
		return console.POST(t, path, map[string]any{"status": status, "reason": reason})
	}

	got := object(t, set("in_review").RequireStatus(t, http.StatusOK))
	events := got["events"].([]any)
	last := events[len(events)-1].(map[string]any)
	if got["status"] != "in_review" || last["kind"] != "status_change" || last["body"] != reason {
		t.Errorf("status = %v, last event = %v, want in_review and its status change", got["status"], last)
	}
	if metadata, _ := last["metadata"].(map[string]any); metadata["from"] != "open" || metadata["to"] != "in_review" {
		t.Errorf("the status change's metadata = %v, want from open to in_review", last["metadata"])
	}
	entry := requireAudit(t, h, "case.status_changed", c.ID.String(), supporter, reason)
	if entry.Metadata["from"] != "open" || entry.Metadata["to"] != "in_review" {
		t.Errorf("audit metadata = %v, want from open to in_review", entry.Metadata)
	}

	// The same status again is not a change.
	set("in_review").RequireStatus(t, http.StatusOK)
	if n := len(auditEntries(t, h, "case.status_changed", c.ID.String())); n != 1 {
		t.Errorf("%d audit entries after setting the same status, want still one", n)
	}
	set("awaiting_approval").RequireStatus(t, http.StatusOK)
	set("open").RequireStatus(t, http.StatusOK)
	if n := len(auditEntries(t, h, "case.status_changed", c.ID.String())); n != 3 {
		t.Errorf("%d audit entries after three changes, want three", n)
	}

	// A case is closed by a decision, never by setting a status.
	for _, status := range []string{"resolved", "dismissed", "closed", ""} {
		requireProblem(t, set(status), http.StatusBadRequest, "validation_failed")
	}
	requireStatus(t, "no reason", console.POST(t, path, map[string]any{"status": "in_review"}), http.StatusBadRequest)
	requireProblem(t, console.POST(t, "/v1/admin/cases/"+uuid.NewString()+"/status",
		map[string]any{"status": "in_review", "reason": reason}), http.StatusNotFound, "not_found")
	if status := scalar[string](t, h, `SELECT status FROM cases WHERE id = $1`, c.ID); status != "open" {
		t.Errorf("the case is %s after refused changes, want open", status)
	}
}

func TestResolveCase(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	supporter := h.Staff(t, authz.RoleSupport)
	console := h.SignIn(t, supporter)
	resolve := func(c casework.Case, body map[string]any) *testkit.Response {
		return console.POST(t, "/v1/admin/cases/"+c.ID.String()+"/resolve", body)
	}

	t.Run("with an outcome of its type", func(t *testing.T) {
		c := openCase(t, h, casework.OpenInput{Type: casework.TypeSupportRequest})
		got := object(t, resolve(c, map[string]any{"resolution_code": "answered", "reason": reason}).RequireStatus(t, http.StatusOK))
		resolution, _ := got["resolution"].(map[string]any)
		if got["status"] != "resolved" || resolution["dismissed"] != false || resolution["code"] != "answered" || resolution["reason"] != reason {
			t.Errorf("status %v, resolution %v, want resolved as answered with the reason", got["status"], resolution)
		}
		if by, _ := resolution["resolved_by"].(map[string]any); by["id"] != supporter.ID.String() {
			t.Errorf("resolved_by = %v, want the member of staff", resolution["resolved_by"])
		}
		events := got["events"].([]any)
		if last := events[len(events)-1].(map[string]any); last["kind"] != "decision" || last["body"] != reason {
			t.Errorf("the last event = %v, want the decision", last)
		}
		entry := requireAudit(t, h, "case.resolved", c.ID.String(), supporter, reason)
		if entry.Metadata["resolution_code"] != "answered" || entry.Metadata["case_type"] != "support_request" {
			t.Errorf("audit metadata = %v", entry.Metadata)
		}
		// In the queue the closed case carries its outcome.
		list := console.GET(t, "/v1/admin/cases?status=resolved").RequireStatus(t, http.StatusOK)
		if rows := items(t, list); len(rows) != 1 || rows[0]["resolution_code"] != "answered" || rows[0]["resolved_at"] == nil {
			t.Errorf("the resolved queue = %s", list.Body)
		}
	})

	t.Run("dismissed without an outcome", func(t *testing.T) {
		c := reportCase(t, h, liveAuction(t, h), "visitor@example.com")
		got := object(t, resolve(c, map[string]any{"dismiss": true, "reason": reason}).RequireStatus(t, http.StatusOK))
		resolution, _ := got["resolution"].(map[string]any)
		if got["status"] != "dismissed" || resolution["dismissed"] != true || resolution["code"] != nil {
			t.Errorf("status %v, resolution %v, want dismissed without a code", got["status"], resolution)
		}
		requireAudit(t, h, "case.dismissed", c.ID.String(), supporter, reason)
		if n := len(auditEntries(t, h, "case.resolved", c.ID.String())); n != 0 {
			t.Errorf("a dismissal was also recorded as a resolution")
		}
	})

	t.Run("an outcome of another type is not applicable", func(t *testing.T) {
		c := reportCase(t, h, liveAuction(t, h), "visitor@example.com")
		for _, code := range []string{"answered", "uphold_buyer_refund", "retry", "warn"} {
			requireProblem(t, resolve(c, map[string]any{"resolution_code": code, "reason": reason}),
				http.StatusUnprocessableEntity, "resolution_not_applicable")
		}
		if status := scalar[string](t, h, `SELECT status FROM cases WHERE id = $1`, c.ID); status != "open" {
			t.Errorf("the case is %s after refused outcomes, want open", status)
		}
	})

	t.Run("what is sent is checked", func(t *testing.T) {
		c := openCase(t, h, casework.OpenInput{Type: casework.TypeSupportRequest})
		for name, body := range map[string]map[string]any{
			"neither an outcome nor a dismissal": {"reason": reason},
			"both an outcome and a dismissal":    {"resolution_code": "answered", "dismiss": true, "reason": reason},
			"a code that does not exist":         {"resolution_code": "refund_everyone", "reason": reason},
			"no reason":                          {"resolution_code": "answered"},
			"a short reason":                     {"resolution_code": "answered", "reason": "done"},
			"a deadline with another outcome":    {"resolution_code": "answered", "reason": reason, "payment_due_at": "2030-01-01T00:00:00Z"},
			"a deadline with a dismissal":        {"dismiss": true, "reason": reason, "payment_due_at": "2030-01-01T00:00:00Z"},
			"an unknown field":                   {"resolution_code": "answered", "reason": reason, "refund": true},
		} {
			requireStatus(t, name, resolve(c, body), http.StatusBadRequest)
		}
		if status := scalar[string](t, h, `SELECT status FROM cases WHERE id = $1`, c.ID); status != "open" {
			t.Errorf("the case is %s after invalid requests, want open", status)
		}
		requireProblem(t, console.POST(t, "/v1/admin/cases/"+uuid.NewString()+"/resolve",
			map[string]any{"dismiss": true, "reason": reason}), http.StatusNotFound, "not_found")
	})
}

// TestClosedCaseRefusesChanges: a closed case does not reopen and cannot be
// reassigned, moved or decided again. Its record still takes a follow-up note.
func TestClosedCaseRefusesChanges(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	supporter := h.Staff(t, authz.RoleSupport)
	console := h.SignIn(t, supporter)

	for _, closing := range []map[string]any{
		{"resolution_code": "answered", "reason": reason},
		{"dismiss": true, "reason": reason},
	} {
		c := openCase(t, h, casework.OpenInput{Type: casework.TypeSupportRequest})
		base := "/v1/admin/cases/" + c.ID.String()
		console.POST(t, base+"/resolve", closing).RequireStatus(t, http.StatusOK)
		closed := scalar[string](t, h, `SELECT status FROM cases WHERE id = $1`, c.ID)
		audited := scalar[int](t, h, `SELECT count(*) FROM audit_log WHERE target_id = $1`, c.ID.String())

		requireProblem(t, console.POST(t, base+"/resolve", map[string]any{"resolution_code": "answered", "reason": reason}),
			http.StatusConflict, "case_closed")
		requireProblem(t, console.POST(t, base+"/resolve", map[string]any{"dismiss": true, "reason": reason}),
			http.StatusConflict, "case_closed")
		requireProblem(t, console.POST(t, base+"/status", map[string]any{"status": "open", "reason": reason}),
			http.StatusConflict, "case_closed")
		requireProblem(t, console.POST(t, base+"/assign", map[string]any{"assignee_id": supporter.ID, "reason": reason}),
			http.StatusConflict, "case_closed")
		requireProblem(t, console.POST(t, base+"/assign", map[string]any{"assignee_id": nil, "reason": reason}),
			http.StatusConflict, "case_closed")

		if now := scalar[string](t, h, `SELECT status FROM cases WHERE id = $1`, c.ID); now != closed {
			t.Errorf("the %s case became %s", closed, now)
		}
		if n := scalar[int](t, h, `SELECT count(*) FROM audit_log WHERE target_id = $1`, c.ID.String()); n != audited {
			t.Errorf("refused changes to a closed case wrote %d audit entries", n-audited)
		}

		// A follow-up is part of the record.
		console.POST(t, base+"/events", map[string]any{"body": "The customer called again to say thanks.", "visible_to_parties": false}).
			RequireStatus(t, http.StatusCreated)
		if now := scalar[string](t, h, `SELECT status FROM cases WHERE id = $1`, c.ID); now != closed {
			t.Errorf("a note reopened the case: it is %s", now)
		}
	}
	if left := items(t, console.GET(t, "/v1/admin/cases?active=true").RequireStatus(t, http.StatusOK)); len(left) != 0 {
		t.Errorf("%d closed cases are listed as work to do", len(left))
	}
}

// TestResolveWithoutAResolver: the outcome of a dispute, a default review, a
// settlement exception or a suspicious-bidding case is carried out by the domain
// that owns the type. Where none is connected the case stays open and the caller is
// told that the outcome cannot take effect.
func TestResolveWithoutAResolver(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	console := h.SignIn(t, h.Staff(t, authz.RoleAdmin))

	outcomes := map[casework.Type]string{
		casework.TypeDispute:             "uphold_seller_continue",
		casework.TypeDefaultReview:       "cancel_sale_buyer_default",
		casework.TypeSettlementException: "retry",
		casework.TypeSuspiciousBidding:   "no_action",
	}
	tested := 0
	for caseType, code := range outcomes {
		if !resolverMissing(t, h, caseType) {
			t.Logf("%s cases have a resolver in this build: its refusals are its owner's to test", caseType)
			continue
		}
		tested++
		c := openCase(t, h, casework.OpenInput{Type: caseType})
		path := "/v1/admin/cases/" + c.ID.String() + "/resolve"
		for _, body := range []map[string]any{
			{"resolution_code": code, "reason": reason},
			{"dismiss": true, "reason": reason},
		} {
			refused := console.POST(t, path, body)
			requireProblem(t, refused, http.StatusUnprocessableEntity, "resolution_blocked")
			if detail, _ := object(t, refused)["detail"].(string); !strings.Contains(detail, "Nothing in this deployment") {
				t.Errorf("%s: detail = %q, want it to say that nothing can carry the outcome out", caseType, detail)
			}
		}
		if status := scalar[string](t, h, `SELECT status FROM cases WHERE id = $1`, c.ID); status != "open" {
			t.Errorf("the %s case is %s after a blocked resolution, want open", caseType, status)
		}
		if n := scalar[int](t, h, `SELECT count(*) FROM audit_log WHERE target_id = $1`, c.ID.String()); n != 0 {
			t.Errorf("a blocked resolution of a %s case wrote %d audit entries", caseType, n)
		}
	}
	if tested == 0 {
		t.Skip("every case type has a resolver in this build")
	}
}

// resolverDouble stands in for the resolver of a case type another domain owns.
type resolverDouble struct {
	calls  atomic.Int32
	last   atomic.Pointer[casework.ResolveInput]
	refuse atomic.Bool
}

// installResolver registers a stand-in for the type's resolver and reports whether
// the platform accepted it: it does not when the owning domain registered its own.
func installResolver(h *testkit.Harness, caseType casework.Type) (*resolverDouble, bool) {
	double := &resolverDouble{}
	installed := register(func() {
		h.Deps.Cases.RegisterResolver(caseType, func(ctx context.Context, tx pgx.Tx, c casework.Case, in casework.ResolveInput) error {
			double.calls.Add(1)
			double.last.Store(&in)
			if double.refuse.Load() {
				return apperr.Unprocessable("payout_already_released", "The seller's proceeds have already been released.")
			}
			// What the real resolver does in its own tables stands or falls with
			// the case; a marker row in the case's own timeline shows that here.
			_, err := tx.Exec(ctx, `
				INSERT INTO case_events (case_id, actor_kind, kind, body)
				VALUES ($1, 'system', 'evidence', 'The resolver carried the outcome out.')`, c.ID)
			return err
		})
	})
	return double, installed
}

// TestResolveThroughTheOwnersResolver drives a resolution end to end through a
// registered resolver: the outcome is carried out in the same transaction, the
// resolver's refusal leaves everything as it was, and the new payment deadline of
// extend_deadline reaches the resolver.
func TestResolveThroughTheOwnersResolver(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	disputes, installedDisputes := installResolver(h, casework.TypeDispute)
	defaults, installedDefaults := installResolver(h, casework.TypeDefaultReview)
	if !installedDisputes || !installedDefaults {
		t.Skip("the settlement domain's resolvers are registered in this build; this test needs stand-ins it can steer")
	}
	officer := h.Staff(t, authz.RoleCompliance)
	compliance := h.SignIn(t, officer)
	finance := h.SignIn(t, h.Staff(t, authz.RoleFinance))

	t.Run("the outcome is carried out with the decision", func(t *testing.T) {
		c := openCase(t, h, casework.OpenInput{Type: casework.TypeDispute})
		got := object(t, compliance.POST(t, "/v1/admin/cases/"+c.ID.String()+"/resolve",
			map[string]any{"resolution_code": "uphold_seller_continue", "reason": reason}).RequireStatus(t, http.StatusOK))
		if got["status"] != "resolved" || disputes.calls.Load() != 1 {
			t.Fatalf("status %v after %d resolver calls, want resolved after exactly one", got["status"], disputes.calls.Load())
		}
		if in := disputes.last.Load(); in.Code != "uphold_seller_continue" || in.Reason != reason || in.By != officer.ID || in.Dismiss || in.PaymentDueAt != nil {
			t.Errorf("the resolver was given %+v", *in)
		}
		if n := scalar[int](t, h, `SELECT count(*) FROM case_events WHERE case_id = $1 AND kind = 'evidence'`, c.ID); n != 1 {
			t.Errorf("the resolver's own change was committed %d times, want once", n)
		}
		requireAudit(t, h, "case.resolved", c.ID.String(), officer, reason)
	})

	t.Run("a refusal by the resolver blocks the resolution and changes nothing", func(t *testing.T) {
		c := openCase(t, h, casework.OpenInput{Type: casework.TypeDispute})
		disputes.refuse.Store(true)
		defer disputes.refuse.Store(false)
		refused := compliance.POST(t, "/v1/admin/cases/"+c.ID.String()+"/resolve",
			map[string]any{"resolution_code": "uphold_buyer_refund", "reason": reason})
		requireProblem(t, refused, http.StatusUnprocessableEntity, "resolution_blocked")
		if detail, _ := object(t, refused)["detail"].(string); detail != "The seller's proceeds have already been released." {
			t.Errorf("detail = %q, want the resolver's own words", detail)
		}
		if status := scalar[string](t, h, `SELECT status FROM cases WHERE id = $1`, c.ID); status != "open" {
			t.Errorf("the case is %s after a refused outcome, want open", status)
		}
		if n := scalar[int](t, h, `SELECT count(*) FROM case_events WHERE case_id = $1`, c.ID); n != 1 {
			t.Errorf("the case has %d events after a refused outcome, want only the opening", n)
		}
		if n := len(auditEntries(t, h, "case.resolved", c.ID.String())); n != 0 {
			t.Errorf("a refused outcome was audited as resolved")
		}
	})

	t.Run("extend_deadline carries the new deadline to the resolver", func(t *testing.T) {
		c := openCase(t, h, casework.OpenInput{Type: casework.TypeDefaultReview})
		path := "/v1/admin/cases/" + c.ID.String() + "/resolve"
		requireProblem(t, finance.POST(t, path, map[string]any{"resolution_code": "extend_deadline", "reason": reason}),
			http.StatusBadRequest, "validation_failed")
		requireProblem(t, finance.POST(t, path, map[string]any{
			"resolution_code": "extend_deadline", "reason": reason, "payment_due_at": "tomorrow"}),
			http.StatusBadRequest, "validation_failed")
		past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
		requireProblem(t, finance.POST(t, path, map[string]any{
			"resolution_code": "extend_deadline", "reason": reason, "payment_due_at": past}),
			http.StatusBadRequest, "validation_failed")
		if defaults.calls.Load() != 0 {
			t.Fatalf("the resolver ran %d times for invalid requests", defaults.calls.Load())
		}

		due := time.Now().Add(72 * time.Hour).UTC().Truncate(time.Second)
		finance.POST(t, path, map[string]any{
			"resolution_code": "extend_deadline", "reason": reason, "payment_due_at": due.Format(time.RFC3339),
		}).RequireStatus(t, http.StatusOK)
		in := defaults.last.Load()
		if in == nil || in.PaymentDueAt == nil || !in.PaymentDueAt.Equal(due) || in.Code != "extend_deadline" {
			t.Fatalf("the resolver was given %+v, want the deadline %s", in, due)
		}
		entries := auditEntries(t, h, "case.resolved", c.ID.String())
		if len(entries) != 1 || entries[0].Metadata["payment_due_at"] != due.Format(time.RFC3339) {
			t.Errorf("audit entries = %+v, want one with the new deadline", entries)
		}
	})
}

// TestConcurrentResolutionsCloseACaseOnce: several members of staff decide the same
// case at the same moment. One decision stands, with one audit entry and one entry
// in the history; the others are told that the case is closed.
func TestConcurrentResolutionsCloseACaseOnce(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)

	const rounds = 6
	for round := range rounds {
		c := openCase(t, h, casework.OpenInput{Type: casework.TypeSupportRequest})
		bodies := []map[string]any{
			{"resolution_code": "answered", "reason": reason},
			{"dismiss": true, "reason": reason},
			{"resolution_code": "answered", "reason": reason},
		}
		clients := make([]*testkit.Client, len(bodies))
		for i := range clients {
			clients[i] = h.SignIn(t, h.Staff(t, authz.RoleSupport))
		}
		responses := make([]*testkit.Response, len(bodies))
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i, client := range clients {
			wg.Go(func() {
				<-start
				responses[i] = client.POST(t, "/v1/admin/cases/"+c.ID.String()+"/resolve", bodies[i])
			})
		}
		close(start)
		wg.Wait()

		closed := 0
		for _, response := range responses {
			switch {
			case response.Status == http.StatusOK:
				closed++
			case response.Status == http.StatusConflict && response.Code() == "case_closed":
			default:
				t.Fatalf("round %d: a decision got %d %q\n%s", round, response.Status, response.Code(), response.Body)
			}
		}
		if closed != 1 {
			t.Fatalf("round %d: %d decisions succeeded, want exactly one", round, closed)
		}
		audited := len(auditEntries(t, h, "case.resolved", c.ID.String())) + len(auditEntries(t, h, "case.dismissed", c.ID.String()))
		decisions := scalar[int](t, h, `SELECT count(*) FROM case_events WHERE case_id = $1 AND kind = 'decision'`, c.ID)
		if audited != 1 || decisions != 1 {
			t.Fatalf("round %d: %d audit entries and %d decisions in the history, want one of each", round, audited, decisions)
		}
	}
}
