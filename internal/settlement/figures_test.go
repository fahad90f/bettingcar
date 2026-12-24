package settlement_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
)

// The acceptance lot from the hammer to the payout: PKR 8,475,000 is PKR 8,559,750
// for the buyer and PKR 8,302,500 for the seller, the same to the rupee in every
// place that states it.
func TestTheAcceptanceFiguresEverywhere(t *testing.T) {
	t.Parallel()
	const hammer, buyerTotal, sellerNet = "8475000.00", "8559750.00", "8302500.00"
	h := newApp(t)
	s := newSale(t, h)
	buyer, seller, finance := h.SignIn(t, s.Buyer), h.SignIn(t, s.Seller), h.SignIn(t, h.Staff(t, authz.RoleFinance))
	is := func(where, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s = %s, want %s", where, got, want)
		}
	}

	session := object(t, buyer.POST(t, settlementPath(s.ID, "/checkout"), nil).RequireStatus(t, http.StatusOK))
	is("the checkout", text(t, session, "amount", "amount"), buyerTotal)
	orderID := uuid.MustParse(text(t, session, "order_id"))
	if minor := one[int64](t, h, `SELECT amount_minor FROM payment_orders WHERE id = $1`, orderID); minor != buyerTotalMinor {
		t.Errorf("our order is for %d", minor)
	}
	if minor := one[int64](t, h, `SELECT amount_minor FROM sandbox_psp.payments WHERE merchant_order = $1 AND currency = 'PKR'`, orderID.String()); minor != buyerTotalMinor {
		t.Errorf("the provider's order is for %d", minor)
	}
	redirect := text(t, session, "redirect_url")
	page := object(t, h.NewClient().GET(t, "/v1/dev/sandbox-payments/"+redirect[strings.LastIndex(redirect, "/")+1:]).RequireStatus(t, http.StatusOK))
	is("the provider's page", text(t, page, "amount", "amount"), buyerTotal)

	pay(t, h, s)
	completeHandover(t, h, s)
	release(t, finance, s.ID).RequireStatus(t, http.StatusOK)

	mine := object(t, buyer.GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK))
	is("the buyer's statement: winning bid", text(t, mine, "buyer_costs", "amount", "amount"), hammer)
	is("the buyer's statement: total", text(t, mine, "buyer_costs", "total", "amount"), buyerTotal)
	is("the buyer's payment", text(t, mine, "payment", "order", "amount", "amount"), buyerTotal)
	invoice := object(t, buyer.GET(t, "/v1/me/invoices/"+text(t, mine, "invoices", 0, "id")).RequireStatus(t, http.StatusOK))
	is("the invoice: winning bid", text(t, invoice, "buyer_costs", "amount", "amount"), hammer)
	is("the invoice: total", text(t, invoice, "buyer_costs", "total", "amount"), buyerTotal)
	win := object(t, buyer.GET(t, "/v1/me/wins").RequireStatus(t, http.StatusOK))
	is("the list of wins", text(t, win, "items", 0, "total", "amount"), buyerTotal)

	theirs := object(t, seller.GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK))
	is("the seller's statement: sale price", text(t, theirs, "seller_proceeds", "sale_price", "amount"), hammer)
	is("the seller's statement: net", text(t, theirs, "seller_proceeds", "net_proceeds", "amount"), sellerNet)
	statement := object(t, seller.GET(t, "/v1/me/invoices/"+text(t, theirs, "invoices", 0, "id")).RequireStatus(t, http.StatusOK))
	is("the seller statement: net", text(t, statement, "seller_proceeds", "net_proceeds", "amount"), sellerNet)
	sold := object(t, seller.GET(t, "/v1/seller/sales").RequireStatus(t, http.StatusOK))
	is("the list of sales", text(t, sold, "items", 0, "total", "amount"), sellerNet)

	staff := adminDetail(t, finance, s.ID)
	is("staff: the buyer's total", text(t, staff, "buyer_statement", "total", "amount"), buyerTotal)
	is("staff: the seller's net", text(t, staff, "seller_statement", "net_proceeds", "amount"), sellerNet)
	is("staff: the payment order", text(t, staff, "payment_orders", 0, "amount", "amount"), buyerTotal)
	is("staff: the provider's event", text(t, staff, "provider_events", 0, "amount", "amount"), buyerTotal)
	is("staff: the payout", text(t, staff, "payout", "amount", "amount"), sellerNet)

	// The lines add up to the totals, on both sides.
	for side, total := range map[string]int64{"buyer": buyerTotalMinor, "seller": sellerNetMinor} {
		sum := one[int64](t, h, `
			SELECT sum(CASE direction WHEN 'add' THEN amount_minor ELSE -amount_minor END)::bigint
			FROM settlement_lines WHERE settlement_id = $1 AND party = $2`, s.ID, side)
		if sum != total {
			t.Errorf("the %s's lines add up to %d, want %d", side, sum, total)
		}
	}
	// What the notices say.
	for user, want := range map[uuid.UUID]string{s.Buyer.ID: "855975000", s.Seller.ID: "830250000"} {
		kind := map[uuid.UUID]string{s.Buyer.ID: "auction_won", s.Seller.ID: "payout_released"}[user]
		field := map[uuid.UUID]string{s.Buyer.ID: "total_minor", s.Seller.ID: "amount_minor"}[user]
		got := one[string](t, h, `
			SELECT payload->'data'->>$3 FROM jobs
			WHERE kind = 'notification.dispatch' AND payload->>'user_id' = $1 AND payload->>'type' = $2`, user.String(), kind, field)
		is("the notice "+kind, got, want)
	}
}
