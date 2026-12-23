package admin_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/ratelimit"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

const supportPath = "/v1/support/requests"

// supportForm is a valid submission; a test changes the field it is about.
func supportForm(changes map[string]any) map[string]any {
	form := map[string]any{
		"name":    "Ayesha Khan",
		"email":   "ayesha.khan@example.com",
		"topic":   "buying",
		"message": "Can I arrange my own inspector to look at Lot 024 before the auction ends?",
	}
	for field, value := range changes {
		if value == nil {
			delete(form, field)
		} else {
			form[field] = value
		}
	}
	return form
}

// submit sends the form as a visitor's browser does.
func submit(t *testing.T, client *testkit.Client, form any) *testkit.Response {
	t.Helper()
	return client.POST(t, supportPath, form, visitorOptions(t, client)...)
}

func TestSupportRequest(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)

	t.Run("from a visitor", func(t *testing.T) {
		form := supportForm(map[string]any{"name": "  Ayesha Khan "})
		receipt := object(t, submit(t, h.NewClient(), form).RequireStatus(t, http.StatusCreated))
		id, _ := uuid.Parse(receipt["id"].(string))
		caseNumber := number(t, receipt["case_number"])
		if caseNumber < 1001 || receipt["created_at"] == nil || receipt["acknowledgement"] != "captured" {
			t.Fatalf("receipt = %v, want a case number and an acknowledgement kept by the local mailbox", receipt)
		}

		// The request is stored as sent, trimmed, and linked to its case.
		var (
			name, email, topic, message string
			userID, caseID              *uuid.UUID
		)
		if err := h.Pool.QueryRow(testContext(t),
			`SELECT name, email, topic, message, user_id, case_id FROM support_requests WHERE id = $1`, id).
			Scan(&name, &email, &topic, &message, &userID, &caseID); err != nil {
			t.Fatal(err)
		}
		if name != "Ayesha Khan" || email != "ayesha.khan@example.com" || topic != "buying" || message != form["message"] || userID != nil || caseID == nil {
			t.Fatalf("stored request = %q %q %q %q user %v case %v", name, email, topic, message, userID, caseID)
		}
		var (
			caseType, status, title, summary, openedByKind string
			number                                         int64
			openedBy, subject                              *uuid.UUID
		)
		if err := h.Pool.QueryRow(testContext(t), `
			SELECT type, status, title, summary, opened_by_kind, case_number, opened_by_user_id, subject_user_id
			FROM cases WHERE id = $1`, caseID).
			Scan(&caseType, &status, &title, &summary, &openedByKind, &number, &openedBy, &subject); err != nil {
			t.Fatal(err)
		}
		if caseType != "support_request" || status != "open" || number != caseNumber || openedByKind != "user" || openedBy != nil || subject != nil {
			t.Errorf("case = %s %s number %d opened by %v (%s), want an open support request with the receipt's number", caseType, status, number, openedBy, openedByKind)
		}
		// The title names the topic and nobody; the summary is the start of the message.
		if title != "Support request about buying" || !strings.HasPrefix(form["message"].(string), strings.TrimSuffix(summary, "…")) {
			t.Errorf("title %q, summary %q", title, summary)
		}

		// The acknowledgement goes to the address given and repeats nothing typed.
		var to, subjectLine, body string
		if err := h.Pool.QueryRow(testContext(t),
			`SELECT to_address, subject, body_text FROM email_messages WHERE dedupe_key = $1`,
			"support_request_received:"+id.String()).Scan(&to, &subjectLine, &body); err != nil {
			t.Fatalf("the acknowledgement: %v", err)
		}
		if to != "ayesha.khan@example.com" || !strings.Contains(subjectLine, fmt.Sprint(caseNumber)) || !strings.Contains(body, fmt.Sprint(caseNumber)) {
			t.Errorf("acknowledgement to %q: %q", to, subjectLine)
		}
		if strings.Contains(body, "Ayesha") || strings.Contains(body, "inspector") {
			t.Errorf("the acknowledgement echoes what was typed: %q", body)
		}
		h.RunJobs(t)
		if status := scalar[string](t, h, `SELECT status FROM email_messages WHERE dedupe_key = $1`, "support_request_received:"+id.String()); status != "captured" {
			t.Errorf("the acknowledgement is %s after the worker ran, want captured", status)
		}

		// The audit entry says that a case was opened, not who wrote or what.
		entries := auditEntries(t, h, "case.opened", caseID.String())
		if len(entries) != 1 || entries[0].Actor != nil || entries[0].ActorKind != "user" || entries[0].Metadata["topic"] != "buying" {
			t.Fatalf("audit entries = %+v, want one by a visitor", entries)
		}
		raw := fmt.Sprint(entries[0].Metadata)
		if strings.Contains(raw, "ayesha") || strings.Contains(raw, "Ayesha") || strings.Contains(raw, "inspector") {
			t.Errorf("the audit entry carries the sender or the message: %s", raw)
		}
	})

	t.Run("from a signed-in account", func(t *testing.T) {
		member := h.VerifiedUser(t)
		client := h.SignIn(t, member)
		// A session makes this a request like any other: without its token it is refused.
		requireProblem(t, client.POST(t, supportPath, supportForm(nil), testkit.WithoutCSRF()), http.StatusForbidden, "csrf_invalid")

		receipt := object(t, client.POST(t, supportPath, supportForm(map[string]any{"topic": "account"})).RequireStatus(t, http.StatusCreated))
		var requestUser, subject, openedBy *uuid.UUID
		if err := h.Pool.QueryRow(testContext(t), `
			SELECT s.user_id, c.subject_user_id, c.opened_by_user_id
			FROM support_requests s JOIN cases c ON c.id = s.case_id WHERE s.id = $1`, receipt["id"]).
			Scan(&requestUser, &subject, &openedBy); err != nil {
			t.Fatal(err)
		}
		for name, got := range map[string]*uuid.UUID{"the request": requestUser, "the case's subject": subject, "the case's opener": openedBy} {
			if got == nil || *got != member.ID {
				t.Errorf("%s is linked to %v, want the member", name, got)
			}
		}
		if n := scalar[int](t, h, `SELECT count(*) FROM support_requests WHERE user_id = $1`, member.ID); n != 1 {
			t.Errorf("%d requests stored for the member, want one: the refused one must leave nothing", n)
		}
	})
}

// TestSupportRequestLimits: every field has a size, the body has one too, and what
// is refused is not stored.
func TestSupportRequestLimits(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	visitor := h.NewClient()
	stored := func() int { return scalar[int](t, h, `SELECT count(*) FROM support_requests`) }

	refused := map[string]struct {
		form  any
		field string
	}{
		"no name":                   {supportForm(map[string]any{"name": nil}), "name"},
		"a blank name":              {supportForm(map[string]any{"name": "   "}), "name"},
		"a name of 121 characters":  {supportForm(map[string]any{"name": strings.Repeat("n", 121)}), "name"},
		"a name over two lines":     {supportForm(map[string]any{"name": "Ayesha\nKhan"}), "name"},
		"no email":                  {supportForm(map[string]any{"email": nil}), "email"},
		"not an email address":      {supportForm(map[string]any{"email": "ayesha.khan"}), "email"},
		"an address with a name":    {supportForm(map[string]any{"email": "Ayesha <ayesha.khan@example.com>"}), "email"},
		"an address with a header":  {supportForm(map[string]any{"email": "a@example.com\r\nBcc: all@example.com"}), "email"},
		"two addresses":             {supportForm(map[string]any{"email": "a@example.com, b@example.com"}), "email"},
		"an address too long":       {supportForm(map[string]any{"email": strings.Repeat("a", 245) + "@example.com"}), "email"},
		"an address with spaces":    {supportForm(map[string]any{"email": " ayesha.khan@example.com "}), "email"},
		"a padded name of 121":      {supportForm(map[string]any{"name": strings.Repeat("n", 119) + "  "}), "name"},
		"no topic":                  {supportForm(map[string]any{"topic": nil}), "topic"},
		"an unknown topic":          {supportForm(map[string]any{"topic": "complaints"}), "topic"},
		"no message":                {supportForm(map[string]any{"message": nil}), "message"},
		"a message of 9 characters": {supportForm(map[string]any{"message": "Too short"}), "message"},
		"a padded short message":    {supportForm(map[string]any{"message": "   short     "}), "message"},
		"a message of 4001":         {supportForm(map[string]any{"message": strings.Repeat("m", 4001)}), "message"},
		"an unknown field":          {supportForm(map[string]any{"priority": "urgent"}), "priority"},
		"a number for a name":       {supportForm(map[string]any{"name": 42}), "name"},
	}
	for name, test := range refused {
		response := submit(t, visitor, test.form)
		if response.Status != http.StatusBadRequest || response.Code() != "validation_failed" {
			t.Errorf("%s: got %d %q, want 400 validation_failed\n%s", name, response.Status, response.Code(), response.Body)
			continue
		}
		named := false
		for _, problem := range object(t, response)["errors"].([]any) {
			named = named || problem.(map[string]any)["field"] == test.field
		}
		if !named {
			t.Errorf("%s: the problem does not name the field %q: %s", name, test.field, response.Body)
		}
	}
	// Every problem of a submission is reported at once.
	all := submit(t, visitor, map[string]any{"name": "", "email": "nobody", "topic": "x", "message": "hi"})
	if problems, _ := object(t, all)["errors"].([]any); all.Status != http.StatusBadRequest || len(problems) != 4 {
		t.Errorf("a submission with four invalid fields: %d %s", all.Status, all.Body)
	}
	if n := stored(); n != 0 {
		t.Fatalf("%d refused submissions were stored", n)
	}

	// The largest and smallest values the contract allows are accepted.
	accepted := map[string]any{
		"a name of 120 characters":  supportForm(map[string]any{"name": strings.Repeat("n", 120)}),
		"a message of 10":           supportForm(map[string]any{"message": "Ten chars."}),
		"a message of 4000":         supportForm(map[string]any{"message": strings.Repeat("m", 4000)}),
		"a message of 4000 letters": supportForm(map[string]any{"message": strings.Repeat("گ", 4000)}),
		"an address of 254":         supportForm(map[string]any{"email": strings.Repeat("a", 60) + "@" + strings.Repeat("b", 189) + ".com"}),
	}
	for name, form := range accepted {
		if response := submit(t, visitor, form); response.Status != http.StatusCreated {
			t.Errorf("%s: status %d, want 201\n%s", name, response.Status, response.Body)
		}
	}
	if n := stored(); n != len(accepted) {
		t.Errorf("%d submissions stored, want the %d valid ones", n, len(accepted))
	}

	// Not JSON, not an object, and far too large.
	requireProblem(t, visitor.POST(t, supportPath, testkit.RawBody{ContentType: "text/plain", Data: []byte("help")}, visitorOptions(t, visitor)...),
		http.StatusUnsupportedMediaType, "unsupported_media_type")
	requireProblem(t, visitor.POST(t, supportPath, testkit.RawBody{ContentType: "application/json", Data: []byte(`["help"]`)}, visitorOptions(t, visitor)...),
		http.StatusBadRequest, "invalid_json")
	requireProblem(t, submit(t, visitor, supportForm(map[string]any{"message": strings.Repeat("m", 70_000)})),
		http.StatusRequestEntityTooLarge, "payload_too_large")
	if n := stored(); n != len(accepted) {
		t.Errorf("a malformed submission was stored")
	}
}

// TestSupportRequestRateLimit: the form is limited per client address, as the
// production policy has it, and a limited submission leaves nothing behind.
func TestSupportRequestRateLimit(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t, testkit.WithRealRateLimits())
	visitor := h.NewClient()
	options := visitorOptions(t, visitor)

	for i := range ratelimit.SupportForm.Limit {
		if response := visitor.POST(t, supportPath, supportForm(nil), options...); response.Status != http.StatusCreated {
			t.Fatalf("submission %d of %d: status %d\n%s", i+1, ratelimit.SupportForm.Limit, response.Status, response.Body)
		}
	}
	limited := visitor.POST(t, supportPath, supportForm(nil), options...)
	requireProblem(t, limited, http.StatusTooManyRequests, "rate_limited")
	if limited.Header.Get("Retry-After") == "" || object(t, limited)["retry_after_seconds"] == nil {
		t.Errorf("the refusal does not say when to try again: %v %s", limited.Header, limited.Body)
	}
	// Invalid submissions count as well: the limit is on asking, not on succeeding.
	requireProblem(t, visitor.POST(t, supportPath, map[string]any{}, options...), http.StatusTooManyRequests, "rate_limited")
	if n := scalar[int](t, h, `SELECT count(*) FROM support_requests`); n != ratelimit.SupportForm.Limit {
		t.Errorf("%d submissions stored, want the %d the limit let through", n, ratelimit.SupportForm.Limit)
	}
	if n := scalar[int](t, h, `SELECT count(*) FROM cases`); n != ratelimit.SupportForm.Limit {
		t.Errorf("%d cases opened, want %d", n, ratelimit.SupportForm.Limit)
	}

	// Another address has its own allowance.
	other := h.NewClient()
	other.POST(t, supportPath, supportForm(nil), visitorOptions(t, other)...).RequireStatus(t, http.StatusCreated)
}

// TestSupportRequestWithoutEmail: where no email sender is configured the request
// is still stored and its case opened, and the receipt says that no acknowledgement
// was sent instead of implying one.
func TestSupportRequestWithoutEmail(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t, testkit.WithConfig(func(cfg *config.Config) { cfg.MailDriver = config.MailNone }))

	receipt := object(t, submit(t, h.NewClient(), supportForm(nil)).RequireStatus(t, http.StatusCreated))
	if receipt["acknowledgement"] != "unavailable" {
		t.Errorf("acknowledgement = %v, want unavailable", receipt["acknowledgement"])
	}
	if number(t, receipt["case_number"]) < 1001 {
		t.Errorf("receipt = %v, want the case number all the same", receipt)
	}
	if n := scalar[int](t, h, `SELECT count(*) FROM email_messages`); n != 0 {
		t.Errorf("%d emails were queued for a sender that does not exist", n)
	}
	if n := scalar[int](t, h, `SELECT count(*) FROM jobs WHERE kind = 'mail.deliver_email'`); n != 0 {
		t.Errorf("%d delivery jobs were queued for a sender that does not exist", n)
	}
	caseID := scalar[uuid.UUID](t, h, `SELECT case_id FROM support_requests WHERE id = $1`, receipt["id"])
	entries := auditEntries(t, h, "case.opened", caseID.String())
	if len(entries) != 1 || entries[0].Metadata["acknowledgement"] != "unavailable" {
		t.Errorf("audit entries = %+v, want the missing acknowledgement on the record", entries)
	}
}
