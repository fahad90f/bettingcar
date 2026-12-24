package settlement_test

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
	"github.com/fahad90f/bettingcar/internal/settlement"
	"github.com/fahad90f/bettingcar/internal/settlement/payments"
)

const anyToken = "psb_Zk3vQ8mT1xWc7Jd2Lr5Nf9Ha4Yb6Ue0Sg3Pi8Ko1Mq5"

func withoutPayments(cfg *config.Config) { cfg.PaymentsProvider = config.PaymentsNone }
func withoutDemo(cfg *config.Config)     { cfg.DemoMode = false }

// The hosted page is there only when the sandbox is the provider and the demo
// facilities are on. In any other deployment its addresses do not exist.
func TestTheHostedPageExistsOnlyWithTheSandboxInDemoMode(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		opts   []testkit.Option
		exists bool
	}{
		"demo with the sandbox":      {nil, true},
		"the sandbox without demo":   {[]testkit.Option{testkit.WithConfig(withoutDemo)}, false},
		"demo without a provider":    {[]testkit.Option{testkit.WithConfig(withoutPayments)}, false},
		"neither demo nor a payment": {[]testkit.Option{testkit.WithConfig(withoutDemo), testkit.WithConfig(withoutPayments)}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newApp(t, test.opts...)
			token := anyToken
			if test.exists {
				s := newSale(t, h)
				_, token = checkout(t, h.SignIn(t, s.Buyer), s.ID)
			}
			page := h.NewClient().GET(t, "/v1/dev/sandbox-payments/"+token)
			outcome := h.NewClient().POST(t, "/v1/dev/sandbox-payments/"+token+"/outcome", map[string]any{"outcome": "succeed"})
			for _, answer := range []*testkit.Response{page, outcome} {
				if test.exists {
					answer.RequireStatus(t, http.StatusOK)
				} else {
					requireProblem(t, answer, http.StatusNotFound, "not_found")
				}
			}
			// A token that was never issued opens nothing anywhere.
			requireProblem(t, h.NewClient().GET(t, "/v1/dev/sandbox-payments/"+anyToken), http.StatusNotFound, "not_found")
		})
	}
}

// Without a payment provider the product says that it cannot take payments. It
// creates no order, takes no events and pretends nothing.
func TestWithoutAProviderNothingPretendsToTakePayments(t *testing.T) {
	t.Parallel()
	h := newApp(t, testkit.WithConfig(withoutPayments))
	s := newSale(t, h)
	buyer := h.SignIn(t, s.Buyer)

	refusal := buyer.POST(t, settlementPath(s.ID, "/checkout"), nil)
	requireProblem(t, refusal, http.StatusConflict, "payments_unavailable")
	if detail := text(t, object(t, refusal), "detail"); !strings.Contains(detail, "Nothing has been charged") {
		t.Errorf("the refusal says %q", detail)
	}
	if got := paymentOf(t, buyer, s.ID); got["status"] != "not_started" || got["can_pay"] != false || got["unavailable_reason"] != "payments_unavailable" || got["order"] != nil {
		t.Errorf("payment = %v", got)
	}
	for table, n := range map[string]int{
		"payment_orders":       one[int](t, h, `SELECT count(*) FROM payment_orders`),
		"sandbox_psp.payments": one[int](t, h, `SELECT count(*) FROM sandbox_psp.payments`),
	} {
		if n != 0 {
			t.Errorf("%s has %d rows", table, n)
		}
	}
	body := []byte(`{"id":"evt_1","type":"payment_succeeded","created":"2026-12-24T15:12:40Z","data":{"payment_ref":"a","merchant_order":"4064bd98-4871-4bff-abd9-f50667869067","amount":"1","currency":"PKR","refunded":"0"}}`)
	for _, provider := range []string{"sandbox", "none"} {
		answer := h.NewClient().POST(t, settlement.WebhookPath+provider, testkit.RawBody{ContentType: "application/json", Data: body},
			testkit.WithHeader(payments.HeaderTimestamp, "1798125160"),
			testkit.WithHeader(payments.HeaderSignature, payments.SignWebhook(h.Config.SandboxWebhookSecret, 1798125160, body)))
		requireProblem(t, answer, http.StatusNotFound, "not_found")
	}
	finance := h.SignIn(t, h.Staff(t, authz.RoleFinance))
	requireProblem(t, finance.POST(t, adminPath(s.ID, "/reconcile"), map[string]any{"reason": "Looking for a payment that cannot be."}),
		http.StatusConflict, "payments_unavailable")
	h.RunJobs(t)
	requireUnpaid(t, h, s.ID)
}

// Each outcome of the hosted page, through the sandbox's signed delivery over
// HTTP, ends in the state it stands for and in no other.
func TestEveryOutcomeOfTheHostedPage(t *testing.T) {
	t.Parallel()
	for outcome, want := range map[payments.Outcome]struct {
		order, settlement string
		events            []string
		deliveries        int
	}{
		payments.OutcomeSucceed:                 {"succeeded", "paid", []string{"payment_succeeded:applied"}, 1},
		payments.OutcomeFail:                    {"failed", "awaiting_payment", []string{"payment_failed:applied"}, 1},
		payments.OutcomeDelay:                   {"pending", "payment_pending", []string{"payment_pending:applied"}, 1},
		payments.OutcomeSucceedDuplicateEvent:   {"succeeded", "paid", []string{"payment_succeeded:applied"}, 2},
		payments.OutcomeSucceedEventsOutOfOrder: {"succeeded", "paid", []string{"payment_succeeded:applied", "payment_pending:stale"}, 2},
	} {
		t.Run(string(outcome), func(t *testing.T) {
			t.Parallel()
			h := newApp(t)
			s := newSale(t, h)
			buyer := h.SignIn(t, s.Buyer)
			orderID, token := checkout(t, buyer, s.ID)
			// The page belongs to whoever holds its address: no session is needed.
			decide(t, h.NewClient(), token, outcome)

			// The buyer comes back before the provider has been heard: nothing about
			// arriving, reloading or asking changes a status.
			before := one[string](t, h, `SELECT md5(s::text) FROM settlements s WHERE id = $1`, s.ID)
			for range 3 {
				if got := paymentOf(t, buyer, s.ID); got["status"] != "pending" || got["paid_at"] != nil {
					t.Fatalf("payment before any event = %v", got)
				}
				buyer.GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK)
			}
			if after := one[string](t, h, `SELECT md5(s::text) FROM settlements s WHERE id = $1`, s.ID); after != before {
				t.Fatal("coming back from the provider's page changed the settlement")
			}

			h.RunJobs(t)
			if order, status := orderStatus(t, h, orderID), settlementStatus(t, h, s.ID); order != want.order || status != want.settlement {
				t.Fatalf("order %s, settlement %s, want %s and %s", order, status, want.order, want.settlement)
			}
			if got := eventOutcomes(t, h, orderID); !reflect.DeepEqual(got, want.events) {
				t.Errorf("events = %v, want %v", got, want.events)
			}
			if n := one[int](t, h, `SELECT sum(deliveries)::int FROM sandbox_psp.events`); n != want.deliveries {
				t.Errorf("%d deliveries, want %d", n, want.deliveries)
			}
			requireProblem(t, h.NewClient().POST(t, "/v1/dev/sandbox-payments/"+token+"/outcome", map[string]any{"outcome": "succeed"}),
				http.StatusConflict, "sandbox_payment_already_decided")
			page := object(t, h.NewClient().GET(t, "/v1/dev/sandbox-payments/"+token).RequireStatus(t, http.StatusOK))
			if page["can_decide"] != false || len(page["outcomes"].([]any)) != 0 {
				t.Errorf("the page still offers %v", page["outcomes"])
			}
		})
	}
}

// What the page accepts is what the contract lists.
func TestTheHostedPageRefusesOtherInput(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	_, orderID := openOrder(t, h)
	token := strings.TrimPrefix(one[string](t, h, `SELECT hosted_url FROM payment_orders WHERE id = $1`, orderID),
		h.Config.PublicWebOrigin+settlement.SandboxPagePath+"/")
	for name, body := range map[string]map[string]any{
		"no outcome":                    {},
		"an outcome that is not one":    {"outcome": "refund"},
		"a delay with another outcome":  {"outcome": "succeed", "delay_seconds": 60},
		"a delay that is too short":     {"outcome": "delay", "delay_seconds": 4},
		"a delay that is too long":      {"outcome": "delay", "delay_seconds": 3601},
		"a card number":                 {"outcome": "succeed", "card_number": "4111111111111111"},
		"an amount of the payer's own":  {"outcome": "succeed", "amount": "1.00"},
		"an address to be sent back to": {"outcome": "succeed", "return_url": "https://evil.example/"},
	} {
		answer := h.NewClient().POST(t, "/v1/dev/sandbox-payments/"+token+"/outcome", body)
		if answer.Status != http.StatusBadRequest || answer.Code() != "validation_failed" {
			t.Errorf("%s was answered %d %q", name, answer.Status, answer.Code())
		}
	}
	if status := one[string](t, h, `SELECT status FROM sandbox_psp.payments WHERE merchant_order = $1`, orderID.String()); status != "requires_action" {
		t.Fatalf("the payment is %s after refused outcomes", status)
	}
}

// The page sends the buyer back to a path of the web application, whatever the
// provider was told: it cannot be turned into a way out to another site.
func TestTheWayBackIsAlwaysAPathOfOurs(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s, orderID := openOrder(t, h)
	token := strings.TrimPrefix(one[string](t, h, `SELECT hosted_url FROM payment_orders WHERE id = $1`, orderID),
		h.Config.PublicWebOrigin+settlement.SandboxPagePath+"/")
	back := func() string {
		t.Helper()
		return text(t, object(t, h.NewClient().GET(t, "/v1/dev/sandbox-payments/"+token).RequireStatus(t, http.StatusOK)), "return_path")
	}
	if got := back(); got != "/account/wins/"+s.ID.String() {
		t.Fatalf("return_path = %q", got)
	}
	// The host of the request does not reach the address: it is built from the
	// configuration alone.
	stored := one[string](t, h, `SELECT return_url FROM sandbox_psp.payments WHERE merchant_order = $1`, orderID.String())
	if stored != h.Config.PublicWebOrigin+"/account/wins/"+s.ID.String() {
		t.Fatalf("return_url = %q", stored)
	}
	for _, hostile := range []string{
		"https://evil.example/pay", "//evil.example/pay", "https://evil.example//evil.example/x", "///evil.example",
		`https://a/\evil.example`, `/\evil.example`, `/\\evil.example`, "javascript:alert(1)", "https://user@evil.example/x", "",
		"/%5Cevil.example", "/%2F/evil.example", "/\tevil", "https://a/%09/evil.example",
	} {
		exec(t, h, `UPDATE sandbox_psp.payments SET return_url = $2 WHERE merchant_order = $1`, orderID.String(), hostile)
		got := back()
		// What a browser resolves against our origin must stay on our origin. It
		// drops tabs and line breaks and reads a backslash as a slash.
		seen := strings.NewReplacer("\t", "", "\n", "", "\r", "", `\`, "/").Replace(got)
		if !strings.HasPrefix(seen, "/") || strings.HasPrefix(seen, "//") {
			t.Errorf("a return address of %q becomes the way back %q", hostile, got)
		}
	}
}
