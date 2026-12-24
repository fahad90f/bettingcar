package settlement_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
	"github.com/fahad90f/bettingcar/internal/settlement"
	"github.com/fahad90f/bettingcar/internal/settlement/payments"
)

// The same event delivered many times at the same moment is applied once, and
// every delivery is acknowledged so that the provider stops.
func TestConcurrentDeliveriesOfOneEvent(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s, orderID := paidAtTheProvider(t, h)
	event := succeededEvent(t, h, orderID)
	const n = 8
	answers := make(chan *testkit.Response, n)
	for range n {
		go func() { answers <- deliverEvent(t, h, event) }()
	}
	fresh := 0
	for range n {
		answer := object(t, (<-answers).RequireStatus(t, http.StatusOK))
		if answer["outcome"] != "applied" {
			t.Errorf("a delivery was answered %v", answer)
		}
		if answer["duplicate"] == false {
			fresh++
		}
	}
	if fresh != 1 || storedEvents(t, h) != 1 || audited(t, h, "payment.succeeded", orderID.String()) != 1 {
		t.Fatalf("%d deliveries were new, %d events stored, the payment recorded %d times", fresh, storedEvents(t, h), audited(t, h, "payment.succeeded", orderID.String()))
	}
	if settlementStatus(t, h, s.ID) != "paid" {
		t.Fatalf("settlement = %s", settlementStatus(t, h, s.ID))
	}
}

// Two different success events for one order at the same moment pay it once.
func TestTwoEventsAboutOnePayment(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s, orderID := paidAtTheProvider(t, h)
	first, second := succeededEvent(t, h, orderID), succeededEvent(t, h, orderID)
	answers := make(chan *testkit.Response, 2)
	for _, event := range []webhookEvent{first, second} {
		go func() { answers <- deliverEvent(t, h, event) }()
	}
	outcomes := map[any]int{}
	for range 2 {
		outcomes[object(t, (<-answers).RequireStatus(t, http.StatusOK))["outcome"]]++
	}
	if outcomes["applied"] != 1 {
		t.Fatalf("outcomes = %v, want exactly one applied", outcomes)
	}
	if got := strings.Join(notices(t, h, s.Buyer), " "); strings.Count(got, "payment_received") != 1 {
		t.Errorf("notices for the buyer = %s", got)
	}
}

// A signed event about one sale's payment cannot pay for another sale, whichever
// of the two references is borrowed.
func TestAnEventCannotPayForAnotherSale(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	paid, paidOrder := paidAtTheProvider(t, h)
	unpaid, unpaidOrder := openOrder(t, h)

	borrowedRef := succeededEvent(t, h, paidOrder)
	borrowedRef.Data.MerchantOrder = unpaidOrder.String()
	borrowedOrder := succeededEvent(t, h, unpaidOrder)
	borrowedOrder.Data.MerchantOrder = paidOrder.String()
	for name, event := range map[string]webhookEvent{"the paid reference": borrowedRef, "the unpaid reference": borrowedOrder} {
		if answer := object(t, deliverEvent(t, h, event).RequireStatus(t, http.StatusOK)); answer["outcome"] != "mismatch" {
			t.Errorf("%s was answered %v", name, answer)
		}
	}
	// An order whose reference was never recorded is not paid by a borrowed one.
	exec(t, h, `UPDATE payment_orders SET provider_ref = NULL, hosted_url = NULL WHERE id = $1`, unpaidOrder)
	again := borrowedRef
	again.ID = "evt_test_" + uuid.NewString()
	if answer := object(t, deliverEvent(t, h, again).RequireStatus(t, http.StatusOK)); answer["outcome"] != "mismatch" {
		t.Errorf("without a recorded reference: %v", answer)
	}
	requireUnpaid(t, h, unpaid.ID)
	requireUnpaid(t, h, paid.ID)
}

// A success reported late never undoes a refund, and one reported for a payment
// that was already returned does not start the handover.
func TestASuccessAfterARefundIsStale(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	orderID := pay(t, h, s)
	refund(t, h.SignIn(t, h.Staff(t, authz.RoleFinance)), s.ID, "8559750").RequireStatus(t, http.StatusOK)
	h.RunJobs(t)
	late := succeededEvent(t, h, orderID)
	late.Created = time.Now().Add(time.Minute).UTC().Format(time.RFC3339Nano)
	if answer := object(t, deliverEvent(t, h, late).RequireStatus(t, http.StatusOK)); answer["outcome"] != "stale" {
		t.Fatalf("answer = %v", answer)
	}
	if status, order := settlementStatus(t, h, s.ID), orderStatus(t, h, orderID); status != "refunded" || order != "refunded" {
		t.Fatalf("settlement %s, order %s", status, order)
	}

	// The first we hear of a payment is that it was refunded.
	other, otherOrder := paidAtTheProvider(t, h)
	exec(t, h, `UPDATE sandbox_psp.payments SET status = 'refunded', refunded_minor = amount_minor WHERE merchant_order = $1`, otherOrder.String())
	returned := succeededEvent(t, h, otherOrder)
	returned.Type, returned.Data.Refunded = "payment_refunded", "8559750.00"
	if answer := object(t, deliverEvent(t, h, returned).RequireStatus(t, http.StatusOK)); answer["outcome"] != "applied" {
		t.Fatalf("answer = %v", answer)
	}
	if status, order := settlementStatus(t, h, other.ID), orderStatus(t, h, otherOrder); status != "refunded" || order != "refunded" {
		t.Fatalf("settlement %s, order %s", status, order)
	}
	requireProblem(t, confirm(t, h.SignIn(t, other.Seller), other.ID, "documents_ready", nil), http.StatusConflict, "settlement_on_hold")
}

// The signature covers the raw bytes: what cannot be read, is too large or was
// written differently is refused before and after verification alike.
func TestWebhookBodiesAtTheEdge(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s, orderID := paidAtTheProvider(t, h)
	event := succeededEvent(t, h, orderID)
	body, _ := json.Marshal(event)
	secret := h.Config.SandboxWebhookSecret

	// Oversized, signed or not.
	padded := append(bytes.Repeat([]byte(" "), 64<<10), body...)
	requireProblem(t, deliver(t, h, padded, secret, time.Now()), http.StatusRequestEntityTooLarge, "payload_too_large")
	requireProblem(t, deliver(t, h, padded, "not-the-secret", time.Now()), http.StatusRequestEntityTooLarge, "payload_too_large")
	// Two documents in one body, an empty body, an array, a bare null.
	for name, raw := range map[string]string{
		"two events": string(body) + string(body), "nothing": "", "an array": "[" + string(body) + "]", "null": "null", "a string": `"paid"`,
	} {
		if answer := deliver(t, h, []byte(raw), secret, time.Now()); answer.Status != http.StatusBadRequest {
			t.Errorf("%s was answered %d %q", name, answer.Status, answer.Code())
		}
	}
	// The same event re-encoded does not carry the signature of the original.
	now := time.Now().Unix()
	indented, _ := json.MarshalIndent(event, "", "  ")
	for name, headers := range map[string][2]string{
		"re-encoded":                  {strconv.FormatInt(now, 10), payments.SignWebhook(secret, now, body)},
		"signed without its time":     {strconv.FormatInt(now, 10), strings.TrimPrefix(payments.SignWebhook(secret, now, nil), "")},
		"a time that is not a number": {"now", payments.SignWebhook(secret, now, indented)},
		"a time before the epoch":     {"-1", payments.SignWebhook(secret, -1, indented)},
		"a time beyond counting":      {"99999999999999999999", payments.SignWebhook(secret, now, indented)},
		"an endless list of guesses":  {strconv.FormatInt(now, 10), strings.Repeat("v1="+strings.Repeat("0", 64)+",", 40) + payments.SignWebhook(secret, now, indented)},
	} {
		requireProblem(t, h.NewClient().POST(t, settlement.WebhookPath+"sandbox", testkit.RawBody{ContentType: "application/json", Data: indented},
			testkit.WithHeader(payments.HeaderTimestamp, headers[0]), testkit.WithHeader(payments.HeaderSignature, headers[1])),
			http.StatusBadRequest, "webhook_signature_invalid")
		_ = name
	}
	// The edge of the freshness window, on both sides of the clock.
	for _, skew := range []time.Duration{-5*time.Minute - 2*time.Second, 5*time.Minute + 2*time.Second} {
		requireProblem(t, deliver(t, h, body, secret, time.Now().Add(skew)), http.StatusBadRequest, "webhook_timestamp_stale")
	}
	if n := storedEvents(t, h); n != 0 {
		t.Fatalf("%d events were stored", n)
	}
	requireUnpaid(t, h, s.ID)
	deliver(t, h, body, secret, time.Now().Add(5*time.Minute-2*time.Second)).RequireStatus(t, http.StatusOK)
	if settlementStatus(t, h, s.ID) != "paid" {
		t.Fatal("an event signed at the edge of the window was not applied")
	}
}

// Many checkouts at the same moment open one order and one page.
func TestSimultaneousCheckoutsOpenOneOrder(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	buyer := h.SignIn(t, s.Buyer)
	const n = 6
	answers := make(chan *testkit.Response, n)
	for range n {
		go func() { answers <- buyer.POST(t, settlementPath(s.ID, "/checkout"), nil) }()
	}
	seen := map[string]bool{}
	for range n {
		answer := object(t, (<-answers).RequireStatus(t, http.StatusOK))
		seen[text(t, answer, "order_id")+" "+text(t, answer, "redirect_url")] = true
	}
	if len(seen) != 1 {
		t.Fatalf("%d checkouts gave %d different orders or pages: %v", n, len(seen), seen)
	}
	if orders, pages := one[int](t, h, `SELECT count(*) FROM payment_orders`), one[int](t, h, `SELECT count(*) FROM sandbox_psp.payments`); orders != 1 || pages != 1 {
		t.Fatalf("%d orders and %d payments at the provider", orders, pages)
	}
	if audited := one[int](t, h, `SELECT count(*) FROM audit_log WHERE action = 'payment.order_created'`); audited != 1 {
		t.Errorf("the order was audited %d times", audited)
	}
}

// The money arriving and staff cancelling the sale at the same moment: whichever
// comes first, the money is accounted for and nobody is told two stories.
func TestAPaymentAndACancellationAtOnce(t *testing.T) {
	t.Parallel()
	for i := range 4 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			h := newApp(t)
			s, orderID := paidAtTheProvider(t, h)
			makeOverdue(t, h, s.ID)
			reviewOverdue(t, h)
			review := caseOf(t, h, s.ID, casework.TypeDefaultReview)
			finance := h.SignIn(t, h.Staff(t, authz.RoleFinance))
			event := succeededEvent(t, h, orderID)

			delivered, decided := make(chan *testkit.Response, 1), make(chan *testkit.Response, 1)
			go func() { delivered <- deliverEvent(t, h, event) }()
			go func() {
				decided <- resolve(t, finance, review, map[string]any{"resolution_code": "cancel_sale_buyer_default", "reason": "No payment and no answer for days."})
			}()
			if answer := object(t, (<-delivered).RequireStatus(t, http.StatusOK)); answer["outcome"] != "applied" {
				t.Fatalf("the event was answered %v", answer)
			}
			decision := <-decided
			if status := orderStatus(t, h, orderID); status != "succeeded" {
				t.Fatalf("order = %s", status)
			}
			switch settlementStatus(t, h, s.ID) {
			case "cancelled":
				decision.RequireStatus(t, http.StatusOK)
				if caseCount(t, h, s.ID, casework.TypeSettlementException) != 1 {
					t.Fatal("the sale is cancelled with the buyer's money on it and nobody was told")
				}
			case "default_review":
				requireProblem(t, decision, http.StatusUnprocessableEntity, "resolution_blocked")
				if one[bool](t, h, `SELECT paid_at IS NULL FROM settlements WHERE id = $1`, s.ID) {
					t.Fatal("the payment is not on the settlement")
				}
			default:
				t.Fatalf("settlement = %s", settlementStatus(t, h, s.ID))
			}
		})
	}
}

// Text that the database cannot keep is refused as invalid input wherever a
// person can write some. It is not a server fault.
func TestTextWithANulCharacterIsInvalidInput(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	pay(t, h, s)
	agreePickup(t, h, s)
	buyer, seller := h.SignIn(t, s.Buyer), h.SignIn(t, s.Seller)
	finance := h.SignIn(t, h.Staff(t, authz.RoleFinance))
	number := one[int](t, h, `SELECT case_number FROM cases WHERE id = $1`, func() uuid.UUID {
		other := newSale(t, h)
		return dispute(t, h, h.SignIn(t, other.Buyer), other.ID)
	}())
	otherBuyer := one[uuid.UUID](t, h, `SELECT s.buyer_user_id FROM settlements s JOIN cases c ON c.settlement_id = s.id WHERE c.case_number = $1`, number)
	disputed := one[uuid.UUID](t, h, `SELECT settlement_id FROM cases WHERE case_number = $1`, number)
	const nul = "a text with a \x00 character in it"
	place, note := pickupTerms(2, nul), pickupTerms(2, "House 27, DHA, Lahore")
	note["contact_note"] = nul

	for name, answer := range map[string]*testkit.Response{
		"a pickup place":     seller.PUT(t, settlementPath(s.ID, "/pickup"), place),
		"a contact note":     seller.PUT(t, settlementPath(s.ID, "/pickup"), note),
		"a step note":        confirm(t, seller, s.ID, "documents_ready", map[string]any{"note": nul}),
		"a dispute":          buyer.POST(t, settlementPath(s.ID, "/disputes"), map[string]any{"reason_code": "other", "details": nul}),
		"a message":          h.SignIn(t, testkit.User{ID: otherBuyer}).POST(t, settlementPath(disputed, "/messages"), map[string]any{"case_number": number, "body": nul}),
		"a payout reference": finance.POST(t, adminPath(s.ID, "/payout"), map[string]any{"action": "release", "reference": "MZN\x00TRF", "reason": "Both parties confirmed the handover."}),
		"a payout reason":    finance.POST(t, adminPath(s.ID, "/payout"), map[string]any{"action": "hold", "reason": nul}),
		"a refund reason":    finance.POST(t, adminPath(s.ID, "/refund"), map[string]any{"amount": "1", "reason": nul}),
		"a reconcile reason": finance.POST(t, adminPath(s.ID, "/reconcile"), map[string]any{"reason": nul}),
		"a staff search":     finance.GET(t, "/v1/admin/settlements?q=a%00b"),
	} {
		if answer.Status != http.StatusBadRequest || answer.Code() != "validation_failed" {
			t.Errorf("%s with a NUL character was answered %d %q", name, answer.Status, answer.Code())
		}
	}
	if status := settlementStatus(t, h, s.ID); status != "in_handover" {
		t.Fatalf("settlement = %s", status)
	}
	if refunded := one[int64](t, h, `SELECT coalesce(sum(refunded_minor), 0)::bigint FROM sandbox_psp.payments`); refunded != 0 {
		t.Fatalf("a refund of %d went out on a refused request", refunded)
	}
}

// Every change of a settlement or a payment order leaves an audit entry written
// by the same transaction.
func TestEveryChangeIsAudited(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	buyer, seller := h.SignIn(t, s.Buyer), h.SignIn(t, s.Seller)
	finance, compliance := h.SignIn(t, h.Staff(t, authz.RoleFinance)), h.SignIn(t, h.Staff(t, authz.RoleCompliance))
	var orderID uuid.UUID
	var token string
	papers := evidence(t, h, s.Buyer, s.ID, "transfer_evidence")
	terms := pickupTerms(2, "House 27, Street 4, Phase 5, DHA, Lahore")
	var caseID uuid.UUID

	for _, change := range []struct {
		name string
		make func()
	}{
		{"opening a checkout", func() { orderID, token = checkout(t, buyer, s.ID) }},
		{"the provider reporting that it is processing", func() {
			buyer.POST(t, "/v1/dev/sandbox-payments/"+token+"/outcome", map[string]any{"outcome": "delay", "delay_seconds": 600}).RequireStatus(t, http.StatusOK)
			deliverPending(t, h)
		}},
		{"the payment", func() {
			exec(t, h, `UPDATE sandbox_psp.payments SET status = 'succeeded' WHERE merchant_order = $1`, orderID.String())
			deliverEvent(t, h, succeededEvent(t, h, orderID)).RequireStatus(t, http.StatusOK)
		}},
		{"proposing a pickup", func() { seller.PUT(t, settlementPath(s.ID, "/pickup"), terms).RequireStatus(t, http.StatusOK) }},
		{"accepting the pickup", func() { buyer.PUT(t, settlementPath(s.ID, "/pickup"), terms).RequireStatus(t, http.StatusOK) }},
		{"confirming the documents", func() { confirm(t, seller, s.ID, "documents_ready", nil).RequireStatus(t, http.StatusOK) }},
		{"a dispute", func() { caseID = dispute(t, h, seller, s.ID) }},
		{"the decision on it", func() {
			resolve(t, compliance, caseID, map[string]any{"dismiss": true, "reason": "The seller found the missing key."}).RequireStatus(t, http.StatusOK)
		}},
		{"collecting the vehicle: seller", func() { confirm(t, seller, s.ID, "vehicle_collected", nil).RequireStatus(t, http.StatusOK) }},
		{"collecting the vehicle: buyer", func() { confirm(t, buyer, s.ID, "vehicle_collected", nil).RequireStatus(t, http.StatusOK) }},
		{"applying for the transfer", func() { confirm(t, buyer, s.ID, "transfer_submitted", nil).RequireStatus(t, http.StatusOK) }},
		{"completing the transfer", func() {
			confirm(t, buyer, s.ID, "transfer_completed", map[string]any{"evidence_asset_id": papers}).RequireStatus(t, http.StatusOK)
		}},
		{"confirming the handover: buyer", func() { confirm(t, buyer, s.ID, "completion_confirmed", nil).RequireStatus(t, http.StatusOK) }},
		{"confirming the handover: seller", func() { confirm(t, seller, s.ID, "completion_confirmed", nil).RequireStatus(t, http.StatusOK) }},
		{"holding the payout", func() { hold(t, finance, s.ID).RequireStatus(t, http.StatusOK) }},
		{"releasing the payout", func() { release(t, finance, s.ID).RequireStatus(t, http.StatusOK) }},
	} {
		type versions struct{ settlement, order, steps string }
		read := func() versions {
			return versions{
				one[string](t, h, `SELECT xmin::text FROM settlements WHERE id = $1`, s.ID),
				one[string](t, h, `SELECT coalesce((SELECT xmin::text FROM payment_orders WHERE settlement_id = $1), '')`, s.ID),
				one[string](t, h, `SELECT string_agg(xmin::text, ',' ORDER BY code) FROM handover_steps WHERE settlement_id = $1`, s.ID),
			}
		}
		before, entries := read(), one[int](t, h, `SELECT count(*) FROM audit_log`)
		change.make()
		if after := read(); reflect.DeepEqual(before, after) {
			t.Fatalf("%s changed nothing", change.name)
		}
		if one[int](t, h, `SELECT count(*) FROM audit_log`) == entries {
			t.Errorf("%s left no audit entry", change.name)
			continue
		}
		// Every transaction that wrote one of the records also wrote an entry.
		silent := one[int](t, h, `
			SELECT count(*) FROM (
			  SELECT xmin FROM settlements WHERE id = $1
			  UNION SELECT xmin FROM payment_orders WHERE settlement_id = $1 AND hosted_url IS NOT NULL AND status <> 'created'
			  UNION SELECT xmin FROM handover_steps WHERE settlement_id = $1
			) w WHERE NOT EXISTS (SELECT 1 FROM audit_log a WHERE a.xmin = w.xmin)`, s.ID)
		if silent != 0 && change.name != "opening a checkout" {
			t.Errorf("after %s, %d transactions changed the sale without an audit entry", change.name, silent)
		}
	}
	// The place of the pickup is between the parties: the log has no address.
	if n := one[int](t, h, `SELECT count(*) FROM audit_log WHERE metadata::text LIKE '%House 27%'`); n != 0 {
		t.Errorf("%d audit entries hold the pickup address", n)
	}
}

// Nothing the parties or staff are told claims an arrangement that does not exist.
func TestNoTextClaimsEscrow(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	pay(t, h, s)
	completeHandover(t, h, s)
	release(t, h.SignIn(t, h.Staff(t, authz.RoleFinance)), s.ID).RequireStatus(t, http.StatusOK)
	h.RunJobs(t)
	for _, table := range []string{"notifications", "email_messages", "cases", "case_events", "handover_steps", "invoices", "settlements"} {
		if n := one[int](t, h, `SELECT count(*) FROM `+table+` r WHERE r::text ~* '\m(escrow|in trust|guaranteed|insured)\M'`); n != 0 {
			t.Errorf("%d rows of %s speak of escrow, trust or a guarantee", n, table)
		}
	}
}

// The sale can be cancelled while the provider is still opening the page. The
// buyer is then not sent there to pay for a sale that no longer exists.
func TestACheckoutOvertakenByACancellation(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	makeOverdue(t, h, s.ID)
	reviewOverdue(t, h)
	finance := h.SignIn(t, h.Staff(t, authz.RoleFinance))
	review := caseOf(t, h, s.ID, casework.TypeDefaultReview)
	resolve(t, finance, review, map[string]any{
		"resolution_code": "extend_deadline", "reason": "One more day, as the buyer asked.", "payment_due_at": time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339),
	}).RequireStatus(t, http.StatusOK)
	buyer := h.SignIn(t, s.Buyer)

	// The provider is slow to open the page: its table takes no new rows.
	provider, err := h.Pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = provider.Rollback(context.Background()) }()
	if _, err := provider.Exec(t.Context(), `LOCK TABLE sandbox_psp.payments IN SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	answered := make(chan *testkit.Response, 1)
	go func() { answered <- buyer.POST(t, settlementPath(s.ID, "/checkout"), nil) }()
	waitForBlocked(t, h, 1)
	caseID := dispute(t, h, h.SignIn(t, s.Seller), s.ID)
	resolve(t, h.SignIn(t, h.Staff(t, authz.RoleCompliance)), caseID, map[string]any{
		"resolution_code": "mutual_cancel", "reason": "Both parties want out of the sale.",
	}).RequireStatus(t, http.StatusOK)
	if err := provider.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	requireProblem(t, <-answered, http.StatusConflict, "settlement_not_payable")
}

// A dispute raised at the very moment the other party completes the handover: one
// of the two happens, never both.
func TestADisputeAndTheLastConfirmationAtOnce(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	pay(t, h, s)
	agreePickup(t, h, s)
	buyer, seller := h.SignIn(t, s.Buyer), h.SignIn(t, s.Seller)
	papers := evidence(t, h, s.Buyer, s.ID, "transfer_evidence")
	confirm(t, seller, s.ID, "documents_ready", nil).RequireStatus(t, http.StatusOK)
	confirm(t, seller, s.ID, "vehicle_collected", nil).RequireStatus(t, http.StatusOK)
	confirm(t, buyer, s.ID, "vehicle_collected", nil).RequireStatus(t, http.StatusOK)
	confirm(t, buyer, s.ID, "transfer_submitted", nil).RequireStatus(t, http.StatusOK)
	confirm(t, buyer, s.ID, "transfer_completed", map[string]any{"evidence_asset_id": papers}).RequireStatus(t, http.StatusOK)
	confirm(t, buyer, s.ID, "completion_confirmed", nil).RequireStatus(t, http.StatusOK)

	disputed, completed := make(chan *testkit.Response, 1), make(chan *testkit.Response, 1)
	go func() {
		disputed <- buyer.POST(t, settlementPath(s.ID, "/disputes"), map[string]any{"reason_code": "other", "details": "I confirmed too early: the spare key is missing."})
	}()
	go func() { completed <- confirm(t, seller, s.ID, "completion_confirmed", nil) }()
	raised, confirmed := <-disputed, <-completed
	switch status, payout := settlementStatus(t, h, s.ID), payoutStatus(t, h, s.ID); status {
	case "completed":
		confirmed.RequireStatus(t, http.StatusOK)
		requireProblem(t, raised, http.StatusConflict, "dispute_not_available")
	case "disputed":
		raised.RequireStatus(t, http.StatusCreated)
		requireProblem(t, confirmed, http.StatusConflict, "settlement_on_hold")
		if payout != "not_due" {
			t.Fatalf("the payout of a disputed sale is %s", payout)
		}
	default:
		t.Fatalf("settlement = %s", status)
	}
}
