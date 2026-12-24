package settlement_test

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
	"github.com/fahad90f/bettingcar/internal/settlement"
	"github.com/fahad90f/bettingcar/internal/settlement/payments"
)

// passTime moves everything the payment records say about when into the past, as
// if the given time had gone by since. The columns are kept by triggers, which a
// test standing in for the clock has to step around.
func passTime(t *testing.T, h *testkit.Harness, d time.Duration) {
	t.Helper()
	for _, statement := range []string{
		`ALTER TABLE payment_orders DISABLE TRIGGER USER`,
		`ALTER TABLE payment_events DISABLE TRIGGER USER`,
		`ALTER TABLE settlements DISABLE TRIGGER USER`,
	} {
		exec(t, h, statement)
	}
	exec(t, h, `UPDATE payment_orders SET created_at = created_at - make_interval(secs => $1), updated_at = updated_at - make_interval(secs => $1),
		last_reconciled_at = last_reconciled_at - make_interval(secs => $1)`, d.Seconds())
	exec(t, h, `UPDATE payment_events SET received_at = received_at - make_interval(secs => $1)`, d.Seconds())
	exec(t, h, `UPDATE settlements SET created_at = created_at - make_interval(secs => $1), updated_at = updated_at - make_interval(secs => $1),
		paid_at = paid_at - make_interval(secs => $1)`, d.Seconds())
	for _, statement := range []string{
		`ALTER TABLE payment_orders ENABLE TRIGGER USER`,
		`ALTER TABLE payment_events ENABLE TRIGGER USER`,
		`ALTER TABLE settlements ENABLE TRIGGER USER`,
	} {
		exec(t, h, statement)
	}
}

// reconcileOnSchedule lets ten minutes pass and runs the scheduled task.
func reconcileOnSchedule(t *testing.T, h *testkit.Harness) {
	t.Helper()
	passTime(t, h, 10*time.Minute)
	if err := module(h).ReconcileDueOrders(t.Context()); err != nil {
		t.Fatalf("the scheduled reconciliation: %v", err)
	}
}

func discrepancies(t *testing.T, staff *testkit.Client) []any {
	t.Helper()
	return object(t, staff.GET(t, "/v1/admin/payments/reconciliation").RequireStatus(t, http.StatusOK))["items"].([]any)
}

// A confirmation whose event never arrived is found by the schedule, or by a
// member of staff who asks the provider, and applied once.
func TestALostConfirmationIsFoundByReconciliation(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	scheduled, scheduledOrder := paidAtTheProvider(t, h)
	asked, askedOrder := paidAtTheProvider(t, h)
	if err := module(h).ReconcileDueOrders(t.Context()); err != nil {
		t.Fatal(err)
	}
	// A new order is left to its events first.
	requireUnpaid(t, h, scheduled.ID)

	staff := h.Staff(t, authz.RoleFinance)
	finance := h.SignIn(t, staff)
	const reason = "The buyer sent a receipt but no event has arrived."
	answer := object(t, finance.POST(t, adminPath(asked.ID, "/reconcile"), map[string]any{"reason": reason}).RequireStatus(t, http.StatusOK))
	if text(t, answer, "orders", 0, "outcome") != "updated" || text(t, answer, "orders", 0, "provider_status") != "succeeded" ||
		text(t, answer, "settlement", "status") != "paid" {
		t.Fatalf("the reconciliation answered %v", answer["orders"])
	}
	if n := one[int](t, h, `
		SELECT count(*) FROM audit_log WHERE action = 'payment.succeeded' AND target_id = $1 AND actor_user_id = $2 AND reason = $3 AND metadata->>'source' = 'reconciliation'`,
		askedOrder.String(), staff.ID, reason); n != 1 {
		t.Errorf("the payment found by staff was audited %d times", n)
	}
	again := object(t, finance.POST(t, adminPath(asked.ID, "/reconcile"), map[string]any{"reason": reason}).RequireStatus(t, http.StatusOK))
	if text(t, again, "orders", 0, "outcome") != "unchanged" {
		t.Errorf("a second reconciliation answered %v", again["orders"])
	}

	for range 3 {
		reconcileOnSchedule(t, h)
	}
	if status, order := settlementStatus(t, h, scheduled.ID), orderStatus(t, h, scheduledOrder); status != "paid" || order != "succeeded" {
		t.Fatalf("settlement %s, order %s", status, order)
	}
	for _, sale := range []sale{scheduled, asked} {
		for _, user := range []testkit.User{sale.Buyer, sale.Seller} {
			if got := strings.Join(notices(t, h, user), " "); strings.Count(got, "payment_received") != 1 {
				t.Errorf("notices for %s = %s", user.DisplayName, got)
			}
		}
	}
	if n := one[int](t, h, `SELECT count(*) FROM payment_discrepancies`); n != 0 {
		t.Errorf("%d discrepancies were found between equal records", n)
	}
	// The event that arrives after all changes nothing.
	answered := object(t, deliverEvent(t, h, succeededEvent(t, h, scheduledOrder)).RequireStatus(t, http.StatusOK))
	if answered["outcome"] != "ignored" {
		t.Errorf("the late event was answered %v", answered)
	}
}

// What cannot be brought into agreement is listed once and has one case, however
// often reconciliation runs, and marks nothing paid. When the records agree again
// it leaves the list.
func TestWhatDisagreesIsReportedOnce(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		disturb string
		restore string
		kind    string
		paid    string
	}{
		"amount": {`UPDATE sandbox_psp.payments SET amount_minor = 800000000 WHERE merchant_order = $1`,
			`UPDATE sandbox_psp.payments SET amount_minor = 855975000 WHERE merchant_order = $1`, "amount_mismatch", "succeeded"},
		"currency": {`UPDATE sandbox_psp.payments SET currency = 'USD' WHERE merchant_order = $1`,
			`UPDATE sandbox_psp.payments SET currency = 'PKR' WHERE merchant_order = $1`, "currency_mismatch", "succeeded"},
		// The provider holds a payment that we recorded as failed.
		"status": {`UPDATE payment_orders SET status = 'failed' WHERE id = $1::uuid`,
			`UPDATE sandbox_psp.payments SET status = 'failed' WHERE merchant_order = $1`, "status_mismatch", "failed"},
		"another order's payment": {`UPDATE sandbox_psp.payments SET merchant_order = '00000000-0000-4000-8000-000000000000' WHERE merchant_order = $1`,
			`UPDATE sandbox_psp.payments SET merchant_order = $1 WHERE merchant_order = '00000000-0000-4000-8000-000000000000'`, "status_mismatch", "succeeded"},
		"no answer": {`WITH p AS (UPDATE sandbox_psp.payments SET status = 'processing' WHERE merchant_order = $1::text)
			UPDATE payment_orders SET status = 'pending', created_at = now() - interval '3 hours' WHERE id = $1::uuid`,
			`UPDATE sandbox_psp.payments SET status = 'succeeded' WHERE merchant_order = $1`, "no_answer", "succeeded"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newApp(t)
			s, orderID := paidAtTheProvider(t, h)
			finance := h.SignIn(t, h.Staff(t, authz.RoleFinance))
			exec(t, h, test.disturb, orderID.String())
			for range 4 {
				reconcileOnSchedule(t, h)
			}
			finance.POST(t, adminPath(s.ID, "/reconcile"), map[string]any{"reason": "Looking at the exception once more."}).RequireStatus(t, http.StatusOK)

			items := discrepancies(t, finance)
			if len(items) != 1 || text(t, items[0], "kind") != test.kind || text(t, items[0], "order", "id") != orderID.String() || text(t, items[0], "detail") == "" {
				t.Fatalf("discrepancies = %v, want one %s", items, test.kind)
			}
			if n := caseCount(t, h, s.ID, casework.TypeSettlementException); n != 1 {
				t.Errorf("%d settlement_exception cases, want 1", n)
			}
			if n := audited(t, h, "payment.mismatch", orderID.String()); n != 1 {
				t.Errorf("the finding was audited %d times", n)
			}
			requireUnpaid(t, h, s.ID)
			// The case cannot be closed as reconciled while the records differ.
			caseID := caseOf(t, h, s.ID, casework.TypeSettlementException)
			settled := map[string]any{"resolution_code": "manual_reconcile", "reason": "Cleared up with the provider by telephone."}
			requireProblem(t, resolve(t, finance, caseID, settled), http.StatusUnprocessableEntity, "resolution_blocked")

			exec(t, h, test.restore, orderID.String())
			reconcileOnSchedule(t, h)
			if items := discrepancies(t, finance); len(items) != 0 {
				t.Fatalf("still listed after the records agreed: %v", items)
			}
			if status := orderStatus(t, h, orderID); status != test.paid {
				t.Errorf("the order is %s after the records agreed, want %s", status, test.paid)
			}
			resolve(t, finance, caseID, settled).RequireStatus(t, http.StatusOK)
		})
	}
}

// A payment the provider has lost is a finding too, and costs the buyer nothing.
func TestAPaymentTheProviderDoesNotKnow(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s, orderID := openOrder(t, h)
	exec(t, h, `DELETE FROM sandbox_psp.payments WHERE merchant_order = $1`, orderID.String())
	for range 3 {
		reconcileOnSchedule(t, h)
	}
	items := discrepancies(t, h.SignIn(t, h.Staff(t, authz.RoleFinance)))
	if len(items) != 1 || text(t, items[0], "kind") != "not_found_at_provider" || caseCount(t, h, s.ID, casework.TypeSettlementException) != 1 {
		t.Fatalf("discrepancies = %v", items)
	}
	requireUnpaid(t, h, s.ID)
}

// Money the provider received for an order we have no record of belongs to
// somebody. It is marked against no sale, and finance staff get one case about it,
// which they can close.
func TestMoneyForAnOrderWeDoNotKnowGetsACase(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s, orderID := openOrder(t, h)
	// The provider's own record of a payment that succeeded for an order that is not
	// among ours, as after our database was restored from an earlier copy.
	stranger := uuid.New()
	exec(t, h, `
		INSERT INTO sandbox_psp.payments (ref, merchant_order, amount_minor, currency, status, return_url)
		VALUES ('sbx_pay_UNKNOWNTOUS00001', $1, 855975000, 'PKR', 'succeeded', 'http://localhost:3000/')`, stranger.String())
	event := succeededEvent(t, h, orderID)
	event.Data.MerchantOrder, event.Data.PaymentRef = stranger.String(), "sbx_pay_UNKNOWNTOUS00001"
	for i := range 3 {
		answer := object(t, deliverEvent(t, h, event).RequireStatus(t, http.StatusOK))
		if answer["outcome"] != "unknown_order" || answer["duplicate"] != (i > 0) {
			t.Fatalf("delivery %d was answered %v", i+1, answer)
		}
	}
	second := event
	second.ID = "evt_test_" + uuid.NewString()
	deliverEvent(t, h, second).RequireStatus(t, http.StatusOK)

	requireUnpaid(t, h, s.ID)
	if n := one[int](t, h, `SELECT count(*) FROM cases`); n != 1 {
		t.Fatalf("%d cases about the payment, want 1", n)
	}
	caseID := one[uuid.UUID](t, h, `SELECT id FROM cases WHERE type = 'settlement_exception' AND settlement_id IS NULL AND details->>'payment_ref' = 'sbx_pay_UNKNOWNTOUS00001'`)
	if n := audited(t, h, "case.opened", caseID.String()); n != 1 {
		t.Errorf("opening the case was audited %d times", n)
	}
	finance := h.SignIn(t, h.Staff(t, authz.RoleFinance))
	requireProblem(t, resolve(t, finance, caseID, map[string]any{"resolution_code": "cancel", "reason": "There is no sale to cancel here."}),
		http.StatusUnprocessableEntity, "resolution_blocked")
	resolve(t, finance, caseID, map[string]any{
		"resolution_code": "manual_reconcile", "reason": "Returned to the payer at the provider's console.",
	}).RequireStatus(t, http.StatusOK)
}

// "Retry" asks the provider again. When the two still disagree afterwards the
// finding must not be left with a closed case: finance would never see it again.
func TestARetryThatFindsTheSameProblemOpensANewCase(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s, orderID := paidAtTheProvider(t, h)
	finance := h.SignIn(t, h.Staff(t, authz.RoleFinance))
	exec(t, h, `UPDATE sandbox_psp.payments SET amount_minor = 800000000 WHERE merchant_order = $1`, orderID.String())
	reconcileOnSchedule(t, h)
	first := caseOf(t, h, s.ID, casework.TypeSettlementException)
	resolve(t, finance, first, map[string]any{"resolution_code": "retry", "reason": "The provider says it has corrected the amount."}).RequireStatus(t, http.StatusOK)
	h.RunJobs(t)

	if items := discrepancies(t, finance); len(items) != 1 {
		t.Fatalf("discrepancies = %v", items)
	}
	open := one[int](t, h, `
		SELECT count(*) FROM payment_discrepancies d JOIN cases c ON c.id = d.case_id
		WHERE d.order_id = $1 AND d.cleared_at IS NULL AND c.status = 'open'`, orderID)
	if open != 1 || caseCount(t, h, s.ID, casework.TypeSettlementException) != 2 {
		t.Fatalf("the finding has %d open cases after the retry; the sale has had %d", open, caseCount(t, h, s.ID, casework.TypeSettlementException))
	}
	reconcileOnSchedule(t, h)
	if n := caseCount(t, h, s.ID, casework.TypeSettlementException); n != 2 {
		t.Fatalf("%d cases after another run", n)
	}

	// A retry that finds the records equal closes the matter.
	exec(t, h, `UPDATE sandbox_psp.payments SET amount_minor = 855975000 WHERE merchant_order = $1`, orderID.String())
	resolve(t, finance, caseOf(t, h, s.ID, casework.TypeSettlementException), map[string]any{
		"resolution_code": "retry", "reason": "The provider has corrected the amount now.",
	}).RequireStatus(t, http.StatusOK)
	h.RunJobs(t)
	if status := settlementStatus(t, h, s.ID); status != "paid" {
		t.Fatalf("settlement = %s", status)
	}
	if items := discrepancies(t, finance); len(items) != 0 {
		t.Fatalf("discrepancies = %v", items)
	}
}

// Cancelling over a payment exception cancels the sale, moves no money and does
// not start the exception over.
func TestCancellingOverAnException(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s, orderID := paidAtTheProvider(t, h)
	finance := h.SignIn(t, h.Staff(t, authz.RoleFinance))
	exec(t, h, `UPDATE sandbox_psp.payments SET amount_minor = 800000000 WHERE merchant_order = $1`, orderID.String())
	reconcileOnSchedule(t, h)
	resolve(t, finance, caseOf(t, h, s.ID, casework.TypeSettlementException), map[string]any{
		"resolution_code": "cancel", "reason": "The buyer paid another amount and wants it back.",
	}).RequireStatus(t, http.StatusOK)
	if status := settlementStatus(t, h, s.ID); status != "cancelled" || sandboxRefunded(t, h, orderID) != 0 {
		t.Fatalf("settlement %s, refunded %d", status, sandboxRefunded(t, h, orderID))
	}
	for range 3 {
		reconcileOnSchedule(t, h)
	}
	if n := caseCount(t, h, s.ID, casework.TypeSettlementException); n != 1 {
		t.Fatalf("%d cases after the cancellation", n)
	}
	// The provider still holds an amount that no order of ours accounts for: that
	// stays on the list.
	if items := discrepancies(t, finance); len(items) != 1 {
		t.Fatalf("discrepancies = %v", items)
	}
}

// A buyer can finish paying on the provider's page after the sale was cancelled.
// When that event is lost too, reconciliation is all that tells us we hold money
// that has to go back.
func TestALostPaymentOfACancelledSaleIsFound(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	buyer := h.SignIn(t, s.Buyer)
	orderID, token := checkout(t, buyer, s.ID)
	// The order was opened days ago; the review took its time.
	passTime(t, h, 4*24*time.Hour)
	makeOverdue(t, h, s.ID)
	reviewOverdue(t, h)
	resolve(t, h.SignIn(t, h.Staff(t, authz.RoleFinance)), caseOf(t, h, s.ID, casework.TypeDefaultReview), map[string]any{
		"resolution_code": "cancel_sale_buyer_default", "reason": "No payment and no answer for five days.",
	}).RequireStatus(t, http.StatusOK)
	decide(t, buyer, token, payments.OutcomeSucceed)
	exec(t, h, `DELETE FROM jobs WHERE kind = $1`, payments.KindSandboxDeliver)

	for range 3 {
		reconcileOnSchedule(t, h)
	}
	if status, order := settlementStatus(t, h, s.ID), orderStatus(t, h, orderID); status != "cancelled" || order != "succeeded" {
		t.Fatalf("settlement %s, order %s: the provider holds the buyer's money and we do not know", status, order)
	}
	if n := caseCount(t, h, s.ID, casework.TypeSettlementException); n != 1 {
		t.Fatalf("%d cases about the refund that is due", n)
	}
}

// countingProvider counts what is asked of a provider and can act between its
// answer and the moment the answer is used.
type countingProvider struct {
	payments.Provider
	fetches  atomic.Int32
	answered func()
}

func (p *countingProvider) FetchPayment(ctx context.Context, ref string) (payments.Payment, error) {
	p.fetches.Add(1)
	payment, err := p.Provider.FetchPayment(ctx, ref)
	if p.answered != nil {
		act := p.answered
		p.answered = nil
		act()
	}
	return payment, err
}

func counted(h *testkit.Harness) (*settlement.Module, *countingProvider) {
	counting := &countingProvider{}
	return settlement.NewWithProvider(h.Deps, func(p payments.Provider) payments.Provider {
		counting.Provider = p
		return counting
	}), counting
}

// A payment that is settled is looked at for a day in case the provider returns
// it, and then left alone. Reading an order is not a change to it: otherwise every
// order ever paid would be asked about every hour, for ever.
func TestASettledOrderIsNotReconciledForEver(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	pay(t, h, newSale(t, h))
	m, provider := counted(h)
	run := func() int32 {
		t.Helper()
		before := provider.fetches.Load()
		passTime(t, h, 2*time.Hour)
		if err := m.ReconcileDueOrders(t.Context()); err != nil {
			t.Fatal(err)
		}
		return provider.fetches.Load() - before
	}
	if n := run(); n != 1 {
		t.Fatalf("two hours after the payment the provider was asked %d times, want once", n)
	}
	for range 14 {
		run()
	}
	if n := run(); n != 0 {
		t.Fatalf("more than a day after the payment the provider is still asked about it")
	}
}

// The provider's answer can be older than what we know: an event may arrive while
// reconciliation is still reading. That is not a disagreement.
func TestAnEventDuringReconciliationIsNoDiscrepancy(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	buyer := h.SignIn(t, s.Buyer)
	orderID, token := checkout(t, buyer, s.ID)
	buyer.POST(t, "/v1/dev/sandbox-payments/"+token+"/outcome", map[string]any{"outcome": "delay", "delay_seconds": 600}).RequireStatus(t, http.StatusOK)
	deliverPending(t, h)

	m, provider := counted(h)
	provider.answered = func() {
		// The provider had just said "processing" when the payment went through and
		// its event was delivered.
		exec(t, h, `UPDATE sandbox_psp.payments SET status = 'succeeded', updated_at = now() WHERE merchant_order = $1`, orderID.String())
		if answer := object(t, deliverEvent(t, h, succeededEvent(t, h, orderID)).RequireStatus(t, http.StatusOK)); answer["outcome"] != "applied" {
			t.Errorf("the event was answered %v", answer)
		}
	}
	outcome, err := m.ReconcileOrder(t.Context(), orderID)
	if err != nil {
		t.Fatal(err)
	}
	if outcome != "unchanged" || openFindings(t, h, orderID) != 0 || caseCount(t, h, s.ID, casework.TypeSettlementException) != 0 {
		t.Fatalf("the reconciliation came out as %s, with %d findings and %d cases about a payment both sides agree on",
			outcome, openFindings(t, h, orderID), caseCount(t, h, s.ID, casework.TypeSettlementException))
	}
	if status := settlementStatus(t, h, s.ID); status != "paid" {
		t.Fatalf("settlement = %s", status)
	}
}

// A refund made at the provider whose event was lost is found, in part and in
// full, and never recorded as more than the provider returned.
func TestALostRefundIsFoundByReconciliation(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	orderID := pay(t, h, s)
	ref := one[string](t, h, `SELECT provider_ref FROM payment_orders WHERE id = $1`, orderID)
	provider := payments.NewSandbox(h.Pool, payments.SandboxConfig{WebhookSecret: h.Config.SandboxWebhookSecret})
	for _, step := range []struct {
		amount, total int64
		order, sale   string
	}{
		{100_000_000, 100_000_000, "partially_refunded", "paid"},
		{buyerTotalMinor - 100_000_000, buyerTotalMinor, "refunded", "refunded"},
	} {
		if _, err := provider.Refund(t.Context(), payments.RefundRequest{ProviderRef: ref, AmountMinor: step.amount, Currency: "PKR", IdempotencyKey: uuid.NewString()}); err != nil {
			t.Fatal(err)
		}
		exec(t, h, `DELETE FROM jobs WHERE kind = $1`, payments.KindSandboxDeliver)
		passTime(t, h, 2*time.Hour)
		if err := module(h).ReconcileDueOrders(t.Context()); err != nil {
			t.Fatal(err)
		}
		if ours := one[int64](t, h, `SELECT refunded_minor FROM payment_orders WHERE id = $1`, orderID); ours != step.total ||
			orderStatus(t, h, orderID) != step.order || settlementStatus(t, h, s.ID) != step.sale {
			t.Fatalf("after %d was returned at the provider: refunded %d, order %s, settlement %s",
				step.total, ours, orderStatus(t, h, orderID), settlementStatus(t, h, s.ID))
		}
	}
}

// Every change a member of staff brings about by reconciling has their entry in
// the audit log in the same transaction, whatever happens to the request later.
func TestReconcilingIsAuditedWithItsEffect(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	buyer := h.SignIn(t, s.Buyer)
	orderID, token := checkout(t, buyer, s.ID)
	buyer.POST(t, "/v1/dev/sandbox-payments/"+token+"/outcome", map[string]any{"outcome": "delay", "delay_seconds": 600}).RequireStatus(t, http.StatusOK)
	exec(t, h, `DELETE FROM jobs WHERE kind = $1`, payments.KindSandboxDeliver)
	staff := h.Staff(t, authz.RoleFinance)
	h.SignIn(t, staff).POST(t, adminPath(s.ID, "/reconcile"), map[string]any{"reason": "The buyer says the bank is working on it."}).RequireStatus(t, http.StatusOK)
	if status := orderStatus(t, h, orderID); status != "pending" {
		t.Fatalf("order = %s", status)
	}
	// xmin names the transaction that wrote a row.
	same := one[int](t, h, `
		SELECT count(*) FROM audit_log a, payment_orders o
		WHERE o.id = $1 AND a.xmin = o.xmin AND a.actor_user_id = $2 AND a.reason IS NOT NULL`, orderID, staff.ID)
	if same == 0 {
		t.Fatal("the order changed on a request of staff in a transaction that recorded nothing about it")
	}
	if got := eventOutcomes(t, h, orderID); !reflect.DeepEqual(got, []string{}) && len(got) != 0 {
		t.Fatalf("events = %v", got)
	}
}

// Dismissing a case says that it needs no decision, not that the records agree. A
// finding that is still true does not come back as a new case every few minutes,
// and it does not leave the list before it is resolved.
func TestADismissedExceptionDoesNotComeBack(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s, orderID := paidAtTheProvider(t, h)
	finance := h.SignIn(t, h.Staff(t, authz.RoleFinance))
	exec(t, h, `UPDATE sandbox_psp.payments SET amount_minor = 800000000 WHERE merchant_order = $1`, orderID.String())
	reconcileOnSchedule(t, h)
	resolve(t, finance, caseOf(t, h, s.ID, casework.TypeSettlementException), map[string]any{
		"dismiss": true, "reason": "Known: the provider will correct it tonight.",
	}).RequireStatus(t, http.StatusOK)
	for range 3 {
		reconcileOnSchedule(t, h)
	}
	if n := caseCount(t, h, s.ID, casework.TypeSettlementException); n != 1 {
		t.Fatalf("%d cases about one finding", n)
	}
	if items := discrepancies(t, finance); len(items) != 1 {
		t.Fatalf("discrepancies = %v", items)
	}
	requireUnpaid(t, h, s.ID)
	exec(t, h, `UPDATE sandbox_psp.payments SET amount_minor = 855975000 WHERE merchant_order = $1`, orderID.String())
	reconcileOnSchedule(t, h)
	if items := discrepancies(t, finance); len(items) != 0 || settlementStatus(t, h, s.ID) != "paid" {
		t.Fatalf("after the correction: settlement %s, discrepancies %v", settlementStatus(t, h, s.ID), items)
	}
}
