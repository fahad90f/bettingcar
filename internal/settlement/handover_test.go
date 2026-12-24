package settlement_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// steps the parties confirm, in the order of the checklist, with who confirms each.
var partySteps = []struct {
	code string
	by   []string
}{
	{"documents_ready", []string{"seller"}},
	{"vehicle_collected", []string{"seller", "buyer"}},
	{"transfer_submitted", []string{"buyer"}},
	{"transfer_completed", []string{"buyer"}},
	{"completion_confirmed", []string{"buyer", "seller"}},
}

// The checklist is worked through in order. At every point only the step the
// handover is waiting for can be confirmed, only by a party responsible for it,
// and every other attempt changes nothing.
func TestHandoverGoesStepByStep(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	client := map[string]*testkit.Client{"buyer": h.SignIn(t, s.Buyer), "seller": h.SignIn(t, s.Seller)}

	// Before payment nothing can be confirmed and no pickup arranged.
	for _, step := range partySteps {
		requireProblem(t, confirm(t, client[step.by[0]], s.ID, step.code, nil), http.StatusConflict, "step_not_ready")
	}
	requireProblem(t, client["seller"].PUT(t, settlementPath(s.ID, "/pickup"), pickupTerms(2, "House 27, DHA, Lahore")),
		http.StatusConflict, "pickup_not_available")

	pay(t, h, s)

	// The steps that nobody confirms by hand, whoever asks and whenever.
	for _, code := range []string{"payment", "pickup_arranged", "payout_released"} {
		for _, role := range []string{"buyer", "seller"} {
			requireProblem(t, confirm(t, client[role], s.ID, code, nil), http.StatusConflict, "step_not_confirmable")
		}
	}
	requireProblem(t, client["buyer"].POST(t, settlementPath(s.ID, "/steps/refund/confirm"), map[string]any{}),
		http.StatusBadRequest, "validation_failed")
	// Nothing is ready until the pickup is agreed.
	requireProblem(t, confirm(t, client["seller"], s.ID, "documents_ready", nil), http.StatusConflict, "step_not_ready")
	agreePickup(t, h, s)

	papers := evidence(t, h, s.Buyer, s.ID, "transfer_evidence")
	body := map[string]map[string]any{"transfer_completed": {"evidence_asset_id": papers}}
	for i, current := range partySteps {
		// No later step can be confirmed ahead of this one.
		for _, later := range partySteps[i+1:] {
			for _, role := range later.by {
				requireProblem(t, confirm(t, client[role], s.ID, later.code, body[later.code]), http.StatusConflict, "step_not_ready")
			}
		}
		// Nor this one by a party it is not for.
		for _, role := range []string{"buyer", "seller"} {
			if !contains(current.by, role) {
				requireProblem(t, confirm(t, client[role], s.ID, current.code, nil), http.StatusForbidden, "forbidden")
			}
		}
		for n, role := range current.by {
			before := object(t, client[role].GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK))
			if step(t, before, current.code)["can_act"] != true {
				t.Fatalf("%s: the %s is not offered the step it is their turn to confirm", current.code, role)
			}
			after := object(t, confirm(t, client[role], s.ID, current.code, body[current.code]).RequireStatus(t, http.StatusOK))
			entry := step(t, after, current.code)
			if entry[role+"_confirmed_at"] == nil || entry["can_act"] != false {
				t.Fatalf("%s after the %s confirmed it = %v", current.code, role, entry)
			}
			last := n == len(current.by)-1
			if last != (entry["status"] == "done") || last != (entry["completed_at"] != nil) {
				t.Fatalf("%s confirmed by %d of %d: %v", current.code, n+1, len(current.by), entry)
			}
			// Confirming again succeeds and changes nothing.
			again := object(t, confirm(t, client[role], s.ID, current.code, map[string]any{"note": "A second confirmation."}).RequireStatus(t, http.StatusOK))
			repeated := step(t, again, current.code)
			if repeated[role+"_confirmed_at"] != entry[role+"_confirmed_at"] || repeated["note"] != entry["note"] ||
				repeated["completed_at"] != entry["completed_at"] {
				t.Fatalf("%s: a repeated confirmation changed the step from %v to %v", current.code, entry, repeated)
			}
		}
	}

	// Both parties have confirmed the handover: it is complete and the payout is due.
	seller := object(t, client["seller"].GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK))
	if seller["status"] != "completed" || seller["completed_at"] == nil || text(t, seller, "payout", "status") != "due" ||
		at(t, seller, "payout", "released_at") != nil || seller["can_open_dispute"] != false {
		t.Fatalf("after completion: status %v, payout %v, can_open_dispute %v", seller["status"], seller["payout"], seller["can_open_dispute"])
	}
	buyerAt, sellerAt := one[*time.Time](t, h, `SELECT buyer_confirmed_at FROM settlements WHERE id = $1`, s.ID),
		one[*time.Time](t, h, `SELECT seller_confirmed_at FROM settlements WHERE id = $1`, s.ID)
	if buyerAt == nil || sellerAt == nil {
		t.Fatal("the settlement does not keep when each party confirmed the handover")
	}
	if n := audited(t, h, "settlement.completed", s.ID.String()); n != 1 {
		t.Errorf("completion was audited %d times", n)
	}
	// Nothing is paid out by completing: that is a decision of finance staff.
	if n := one[int](t, h, `SELECT count(*) FROM settlements WHERE payout_released_at IS NOT NULL OR payout_reference IS NOT NULL`); n != 0 {
		t.Fatal("completing the handover recorded a payout")
	}
	// A completed sale has nothing more to confirm, arrange or dispute.
	requireProblem(t, client["buyer"].PUT(t, settlementPath(s.ID, "/pickup"), pickupTerms(3, "Somewhere else")),
		http.StatusConflict, "pickup_not_available")
	requireProblem(t, client["buyer"].POST(t, settlementPath(s.ID, "/disputes"), map[string]any{
		"reason_code": "other", "details": "Raised after the handover was confirmed.",
	}), http.StatusConflict, "dispute_not_available")
}

// Transfer evidence is required, and only the caller's own upload for this very
// sale, with the right purpose and through its checks, counts as evidence.
func TestTheTransferNeedsTheBuyersOwnEvidence(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s, other := newSale(t, h), newSale(t, h)
	pay(t, h, s)
	agreePickup(t, h, s)
	buyer, seller := h.SignIn(t, s.Buyer), h.SignIn(t, s.Seller)
	confirm(t, seller, s.ID, "documents_ready", map[string]any{"note": "Registration book and both keys are ready."}).RequireStatus(t, http.StatusOK)
	for _, client := range []*testkit.Client{buyer, seller} {
		confirm(t, client, s.ID, "vehicle_collected", nil).RequireStatus(t, http.StatusOK)
	}
	confirm(t, buyer, s.ID, "transfer_submitted", nil).RequireStatus(t, http.StatusOK)

	requireProblem(t, confirm(t, buyer, s.ID, "transfer_completed", nil), http.StatusUnprocessableEntity, "evidence_required")
	requireProblem(t, confirm(t, buyer, s.ID, "transfer_completed", map[string]any{"note": "The office has it."}),
		http.StatusUnprocessableEntity, "evidence_required")

	unprocessed := evidence(t, h, s.Buyer, s.ID, "transfer_evidence")
	exec(t, h, `UPDATE media_assets SET status = 'quarantined' WHERE id = $1`, unprocessed)
	withdrawn := evidence(t, h, s.Buyer, s.ID, "transfer_evidence")
	exec(t, h, `UPDATE media_assets SET status = 'removed' WHERE id = $1`, withdrawn)
	for name, asset := range map[string]uuid.UUID{
		"an upload that does not exist":       uuid.New(),
		"the other party's upload":            evidence(t, h, s.Seller, s.ID, "transfer_evidence"),
		"an upload for another sale":          evidence(t, h, other.Buyer, other.ID, "transfer_evidence"),
		"the buyer's own dispute evidence":    evidence(t, h, s.Buyer, s.ID, "dispute_evidence"),
		"the buyer's own payment receipt":     evidence(t, h, s.Buyer, s.ID, "payment_receipt"),
		"an upload that is still quarantined": unprocessed,
		"an upload that was withdrawn":        withdrawn,
	} {
		answer := confirm(t, buyer, s.ID, "transfer_completed", map[string]any{"evidence_asset_id": asset})
		if answer.Status != http.StatusBadRequest || answer.Code() != "validation_failed" {
			t.Errorf("%s was answered %d %q, want 400 validation_failed", name, answer.Status, answer.Code())
		}
	}
	if done := one[bool](t, h, `SELECT completed_at IS NOT NULL FROM handover_steps WHERE settlement_id = $1 AND code = 'transfer_completed'`, s.ID); done {
		t.Fatal("the transfer is complete without evidence")
	}

	papers := evidence(t, h, s.Buyer, s.ID, "transfer_evidence")
	confirm(t, buyer, s.ID, "transfer_completed", map[string]any{"evidence_asset_id": papers}).RequireStatus(t, http.StatusOK)
	// The other party sees that evidence is attached, and which.
	view := object(t, seller.GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK))
	if entry := step(t, view, "transfer_completed"); entry["has_evidence"] != true || entry["evidence_asset_id"] != papers.String() {
		t.Fatalf("the seller's view of the transfer = %v", entry)
	}
	// The uploads list stays each party's own.
	for _, upload := range view["uploads"].([]any) {
		if text(t, upload, "id") == papers.String() {
			t.Fatal("the seller's own uploads list the buyer's file")
		}
	}
	if note := step(t, view, "documents_ready")["note"]; note != "Registration book and both keys are ready." {
		t.Errorf("the note left with a confirmation = %v", note)
	}
}

// A pickup is agreed when both parties have sent the same terms. Different terms
// are a counter-proposal, which takes back the other party's acceptance.
func TestPickupIsAgreedByEqualTerms(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	buyer, seller := h.SignIn(t, s.Buyer), h.SignIn(t, s.Seller)
	path := settlementPath(s.ID, "/pickup")
	pay(t, h, s)

	requireProblem(t, seller.PUT(t, path, pickupTerms(-1, "House 27, DHA, Lahore")), http.StatusBadRequest, "validation_failed")
	requireProblem(t, seller.PUT(t, path, map[string]any{"location": "House 27, DHA, Lahore"}), http.StatusBadRequest, "validation_failed")
	requireProblem(t, seller.PUT(t, path, pickupTerms(2, "  x  "), testkit.NoContract()), http.StatusBadRequest, "validation_failed")

	pickup := func(r *testkit.Response) map[string]any {
		t.Helper()
		return object(t, r.RequireStatus(t, http.StatusOK))["pickup"].(map[string]any)
	}
	first := pickupTerms(2, "House 27, Street 4, Phase 5, DHA, Lahore")
	first["contact_note"] = "Please call from the main gate."
	view := pickup(seller.PUT(t, path, first))
	if view["proposed_by"] != "seller" || view["seller_accepted_at"] == nil || view["buyer_accepted_at"] != nil || view["agreed"] != false {
		t.Fatalf("after the seller's proposal = %v", view)
	}
	// The proposer sending the same again does not become the other's acceptance.
	if again := pickup(seller.PUT(t, path, first)); again["agreed"] != false || again["seller_accepted_at"] != view["seller_accepted_at"] {
		t.Fatalf("after the seller sent the same terms twice = %v", again)
	}
	// Nor does a time given more precisely than it is kept become another time.
	precise := map[string]any{"location": first["location"], "contact_note": first["contact_note"],
		"pickup_at": strings.TrimSuffix(first["pickup_at"].(string), "Z") + ".123456789Z"}
	view = pickup(seller.PUT(t, path, precise))
	if again := pickup(seller.PUT(t, path, precise)); again["proposed_at"] != view["proposed_at"] {
		t.Fatalf("the same time sent twice became a new proposal: %v and %v", view, again)
	}
	pickup(seller.PUT(t, path, first))
	// A different note is a different arrangement.
	second := map[string]any{"pickup_at": first["pickup_at"], "location": first["location"], "contact_note": "I will come with a mechanic."}
	view = pickup(buyer.PUT(t, path, second))
	if view["proposed_by"] != "buyer" || view["buyer_accepted_at"] == nil || view["seller_accepted_at"] != nil || view["agreed"] != false ||
		view["contact_note"] != second["contact_note"] {
		t.Fatalf("after the buyer's counter-proposal = %v", view)
	}
	// The seller still answers the terms they last saw: that is a proposal again,
	// never an acceptance of terms they have not seen.
	if view = pickup(seller.PUT(t, path, first)); view["agreed"] != false || view["proposed_by"] != "seller" {
		t.Fatalf("after the seller repeated their own terms = %v", view)
	}
	// Equal values, compared after trimming, from the other party: agreed.
	spaced := map[string]any{"pickup_at": first["pickup_at"], "location": "  " + first["location"].(string) + " ", "contact_note": first["contact_note"]}
	agreed := object(t, buyer.PUT(t, path, spaced).RequireStatus(t, http.StatusOK))
	if at(t, agreed, "pickup", "agreed") != true || step(t, agreed, "pickup_arranged")["status"] != "done" || agreed["status"] != "in_handover" {
		t.Fatalf("after equal terms: pickup %v, step %v, status %v", agreed["pickup"], step(t, agreed, "pickup_arranged"), agreed["status"])
	}
	// The other party was told each time it was their turn.
	if got := strings.Join(notices(t, h, s.Buyer), " "); strings.Count(got, "handover_update") != 4 {
		t.Errorf("notices for the buyer = %s, want one for each of the seller's four proposals", got)
	}
	if got := strings.Join(notices(t, h, s.Seller), " "); strings.Count(got, "handover_update") != 2 {
		t.Errorf("notices for the seller = %s, want the counter-proposal and the agreement", got)
	}

	// A change after agreement reopens it, and the steps behind it wait again.
	moved := object(t, buyer.PUT(t, path, pickupTerms(4, "House 27, Street 4, Phase 5, DHA, Lahore")).RequireStatus(t, http.StatusOK))
	if at(t, moved, "pickup", "agreed") != false || step(t, moved, "pickup_arranged")["completed_at"] != nil {
		t.Fatalf("after a change to an agreed pickup = %v", moved["pickup"])
	}
	requireProblem(t, confirm(t, seller, s.ID, "documents_ready", nil), http.StatusConflict, "step_not_ready")
}

// Two proposals sent at the same moment never add up to an agreement on terms
// that one of the two has not seen.
func TestSimultaneousProposalsAreNotAnAgreement(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	pay(t, h, s)
	buyer, seller := h.SignIn(t, s.Buyer), h.SignIn(t, s.Seller)

	done := make(chan struct{})
	go func() {
		defer close(done)
		buyer.PUT(t, settlementPath(s.ID, "/pickup"), pickupTerms(2, "The buyer's choice of place"))
	}()
	seller.PUT(t, settlementPath(s.ID, "/pickup"), pickupTerms(2, "The seller's choice of place"))
	<-done
	view := object(t, buyer.GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK))["pickup"].(map[string]any)
	accepted := 0
	for _, side := range []string{"buyer_accepted_at", "seller_accepted_at"} {
		if view[side] != nil {
			accepted++
		}
	}
	if view["agreed"] != false || accepted != 1 {
		t.Fatalf("after two different proposals = %v", view)
	}
}

// The parties know each other by first name and city until payment is confirmed
// and by full name afterwards. No answer ever carries an email address or a phone
// number, and the pickup address is not there before payment.
func TestTheCounterpartyIsNamedOnlyAfterPayment(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	address := one[string](t, h, `SELECT pickup_address_private FROM listings WHERE id = $1`, s.Auction.ListingID)

	views := map[string]struct {
		client      *testkit.Client
		self, other testkit.User
		page        string
	}{
		"buyer":  {h.SignIn(t, s.Buyer), s.Buyer, s.Seller, "/v1/me/wins"},
		"seller": {h.SignIn(t, s.Seller), s.Seller, s.Buyer, "/v1/seller/sales"},
	}
	read := func(role string) (map[string]any, string) {
		t.Helper()
		view := views[role]
		detail := view.client.GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK)
		list := view.client.GET(t, view.page).RequireStatus(t, http.StatusOK)
		payment := view.client.GET(t, settlementPath(s.ID, "/payment")).RequireStatus(t, http.StatusOK)
		invoice := view.client.GET(t, "/v1/me/invoices/"+text(t, object(t, detail), "invoices", 0, "id")).RequireStatus(t, http.StatusOK)
		return object(t, detail), string(detail.Body) + string(list.Body) + string(payment.Body) + string(invoice.Body)
	}
	for role, view := range views {
		detail, all := read(role)
		if name := at(t, detail, "counterparty", "full_name"); name != nil {
			t.Errorf("before payment the %s reads the full name %v", role, name)
		}
		if first := text(t, detail, "counterparty", "first_name"); first != "Test" {
			t.Errorf("before payment the %s reads the first name %q", role, first)
		}
		if detail["pickup"] != nil {
			t.Errorf("before payment the %s reads the pickup %v", role, detail["pickup"])
		}
		for _, secret := range []string{view.other.DisplayName, view.other.Email, view.other.Phone, address} {
			if strings.Contains(all, secret) {
				t.Errorf("before payment the %s can read %q", role, secret)
			}
		}
	}

	pay(t, h, s)
	for role, view := range views {
		detail, all := read(role)
		if name := text(t, detail, "counterparty", "full_name"); name != view.other.DisplayName {
			t.Errorf("after payment the %s reads the full name %q, want %q", role, name, view.other.DisplayName)
		}
		if listed := at(t, detail, "pickup", "listed_address"); listed != address {
			t.Errorf("after payment the %s reads the pickup address %v, want %q", role, listed, address)
		}
		for _, secret := range []string{view.other.Email, view.other.Phone} {
			if strings.Contains(all, secret) {
				t.Errorf("after payment the %s can read the contact detail %q", role, secret)
			}
		}
	}
}

// While a dispute holds the settlement no step moves; when the hold ends the
// handover goes on from where it was.
func TestADisputeStopsTheHandover(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	pay(t, h, s)
	agreePickup(t, h, s)
	buyer, seller := h.SignIn(t, s.Buyer), h.SignIn(t, s.Seller)
	confirm(t, seller, s.ID, "documents_ready", nil).RequireStatus(t, http.StatusOK)
	confirm(t, seller, s.ID, "vehicle_collected", nil).RequireStatus(t, http.StatusOK)

	caseID := dispute(t, h, buyer, s.ID)
	requireProblem(t, confirm(t, buyer, s.ID, "vehicle_collected", nil), http.StatusConflict, "settlement_on_hold")
	requireProblem(t, buyer.PUT(t, settlementPath(s.ID, "/pickup"), pickupTerms(3, "Another place")), http.StatusConflict, "pickup_not_available")
	held := object(t, buyer.GET(t, settlementPath(s.ID)).RequireStatus(t, http.StatusOK))
	if held["status"] != "disputed" || step(t, held, "vehicle_collected")["status"] != "blocked" ||
		step(t, held, "vehicle_collected")["can_act"] != false || step(t, held, "documents_ready")["status"] != "done" {
		t.Fatalf("on hold: status %v, checklist %v", held["status"], held["checklist"])
	}

	compliance := h.SignIn(t, h.Staff(t, authz.RoleCompliance))
	resolve(t, compliance, caseID, map[string]any{
		"resolution_code": "uphold_seller_continue", "reason": "The lot page shows the same reading as the photographs.",
	}).RequireStatus(t, http.StatusOK)
	if status := settlementStatus(t, h, s.ID); status != "in_handover" {
		t.Fatalf("after the hold ended the settlement is %q, want in_handover", status)
	}
	confirm(t, buyer, s.ID, "vehicle_collected", nil).RequireStatus(t, http.StatusOK)
}

// Both parties confirming the handover at the same moment complete it once.
func TestSimultaneousCompletionCompletesOnce(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	pay(t, h, s)
	agreePickup(t, h, s)
	buyer, seller := h.SignIn(t, s.Buyer), h.SignIn(t, s.Seller)
	papers := evidence(t, h, s.Buyer, s.ID, "handover_evidence")
	confirm(t, seller, s.ID, "documents_ready", nil).RequireStatus(t, http.StatusOK)
	confirm(t, seller, s.ID, "vehicle_collected", nil).RequireStatus(t, http.StatusOK)
	confirm(t, buyer, s.ID, "vehicle_collected", nil).RequireStatus(t, http.StatusOK)
	confirm(t, buyer, s.ID, "transfer_submitted", nil).RequireStatus(t, http.StatusOK)
	confirm(t, buyer, s.ID, "transfer_completed", map[string]any{"evidence_asset_id": papers}).RequireStatus(t, http.StatusOK)

	answers := make(chan int, 6)
	for range 3 {
		for _, client := range []*testkit.Client{buyer, seller} {
			go func() { answers <- confirm(t, client, s.ID, "completion_confirmed", nil).Status }()
		}
	}
	for range 6 {
		if status := <-answers; status != http.StatusOK {
			t.Errorf("a simultaneous confirmation was answered %d", status)
		}
	}
	if status := settlementStatus(t, h, s.ID); status != "completed" {
		t.Fatalf("settlement = %s", status)
	}
	if n := audited(t, h, "settlement.completed", s.ID.String()); n != 1 {
		t.Fatalf("completion was audited %d times", n)
	}
}
