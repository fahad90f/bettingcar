package settlement_test

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
	"github.com/fahad90f/bettingcar/internal/settlement"
	"github.com/fahad90f/bettingcar/internal/settlement/payments"
)

// openOrder is a sale whose buyer has opened a checkout and done nothing more.
func openOrder(t *testing.T, h *testkit.Harness) (sale, uuid.UUID) {
	t.Helper()
	s := newSale(t, h)
	orderID, _ := checkout(t, h.SignIn(t, s.Buyer), s.ID)
	return s, orderID
}

// paidAtTheProvider is a sale whose payment has succeeded at the provider while
// no event about it has reached us: the delivery was lost on the way.
func paidAtTheProvider(t *testing.T, h *testkit.Harness) (sale, uuid.UUID) {
	t.Helper()
	s := newSale(t, h)
	buyer := h.SignIn(t, s.Buyer)
	orderID, token := checkout(t, buyer, s.ID)
	decide(t, buyer, token, payments.OutcomeSucceed)
	exec(t, h, `DELETE FROM jobs WHERE kind = $1`, payments.KindSandboxDeliver)
	return s, orderID
}

func storedEvents(t *testing.T, h *testkit.Harness) int {
	t.Helper()
	return one[int](t, h, `SELECT count(*) FROM payment_events`)
}

// A delivery that is not signed with the shared secret is refused before anything
// is read from it, and nothing is stored.
func TestWebhookRefusesABadSignature(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s, orderID := paidAtTheProvider(t, h)
	body, _ := json.Marshal(succeededEvent(t, h, orderID))
	now := time.Now()
	stamp := strconv.FormatInt(now.Unix(), 10)
	valid := payments.SignWebhook(h.Config.SandboxWebhookSecret, now.Unix(), body)
	path := settlement.WebhookPath + "sandbox"
	raw := testkit.RawBody{ContentType: "application/json", Data: body}

	// Signed with another secret.
	requireProblem(t, deliver(t, h, body, "not-the-shared-secret", now), http.StatusBadRequest, "webhook_signature_invalid")
	// A valid signature for a different body: one byte of the amount was changed.
	tampered := []byte(string(body[:len(body)-1]) + " }")
	requireProblem(t, h.NewClient().POST(t, path, testkit.RawBody{ContentType: "application/json", Data: tampered},
		testkit.WithHeader(payments.HeaderTimestamp, stamp), testkit.WithHeader(payments.HeaderSignature, valid)),
		http.StatusBadRequest, "webhook_signature_invalid")
	// A valid signature presented with another timestamp.
	requireProblem(t, h.NewClient().POST(t, path, raw,
		testkit.WithHeader(payments.HeaderTimestamp, strconv.FormatInt(now.Unix()+1, 10)), testkit.WithHeader(payments.HeaderSignature, valid)),
		http.StatusBadRequest, "webhook_signature_invalid")
	// No signature, no timestamp, and signatures that are not in the scheme.
	requireProblem(t, h.NewClient().POST(t, path, raw, testkit.WithHeader(payments.HeaderTimestamp, stamp)),
		http.StatusBadRequest, "webhook_signature_invalid")
	requireProblem(t, h.NewClient().POST(t, path, raw, testkit.WithHeader(payments.HeaderSignature, valid)),
		http.StatusBadRequest, "webhook_signature_invalid")
	for _, malformed := range []string{valid[3:], "v2=" + valid[3:], "v1=zz" + valid[5:], "V1=" + valid[3:], valid + ","} {
		requireProblem(t, h.NewClient().POST(t, path, raw,
			testkit.WithHeader(payments.HeaderTimestamp, stamp), testkit.WithHeader(payments.HeaderSignature, malformed)),
			http.StatusBadRequest, "webhook_signature_invalid")
	}

	requireUnpaid(t, h, s.ID)
	if n := storedEvents(t, h); n != 0 {
		t.Fatalf("%d events were stored from deliveries that failed verification", n)
	}

	// While a secret is rotated the header may carry several signatures; one valid
	// one is enough.
	rotated := payments.SignWebhook("the-previous-secret", now.Unix(), body) + "," + valid
	answer := object(t, h.NewClient().POST(t, path, raw,
		testkit.WithHeader(payments.HeaderTimestamp, stamp), testkit.WithHeader(payments.HeaderSignature, rotated)).
		RequireStatus(t, http.StatusOK))
	if answer["outcome"] != "applied" || answer["duplicate"] != false {
		t.Fatalf("a correctly signed delivery was answered %v", answer)
	}
}

// A correctly signed delivery outside the freshness window is refused, so that a
// captured request cannot be replayed later.
func TestWebhookRefusesAStaleTimestamp(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s, orderID := paidAtTheProvider(t, h)
	body, _ := json.Marshal(succeededEvent(t, h, orderID))
	secret := h.Config.SandboxWebhookSecret

	for name, signedAt := range map[string]time.Time{
		"six minutes ago":  time.Now().Add(-6 * time.Minute),
		"a day ago":        time.Now().Add(-24 * time.Hour),
		"six minutes away": time.Now().Add(6 * time.Minute),
	} {
		answer := deliver(t, h, body, secret, signedAt)
		if answer.Status != http.StatusBadRequest || answer.Code() != "webhook_timestamp_stale" {
			t.Errorf("signed %s: answer = %d %q, want 400 webhook_timestamp_stale", name, answer.Status, answer.Code())
		}
	}
	requireUnpaid(t, h, s.ID)
	if n := storedEvents(t, h); n != 0 {
		t.Fatalf("%d events were stored from stale deliveries", n)
	}
	// Inside the window, earlier or later, the same body is accepted.
	deliver(t, h, body, secret, time.Now().Add(-4*time.Minute)).RequireStatus(t, http.StatusOK)
	if settlementStatus(t, h, s.ID) != "paid" {
		t.Fatal("a fresh, correctly signed event was not applied")
	}
}

// A replayed event changes nothing and is answered as a duplicate with the
// outcome recorded the first time.
func TestWebhookAnswersAReplayedEventAsADuplicate(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s, orderID := paidAtTheProvider(t, h)
	event := succeededEvent(t, h, orderID)

	first := object(t, deliverEvent(t, h, event).RequireStatus(t, http.StatusOK))
	if first["received"] != true || first["duplicate"] != false || first["outcome"] != "applied" {
		t.Fatalf("first delivery = %v", first)
	}
	paidAt := one[time.Time](t, h, `SELECT paid_at FROM settlements WHERE id = $1`, s.ID)

	for range 3 {
		again := object(t, deliverEvent(t, h, event).RequireStatus(t, http.StatusOK))
		if again["duplicate"] != true || again["outcome"] != "applied" {
			t.Fatalf("replayed delivery = %v", again)
		}
	}
	// The same id with another story is still the same event: it is not read again.
	forged := event
	forged.Type, forged.Data.Refunded = "payment_refunded", "8559750.00"
	if again := object(t, deliverEvent(t, h, forged).RequireStatus(t, http.StatusOK)); again["duplicate"] != true {
		t.Fatalf("an event id seen before was processed again: %v", again)
	}

	if got := eventOutcomes(t, h, orderID); !reflect.DeepEqual(got, []string{"payment_succeeded:applied"}) {
		t.Fatalf("stored events = %v", got)
	}
	if !paidAt.Equal(one[time.Time](t, h, `SELECT paid_at FROM settlements WHERE id = $1`, s.ID)) || orderStatus(t, h, orderID) != "succeeded" {
		t.Fatal("a replay changed the settlement")
	}
	if n := audited(t, h, "payment.succeeded", orderID.String()); n != 1 {
		t.Fatalf("the payment was recorded %d times", n)
	}
}

// An event that names no payment order of ours is recorded and changes nothing.
func TestWebhookRecordsAnUnknownOrder(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s, orderID := openOrder(t, h)
	event := succeededEvent(t, h, orderID)
	event.Data.MerchantOrder = uuid.NewString()

	answer := object(t, deliverEvent(t, h, event).RequireStatus(t, http.StatusOK))
	if answer["outcome"] != "unknown_order" || answer["duplicate"] != false {
		t.Fatalf("answer = %v", answer)
	}
	if again := object(t, deliverEvent(t, h, event).RequireStatus(t, http.StatusOK)); again["outcome"] != "unknown_order" || again["duplicate"] != true {
		t.Fatalf("second delivery = %v", again)
	}
	outcome := one[string](t, h, `SELECT outcome FROM payment_events WHERE provider_event_id = $1 AND order_id IS NULL`, event.ID)
	if outcome != "unknown_order" || storedEvents(t, h) != 1 {
		t.Fatalf("recorded outcome = %s, events = %d", outcome, storedEvents(t, h))
	}
	requireUnpaid(t, h, s.ID)
	if orderStatus(t, h, orderID) != "created" {
		t.Fatalf("the real order moved to %s", orderStatus(t, h, orderID))
	}
	if n := one[int](t, h, `SELECT count(*) FROM cases`); n != 0 {
		t.Fatalf("%d cases were opened for an event that names no sale", n)
	}
}

// An event that disagrees with its order on the amount, the currency or the
// reference never marks anything paid. It is recorded as a mismatch, listed for
// finance staff and given a settlement_exception case.
func TestWebhookMismatchesNeverMarkAnythingPaid(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		change func(*webhookEvent)
		kind   string
	}{
		"wrong amount":          {func(e *webhookEvent) { e.Data.Amount = "8559749.99" }, "amount_mismatch"},
		"a much smaller amount": {func(e *webhookEvent) { e.Data.Amount = "1.00" }, "amount_mismatch"},
		"wrong currency":        {func(e *webhookEvent) { e.Data.Currency = "USD" }, "currency_mismatch"},
		"a currency this deployment does not handle": {func(e *webhookEvent) { e.Data.Currency = "XTS" }, "currency_mismatch"},
		"another payment's reference":                {func(e *webhookEvent) { e.Data.PaymentRef = "sbx_pay_SOMEONEELSES0000" }, "status_mismatch"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newApp(t)
			s, orderID := paidAtTheProvider(t, h)
			event := succeededEvent(t, h, orderID)
			test.change(&event)

			answer := object(t, deliverEvent(t, h, event).RequireStatus(t, http.StatusOK))
			if answer["outcome"] != "mismatch" || answer["duplicate"] != false {
				t.Fatalf("answer = %v", answer)
			}
			requireUnpaid(t, h, s.ID)
			if orderStatus(t, h, orderID) != "created" || settlementStatus(t, h, s.ID) != "payment_pending" {
				t.Fatalf("order %s, settlement %s", orderStatus(t, h, orderID), settlementStatus(t, h, s.ID))
			}
			if got := eventOutcomes(t, h, orderID); !reflect.DeepEqual(got, []string{"payment_succeeded:mismatch"}) {
				t.Fatalf("stored events = %v", got)
			}
			if kind := one[string](t, h, `SELECT kind FROM payment_discrepancies WHERE order_id = $1 AND cleared_at IS NULL`, orderID); kind != test.kind {
				t.Fatalf("discrepancy kind = %s, want %s", kind, test.kind)
			}
			if n := caseCount(t, h, s.ID, casework.TypeSettlementException); n != 1 {
				t.Fatalf("%d settlement_exception cases, want 1", n)
			}
			if audited(t, h, "payment.mismatch", orderID.String()) != 1 {
				t.Error("the mismatch was not audited")
			}
			// A second mismatching event about the same order adds to the same
			// finding; it does not open a second case.
			second := succeededEvent(t, h, orderID)
			test.change(&second)
			deliverEvent(t, h, second).RequireStatus(t, http.StatusOK)
			if n := caseCount(t, h, s.ID, casework.TypeSettlementException); n != 1 {
				t.Fatalf("%d settlement_exception cases after a second mismatch, want 1", n)
			}
			requireUnpaid(t, h, s.ID)

			// The right event still gets through afterwards, and the finding clears.
			deliverEvent(t, h, succeededEvent(t, h, orderID)).RequireStatus(t, http.StatusOK)
			if settlementStatus(t, h, s.ID) != "paid" {
				t.Fatalf("settlement = %s after the correct event", settlementStatus(t, h, s.ID))
			}
			if open := one[int](t, h, `SELECT count(*) FROM payment_discrepancies WHERE cleared_at IS NULL`); open != 0 {
				t.Fatalf("%d discrepancies are still open after the records agreed", open)
			}
		})
	}
}

// A signed event that claims a payment the provider's own record does not show is
// not believed.
func TestWebhookDoesNotBelieveWhatTheProviderDoesNotConfirm(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s, orderID := openOrder(t, h)

	// The buyer has done nothing at the provider: its record says requires_action.
	answer := object(t, deliverEvent(t, h, succeededEvent(t, h, orderID)).RequireStatus(t, http.StatusOK))
	if answer["outcome"] != "mismatch" {
		t.Fatalf("answer = %v", answer)
	}
	requireUnpaid(t, h, s.ID)
	if n := caseCount(t, h, s.ID, casework.TypeSettlementException); n != 1 {
		t.Fatalf("%d settlement_exception cases, want 1", n)
	}
}

// A body that is not a payment event is refused after the signature has been
// checked, and nothing is stored.
func TestWebhookRefusesWhatIsNotAnEvent(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	_, orderID := openOrder(t, h)
	secret := h.Config.SandboxWebhookSecret

	requireProblem(t, deliver(t, h, []byte(`{"id": "evt_1", "type":`), secret, time.Now()), http.StatusBadRequest, "invalid_json")
	requireProblem(t, deliver(t, h, []byte(`not json at all`), secret, time.Now()), http.StatusBadRequest, "invalid_json")

	valid := succeededEvent(t, h, orderID)
	invalid := map[string]func(map[string]any){
		"an unknown type":         func(e map[string]any) { e["type"] = "payment_reversed" },
		"no id":                   func(e map[string]any) { delete(e, "id") },
		"an extra member":         func(e map[string]any) { e["card_number"] = "4111111111111111" },
		"a negative amount":       func(e map[string]any) { e["data"].(map[string]any)["amount"] = "-1.00" },
		"a zero amount":           func(e map[string]any) { e["data"].(map[string]any)["amount"] = "0.00" },
		"an amount as a number":   func(e map[string]any) { e["data"].(map[string]any)["amount"] = 8559750 },
		"a lower-case currency":   func(e map[string]any) { e["data"].(map[string]any)["currency"] = "pkr" },
		"an order that is no id":  func(e map[string]any) { e["data"].(map[string]any)["merchant_order"] = "order-24" },
		"a date that is not one":  func(e map[string]any) { e["created"] = "yesterday" },
		"no data":                 func(e map[string]any) { delete(e, "data") },
		"an extra member of data": func(e map[string]any) { e["data"].(map[string]any)["cvv"] = "123" },
	}
	for name, change := range invalid {
		var event map[string]any
		encoded, _ := json.Marshal(valid)
		_ = json.Unmarshal(encoded, &event)
		change(event)
		body, _ := json.Marshal(event)
		answer := deliver(t, h, body, secret, time.Now())
		if answer.Status != http.StatusBadRequest || answer.Code() != "validation_failed" {
			t.Errorf("%s: answer = %d %q, want 400 validation_failed\nbody: %s", name, answer.Status, answer.Code(), answer.Body)
		}
	}
	if n := storedEvents(t, h); n != 0 {
		t.Fatalf("%d events were stored from bodies that are not events", n)
	}
	if orderStatus(t, h, orderID) != "created" {
		t.Fatalf("order = %s", orderStatus(t, h, orderID))
	}
}

// The path must name the provider this deployment is configured with.
func TestWebhookIsForTheConfiguredProviderOnly(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	_, orderID := openOrder(t, h)
	body, _ := json.Marshal(succeededEvent(t, h, orderID))
	now := time.Now()
	answer := h.NewClient().POST(t, settlement.WebhookPath+"stripe",
		testkit.RawBody{ContentType: "application/json", Data: body},
		testkit.WithHeader(payments.HeaderTimestamp, strconv.FormatInt(now.Unix(), 10)),
		testkit.WithHeader(payments.HeaderSignature, payments.SignWebhook(h.Config.SandboxWebhookSecret, now.Unix(), body)))
	requireProblem(t, answer, http.StatusNotFound, "not_found")
	if n := storedEvents(t, h); n != 0 {
		t.Fatalf("%d events stored", n)
	}
}

// An event about an order that has moved on is stale by its state as well as by
// its time: a failure or a pending notice never undoes a confirmed payment.
func TestWebhookNeverMovesAnOrderBackwards(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	orderID := pay(t, h, s)

	late := succeededEvent(t, h, orderID)
	late.Type = "payment_pending"
	late.Created = time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano) // newer by its own account
	if answer := object(t, deliverEvent(t, h, late).RequireStatus(t, http.StatusOK)); answer["outcome"] != "stale" {
		t.Fatalf("a pending event after success was answered %v", answer)
	}
	failure := succeededEvent(t, h, orderID)
	failure.Type = "payment_failed"
	failure.Created = time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339Nano)
	if answer := object(t, deliverEvent(t, h, failure).RequireStatus(t, http.StatusOK)); answer["outcome"] != "mismatch" {
		t.Fatalf("a failure reported for a paid order was answered %v", answer)
	}
	repeat := succeededEvent(t, h, orderID)
	repeat.Created = time.Now().Add(3 * time.Hour).UTC().Format(time.RFC3339Nano)
	if answer := object(t, deliverEvent(t, h, repeat).RequireStatus(t, http.StatusOK)); answer["outcome"] != "ignored" {
		t.Fatalf("a second success event was answered %v", answer)
	}
	if orderStatus(t, h, orderID) != "succeeded" || settlementStatus(t, h, s.ID) != "paid" {
		t.Fatalf("order %s, settlement %s", orderStatus(t, h, orderID), settlementStatus(t, h, s.ID))
	}
}
