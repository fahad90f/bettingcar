package settlement_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
	"github.com/fahad90f/bettingcar/internal/settlement"
)

// The statement of the acceptance lot, to the rupee: a winning bid of
// PKR 8,475,000 on the sample schedule.
func TestOpeningComputesTheStatementToTheRupee(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)

	var hammer, buyerFee, buyerTax, buyerTotal, commission, fixedFees, sellerTax, sellerNet int64
	var status, payout, currency string
	var createdAt, dueAt time.Time
	err := h.Pool.QueryRow(context.Background(), `
		SELECT hammer_minor, buyer_fee_minor, buyer_tax_minor, buyer_total_minor,
		       seller_commission_minor, seller_fixed_fees_minor, seller_tax_minor, seller_net_minor,
		       status, payout_status, currency, created_at, payment_due_at
		FROM settlements WHERE id = $1`, s.ID).
		Scan(&hammer, &buyerFee, &buyerTax, &buyerTotal, &commission, &fixedFees, &sellerTax, &sellerNet,
			&status, &payout, &currency, &createdAt, &dueAt)
	if err != nil {
		t.Fatal(err)
	}
	got := []int64{hammer, buyerFee, buyerTax, buyerTotal, commission, fixedFees, sellerTax, sellerNet}
	want := []int64{hammerMinor, buyerFeeMinor, 0, buyerTotalMinor, commissionMinor, docFeeMinor, 0, sellerNetMinor}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("stored amounts = %v, want %v", got, want)
			break
		}
	}
	if status != "awaiting_payment" || payout != "not_due" || currency != "PKR" {
		t.Errorf("status, payout, currency = %s, %s, %s", status, payout, currency)
	}
	// The payment window of the sample schedule is 72 hours from the close.
	if !createdAt.Equal(s.Outcome.ClosedAt) || !dueAt.Equal(s.Outcome.ClosedAt.Add(72*time.Hour)) {
		t.Errorf("created %s, due %s; closed %s", createdAt, dueAt, s.Outcome.ClosedAt)
	}

	// The buyer reads the buyer's statement and nothing of the seller's.
	buyer := object(t, h.SignIn(t, s.Buyer).GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK))
	if buyer["role"] != "buyer" || buyer["seller_proceeds"] != nil || buyer["payout"] != nil {
		t.Errorf("the buyer's view carries the seller's side: role=%v seller_proceeds=%v payout=%v",
			buyer["role"], buyer["seller_proceeds"], buyer["payout"])
	}
	for path, want := range map[string]string{
		"amount": "8475000.00", "buyer_fee": "84750.00", "taxes": "0.00", "total": "8559750.00",
	} {
		if got := text(t, buyer, "buyer_costs", path, "amount"); got != want {
			t.Errorf("buyer_costs.%s = %s, want %s", path, got, want)
		}
	}
	if code, detail := text(t, buyer, "buyer_costs", "lines", 1, "code"), text(t, buyer, "buyer_costs", "lines", 1, "detail"); code != "buyer_fee" || detail != "1% of the winning bid" {
		t.Errorf("second buyer line = %s (%s)", code, detail)
	}
	if got := text(t, buyer, "buyer_costs", "fee_schedule", "code"); got != "PK-SAMPLE" {
		t.Errorf("fee schedule = %s", got)
	}

	seller := object(t, h.SignIn(t, s.Seller).GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK))
	if seller["role"] != "seller" || seller["buyer_costs"] != nil {
		t.Errorf("the seller's view carries the buyer's side: role=%v buyer_costs=%v", seller["role"], seller["buyer_costs"])
	}
	for path, want := range map[string]string{
		"sale_price": "8475000.00", "commission": "169500.00", "fixed_fees": "3000.00", "taxes": "0.00", "net_proceeds": "8302500.00",
	} {
		if got := text(t, seller, "seller_proceeds", path, "amount"); got != want {
			t.Errorf("seller_proceeds.%s = %s, want %s", path, got, want)
		}
	}
	if code, amount := text(t, seller, "seller_proceeds", "lines", 2, "code"), text(t, seller, "seller_proceeds", "lines", 2, "amount", "amount"); code != "fee:documentation" || amount != "3000.00" {
		t.Errorf("third seller line = %s %s", code, amount)
	}

	// The checklist is the market configuration's, in its order, with the payment
	// due at the deadline.
	checklist := buyer["checklist"].([]any)
	steps := h.Market.Settlement.HandoverSteps
	if len(checklist) != len(steps) {
		t.Fatalf("checklist has %d steps, the market configuration %d", len(checklist), len(steps))
	}
	for i, configured := range steps {
		entry := checklist[i].(map[string]any)
		if entry["code"] != configured.Code || entry["label"] != configured.Label || entry["responsible"] != configured.Responsible || entry["status"] != "pending" {
			t.Errorf("step %d = %v, want %+v pending", i, entry, configured)
		}
	}
	if due := text(t, buyer, "checklist", 0, "due_at"); due == "" {
		t.Error("the payment step has no deadline")
	}

	// Winner and seller are told, once each.
	if got := notices(t, h, s.Buyer); len(got) != 1 || got[0] != "auction_won" {
		t.Errorf("notices for the winner = %v", got)
	}
	if got := notices(t, h, s.Seller); len(got) != 1 || got[0] != "auction_sold_seller" {
		t.Errorf("notices for the seller = %v", got)
	}
	if got := notices(t, h, s.RunnerUp); len(got) != 0 {
		t.Errorf("the runner-up was sent %v by the settlement", got)
	}
	if audited(t, h, "settlement.opened", s.ID.String()) != 1 {
		t.Error("opening the settlement was not audited")
	}
}

func TestOpeningTwiceCreatesOneSettlement(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)

	openSettlement(t, h, s.Auction.ID, s.Outcome.ClosedAt)
	openSettlement(t, h, s.Auction.ID, s.Outcome.ClosedAt.Add(time.Minute))

	for table, want := range map[string]int{
		"settlements": 1, "invoices": 2, "handover_steps": len(h.Market.Settlement.HandoverSteps), "settlement_lines": 5,
	} {
		got := one[int](t, h, `SELECT count(*) FROM `+table)
		if got != want {
			t.Errorf("%s has %d rows after opening three times, want %d", table, got, want)
		}
	}
	if got := notices(t, h, s.Buyer); len(got) != 1 {
		t.Errorf("the winner was notified %d times", len(got))
	}
	if n := audited(t, h, "settlement.opened", s.ID.String()); n != 1 {
		t.Errorf("settlement.opened was audited %d times", n)
	}
}

// Nothing is settled without a sale the bid ledger records.
func TestOpeningRefusesALotThatDidNotSell(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	ctx := context.Background()
	seller := h.VerifiedSeller(t)
	unsold := h.PublishedAuction(t, h.Listing(t, seller, testkit.ListingOptions{}),
		testkit.AuctionOptions{StartsIn: -2 * time.Hour, EndsIn: -time.Minute})
	closed := h.CloseAuctionSQL(t, unsold)
	if closed.Result != "unsold_no_bids" {
		t.Fatalf("outcome = %s", closed.Result)
	}
	live := h.PublishedAuction(t, h.Listing(t, seller, testkit.ListingOptions{}), testkit.AuctionOptions{})

	for name, auction := range map[string]testkit.Auction{"closed without bids": unsold, "still open": live} {
		err := pg.InTx(ctx, h.Pool, func(tx pgx.Tx) error {
			return settlement.New(h.Deps).OpenForSoldAuction(ctx, tx, auction.ID, time.Now())
		})
		if !errors.Is(err, settlement.ErrNotSold) {
			t.Errorf("%s: OpenForSoldAuction = %v, want ErrNotSold", name, err)
		}
	}
	if n := one[int](t, h, `SELECT count(*) FROM settlements`); n != 0 {
		t.Errorf("%d settlements exist for lots that did not sell", n)
	}
}

// The two documents are frozen when they are issued and belong to one party each.
func TestInvoicesAreIssuedOncePerParty(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	buyer, seller := h.SignIn(t, s.Buyer), h.SignIn(t, s.Seller)

	buyerView := object(t, buyer.GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK))
	sellerView := object(t, seller.GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK))
	invoiceID, invoiceNo := text(t, buyerView, "invoices", 0, "id"), text(t, buyerView, "invoices", 0, "number")
	statementID, statementNo := text(t, sellerView, "invoices", 0, "id"), text(t, sellerView, "invoices", 0, "number")
	if len(buyerView["invoices"].([]any)) != 1 || len(sellerView["invoices"].([]any)) != 1 {
		t.Fatalf("each party lists exactly its own document: buyer %v, seller %v", buyerView["invoices"], sellerView["invoices"])
	}
	if invoiceNo[:4] != "INV-" || statementNo[:4] != "STM-" || invoiceNo[4:] != statementNo[4:] {
		t.Errorf("document numbers = %s and %s, want one number under two prefixes", invoiceNo, statementNo)
	}

	invoice := object(t, buyer.GET(t, "/v1/me/invoices/"+invoiceID).RequireStatus(t, http.StatusOK))
	if invoice["kind"] != "buyer_invoice" || invoice["seller_proceeds"] != nil ||
		text(t, invoice, "buyer_costs", "total", "amount") != "8559750.00" {
		t.Errorf("buyer invoice = %s", describe(invoice))
	}
	// The recipient is named in full; the other party by first name only.
	if text(t, invoice, "recipient", "name") != s.Buyer.DisplayName || text(t, invoice, "counterparty", "name") != "Test" {
		t.Errorf("invoice names recipient %q and counterparty %q", text(t, invoice, "recipient", "name"), text(t, invoice, "counterparty", "name"))
	}
	if masked := text(t, invoice, "chassis_number_masked"); len(masked) != 12 || masked[:6] != "******" {
		t.Errorf("chassis_number_masked = %q", masked)
	}
	statement := object(t, seller.GET(t, "/v1/me/invoices/"+statementID).RequireStatus(t, http.StatusOK))
	if statement["kind"] != "seller_statement" || statement["buyer_costs"] != nil ||
		text(t, statement, "seller_proceeds", "net_proceeds", "amount") != "8302500.00" {
		t.Errorf("seller statement = %s", describe(statement))
	}
	if text(t, statement, "terms", "kind") != "seller_terms" || text(t, invoice, "terms", "kind") != "buyer_terms" {
		t.Errorf("terms on the documents: %v and %v", statement["terms"], invoice["terms"])
	}

	// Each document is for its recipient alone: the other party is told it does
	// not exist.
	requireProblem(t, seller.GET(t, "/v1/me/invoices/"+invoiceID), http.StatusNotFound, "not_found")
	requireProblem(t, buyer.GET(t, "/v1/me/invoices/"+statementID), http.StatusNotFound, "not_found")

	// A document does not change when the account behind it does.
	exec(t, h, `UPDATE users SET legal_name = 'Changed Afterwards', display_name = 'Changed Afterwards' WHERE id = $1`, s.Buyer.ID)
	exec(t, h, `UPDATE bidder_profiles SET legal_name = 'Changed Afterwards' WHERE user_id = $1`, s.Buyer.ID)
	again := object(t, buyer.GET(t, "/v1/me/invoices/"+invoiceID).RequireStatus(t, http.StatusOK))
	if text(t, again, "recipient", "name") != s.Buyer.DisplayName {
		t.Errorf("the issued invoice now names %q", text(t, again, "recipient", "name"))
	}
}
