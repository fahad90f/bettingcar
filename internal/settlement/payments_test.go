package settlement_test

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
	"github.com/fahad90f/bettingcar/internal/settlement/payments"
)

// paymentOf reads the buyer's payment status endpoint.
func paymentOf(t *testing.T, client *testkit.Client, id uuid.UUID) map[string]any {
	t.Helper()
	return object(t, client.GET(t, settlementPath(id, "/payment")).RequireStatus(t, http.StatusOK))
}

// A payment that succeeds: the sandbox's signed event, delivered over HTTP by a
// job, is what makes the settlement paid.
func TestPaymentSucceedsThroughTheWebhook(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	buyer, seller := h.SignIn(t, s.Buyer), h.SignIn(t, s.Seller)

	before := paymentOf(t, buyer, s.ID)
	if before["status"] != "not_started" || before["can_pay"] != true || before["order"] != nil {
		t.Fatalf("payment before checkout = %v", before)
	}

	session := object(t, buyer.POST(t, settlementPath(s.ID, "/checkout"), nil).RequireStatus(t, http.StatusOK))
	if session["provider"] != "sandbox" || session["sandbox"] != true || session["status"] != "created" ||
		text(t, session, "amount", "amount") != "8559750.00" {
		t.Fatalf("checkout session = %v", session)
	}
	orderID, token := checkout(t, buyer, s.ID)
	if orderID.String() != session["order_id"] {
		t.Fatalf("a second checkout made order %s, the first %s", orderID, session["order_id"])
	}
	// An open order is not a payment.
	if status := settlementStatus(t, h, s.ID); status != "payment_pending" {
		t.Fatalf("settlement = %s with an open order", status)
	}
	requireUnpaid(t, h, s.ID)

	// The provider's page shows what is asked for, and nothing has a place for a card.
	page := object(t, h.NewClient().GET(t, "/v1/dev/sandbox-payments/"+token).RequireStatus(t, http.StatusOK))
	if page["order_reference"] != orderID.String() || text(t, page, "amount", "amount") != "8559750.00" ||
		page["merchant_name"] != h.Market.Brand.Name || page["can_decide"] != true ||
		page["return_path"] != "/account/wins/"+s.ID.String() {
		t.Fatalf("hosted page = %v", page)
	}

	decide(t, buyer, token, payments.OutcomeSucceed)
	// The sandbox has decided; the marketplace has not been told yet.
	requireUnpaid(t, h, s.ID)
	if got := paymentOf(t, buyer, s.ID); got["status"] != "pending" || got["paid_at"] != nil {
		t.Fatalf("payment before the event arrives = %v", got)
	}

	h.RunJobs(t)

	if got := eventOutcomes(t, h, orderID); !reflect.DeepEqual(got, []string{"payment_succeeded:applied"}) {
		t.Fatalf("events = %v", got)
	}
	paid := paymentOf(t, buyer, s.ID)
	if paid["status"] != "received" || paid["paid_at"] == nil || paid["can_pay"] != false ||
		paid["unavailable_reason"] != "already_paid" || text(t, paid, "order", "status") != "succeeded" {
		t.Fatalf("payment after the event = %v", paid)
	}
	// The seller learns the status and not the order.
	if got := paymentOf(t, seller, s.ID); got["status"] != "received" || got["order"] != nil || got["unavailable_reason"] != "not_buyer" {
		t.Fatalf("the seller's view of the payment = %v", got)
	}
	detail := object(t, buyer.GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK))
	if detail["status"] != "paid" || step(t, detail, "payment")["status"] != "done" ||
		step(t, detail, "pickup_arranged")["status"] != "in_progress" ||
		step(t, detail, "vehicle_collected")["due_at"] == nil || detail["pickup"] == nil {
		t.Fatalf("settlement after payment: status %v, checklist %v", detail["status"], detail["checklist"])
	}
	if audited(t, h, "payment.succeeded", orderID.String()) != 1 {
		t.Error("the confirmed payment was not audited")
	}
	for _, user := range []testkit.User{s.Buyer, s.Seller} {
		if !contains(notices(t, h, user), "payment_received") {
			t.Errorf("%s was not told that the payment was received", user.DisplayName)
		}
	}
	// A paid settlement cannot be paid again.
	requireProblem(t, buyer.POST(t, settlementPath(s.ID, "/checkout"), nil), http.StatusConflict, "already_paid")
	// And the sandbox's page has nothing left to decide.
	requireProblem(t, buyer.POST(t, "/v1/dev/sandbox-payments/"+token+"/outcome", map[string]any{"outcome": "fail"}),
		http.StatusConflict, "sandbox_payment_already_decided")
}

// A failed attempt leaves the amount owed; a second checkout is a new order.
func TestPaymentFailsAndASecondAttemptSucceeds(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	buyer := h.SignIn(t, s.Buyer)

	first, token := checkout(t, buyer, s.ID)
	decide(t, buyer, token, payments.OutcomeFail)
	h.RunJobs(t)

	if got := eventOutcomes(t, h, first); !reflect.DeepEqual(got, []string{"payment_failed:applied"}) {
		t.Fatalf("events of the first order = %v", got)
	}
	requireUnpaid(t, h, s.ID)
	failed := paymentOf(t, buyer, s.ID)
	if failed["status"] != "failed" || failed["can_pay"] != true || text(t, failed, "order", "failure_reason") == "" {
		t.Fatalf("payment after a failed attempt = %v", failed)
	}
	if status := settlementStatus(t, h, s.ID); status != "awaiting_payment" {
		t.Fatalf("settlement = %s after a failed attempt", status)
	}
	if !contains(notices(t, h, s.Buyer), "payment_failed") {
		t.Error("the buyer was not told that the attempt failed")
	}

	second, token := checkout(t, buyer, s.ID)
	if second == first {
		t.Fatal("the second checkout reused the failed order")
	}
	decide(t, buyer, token, payments.OutcomeSucceed)
	h.RunJobs(t)
	if orderStatus(t, h, first) != "failed" || orderStatus(t, h, second) != "succeeded" || settlementStatus(t, h, s.ID) != "paid" {
		t.Fatalf("orders = %s, %s; settlement = %s", orderStatus(t, h, first), orderStatus(t, h, second), settlementStatus(t, h, s.ID))
	}
}

// A delayed confirmation: the settlement stays unpaid until the provider's event
// arrives, whatever the browser does in the meantime.
func TestDelayedPaymentIsUnpaidUntilTheEventArrives(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	buyer := h.SignIn(t, s.Buyer)

	orderID, token := checkout(t, buyer, s.ID)
	buyer.POST(t, "/v1/dev/sandbox-payments/"+token+"/outcome", map[string]any{"outcome": "delay", "delay_seconds": 600}).
		RequireStatus(t, http.StatusOK)
	h.RunJobs(t)

	if got := eventOutcomes(t, h, orderID); !reflect.DeepEqual(got, []string{"payment_pending:applied"}) {
		t.Fatalf("events = %v", got)
	}
	// The buyer comes back from the provider's page, reloads, asks again and tries
	// to pay again. None of it is a payment.
	for range 3 {
		buyer.GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK)
		if got := paymentOf(t, buyer, s.ID); got["status"] != "pending" || got["paid_at"] != nil {
			t.Fatalf("payment while the provider is processing = %v", got)
		}
		again, _ := checkout(t, buyer, s.ID)
		if again != orderID {
			t.Fatalf("a checkout during processing made a second order")
		}
	}
	h.RunJobs(t) // the scheduled reconciliation asks the provider, which says: processing
	requireUnpaid(t, h, s.ID)
	if orderStatus(t, h, orderID) != "pending" || settlementStatus(t, h, s.ID) != "payment_pending" {
		t.Fatalf("order %s, settlement %s", orderStatus(t, h, orderID), settlementStatus(t, h, s.ID))
	}

	// Time passes at the provider.
	exec(t, h, `UPDATE sandbox_psp.payments SET settle_after = now() WHERE merchant_order = $1`, orderID.String())
	exec(t, h, `UPDATE jobs SET run_at = now() WHERE kind = $1 AND status = 'queued'`, payments.KindSandboxSettle)
	h.RunJobs(t)

	if got := eventOutcomes(t, h, orderID); !reflect.DeepEqual(got, []string{"payment_pending:applied", "payment_succeeded:applied"}) {
		t.Fatalf("events = %v", got)
	}
	if settlementStatus(t, h, s.ID) != "paid" {
		t.Fatalf("settlement = %s after the delayed confirmation", settlementStatus(t, h, s.ID))
	}
}

// The same event delivered twice is applied once.
func TestADuplicatedEventIsAppliedOnce(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	buyer := h.SignIn(t, s.Buyer)

	orderID, token := checkout(t, buyer, s.ID)
	decide(t, buyer, token, payments.OutcomeSucceedDuplicateEvent)
	h.RunJobs(t)

	if deliveries := one[int](t, h, `
		SELECT e.deliveries FROM sandbox_psp.events e JOIN sandbox_psp.payments p ON p.ref = e.payment_ref
		WHERE p.merchant_order = $1`, orderID.String()); deliveries != 2 {
		t.Fatalf("the sandbox delivered its event %d times, want twice", deliveries)
	}
	if got := eventOutcomes(t, h, orderID); !reflect.DeepEqual(got, []string{"payment_succeeded:applied"}) {
		t.Fatalf("stored events = %v, want the one event once", got)
	}
	if n := audited(t, h, "payment.succeeded", orderID.String()); n != 1 {
		t.Errorf("the payment was recorded %d times", n)
	}
	if got := notices(t, h, s.Buyer); !reflect.DeepEqual(got, []string{"auction_won", "payment_received"}) {
		t.Errorf("notices for the buyer = %v", got)
	}
	if settlementStatus(t, h, s.ID) != "paid" {
		t.Fatalf("settlement = %s", settlementStatus(t, h, s.ID))
	}
}

// Events that arrive out of order: the older one never overrides the newer state.
func TestAnOlderEventDoesNotOverrideANewerState(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	buyer := h.SignIn(t, s.Buyer)

	orderID, token := checkout(t, buyer, s.ID)
	decide(t, buyer, token, payments.OutcomeSucceedEventsOutOfOrder)
	h.RunJobs(t)

	if got := eventOutcomes(t, h, orderID); !reflect.DeepEqual(got, []string{"payment_succeeded:applied", "payment_pending:stale"}) {
		t.Fatalf("events = %v, want the success applied and the late pending event stale", got)
	}
	if orderStatus(t, h, orderID) != "succeeded" || settlementStatus(t, h, s.ID) != "paid" {
		t.Fatalf("order %s, settlement %s", orderStatus(t, h, orderID), settlementStatus(t, h, s.ID))
	}
}

// A refund asked for by staff goes through the provider, in part and then in full.
// The settlement is refunded when the provider has confirmed all of it.
func TestRefundAfterSuccessInPartAndInFull(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	orderID := pay(t, h, s)
	finance := h.SignIn(t, h.Staff(t, authz.RoleFinance))

	partial := object(t, finance.POST(t, adminPath(s.ID, "/refund"), map[string]any{
		"amount": "559750.00", "reason": "Goodwill refund of the buyer fee and part of the price.",
	}).RequireStatus(t, http.StatusOK))
	if text(t, partial, "payment_orders", 0, "status") != "partially_refunded" ||
		text(t, partial, "payment_orders", 0, "refunded", "amount") != "559750.00" || partial["status"] != "paid" {
		t.Fatalf("after a partial refund: order %v, settlement %v", at(t, partial, "payment_orders", 0), partial["status"])
	}
	if got := paymentOf(t, h.SignIn(t, s.Buyer), s.ID); got["status"] != "partially_refunded" {
		t.Fatalf("the buyer's payment status = %v", got["status"])
	}
	// The provider's own ledger moved, and its event follows.
	if refunded := one[int64](t, h, `SELECT refunded_minor FROM sandbox_psp.payments WHERE merchant_order = $1`, orderID.String()); refunded != 55_975_000 {
		t.Fatalf("the provider records %d refunded", refunded)
	}
	h.RunJobs(t)
	if got := eventOutcomes(t, h, orderID); !reflect.DeepEqual(got, []string{"payment_succeeded:applied", "payment_refunded:ignored"}) {
		t.Fatalf("events = %v: the refund event repeats what the provider's answer already confirmed", got)
	}

	// Never more than what is left.
	requireProblem(t, finance.POST(t, adminPath(s.ID, "/refund"), map[string]any{
		"amount": "8000000.01", "reason": "One paisa more than remains of the payment.",
	}), http.StatusUnprocessableEntity, "refund_exceeds_payment")

	full := object(t, finance.POST(t, adminPath(s.ID, "/refund"), map[string]any{
		"amount": "8000000", "reason": "The sale could not be completed: the rest is returned.",
	}).RequireStatus(t, http.StatusOK))
	if text(t, full, "payment_orders", 0, "status") != "refunded" ||
		text(t, full, "payment_orders", 0, "refunded", "amount") != "8559750.00" || full["status"] != "refunded" {
		t.Fatalf("after the full refund: order %v, settlement %v", at(t, full, "payment_orders", 0), full["status"])
	}
	h.RunJobs(t)
	if n := audited(t, h, "payment.refunded", orderID.String()); n != 2 {
		t.Errorf("%d refunds were audited, want 2", n)
	}
	if n := audited(t, h, "payment.refund_requested", orderID.String()); n != 2 {
		t.Errorf("%d refund requests were audited, want 2", n)
	}
	requireProblem(t, finance.POST(t, adminPath(s.ID, "/refund"), map[string]any{
		"amount": "1", "reason": "Nothing is left to refund on this order.",
	}), http.StatusConflict, "no_refundable_payment")
}

// A refund made at the provider, not through this API, reaches the settlement by
// the provider's signed event.
func TestARefundMadeAtTheProviderArrivesByItsEvent(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	orderID := pay(t, h, s)

	ref := one[string](t, h, `SELECT provider_ref FROM payment_orders WHERE id = $1`, orderID)
	provider := payments.NewSandbox(h.Pool, payments.SandboxConfig{WebhookSecret: h.Config.SandboxWebhookSecret})
	if _, err := provider.Refund(context.Background(), payments.RefundRequest{
		ProviderRef: ref, AmountMinor: buyerTotalMinor, Currency: "PKR", IdempotencyKey: "at-the-provider-1",
	}); err != nil {
		t.Fatalf("refunding at the provider: %v", err)
	}
	if orderStatus(t, h, orderID) != "succeeded" {
		t.Fatal("the order changed before the provider said anything")
	}
	h.RunJobs(t)

	if got := eventOutcomes(t, h, orderID); !reflect.DeepEqual(got, []string{"payment_succeeded:applied", "payment_refunded:applied"}) {
		t.Fatalf("events = %v", got)
	}
	if orderStatus(t, h, orderID) != "refunded" || settlementStatus(t, h, s.ID) != "refunded" {
		t.Fatalf("order %s, settlement %s", orderStatus(t, h, orderID), settlementStatus(t, h, s.ID))
	}
}

// Only the winner can open a checkout, and one order is open at a time.
func TestCheckoutIsTheWinnersAndOpensOneOrder(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	buyer := h.SignIn(t, s.Buyer)

	requireProblem(t, h.SignIn(t, s.Seller).POST(t, settlementPath(s.ID, "/checkout"), nil), http.StatusForbidden, "forbidden")
	requireProblem(t, h.SignIn(t, s.RunnerUp).POST(t, settlementPath(s.ID, "/checkout"), nil), http.StatusNotFound, "not_found")
	requireProblem(t, h.POST(t, settlementPath(s.ID, "/checkout"), nil), http.StatusUnauthorized, "unauthenticated")
	if n := one[int](t, h, `SELECT count(*) FROM payment_orders`); n != 0 {
		t.Fatalf("%d orders exist after three refused checkouts", n)
	}

	first, firstToken := checkout(t, buyer, s.ID)
	second, secondToken := checkout(t, buyer, s.ID)
	if first != second || firstToken != secondToken {
		t.Fatalf("two checkouts gave orders %s and %s", first, second)
	}
	if n := one[int](t, h, `SELECT count(*) FROM payment_orders WHERE settlement_id = $1`, s.ID); n != 1 {
		t.Fatalf("%d orders exist for the settlement", n)
	}
	// The database refuses a second open order whatever the application does.
	_, err := h.Pool.Exec(context.Background(), `
		INSERT INTO payment_orders (settlement_id, provider, amount_minor, currency) VALUES ($1, 'sandbox', $2, 'PKR')`,
		s.ID, int64(buyerTotalMinor))
	if err == nil {
		t.Fatal("the database accepted a second open order for the settlement")
	}
	// Every order ever made is the winner's.
	if n := one[int](t, h, `SELECT count(*) FROM payment_orders WHERE created_by IS DISTINCT FROM $1`, s.Buyer.ID); n != 0 {
		t.Fatalf("%d orders were created by someone other than the winner", n)
	}
	if audited(t, h, "payment.order_created", first.String()) != 1 {
		t.Error("creating the order was not audited")
	}
	// The checkout token is not guessable from what staff and events carry.
	ref := one[string](t, h, `SELECT provider_ref FROM payment_orders WHERE id = $1`, first)
	for _, guess := range []string{ref, "psb_" + ref, first.String()} {
		requireProblem(t, h.NewClient().GET(t, "/v1/dev/sandbox-payments/"+guess, testkit.NoContract()), http.StatusNotFound, "not_found")
	}
}
