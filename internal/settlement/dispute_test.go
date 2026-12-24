package settlement_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// Either party can raise a dispute, before or after payment. It holds the
// settlement, opens one case, tells both parties and shares the reason but not
// what was written.
func TestEitherPartyCanRaiseADispute(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		by   string
		paid bool
		back string
	}{
		{"the buyer after payment", "buyer", true, "paid"},
		{"the seller after payment", "seller", true, "paid"},
		{"the buyer before payment", "buyer", false, "awaiting_payment"},
		{"the seller before payment", "seller", false, "awaiting_payment"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			h := newApp(t)
			s, elsewhere := newSale(t, h), newSale(t, h)
			if test.paid {
				pay(t, h, s)
			}
			opener, other := s.Buyer, s.Seller
			if test.by == "seller" {
				opener, other = s.Seller, s.Buyer
			}
			client, counterpart := h.SignIn(t, opener), h.SignIn(t, other)
			path := settlementPath(s.ID, "/disputes")
			const story = "The odometer reads 52,180 km; the lot page says 38,400 km."

			// Evidence must be the caller's own dispute evidence for this sale.
			for name, asset := range map[string]uuid.UUID{
				"the other party's file":   evidence(t, h, other, s.ID, "dispute_evidence"),
				"a file of another sale":   evidence(t, h, elsewhere.Buyer, elsewhere.ID, "dispute_evidence"),
				"a file for the handover":  evidence(t, h, opener, s.ID, "handover_evidence"),
				"a file that is not there": uuid.New(),
			} {
				answer := client.POST(t, path, map[string]any{"reason_code": "not_as_described", "details": story, "evidence_asset_ids": []uuid.UUID{asset}})
				if answer.Status != http.StatusBadRequest || answer.Code() != "validation_failed" {
					t.Errorf("%s as evidence was answered %d %q", name, answer.Status, answer.Code())
				}
			}
			if status := settlementStatus(t, h, s.ID); status != test.back {
				t.Fatalf("a refused dispute left the settlement %s", status)
			}

			photo := evidence(t, h, opener, s.ID, "dispute_evidence")
			opened := object(t, client.POST(t, path, map[string]any{
				"reason_code": "not_as_described", "details": story, "evidence_asset_ids": []uuid.UUID{photo},
			}).RequireStatus(t, http.StatusCreated))
			if opened["status"] != "open" || opened["opened_by"] != test.by || opened["details"] != story || opened["resolution"] != nil {
				t.Fatalf("the dispute as opened = %v", opened)
			}
			caseID := caseOf(t, h, s.ID, casework.TypeDispute)
			if back := one[string](t, h, `SELECT status_before_hold FROM settlements WHERE id = $1 AND status = 'disputed'`, s.ID); back != test.back {
				t.Fatalf("the settlement would return to %q, want %q", back, test.back)
			}
			if audited(t, h, "case.opened", caseID.String()) != 1 {
				t.Error("opening the dispute was not audited")
			}
			for _, user := range []testkit.User{s.Buyer, s.Seller} {
				if !contains(notices(t, h, user), "dispute_opened") {
					t.Errorf("%s was not told of the dispute", user.DisplayName)
				}
			}
			if n := one[int](t, h, `SELECT count(*) FROM case_events WHERE case_id = $1 AND kind = 'evidence' AND metadata->>'asset_id' = $2`, caseID, photo.String()); n != 1 {
				t.Errorf("the evidence is attached to the case %d times", n)
			}

			// The other party learns of the dispute and its reason, not of its wording.
			answer := counterpart.GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK)
			view := object(t, answer)
			if text(t, view, "dispute", "reason_code") != "not_as_described" || at(t, view, "dispute", "details") != nil || strings.Contains(string(answer.Body), "52,180") {
				t.Fatalf("the other party reads the dispute as %v", view["dispute"])
			}
			// One dispute at a time, for either party.
			for _, c := range []*testkit.Client{client, counterpart} {
				requireProblem(t, c.POST(t, path, map[string]any{"reason_code": "other", "details": "A second one while the first is open."}),
					http.StatusConflict, "dispute_already_open")
			}
			// The buyer cannot pay while it is open.
			if !test.paid {
				buyer := h.SignIn(t, s.Buyer)
				requireProblem(t, buyer.POST(t, settlementPath(s.ID, "/checkout"), nil), http.StatusConflict, "settlement_not_payable")
				if got := paymentOf(t, buyer, s.ID); got["can_pay"] != false || got["unavailable_reason"] != "on_hold" {
					t.Errorf("payment while the dispute is open = %v", got)
				}
			}
		})
	}
}

// Messages go to staff and back. Neither party reads what the other wrote, and
// nobody reads the staff's notes.
func TestDisputeMessagesStayBetweenAPartyAndStaff(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	pay(t, h, s)
	buyer, seller := h.SignIn(t, s.Buyer), h.SignIn(t, s.Seller)
	caseID := dispute(t, h, buyer, s.ID)
	number := one[int](t, h, `SELECT case_number FROM cases WHERE id = $1`, caseID)
	path := settlementPath(s.ID, "/messages")

	sent := object(t, buyer.POST(t, path, map[string]any{"case_number": number, "body": "  I have photographs of the odometer.  "}).RequireStatus(t, http.StatusCreated))
	if sent["body"] != "I have photographs of the odometer." || sent["sent_by"] != "buyer" || sent["case_type"] != "dispute" {
		t.Fatalf("the message as stored = %v", sent)
	}
	seller.POST(t, path, map[string]any{"case_number": number, "body": "The meter was changed at the dealership."}).RequireStatus(t, http.StatusCreated)
	compliance := h.SignIn(t, h.Staff(t, authz.RoleCompliance))
	events := "/v1/admin/cases/" + caseID.String() + "/events"
	compliance.POST(t, events, map[string]any{"body": "Please both send the last service invoice.", "visible_to_parties": true}).RequireStatus(t, http.StatusCreated)
	compliance.POST(t, events, map[string]any{"body": "Internal: the seller has two earlier complaints.", "visible_to_parties": false}).RequireStatus(t, http.StatusCreated)

	for role, client := range map[string]*testkit.Client{"buyer": buyer, "seller": seller} {
		answer := client.GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK)
		messages := object(t, answer)["messages"].([]any)
		if len(messages) != 2 || text(t, messages[0], "sent_by") != role || text(t, messages[1], "sent_by") != "staff" {
			t.Errorf("the %s reads %v", role, messages)
		}
		hidden := map[string]string{"buyer": "changed at the dealership", "seller": "photographs of the odometer"}[role]
		for _, secret := range []string{hidden, "earlier complaints"} {
			if strings.Contains(string(answer.Body), secret) {
				t.Errorf("the %s can read %q", role, secret)
			}
		}
	}

	// A case the parties were never brought into is not one they can write in.
	exec(t, h, `INSERT INTO cases (type, title, settlement_id, opened_by_kind) VALUES ('settlement_exception', 'Internal', $1, 'system')`, s.ID)
	internal := one[int](t, h, `SELECT case_number FROM cases WHERE title = 'Internal'`)
	for _, unknown := range []int{internal, 999_999} {
		requireProblem(t, buyer.POST(t, path, map[string]any{"case_number": unknown, "body": "Hello?"}), http.StatusBadRequest, "validation_failed")
	}

	resolve(t, compliance, caseID, map[string]any{"dismiss": true, "reason": "Raised by mistake; both parties confirmed."}).RequireStatus(t, http.StatusOK)
	requireProblem(t, buyer.POST(t, path, map[string]any{"case_number": number, "body": "One more thing."}), http.StatusConflict, "case_closed")
}

// Every outcome of a dispute, with its effect on the settlement, its audit entry
// and both notices. None of them moves money: a sale that is undone with a payment
// on it has a refund due, which only the refund operation issues.
func TestDisputeOutcomes(t *testing.T) {
	t.Parallel()
	const reason = "Compared with the lot page as it was frozen at publication."
	for name, test := range map[string]struct {
		decision map[string]any
		paid     bool
		status   string
		action   string
		refund   int64
		says     string
	}{
		"the buyer is right after payment": {map[string]any{"resolution_code": "uphold_buyer_refund"}, true, "cancelled",
			"settlement.cancelled", buyerTotalMinor, "complaint was upheld"},
		"the seller is right": {map[string]any{"resolution_code": "uphold_seller_continue"}, true, "paid",
			"settlement.hold_released", 0, "the sale continues"},
		"both agree to undo a paid sale": {map[string]any{"resolution_code": "mutual_cancel"}, true, "cancelled",
			"settlement.cancelled", buyerTotalMinor, "by agreement of both parties"},
		"the case is dismissed": {map[string]any{"dismiss": true}, true, "paid",
			"settlement.hold_released", 0, "closed without a decision"},
		"the buyer is right before payment": {map[string]any{"resolution_code": "uphold_buyer_refund"}, false, "cancelled",
			"settlement.cancelled", 0, "complaint was upheld"},
		"both agree to undo an unpaid sale": {map[string]any{"resolution_code": "mutual_cancel"}, false, "cancelled",
			"settlement.cancelled", 0, "by agreement of both parties"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newApp(t)
			s := newSale(t, h)
			var orderID uuid.UUID
			if test.paid {
				orderID = pay(t, h, s)
			} else {
				orderID, _ = checkout(t, h.SignIn(t, s.Buyer), s.ID)
			}
			buyer := h.SignIn(t, s.Buyer)
			caseID := dispute(t, h, buyer, s.ID)
			staff := h.Staff(t, authz.RoleCompliance)
			decision := map[string]any{"reason": reason}
			for member, value := range test.decision {
				decision[member] = value
			}
			// Finance staff do not decide disputes.
			requireProblem(t, resolve(t, h.SignIn(t, h.Staff(t, authz.RoleFinance)), caseID, decision), http.StatusForbidden, "forbidden")
			resolve(t, h.SignIn(t, staff), caseID, decision).RequireStatus(t, http.StatusOK)

			if status := settlementStatus(t, h, s.ID); status != test.status {
				t.Fatalf("settlement = %s, want %s", status, test.status)
			}
			if n := one[int](t, h, `SELECT count(*) FROM settlements WHERE id = $1 AND status_before_hold IS NULL`, s.ID); n != 1 {
				t.Error("the settlement still remembers a hold")
			}
			// The decision is on the record with who took it and why.
			if n := one[int](t, h, `
				SELECT count(*) FROM audit_log WHERE action = $1 AND target_id = $2 AND actor_user_id = $3 AND actor_kind = 'staff' AND reason = $4`,
				test.action, s.ID.String(), staff.ID, reason); n != 1 {
				t.Errorf("%s was audited %d times", test.action, n)
			}
			// Both are told once.
			for _, user := range []testkit.User{s.Buyer, s.Seller} {
				if got := strings.Join(notices(t, h, user), " "); strings.Count(got, "dispute_resolved") != 1 {
					t.Errorf("notices for %s = %s", user.DisplayName, got)
				}
			}
			view := object(t, buyer.GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK))
			if resolution := text(t, view, "dispute", "resolution"); !strings.Contains(resolution, test.says) || !strings.Contains(resolution, reason) {
				t.Errorf("the parties read %q", resolution)
			}

			// No money has moved, here or at the provider.
			if refunded := sandboxRefunded(t, h, orderID); refunded != 0 {
				t.Fatalf("the decision refunded %d at the provider", refunded)
			}
			want := "cancelled"
			if test.paid {
				want = "succeeded"
			}
			if status := orderStatus(t, h, orderID); status != want {
				t.Errorf("the payment order is %s, want %s", status, want)
			}
			due := one[*int64](t, h, `SELECT max((metadata->>'refund_due_minor')::bigint) FROM audit_log WHERE action = 'settlement.refund_due' AND target_id = $1`, s.ID.String())
			if (test.refund == 0) != (due == nil) || (due != nil && *due != test.refund) {
				t.Errorf("refund due on the record = %v, want %d", due, test.refund)
			}
			h.RunJobs(t)
			if refunded := sandboxRefunded(t, h, orderID); refunded != 0 {
				t.Fatalf("a job refunded %d at the provider after the decision", refunded)
			}
			if test.refund == 0 {
				return
			}
			// The refund is finance's act, and the sale is refunded once the provider
			// has confirmed it.
			finance := h.SignIn(t, h.Staff(t, authz.RoleFinance))
			after := object(t, finance.POST(t, adminPath(s.ID, "/refund"), map[string]any{
				"amount": "8559750.00", "reason": "The refund that the dispute decision left due.",
			}).RequireStatus(t, http.StatusOK))
			if after["status"] != "refunded" || sandboxRefunded(t, h, orderID) != buyerTotalMinor {
				t.Fatalf("after the refund the settlement is %v and the provider returned %d", after["status"], sandboxRefunded(t, h, orderID))
			}
		})
	}
}

// The words for a decision never claim a payment that was not made. A complaint
// upheld before the buyer paid owes nobody a refund.
func TestAnUpheldDisputeBeforePaymentPromisesNoRefund(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	seller := h.SignIn(t, s.Seller)
	caseID := dispute(t, h, h.SignIn(t, s.Buyer), s.ID)
	resolve(t, h.SignIn(t, h.Staff(t, authz.RoleCompliance)), caseID, map[string]any{
		"resolution_code": "uphold_buyer_refund", "reason": "The chassis number is not the one on the lot page.",
	}).RequireStatus(t, http.StatusOK)

	resolution := text(t, object(t, seller.GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK)), "dispute", "resolution")
	notice := one[string](t, h, `
		SELECT payload->'data'->>'outcome' FROM jobs
		WHERE kind = 'notification.dispatch' AND payload->>'type' = 'dispute_resolved' AND payload->>'user_id' = $1`, s.Seller.ID.String())
	for where, words := range map[string]string{"the settlement": resolution, "the notice": notice} {
		if strings.Contains(words, "the buyer's payment is to be refunded") {
			t.Errorf("%s speaks of a payment that was never made: %q", where, words)
		}
	}
}

// A decision that does not belong to a dispute is refused and changes nothing.
func TestADisputeTakesOnlyItsOwnOutcomes(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	pay(t, h, s)
	caseID := dispute(t, h, h.SignIn(t, s.Seller), s.ID)
	compliance := h.SignIn(t, h.Staff(t, authz.RoleCompliance))
	for _, code := range []string{"cancel_sale_buyer_default", "retry", "cancel", "manual_reconcile", "answered"} {
		requireProblem(t, resolve(t, compliance, caseID, map[string]any{"resolution_code": code, "reason": "An outcome of another type of case."}),
			http.StatusUnprocessableEntity, "resolution_not_applicable")
	}
	if status := settlementStatus(t, h, s.ID); status != "disputed" {
		t.Fatalf("settlement = %s", status)
	}
}

// Closing one case never speaks for a sale that another decision has already
// undone: nobody is told that a cancelled sale continues.
func TestClosingACaseDoesNotReviveACancelledSale(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	makeOverdue(t, h, s.ID)
	if err := module(h).ReviewOverduePayments(t.Context()); err != nil {
		t.Fatal(err)
	}
	review := caseOf(t, h, s.ID, casework.TypeDefaultReview)
	disputed := dispute(t, h, h.SignIn(t, s.Buyer), s.ID)
	resolve(t, h.SignIn(t, h.Staff(t, authz.RoleCompliance)), disputed, map[string]any{
		"resolution_code": "mutual_cancel", "reason": "Both parties wrote that they want out of the sale.",
	}).RequireStatus(t, http.StatusOK)
	exec(t, h, `DELETE FROM jobs WHERE kind = 'notification.dispatch'`)

	resolve(t, h.SignIn(t, h.Staff(t, authz.RoleFinance)), review, map[string]any{
		"dismiss": true, "reason": "The sale was already cancelled through the dispute.",
	}).RequireStatus(t, http.StatusOK)
	if status := settlementStatus(t, h, s.ID); status != "cancelled" {
		t.Fatalf("settlement = %s", status)
	}
	if n := one[int](t, h, `SELECT count(*) FROM jobs WHERE kind = 'notification.dispatch' AND payload->'data'->>'note' LIKE '%sale continues%'`); n != 0 {
		t.Errorf("%d notices say that a cancelled sale continues", n)
	}
}
