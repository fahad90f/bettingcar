package settlement_test

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
	"github.com/fahad90f/bettingcar/internal/settlement/payments"
)

// reviewOverdue runs the periodic default review once.
func reviewOverdue(t *testing.T, h *testkit.Harness) {
	t.Helper()
	if err := module(h).ReviewOverduePayments(t.Context()); err != nil {
		t.Fatalf("the default review: %v", err)
	}
}

// requireNobodyElseCharged fails if a payment order exists for anyone but the
// winner, or if the provider holds a payment without the buyer having made one.
func requireNobodyElseCharged(t *testing.T, h *testkit.Harness, s sale, orders int) {
	t.Helper()
	if n := one[int](t, h, `SELECT count(*) FROM payment_orders WHERE created_by IS DISTINCT FROM $1`, s.Buyer.ID); n != 0 {
		t.Errorf("%d payment orders belong to somebody other than the winner", n)
	}
	if n := one[int](t, h, `SELECT count(*) FROM payment_orders`); n != orders {
		t.Errorf("%d payment orders exist, want %d", n, orders)
	}
	if n := one[int](t, h, `SELECT count(*) FROM sandbox_psp.payments WHERE status NOT IN ('requires_action', 'failed')`); n != 0 {
		t.Errorf("the provider collected %d payments", n)
	}
	if got := notices(t, h, s.RunnerUp); len(got) != 0 {
		t.Errorf("the runner-up was sent %v", got)
	}
	if n := one[int](t, h, `SELECT count(*) FROM settlements WHERE buyer_user_id = $1`, s.RunnerUp.ID); n != 0 {
		t.Error("a settlement exists for the runner-up")
	}
}

// Past the deadline an unpaid sale gets one review, however often and however
// many workers run the task. It charges nobody.
func TestAnOverduePaymentGetsOneReview(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s, punctual := newSale(t, h), newSale(t, h)

	reviewOverdue(t, h)
	if n := caseCount(t, h, s.ID, casework.TypeDefaultReview); n != 0 {
		t.Fatalf("%d reviews before the deadline", n)
	}

	makeOverdue(t, h, s.ID)
	var workers sync.WaitGroup
	for range 4 {
		workers.Go(func() { reviewOverdue(t, h) })
	}
	workers.Wait()
	for range 3 {
		reviewOverdue(t, h)
	}
	h.RunJobs(t)

	if n := caseCount(t, h, s.ID, casework.TypeDefaultReview); n != 1 {
		t.Fatalf("%d default reviews, want 1", n)
	}
	if n := caseCount(t, h, punctual.ID, casework.TypeDefaultReview); n != 0 {
		t.Fatal("a sale that is not overdue got a review")
	}
	if status := settlementStatus(t, h, s.ID); status != "default_review" {
		t.Fatalf("settlement = %s", status)
	}
	if n := audited(t, h, "settlement.default_review_opened", s.ID.String()); n != 1 {
		t.Errorf("the review was audited %d times", n)
	}
	// The summary is read by people, so the deadline is in the market's time.
	due := one[time.Time](t, h, `SELECT payment_due_at FROM settlements WHERE id = $1`, s.ID)
	wantDue := due.In(h.Deps.Market.Location()).Format("Mon 2 Jan 2006, 15:04") + " PKT"
	if summary := one[string](t, h, `SELECT summary FROM cases WHERE settlement_id = $1 AND type = 'default_review'`, s.ID); !strings.Contains(summary, "due by "+wantDue+" and") {
		t.Errorf("summary = %q, want the deadline %q in it", summary, wantDue)
	}
	if got := strings.Join(notices(t, h, s.Buyer), " "); strings.Count(got, "payment_overdue") != 1 {
		t.Errorf("notices for the buyer = %s", got)
	}
	if got := strings.Join(notices(t, h, s.Seller), " "); strings.Count(got, "handover_update") != 1 {
		t.Errorf("notices for the seller = %s", got)
	}
	requireNobodyElseCharged(t, h, s, 0)
	// The buyer is told why they cannot pay now.
	buyer := h.SignIn(t, s.Buyer)
	requireProblem(t, buyer.POST(t, settlementPath(s.ID, "/checkout"), nil), http.StatusConflict, "settlement_not_payable")
	if got := paymentOf(t, buyer, s.ID); got["overdue"] != true || got["unavailable_reason"] != "on_hold" {
		t.Errorf("payment under review = %v", got)
	}
}

// More time to pay: the sale leaves the review with the new deadline and can be
// paid. Falling overdue again is a new occurrence with a review of its own.
func TestExtendingTheDeadline(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	makeOverdue(t, h, s.ID)
	reviewOverdue(t, h)
	review := caseOf(t, h, s.ID, casework.TypeDefaultReview)
	staff := h.Staff(t, authz.RoleFinance)
	finance := h.SignIn(t, staff)
	const reason = "The buyer's bank released the transfer a day late."

	requireProblem(t, resolve(t, finance, review, map[string]any{"resolution_code": "extend_deadline", "reason": reason}),
		http.StatusBadRequest, "validation_failed")
	requireProblem(t, resolve(t, finance, review, map[string]any{
		"resolution_code": "extend_deadline", "reason": reason, "payment_due_at": time.Now().Add(-time.Hour).UTC().Format(time.RFC3339),
	}), http.StatusBadRequest, "validation_failed")

	due := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second)
	resolve(t, finance, review, map[string]any{
		"resolution_code": "extend_deadline", "reason": reason, "payment_due_at": due.Format(time.RFC3339),
	}).RequireStatus(t, http.StatusOK)

	if stored := one[time.Time](t, h, `SELECT payment_due_at FROM settlements WHERE id = $1`, s.ID); !stored.Equal(due) {
		t.Fatalf("the deadline is %s, want %s", stored, due)
	}
	if stored := one[time.Time](t, h, `SELECT due_at FROM handover_steps WHERE settlement_id = $1 AND code = 'payment'`, s.ID); !stored.Equal(due) {
		t.Errorf("the payment step is due %s, want %s", stored, due)
	}
	if n := one[int](t, h, `
		SELECT count(*) FROM audit_log WHERE action = 'settlement.payment_deadline_extended' AND target_id = $1 AND actor_user_id = $2 AND reason = $3`,
		s.ID.String(), staff.ID, reason); n != 1 {
		t.Errorf("the extension was audited %d times", n)
	}
	reviewOverdue(t, h)
	if status := settlementStatus(t, h, s.ID); status != "awaiting_payment" {
		t.Fatalf("settlement = %s", status)
	}

	makeOverdue(t, h, s.ID)
	reviewOverdue(t, h)
	reviewOverdue(t, h)
	if n := caseCount(t, h, s.ID, casework.TypeDefaultReview); n != 2 {
		t.Fatalf("%d reviews after falling overdue twice, want 2", n)
	}
	second := caseOf(t, h, s.ID, casework.TypeDefaultReview)
	resolve(t, finance, second, map[string]any{
		"resolution_code": "extend_deadline", "reason": reason, "payment_due_at": due.Format(time.RFC3339),
	}).RequireStatus(t, http.StatusOK)
	pay(t, h, s)
}

// Cancelling for default charges nobody, offers the lot to nobody and leaves
// nothing that can still be paid.
func TestCancellingForDefault(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	buyer := h.SignIn(t, s.Buyer)
	orderID, _ := checkout(t, buyer, s.ID)
	makeOverdue(t, h, s.ID)
	reviewOverdue(t, h)
	review := caseOf(t, h, s.ID, casework.TypeDefaultReview)

	// Compliance staff decide disputes, not defaults.
	decision := map[string]any{"resolution_code": "cancel_sale_buyer_default", "reason": "No payment and no answer for five days."}
	requireProblem(t, resolve(t, h.SignIn(t, h.Staff(t, authz.RoleCompliance)), review, decision), http.StatusForbidden, "forbidden")
	resolve(t, h.SignIn(t, h.Staff(t, authz.RoleFinance)), review, decision).RequireStatus(t, http.StatusOK)
	h.RunJobs(t)
	reviewOverdue(t, h)

	if status := settlementStatus(t, h, s.ID); status != "cancelled" {
		t.Fatalf("settlement = %s", status)
	}
	if status := orderStatus(t, h, orderID); status != "cancelled" {
		t.Errorf("the open order is %s", status)
	}
	if audited(t, h, "settlement.cancelled", s.ID.String()) != 1 || audited(t, h, "settlement.refund_due", s.ID.String()) != 0 {
		t.Error("the cancellation is not on the record as it happened")
	}
	if n := caseCount(t, h, s.ID, casework.TypeDefaultReview); n != 1 {
		t.Errorf("%d reviews after the cancellation", n)
	}
	requireNobodyElseCharged(t, h, s, 1)
	requireProblem(t, buyer.POST(t, settlementPath(s.ID, "/checkout"), nil), http.StatusConflict, "settlement_not_payable")
	view := object(t, buyer.GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK))
	if text(t, view, "cancel_reason") == "" || view["can_open_dispute"] != false || text(t, view, "payment", "unavailable_reason") != "settlement_closed" {
		t.Errorf("the buyer reads the cancelled sale as %v, %v, %v", view["cancel_reason"], view["can_open_dispute"], view["payment"])
	}
	// The auction keeps its outcome: the sale is not passed on.
	if winner := one[uuid.UUID](t, h, `SELECT winner_user_id FROM auction_outcomes WHERE auction_id = $1`, s.Auction.ID); winner != s.Buyer.ID {
		t.Error("the outcome names another winner")
	}
}

// A payment confirmed after the deadline, before anyone has looked, is a payment.
func TestALatePaymentBeforeTheReviewCounts(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	buyer := h.SignIn(t, s.Buyer)
	_, token := checkout(t, buyer, s.ID)
	makeOverdue(t, h, s.ID)
	decide(t, buyer, token, payments.OutcomeSucceed)
	deliverPending(t, h)

	if status := settlementStatus(t, h, s.ID); status != "paid" {
		t.Fatalf("settlement = %s", status)
	}
	reviewOverdue(t, h)
	if n := caseCount(t, h, s.ID, casework.TypeDefaultReview); n != 0 {
		t.Fatalf("a paid sale got %d reviews", n)
	}
	if got := paymentOf(t, buyer, s.ID); got["overdue"] != false {
		t.Errorf("a paid sale reads as overdue: %v", got)
	}
}

// deliverPending posts the sandbox's undelivered events to the webhook endpoint
// without running a worker, so that no periodic task runs beside the test.
func deliverPending(t *testing.T, h *testkit.Harness) {
	t.Helper()
	rows, err := h.Pool.Query(t.Context(), `SELECT payload::text FROM sandbox_psp.events WHERE delivered_at IS NULL ORDER BY created_at`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var bodies []string
	for rows.Next() {
		var body string
		if err := rows.Scan(&body); err != nil {
			t.Fatal(err)
		}
		bodies = append(bodies, body)
	}
	for _, body := range bodies {
		deliver(t, h, []byte(body), h.Config.SandboxWebhookSecret, time.Now()).RequireStatus(t, http.StatusOK)
	}
	exec(t, h, `UPDATE sandbox_psp.events SET delivered_at = now() WHERE delivered_at IS NULL`)
	exec(t, h, `DELETE FROM jobs WHERE kind = $1`, payments.KindSandboxDeliver)
}

// A payment that arrives while the default is under review is recorded, stays on
// hold until staff close the review, and can then no longer be called a default.
func TestAPaymentDuringTheReview(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	buyer := h.SignIn(t, s.Buyer)
	orderID, token := checkout(t, buyer, s.ID)
	makeOverdue(t, h, s.ID)
	reviewOverdue(t, h)
	decide(t, buyer, token, payments.OutcomeSucceed)
	deliverPending(t, h)

	if status := orderStatus(t, h, orderID); status != "succeeded" {
		t.Fatalf("order = %s", status)
	}
	if n := one[int](t, h, `
		SELECT count(*) FROM settlements WHERE id = $1 AND status = 'default_review' AND status_before_hold = 'paid' AND paid_at IS NOT NULL`, s.ID); n != 1 {
		t.Fatal("the settlement does not hold the payment under the review")
	}
	requireProblem(t, confirm(t, h.SignIn(t, s.Seller), s.ID, "documents_ready", nil), http.StatusConflict, "settlement_on_hold")

	finance := h.SignIn(t, h.Staff(t, authz.RoleFinance))
	review := caseOf(t, h, s.ID, casework.TypeDefaultReview)
	for _, decision := range []map[string]any{
		{"resolution_code": "cancel_sale_buyer_default", "reason": "Too late, whatever the provider says."},
		{"resolution_code": "extend_deadline", "reason": "A deadline that nobody needs any more.", "payment_due_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)},
	} {
		requireProblem(t, resolve(t, finance, review, decision), http.StatusUnprocessableEntity, "resolution_blocked")
	}
	resolve(t, finance, review, map[string]any{"dismiss": true, "reason": "The payment arrived during the review."}).RequireStatus(t, http.StatusOK)
	if status := settlementStatus(t, h, s.ID); status != "paid" {
		t.Fatalf("settlement = %s, want paid", status)
	}
	reviewOverdue(t, h)
	if n := caseCount(t, h, s.ID, casework.TypeDefaultReview); n != 1 {
		t.Fatalf("%d reviews of a paid sale", n)
	}
}

// A payment that arrives after the sale was cancelled does not revive it. The
// money is recorded, finance staff get a case because a refund is due, and only
// the refund operation returns it.
func TestAPaymentAfterCancellationIsARefundDue(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	buyer := h.SignIn(t, s.Buyer)
	orderID, token := checkout(t, buyer, s.ID)
	makeOverdue(t, h, s.ID)
	reviewOverdue(t, h)
	finance := h.SignIn(t, h.Staff(t, authz.RoleFinance))
	resolve(t, finance, caseOf(t, h, s.ID, casework.TypeDefaultReview), map[string]any{
		"resolution_code": "cancel_sale_buyer_default", "reason": "No payment and no answer for five days.",
	}).RequireStatus(t, http.StatusOK)

	decide(t, buyer, token, payments.OutcomeSucceedDuplicateEvent)
	h.RunJobs(t)

	if status, order := settlementStatus(t, h, s.ID), orderStatus(t, h, orderID); status != "cancelled" || order != "succeeded" {
		t.Fatalf("settlement %s, order %s", status, order)
	}
	if n := caseCount(t, h, s.ID, casework.TypeSettlementException); n != 1 {
		t.Fatalf("%d cases about the payment, want 1", n)
	}
	if got := notices(t, h, s.Seller); contains(got, "payment_received") {
		t.Error("the seller was told to arrange the handover of a cancelled sale")
	}
	if got := paymentOf(t, buyer, s.ID); got["status"] != "received" || got["overdue"] != false || got["can_pay"] != false {
		t.Errorf("the buyer reads the payment that was received as %v", got)
	}
	view := object(t, finance.POST(t, adminPath(s.ID, "/refund"), map[string]any{
		"amount": "8559750", "reason": "Paid after the sale had been cancelled.",
	}).RequireStatus(t, http.StatusOK))
	if view["status"] != "refunded" || sandboxRefunded(t, h, orderID) != buyerTotalMinor {
		t.Fatalf("after the refund: settlement %v, provider returned %d", view["status"], sandboxRefunded(t, h, orderID))
	}
}

// Reminders go out once per threshold, however often the task runs, and once more
// when the deadline has moved.
func TestPaymentRemindersAreSentOnce(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s, paid := newSale(t, h), newSale(t, h)
	pay(t, h, paid)
	remind := func() {
		t.Helper()
		for range 3 {
			if err := module(h).SendPaymentReminders(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
	}
	due := func(in time.Duration) {
		t.Helper()
		exec(t, h, `UPDATE settlements SET payment_due_at = now() + make_interval(secs => $2) WHERE id = $1`, s.ID, in.Seconds())
		exec(t, h, `UPDATE settlements SET payment_due_at = now() + make_interval(secs => $2) WHERE id = $1`, paid.ID, in.Seconds())
	}
	reminders := func(user testkit.User) int {
		return strings.Count(strings.Join(notices(t, h, user), " "), "payment_due")
	}
	for _, stage := range []struct {
		in   time.Duration
		want int
		when string
	}{
		{48 * time.Hour, 0, "two days ahead"},
		{20 * time.Hour, 1, "inside a day"},
		{2 * time.Hour, 2, "inside three hours"},
		{-time.Minute, 2, "past the deadline"},
		{21 * time.Hour, 3, "inside a day of a new deadline"},
	} {
		due(stage.in)
		remind()
		if n := reminders(s.Buyer); n != stage.want {
			t.Fatalf("%s: %d reminders so far, want %d", stage.when, n, stage.want)
		}
	}
	for who, user := range map[string]testkit.User{"a buyer who has paid": paid.Buyer, "the seller": s.Seller, "the runner-up": s.RunnerUp} {
		if n := reminders(user); n != 0 {
			t.Errorf("%s got %d reminders", who, n)
		}
	}
}
