package admin_test

import (
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// record appends an audit entry the way every domain does.
func record(t *testing.T, h *testkit.Harness, entry audit.Entry) {
	t.Helper()
	if err := audit.Record(testContext(t), h.Pool, entry); err != nil {
		t.Fatalf("recording %s: %v", entry.Action, err)
	}
}

// auditIDs lists the entry ids of a page, in order.
func auditIDs(t *testing.T, response *testkit.Response) []int64 {
	t.Helper()
	var ids []int64
	for _, item := range items(t, response) {
		ids = append(ids, number(t, item["id"]))
	}
	return ids
}

func TestAuditLogViewer(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	admin := h.Staff(t, authz.RoleAdmin)
	console := h.SignIn(t, admin)
	manager := h.Staff(t, authz.RoleAuctionManager)
	auction, listing := uuid.NewString(), uuid.NewString()

	// Three entries by three kinds of actor. The first carries what a careless
	// caller might put into metadata.
	record(t, h, audit.Entry{
		ActorUserID: &manager.ID, ActorKind: audit.ActorStaff, ActorRoles: manager.Roles,
		Action: audit.ActionAuctionPublished, TargetType: audit.TargetAuction, TargetID: auction,
		Reason: "Listing approved and the seller confirmed the one-week schedule.",
		Metadata: map[string]any{
			"lot_number": 24, "reserve_minor": 912345600, "vin": "JHMFC1F30KX012345",
			"payout": map[string]any{"iban": "PK36ALDR0000001234567890", "iban_last4": "7890"},
		},
		RequestID: "REQUEST-ID-0001", IP: netip.MustParseAddr("203.0.113.24"),
	})
	record(t, h, audit.Entry{
		ActorKind: audit.ActorSystem, Action: audit.ActionAuctionStarted, TargetType: audit.TargetAuction, TargetID: auction,
	})
	record(t, h, audit.Entry{
		ActorKind: audit.ActorProvider, Action: audit.ActionPaymentSucceeded, TargetType: audit.TargetPaymentOrder, TargetID: listing,
	})

	t.Run("newest first, with the actor and redacted metadata", func(t *testing.T) {
		list := console.GET(t, "/v1/admin/audit-log?target_type=auction&target_id="+auction).RequireStatus(t, http.StatusOK)
		entries := items(t, list)
		if len(entries) != 2 || entries[0]["action"] != "auction.started" || entries[1]["action"] != "auction.published" {
			t.Fatalf("entries = %s, want the start and then the publication", list.Body)
		}
		if object(t, list)["next_before"] != nil {
			t.Errorf("next_before = %v on the only page, want null", object(t, list)["next_before"])
		}

		published := entries[1]
		actor, _ := published["actor"].(map[string]any)
		if actor["id"] != manager.ID.String() || actor["email"] != manager.Email || published["actor_kind"] != "staff" {
			t.Errorf("actor = %v (%v), want the auction manager", published["actor"], published["actor_kind"])
		}
		if roles, _ := published["actor_roles"].([]any); len(roles) != 1 || roles[0] != authz.RoleAuctionManager {
			t.Errorf("actor_roles = %v", published["actor_roles"])
		}
		if published["reason"] != "Listing approved and the seller confirmed the one-week schedule." ||
			published["request_id"] != "REQUEST-ID-0001" || published["ip"] != "203.0.113.24" {
			t.Errorf("entry = %v", published)
		}
		// What was confidential was replaced when the entry was written; the
		// viewer has nothing to hide because nothing was stored.
		metadata, _ := published["metadata"].(map[string]any)
		payout, _ := metadata["payout"].(map[string]any)
		if metadata["reserve_minor"] != audit.Redacted || metadata["vin"] != audit.Redacted || payout["iban"] != audit.Redacted {
			t.Errorf("metadata = %v, want the reserve, the chassis number and the account number redacted", metadata)
		}
		if number(t, metadata["lot_number"]) != 24 || payout["iban_last4"] != "7890" {
			t.Errorf("metadata = %v, want the lot number and the last four characters kept", metadata)
		}
		for _, secret := range []string{"912345600", "JHMFC1F30KX012345", "PK36ALDR0000001234567890"} {
			if strings.Contains(string(list.Body), secret) {
				t.Errorf("the audit log shows %s", secret)
			}
		}

		started := entries[0]
		if started["actor"] != nil || started["actor_kind"] != "system" || started["reason"] != nil ||
			started["request_id"] != nil || started["ip"] != nil {
			t.Errorf("the system's entry = %v, want no actor, reason, request or address", started)
		}
		if roles, isList := started["actor_roles"].([]any); !isList || len(roles) != 0 {
			t.Errorf("actor_roles of the system's entry = %v, want an empty list", started["actor_roles"])
		}
	})

	t.Run("filters", func(t *testing.T) {
		tests := []struct {
			query string
			want  []string
		}{
			{"action=auction.published", []string{"auction.published"}},
			{"actor=" + manager.ID.String(), []string{"auction.published"}},
			{"target_type=payment_order", []string{"payment.succeeded"}},
			{"target_type=auction&action=auction.started", []string{"auction.started"}},
			{"target_type=auction&target_id=" + uuid.NewString(), nil},
			{"actor=" + uuid.NewString(), nil},
		}
		for _, test := range tests {
			var got []string
			for _, entry := range items(t, console.GET(t, "/v1/admin/audit-log?"+test.query).RequireStatus(t, http.StatusOK)) {
				got = append(got, entry["action"].(string))
			}
			if strings.Join(got, ",") != strings.Join(test.want, ",") {
				t.Errorf("?%s lists %v, want %v", test.query, got, test.want)
			}
		}
		for _, query := range []string{
			"target_id=" + auction, // without the kind of record it means nothing
			"target_type=Auction", "target_type=auction%3Bdrop", "target_type=listing+reviews", "target_type=" + strings.Repeat("a", 41),
			"target_type=auction&target_id=" + strings.Repeat("9", 65), "target_type=auction&target_id=a%00b",
			"actor=the-manager", "action=published", "action=Auction.Published", "action=" + strings.Repeat("a.", 41),
			"before=0", "before=-5", "before=abc", "limit=0", "limit=201", "limit=many",
		} {
			requireProblem(t, console.GET(t, "/v1/admin/audit-log?"+query), http.StatusBadRequest, "validation_failed")
		}
	})

	t.Run("pages by entry id stay exact while the log grows", func(t *testing.T) {
		target := uuid.NewString()
		for i := range 5 {
			record(t, h, audit.Entry{
				ActorKind: audit.ActorSystem, Action: "test.step_recorded", TargetType: "test_record", TargetID: target,
				Metadata: map[string]any{"step": i},
			})
		}
		base := "/v1/admin/audit-log?target_type=test_record&target_id=" + target + "&limit=2"
		var seen []int64
		next := ""
		for pages := 0; ; pages++ {
			if pages > 3 {
				t.Fatalf("still paging after %d pages: %v", pages, seen)
			}
			page := console.GET(t, base+next).RequireStatus(t, http.StatusOK)
			ids := auditIDs(t, page)
			seen = append(seen, ids...)
			// Entries written between two pages do not shift the next page.
			record(t, h, audit.Entry{
				ActorKind: audit.ActorSystem, Action: "test.step_recorded", TargetType: "test_record", TargetID: target,
			})
			cursor := object(t, page)["next_before"]
			if cursor == nil {
				break
			}
			if number(t, cursor) != ids[len(ids)-1] {
				t.Fatalf("next_before = %v, want the id of the page's last entry %d", cursor, ids[len(ids)-1])
			}
			next = fmt.Sprintf("&before=%d", number(t, cursor))
		}
		if len(seen) != 5 {
			t.Fatalf("paging returned %d entries (%v), want the five that existed when it began", len(seen), seen)
		}
		for i := 1; i < len(seen); i++ {
			if seen[i] >= seen[i-1] {
				t.Fatalf("ids are not strictly descending: %v", seen)
			}
		}
		// A page that is exactly full, with nothing older, says so.
		oldest := console.GET(t, fmt.Sprintf("%s&before=%d", base, seen[2])).RequireStatus(t, http.StatusOK)
		if ids := auditIDs(t, oldest); len(ids) != 2 || object(t, oldest)["next_before"] != nil {
			t.Errorf("the last full page = %s, want two entries and no next_before", oldest.Body)
		}
	})

	t.Run("reading the log is itself recorded", func(t *testing.T) {
		before := len(auditEntries(t, h, "audit_log.viewed", ""))
		page := console.GET(t, "/v1/admin/audit-log?action=auction.published&limit=10").RequireStatus(t, http.StatusOK)
		views := auditEntries(t, h, "audit_log.viewed", "")
		if len(views) != before+1 {
			t.Fatalf("%d view entries after one more reading, want %d", len(views), before+1)
		}
		view := views[len(views)-1]
		if view.Actor == nil || *view.Actor != admin.ID || view.ActorKind != "staff" || view.Metadata["filter_action"] != "auction.published" {
			t.Errorf("the view entry = %+v, want it by the admin with the filter used", view)
		}
		// The page was read before its own reading was written.
		for _, id := range auditIDs(t, page) {
			if id == view.ID {
				t.Errorf("a page contains the entry about its own reading")
			}
		}
		// And the next reader sees that someone looked.
		latest := items(t, console.GET(t, "/v1/admin/audit-log?action=audit_log.viewed&limit=1").RequireStatus(t, http.StatusOK))
		if len(latest) != 1 || number(t, latest[0]["id"]) != view.ID {
			t.Errorf("the newest view entry = %v, want entry %d", latest, view.ID)
		}
	})
}

// TestAuditLogCannotBeChanged: the API has no operation that edits or removes an
// entry, and the database refuses both to every role, the table's owner included.
func TestAuditLogCannotBeChanged(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	console := h.SignIn(t, h.Staff(t, authz.RoleAdmin))
	record(t, h, audit.Entry{
		ActorKind: audit.ActorSystem, Action: audit.ActionAuctionClosed, TargetType: audit.TargetAuction, TargetID: uuid.NewString(),
		Metadata: map[string]any{"result": "sold"},
	})
	id := scalar[int64](t, h, `SELECT max(id) FROM audit_log`)
	entry := fmt.Sprintf("/v1/admin/audit-log/%d", id)

	t.Run("no operation edits or deletes", func(t *testing.T) {
		body := map[string]any{"reason": "Tidying up the record."}
		for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
			var payload any
			if method != http.MethodDelete {
				payload = body
			}
			requireProblem(t, console.Do(t, method, "/v1/admin/audit-log", payload), http.StatusMethodNotAllowed, "method_not_allowed")
			requireProblem(t, console.Do(t, method, entry, payload), http.StatusNotFound, "not_found")
		}
		requireProblem(t, console.GET(t, entry), http.StatusNotFound, "not_found")
	})

	t.Run("the database refuses UPDATE, DELETE and TRUNCATE", func(t *testing.T) {
		ctx := testContext(t)
		before := scalar[string](t, h, `SELECT md5(string_agg(a::text, '|' ORDER BY id)) FROM audit_log a`)
		for name, statement := range map[string]string{
			"UPDATE of a reason":    `UPDATE audit_log SET reason = 'rewritten' WHERE id = $1`,
			"UPDATE of metadata":    `UPDATE audit_log SET metadata = '{}' WHERE id = $1`,
			"UPDATE of the actor":   `UPDATE audit_log SET actor_user_id = NULL, actor_kind = 'system' WHERE id = $1`,
			"UPDATE without change": `UPDATE audit_log SET action = action WHERE id = $1`,
			"DELETE":                `DELETE FROM audit_log WHERE id = $1`,
		} {
			_, err := h.Pool.Exec(ctx, statement, id)
			if !pg.IsRestrictViolation(err) {
				t.Errorf("%s: err = %v, want the append-only trigger's refusal", name, err)
			}
		}
		if _, err := h.Pool.Exec(ctx, `DELETE FROM audit_log`); !pg.IsRestrictViolation(err) {
			t.Errorf("DELETE of everything: err = %v, want the append-only trigger's refusal", err)
		}
		if _, err := h.Pool.Exec(ctx, `TRUNCATE audit_log`); !pg.IsRestrictViolation(err) {
			t.Errorf("TRUNCATE: err = %v, want the append-only trigger's refusal", err)
		}
		if after := scalar[string](t, h, `SELECT md5(string_agg(a::text, '|' ORDER BY id)) FROM audit_log a`); after != before {
			t.Errorf("the audit log changed under refused statements")
		}
	})
}
