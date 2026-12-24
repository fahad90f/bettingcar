package settlement_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
	"github.com/fahad90f/bettingcar/internal/settlement/payments"
)

func release(t *testing.T, client *testkit.Client, id uuid.UUID) *testkit.Response {
	t.Helper()
	return client.POST(t, adminPath(id, "/payout"), map[string]any{
		"action": "release", "reference": "MZN-TRF-20261231-004417", "reason": "Both parties confirmed the handover.",
	})
}

func hold(t *testing.T, client *testkit.Client, id uuid.UUID) *testkit.Response {
	t.Helper()
	return client.POST(t, adminPath(id, "/payout"), map[string]any{"action": "hold", "reason": "Waiting for an answer from the seller's bank."})
}

func refund(t *testing.T, client *testkit.Client, id uuid.UUID, amount string) *testkit.Response {
	t.Helper()
	return client.POST(t, adminPath(id, "/refund"), map[string]any{"amount": amount, "reason": "Agreed with the buyer after the inspection."})
}

func payoutStatus(t *testing.T, h *testkit.Harness, id uuid.UUID) string {
	t.Helper()
	return one[string](t, h, `SELECT payout_status FROM settlements WHERE id = $1`, id)
}

// The proceeds are released once, by finance staff who have just proved who they
// are, for a paid and completed sale that nothing holds, to the seller's active
// destination. What is recorded is the reference of a transfer finance has made.
func TestPayoutRelease(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	staff := h.Staff(t, authz.RoleFinance)
	finance := h.SignIn(t, staff)

	requireProblem(t, release(t, finance, s.ID), http.StatusUnprocessableEntity, "payment_not_confirmed")
	pay(t, h, s)
	requireProblem(t, release(t, finance, s.ID), http.StatusConflict, "payout_not_due")
	caseID := dispute(t, h, h.SignIn(t, s.Buyer), s.ID)
	requireProblem(t, release(t, finance, s.ID), http.StatusConflict, "settlement_on_hold")
	resolve(t, h.SignIn(t, h.Staff(t, authz.RoleCompliance)), caseID, map[string]any{
		"dismiss": true, "reason": "Raised by mistake; the buyer has written so.",
	}).RequireStatus(t, http.StatusOK)
	completeHandover(t, h, s)

	// The queue of proceeds waiting to be released has this one in it.
	queue := object(t, finance.GET(t, "/v1/admin/settlements?payout_status=due").RequireStatus(t, http.StatusOK))["items"].([]any)
	if len(queue) != 1 || text(t, queue[0], "id") != s.ID.String() || text(t, queue[0], "seller_net_proceeds", "amount") != "8302500.00" {
		t.Fatalf("payouts due = %v", queue)
	}

	// Not without the permission, and not on an old proof of identity.
	for _, role := range []string{authz.RoleCompliance, authz.RoleSupport, authz.RoleReviewer} {
		requireProblem(t, release(t, h.SignIn(t, h.Staff(t, role)), s.ID), http.StatusForbidden, "forbidden")
	}
	stale(t, h, staff)
	requireProblem(t, release(t, finance, s.ID), http.StatusForbidden, "reauth_required")
	requireProblem(t, hold(t, finance, s.ID), http.StatusForbidden, "reauth_required")
	finance = h.SignIn(t, staff)
	// Not without the bank's reference or a reason.
	for name, body := range map[string]map[string]any{
		"no reference":           {"action": "release", "reason": "Both parties confirmed the handover."},
		"a blank reference":      {"action": "release", "reference": "     ", "reason": "Both parties confirmed the handover."},
		"no reason":              {"action": "release", "reference": "MZN-1"},
		"a reason of one word":   {"action": "release", "reference": "MZN-1", "reason": "ok        "},
		"a reference for a hold": {"action": "hold", "reference": "MZN-1", "reason": "Waiting for the seller's bank."},
	} {
		if answer := finance.POST(t, adminPath(s.ID, "/payout"), body); answer.Status != http.StatusBadRequest || answer.Code() != "validation_failed" {
			t.Errorf("%s was answered %d %q", name, answer.Status, answer.Code())
		}
	}
	if payoutStatus(t, h, s.ID) != "due" {
		t.Fatal("a refused request changed the payout")
	}

	// Two members of staff at once: one release.
	second := h.SignIn(t, h.Staff(t, authz.RoleFinance))
	answers := make(chan *testkit.Response, 2)
	for _, client := range []*testkit.Client{finance, second} {
		go func() { answers <- release(t, client, s.ID) }()
	}
	var released, refused int
	for range 2 {
		switch answer := <-answers; {
		case answer.Status == http.StatusOK:
			released++
		case answer.Code() == "payout_already_released":
			refused++
		default:
			t.Errorf("a simultaneous release was answered %d %q", answer.Status, answer.Code())
		}
	}
	if released != 1 || refused != 1 {
		t.Fatalf("%d releases and %d refusals", released, refused)
	}
	for _, again := range []*testkit.Response{release(t, finance, s.ID), hold(t, finance, s.ID)} {
		requireProblem(t, again, http.StatusConflict, "payout_already_released")
	}

	view := adminDetail(t, finance, s.ID)
	if text(t, view, "payout", "status") != "released" || text(t, view, "payout", "amount", "amount") != "8302500.00" ||
		text(t, view, "payout", "reference") != "MZN-TRF-20261231-004417" || at(t, view, "payout", "released_by") == nil ||
		text(t, view, "payout", "destination", "id") != s.Seller.PayoutDestinationID.String() {
		t.Fatalf("the payout as recorded = %v", view["payout"])
	}
	if n := audited(t, h, "payout.released", s.ID.String()); n != 1 {
		t.Errorf("the release was audited %d times", n)
	}
	// The record says what was released, to where and under which reference. It has
	// nothing that claims the platform moved the money.
	entry := one[string](t, h, `SELECT metadata::text FROM audit_log WHERE action = 'payout.released' AND target_id = $1`, s.ID.String())
	if !strings.Contains(entry, "830250000") || !strings.Contains(entry, "MZN-TRF-20261231-004417") || strings.Contains(entry, "PK36") {
		t.Errorf("the audit entry = %s", entry)
	}
	seller := object(t, h.SignIn(t, s.Seller).GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK))
	if text(t, seller, "payout", "reference") != "MZN-TRF-20261231-004417" || step(t, seller, "payout_released")["status"] != "done" {
		t.Errorf("the seller reads the payout as %v", seller["payout"])
	}
	if got := strings.Join(notices(t, h, s.Seller), " "); strings.Count(got, "payout_released") != 1 {
		t.Errorf("notices for the seller = %s", got)
	}
	if got := notices(t, h, s.Buyer); contains(got, "payout_released") {
		t.Error("the buyer was told about the seller's payout")
	}
	// Nothing can be returned once the money has gone to the seller.
	requireProblem(t, refund(t, finance, s.ID, "1"), http.StatusConflict, "payout_already_released")
}

// Without the seller's own active destination nothing is released, whatever the
// staff want: the application says so and the database refuses it too.
func TestPayoutNeedsTheSellersActiveDestination(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h, sellerWithoutPayoutDestination())
	other := newSale(t, h)
	pay(t, h, s)
	completeHandover(t, h, s)
	finance := h.SignIn(t, h.Staff(t, authz.RoleFinance))
	requireProblem(t, release(t, finance, s.ID), http.StatusUnprocessableEntity, "payout_destination_missing")

	seller := object(t, h.SignIn(t, s.Seller).GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK))
	if at(t, seller, "payout", "destination_ready") != false || text(t, seller, "payout", "status") != "due" {
		t.Errorf("the seller reads the payout as %v", seller["payout"])
	}
	_, err := h.Pool.Exec(t.Context(), `UPDATE settlements SET payout_status = 'released', payout_destination_id = $2 WHERE id = $1`,
		s.ID, other.Seller.PayoutDestinationID)
	if err == nil {
		t.Fatal("the database released proceeds to another seller's destination")
	}
	if payoutStatus(t, h, s.ID) != "due" {
		t.Fatal("the payout changed")
	}
}

// Holding the proceeds keeps them back before and after they fall due; only a
// release by staff ends the hold.
func TestHoldingThePayout(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	finance := h.SignIn(t, h.Staff(t, authz.RoleFinance))
	pay(t, h, s)
	hold(t, finance, s.ID).RequireStatus(t, http.StatusOK)
	completeHandover(t, h, s)
	if status := payoutStatus(t, h, s.ID); status != "held" {
		t.Fatalf("completing the handover turned a held payout into %q", status)
	}
	if n := audited(t, h, "payout.held", s.ID.String()); n != 1 {
		t.Errorf("the hold was audited %d times", n)
	}
	release(t, finance, s.ID).RequireStatus(t, http.StatusOK)
	if status := payoutStatus(t, h, s.ID); status != "released" {
		t.Fatalf("payout = %s", status)
	}
}

// A refund needs the permission, a fresh proof of identity, a payment that was
// received, and no case open on the sale. It is the provider that returns money.
func TestRefundRefusals(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	staff := h.Staff(t, authz.RoleFinance)
	finance := h.SignIn(t, staff)

	requireProblem(t, refund(t, finance, s.ID, "100"), http.StatusConflict, "no_refundable_payment")
	orderID, token := checkout(t, h.SignIn(t, s.Buyer), s.ID)
	requireProblem(t, refund(t, finance, s.ID, "100"), http.StatusConflict, "no_refundable_payment")
	decide(t, h.NewClient(), token, payments.OutcomeSucceed)
	h.RunJobs(t)

	for _, role := range []string{authz.RoleCompliance, authz.RoleSupport, authz.RoleReviewer, authz.RoleAuctionManager} {
		requireProblem(t, refund(t, h.SignIn(t, h.Staff(t, role)), s.ID, "100"), http.StatusForbidden, "forbidden")
	}
	stale(t, h, staff)
	requireProblem(t, refund(t, finance, s.ID, "100"), http.StatusForbidden, "reauth_required")
	finance = h.SignIn(t, staff)

	for _, amount := range []string{"0", "0.00", "0.001", "-5", "1e3", "8,000", "all", "", "99999999999999999999"} {
		answer := finance.POST(t, adminPath(s.ID, "/refund"), map[string]any{"amount": amount, "reason": "An amount that is not an amount."})
		if answer.Status != http.StatusBadRequest || answer.Code() != "validation_failed" {
			t.Errorf("a refund of %q was answered %d %q", amount, answer.Status, answer.Code())
		}
	}
	requireProblem(t, refund(t, finance, s.ID, "8559750.01"), http.StatusUnprocessableEntity, "refund_exceeds_payment")
	requireProblem(t, finance.POST(t, adminPath(s.ID, "/refund"), map[string]any{"amount": "100"}), http.StatusBadRequest, "validation_failed")
	requireProblem(t, refund(t, finance, uuid.New(), "100"), http.StatusNotFound, "not_found")

	caseID := dispute(t, h, h.SignIn(t, s.Buyer), s.ID)
	requireProblem(t, refund(t, finance, s.ID, "100"), http.StatusConflict, "settlement_on_hold")
	resolve(t, h.SignIn(t, h.Staff(t, authz.RoleCompliance)), caseID, map[string]any{
		"dismiss": true, "reason": "Raised by mistake; the buyer has written so.",
	}).RequireStatus(t, http.StatusOK)

	if refunded := sandboxRefunded(t, h, orderID); refunded != 0 {
		t.Fatalf("the refused requests returned %d at the provider", refunded)
	}
	if n := one[int](t, h, `SELECT count(*) FROM audit_log WHERE action IN ('payment.refund_requested', 'payment.refunded')`); n != 0 {
		t.Errorf("%d refunds are on the record after refusals", n)
	}
}

// What the provider did not carry out is on the record as that, and changes
// nothing: not when it refuses, and not when it does not answer.
func TestARefundTheProviderDoesNotCarryOut(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		disturb string
		status  int
		code    string
		action  string
	}{
		"it refuses": {`UPDATE sandbox_psp.payments SET status = 'failed'`,
			http.StatusUnprocessableEntity, "refund_exceeds_payment", "payment.refund_refused"},
		"it does not answer": {`ALTER TABLE sandbox_psp.payments RENAME TO payments_out_of_order`,
			http.StatusInternalServerError, "internal_error", "payment.refund_unanswered"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newApp(t)
			s := newSale(t, h)
			orderID := pay(t, h, s)
			exec(t, h, test.disturb)
			requireProblem(t, refund(t, h.SignIn(t, h.Staff(t, authz.RoleFinance)), s.ID, "8559750"), test.status, test.code)
			if audited(t, h, "payment.refund_requested", orderID.String()) != 1 || audited(t, h, test.action, orderID.String()) != 1 ||
				audited(t, h, "payment.refunded", orderID.String()) != 0 {
				t.Error("the record does not say that the refund was asked for and not carried out")
			}
			if order, status := orderStatus(t, h, orderID), settlementStatus(t, h, s.ID); order != "succeeded" || status != "paid" {
				t.Fatalf("order %s, settlement %s", order, status)
			}
			// The order is read back from the provider before long, whatever happened.
			if n := one[int](t, h, `SELECT count(*) FROM jobs WHERE kind = 'settlement.reconcile_order' AND status = 'queued' AND run_at > now()`); n != 1 {
				t.Errorf("%d checks of the order are planned", n)
			}
		})
	}
}

// Two members of staff refunding at the same moment never return more than was
// paid, and each request that reached the provider is on the record.
func TestTwoStaffRefundingAtOnce(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		amounts []string
		// returned lists what the provider may have returned when both are done.
		returned []int64
	}{
		"the whole payment twice":        {[]string{"8559750", "8559750"}, []int64{buyerTotalMinor}},
		"more than was paid between two": {[]string{"5000000", "4000000"}, []int64{500_000_000, 400_000_000}},
		"two parts that fit":             {[]string{"3000000", "2000000"}, []int64{500_000_000}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newApp(t)
			s := newSale(t, h)
			orderID := pay(t, h, s)
			answers := make(chan *testkit.Response, len(test.amounts))
			for _, amount := range test.amounts {
				client := h.SignIn(t, h.Staff(t, authz.RoleFinance))
				go func() { answers <- refund(t, client, s.ID, amount) }()
			}
			for range test.amounts {
				answer := <-answers
				if answer.Status != http.StatusOK && answer.Code() != "refund_exceeds_payment" && answer.Code() != "no_refundable_payment" {
					t.Errorf("a simultaneous refund was answered %d %q", answer.Status, answer.Code())
				}
			}
			h.RunJobs(t)
			returned := sandboxRefunded(t, h, orderID)
			allowed := false
			for _, want := range test.returned {
				allowed = allowed || returned == want
			}
			if !allowed || returned > buyerTotalMinor {
				t.Fatalf("the provider returned %d, want one of %v", returned, test.returned)
			}
			if ours := one[int64](t, h, `SELECT refunded_minor FROM payment_orders WHERE id = $1`, orderID); ours != returned {
				t.Fatalf("we record %d refunded and the provider %d", ours, returned)
			}
			if full := settlementStatus(t, h, s.ID) == "refunded"; full != (returned == buyerTotalMinor) {
				t.Fatalf("the settlement is %s after %d was returned", settlementStatus(t, h, s.ID), returned)
			}
		})
	}
}

// waitForBlocked waits until n sessions of the test's database wait for a lock.
func waitForBlocked(t *testing.T, h *testkit.Harness, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		blocked := one[int](t, h, `
			SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`)
		if blocked >= n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d sessions wait for a lock, want %d", blocked, n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// The buyer's money cannot go back to the buyer and out to the seller. While the
// provider is carrying out a refund the proceeds are not released, and what the
// release then finds decides.
func TestARefundInFlightStopsTheRelease(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	orderID := pay(t, h, s)
	completeHandover(t, h, s)
	refunder, releaser := h.SignIn(t, h.Staff(t, authz.RoleFinance)), h.SignIn(t, h.Staff(t, authz.RoleFinance))

	// The provider takes its time over the refund: its own row is locked.
	provider, err := h.Pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = provider.Rollback(context.Background()) }()
	if _, err := provider.Exec(t.Context(), `SELECT 1 FROM sandbox_psp.payments WHERE merchant_order = $1 FOR UPDATE`, orderID.String()); err != nil {
		t.Fatal(err)
	}
	refunded := make(chan *testkit.Response, 1)
	go func() { refunded <- refund(t, refunder, s.ID, "8559750") }()
	waitForBlocked(t, h, 1)
	released := make(chan *testkit.Response, 1)
	go func() { released <- release(t, releaser, s.ID) }()
	// Give the release every chance to go ahead of the refund.
	select {
	case answer := <-released:
		if answer.Status == http.StatusOK {
			t.Errorf("the proceeds were released while a refund was in flight")
		}
		released <- answer
	case <-time.After(500 * time.Millisecond):
	}
	if err := provider.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	(<-refunded).RequireStatus(t, http.StatusOK)
	if answer := <-released; answer.Status == http.StatusOK {
		t.Errorf("the proceeds were released: %s", answer.Body)
	}
	if settlement, payout := settlementStatus(t, h, s.ID), payoutStatus(t, h, s.ID); settlement != "refunded" || payout == "released" {
		t.Fatalf("the buyer has %d back and the settlement is %s with the payout %s", sandboxRefunded(t, h, orderID), settlement, payout)
	}
}

// Money that a member of staff has sent back is on the record under their name and
// reason even when their connection breaks while it is being sent, and what we
// record is what the provider returned.
func TestARefundIsRecordedWhenTheRequestIsAbandoned(t *testing.T) {
	t.Parallel()
	for name, lock := range map[string]string{
		"while the provider is working": `SELECT 1 FROM sandbox_psp.payments WHERE merchant_order = $1::text FOR UPDATE`,
		"while our own record is busy":  `SELECT 1 FROM settlements WHERE id = (SELECT settlement_id FROM payment_orders WHERE id = $1::uuid) FOR UPDATE`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newApp(t)
			s := newSale(t, h)
			orderID := pay(t, h, s)
			staff := h.Staff(t, authz.RoleFinance)

			busy, err := h.Pool.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = busy.Rollback(context.Background()) }()
			if _, err := busy.Exec(t.Context(), lock, orderID.String()); err != nil {
				t.Fatal(err)
			}
			abandon := abandonable(t, h, staff, adminPath(s.ID, "/refund"), `{"amount": "8559750", "reason": "Agreed with the buyer after the inspection."}`)
			waitForBlocked(t, h, 1)
			abandon()
			time.Sleep(200 * time.Millisecond) // the server notices that the browser is gone
			if err := busy.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}
			// Whatever the server still does about the request, it does now.
			time.Sleep(300 * time.Millisecond)
			h.RunJobs(t)

			returned := sandboxRefunded(t, h, orderID)
			requested := one[int](t, h, `
				SELECT count(*) FROM audit_log WHERE action = 'payment.refund_requested' AND target_id = $1 AND actor_user_id = $2 AND reason IS NOT NULL`,
				orderID.String(), staff.ID)
			if returned > 0 && requested != 1 {
				t.Fatalf("the provider returned %d and %d entries say who asked for it", returned, requested)
			}
			if ours := one[int64](t, h, `SELECT refunded_minor FROM payment_orders WHERE id = $1`, orderID); ours != returned {
				t.Fatalf("we record %d refunded and the provider %d", ours, returned)
			}
		})
	}
}

// A sale that was undone owes the seller nothing: the proceeds leave the queue of
// payouts due, and the seller is not told to expect them.
func TestNoPayoutIsDueOnASaleThatWasUndone(t *testing.T) {
	t.Parallel()
	for name, undo := range map[string]func(t *testing.T, h *testkit.Harness, s sale, finance *testkit.Client){
		"refunded in full": func(t *testing.T, h *testkit.Harness, s sale, finance *testkit.Client) {
			refund(t, finance, s.ID, "8559750").RequireStatus(t, http.StatusOK)
		},
		"refunded at the provider": func(t *testing.T, h *testkit.Harness, s sale, _ *testkit.Client) {
			ref := one[string](t, h, `SELECT provider_ref FROM payment_orders WHERE settlement_id = $1`, s.ID)
			provider := payments.NewSandbox(h.Pool, payments.SandboxConfig{WebhookSecret: h.Config.SandboxWebhookSecret})
			if _, err := provider.Refund(t.Context(), payments.RefundRequest{ProviderRef: ref, AmountMinor: buyerTotalMinor, Currency: "PKR", IdempotencyKey: "chargeback"}); err != nil {
				t.Fatal(err)
			}
			h.RunJobs(t)
		},
		"cancelled over its payment": func(t *testing.T, h *testkit.Harness, s sale, finance *testkit.Client) {
			event := succeededEvent(t, h, one[uuid.UUID](t, h, `SELECT id FROM payment_orders WHERE settlement_id = $1`, s.ID))
			event.Type = "payment_failed"
			event.Created = time.Now().Add(time.Minute).UTC().Format(time.RFC3339Nano)
			deliverEvent(t, h, event).RequireStatus(t, http.StatusOK)
			resolve(t, finance, caseOf(t, h, s.ID, casework.TypeSettlementException), map[string]any{
				"resolution_code": "cancel", "reason": "The provider reversed the payment.",
			}).RequireStatus(t, http.StatusOK)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newApp(t)
			s := newSale(t, h)
			pay(t, h, s)
			completeHandover(t, h, s)
			finance := h.SignIn(t, h.Staff(t, authz.RoleFinance))
			undo(t, h, s, finance)

			status := settlementStatus(t, h, s.ID)
			if status != "refunded" && status != "cancelled" {
				t.Fatalf("settlement = %s", status)
			}
			if payout := payoutStatus(t, h, s.ID); payout != "not_due" {
				t.Errorf("a %s sale has a payout that is %s", status, payout)
			}
			if queue := object(t, finance.GET(t, "/v1/admin/settlements?payout_status=due").RequireStatus(t, http.StatusOK))["items"].([]any); len(queue) != 0 {
				t.Errorf("%d payouts wait to be released", len(queue))
			}
			seller := object(t, h.SignIn(t, s.Seller).GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK))
			if payout := text(t, seller, "payout", "status"); payout != "not_due" {
				t.Errorf("the seller is told the proceeds are %s", payout)
			}
			requireProblem(t, release(t, finance, s.ID), http.StatusConflict, "payout_not_due")
			requireProblem(t, hold(t, finance, s.ID), http.StatusConflict, "payout_not_due")
		})
	}
}

// Staff cannot mark anything paid: no staff operation, on any input, turns an
// unpaid sale into a paid one.
func TestNoStaffOperationMarksASalePaid(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s, orderID := openOrder(t, h)
	admin := h.SignIn(t, h.Staff(t, authz.RoleAdmin))
	admin.POST(t, adminPath(s.ID, "/reconcile"), map[string]any{"reason": "The buyer sent us a photograph of a receipt."}).RequireStatus(t, http.StatusOK)
	hold(t, admin, s.ID).RequireStatus(t, http.StatusOK)
	requireProblem(t, release(t, admin, s.ID), http.StatusUnprocessableEntity, "payment_not_confirmed")
	requireUnpaid(t, h, s.ID)
	if orderStatus(t, h, orderID) != "created" {
		t.Fatalf("order = %s", orderStatus(t, h, orderID))
	}
	// The database keeps the last word.
	_, err := h.Pool.Exec(t.Context(), `UPDATE settlements SET payout_status = 'released', payout_destination_id = $2 WHERE id = $1`,
		s.ID, s.Seller.PayoutDestinationID)
	if err == nil {
		t.Fatal("the database released the proceeds of an unpaid sale")
	}
}

// A member of staff who is a party to a sale does not decide about its money or
// its cases, whatever their role allows them on other sales.
func TestStaffDoNotDecideOnTheirOwnSale(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	orderID := pay(t, h, s)
	completeHandover(t, h, s)
	disputed, overdue := newSale(t, h), newSale(t, h)
	makeOverdue(t, h, overdue.ID)
	reviewOverdue(t, h)
	pay(t, h, disputed)
	caseID := dispute(t, h, h.SignIn(t, disputed.Buyer), disputed.ID)
	// The parties of these sales are given staff roles afterwards.
	colleague := h.VerifiedUser(t)
	exec(t, h, `INSERT INTO seller_team_members (seller_user_id, member_user_id, role) VALUES ($1, $2, 'agent')`, s.Seller.ID, colleague.ID)
	for user, role := range map[uuid.UUID]string{
		s.Seller.ID: authz.RoleFinance, s.Buyer.ID: authz.RoleFinance, colleague.ID: authz.RoleFinance,
		disputed.Buyer.ID: authz.RoleCompliance, overdue.Buyer.ID: authz.RoleFinance,
	} {
		exec(t, h, `INSERT INTO staff_roles (user_id, role) VALUES ($1, $2)`, user, role)
	}

	for who, user := range map[string]testkit.User{"the seller": s.Seller, "the buyer": s.Buyer, "a member of the seller's team": colleague} {
		client := h.SignIn(t, user)
		for what, answer := range map[string]*testkit.Response{
			"release the payout": release(t, client, s.ID), "hold the payout": hold(t, client, s.ID), "refund": refund(t, client, s.ID, "8559750"),
		} {
			if answer.Status != http.StatusForbidden || answer.Code() != "forbidden" {
				t.Errorf("%s could %s: %d %q", who, what, answer.Status, answer.Code())
			}
		}
	}
	requireProblem(t, resolve(t, h.SignIn(t, disputed.Buyer), caseID, map[string]any{
		"resolution_code": "uphold_buyer_refund", "reason": "I am right about my own purchase.",
	}), http.StatusUnprocessableEntity, "resolution_blocked")
	requireProblem(t, resolve(t, h.SignIn(t, overdue.Buyer), caseOf(t, h, overdue.ID, casework.TypeDefaultReview), map[string]any{
		"resolution_code": "extend_deadline", "reason": "I would like more time to pay.", "payment_due_at": time.Now().Add(24 * 30 * time.Hour).UTC().Format(time.RFC3339),
	}), http.StatusUnprocessableEntity, "resolution_blocked")

	if status, payout := settlementStatus(t, h, s.ID), payoutStatus(t, h, s.ID); status != "completed" || payout != "due" || sandboxRefunded(t, h, orderID) != 0 {
		t.Fatalf("settlement %s, payout %s, refunded %d", status, payout, sandboxRefunded(t, h, orderID))
	}
	if status := settlementStatus(t, h, disputed.ID); status != "disputed" {
		t.Fatalf("the disputed sale is %s", status)
	}
	release(t, h.SignIn(t, h.Staff(t, authz.RoleFinance)), s.ID).RequireStatus(t, http.StatusOK)
}
