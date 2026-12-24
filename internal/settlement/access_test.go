package settlement_test

import (
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// partyOperations is every operation of the two parties about one sale, with a
// body the contract accepts, so that a refusal is about who asks and not what.
func partyOperations(id, invoice, asset uuid.UUID, caseNumber int) map[string]func(*testing.T, *testkit.Client) *testkit.Response {
	get := func(path string) func(*testing.T, *testkit.Client) *testkit.Response {
		return func(t *testing.T, c *testkit.Client) *testkit.Response { t.Helper(); return c.GET(t, path) }
	}
	post := func(path string, body any) func(*testing.T, *testkit.Client) *testkit.Response {
		return func(t *testing.T, c *testkit.Client) *testkit.Response { t.Helper(); return c.POST(t, path, body) }
	}
	return map[string]func(*testing.T, *testkit.Client) *testkit.Response{
		"read the settlement": get(settlementPath(id)),
		"read the payment":    get(settlementPath(id, "/payment")),
		"read the document":   get("/v1/me/invoices/" + invoice.String()),
		"open the evidence":   get("/v1/media/" + asset.String() + "/access"),
		"open a checkout":     post(settlementPath(id, "/checkout"), nil),
		"arrange the pickup": func(t *testing.T, c *testkit.Client) *testkit.Response {
			t.Helper()
			return c.PUT(t, settlementPath(id, "/pickup"), pickupTerms(2, "An address of the intruder's choice"))
		},
		"confirm a step":  post(settlementPath(id, "/steps/documents_ready/confirm"), map[string]any{}),
		"raise a dispute": post(settlementPath(id, "/disputes"), map[string]any{"reason_code": "other", "details": "I am no party to this sale."}),
		"write to staff":  post(settlementPath(id, "/messages"), map[string]any{"case_number": caseNumber, "body": "I am no party to this sale."}),
		"attach a file": post("/v1/uploads", map[string]any{
			"purpose": "handover_evidence", "settlement_id": id, "filename": "a.pdf", "content_type": "application/pdf", "byte_size": 1000,
		}),
	}
}

// Nobody but the two parties gets anything out of a settlement, a document, a
// message, a piece of evidence or a list of sales: the sale does not exist for
// them, whatever they ask and whoever else they are.
func TestASaleExistsForItsTwoPartiesOnly(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s, other := newSale(t, h), newSale(t, h)
	pay(t, h, s)
	asset := evidence(t, h, s.Buyer, s.ID, "handover_evidence")
	number := one[int](t, h, `SELECT case_number FROM cases WHERE id = $1`, dispute(t, h, h.SignIn(t, s.Buyer), s.ID))
	document := func(kind string) uuid.UUID {
		return one[uuid.UUID](t, h, `SELECT id FROM invoices WHERE settlement_id = $1 AND kind = $2`, s.ID, kind)
	}
	before := one[string](t, h, `SELECT md5(s::text) FROM settlements s WHERE id = $1`, s.ID)

	strangers := map[string]testkit.User{
		"the runner-up": s.RunnerUp, "another buyer": other.Buyer, "another seller": other.Seller,
		"an account with nothing": h.VerifiedUser(t),
		// Staff read a sale through the staff operations, not as if they were a party.
		"finance staff": h.Staff(t, authz.RoleFinance), "an administrator": h.Staff(t, authz.RoleAdmin),
	}
	for _, kind := range []string{"buyer_invoice", "seller_statement"} {
		operations := partyOperations(s.ID, document(kind), asset, number)
		for who, user := range strangers {
			client := h.SignIn(t, user)
			for what, ask := range operations {
				if answer := ask(t, client); answer.Status != http.StatusNotFound || answer.Code() != "not_found" {
					t.Errorf("%s could %s: %d %q", who, what, answer.Status, answer.Code())
				}
			}
			// The answer is the same as for a sale that does not exist at all.
			missing := object(t, client.GET(t, settlementPath(uuid.New())))
			real := object(t, client.GET(t, settlementPath(s.ID)))
			for _, member := range []string{"status", "code", "title", "detail"} {
				if !reflect.DeepEqual(missing[member], real[member]) {
					t.Errorf("%s can tell a sale from a missing one by its %s: %v and %v", who, member, real[member], missing[member])
				}
			}
			for _, list := range []string{"/v1/me/wins", "/v1/seller/sales"} {
				if body := client.GET(t, list).RequireStatus(t, http.StatusOK); strings.Contains(string(body.Body), s.ID.String()) {
					t.Errorf("%s finds the sale in %s", who, list)
				}
			}
		}
		for what, ask := range operations {
			visitor := h.NewClient()
			if answer := ask(t, visitor); answer.Status != http.StatusUnauthorized {
				t.Errorf("a visitor could %s: %d %q", what, answer.Status, answer.Code())
			}
		}
	}
	for _, list := range []string{"/v1/me/wins", "/v1/seller/sales"} {
		requireProblem(t, h.NewClient().GET(t, list), http.StatusUnauthorized, "unauthenticated")
	}

	// A buyer's list of sales and a seller's list of wins hold nothing of theirs.
	for path, user := range map[string]testkit.User{"/v1/seller/sales": s.Buyer, "/v1/me/wins": s.Seller} {
		if items := object(t, h.SignIn(t, user).GET(t, path).RequireStatus(t, http.StatusOK))["items"].([]any); len(items) != 0 {
			t.Errorf("%s lists %d entries for the other side of the sale", path, len(items))
		}
	}
	// A case number of another sale opens nothing, for a real party either.
	requireProblem(t, h.SignIn(t, other.Buyer).POST(t, settlementPath(other.ID, "/messages"),
		map[string]any{"case_number": number, "body": "A case of somebody else's sale."}), http.StatusBadRequest, "validation_failed")

	if after := one[string](t, h, `SELECT md5(s::text) FROM settlements s WHERE id = $1`, s.ID); after != before {
		t.Error("a refused request changed the settlement")
	}
	if n := one[int](t, h, `SELECT count(*) FROM case_events WHERE kind = 'message'`); n != 0 {
		t.Errorf("%d messages were stored from refused requests", n)
	}
	if n := one[int](t, h, `SELECT count(*) FROM media_assets WHERE settlement_id = $1`, s.ID); n != 1 {
		t.Errorf("the settlement has %d files, want the buyer's one", n)
	}
}

// The staff operations of this domain need their permission and a second factor.
func TestStaffOperationsNeedTheirPermission(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	orderID := pay(t, h, s)
	completeHandover(t, h, s)
	reason := "Checking that this is refused before anything happens."

	operations := map[string]struct {
		ask     func(*testkit.Client) *testkit.Response
		allowed []string
	}{
		"list settlements": {func(c *testkit.Client) *testkit.Response { return c.GET(t, "/v1/admin/settlements") },
			[]string{"support", "finance", "compliance", "admin"}},
		"read a settlement": {func(c *testkit.Client) *testkit.Response { return c.GET(t, adminPath(s.ID)) },
			[]string{"support", "finance", "compliance", "admin"}},
		"list discrepancies": {func(c *testkit.Client) *testkit.Response { return c.GET(t, "/v1/admin/payments/reconciliation") },
			[]string{"finance", "admin"}},
		"reconcile": {func(c *testkit.Client) *testkit.Response {
			return c.POST(t, adminPath(s.ID, "/reconcile"), map[string]any{"reason": reason})
		}, []string{"finance", "admin"}},
		"hold the payout": {func(c *testkit.Client) *testkit.Response {
			return c.POST(t, adminPath(s.ID, "/payout"), map[string]any{"action": "hold", "reason": reason})
		}, []string{"finance", "admin"}},
		// More than was paid, so that the permitted roles are refused by the amount.
		"refund": {func(c *testkit.Client) *testkit.Response {
			return c.POST(t, adminPath(s.ID, "/refund"), map[string]any{"amount": "99999999", "reason": reason})
		}, []string{"finance", "admin"}},
	}
	for name, operation := range operations {
		for _, role := range authz.Roles() {
			answer := operation.ask(h.SignIn(t, h.Staff(t, role)))
			switch {
			case contains(operation.allowed, role):
				if answer.Status == http.StatusForbidden {
					t.Errorf("%s may %s and was refused: %s", role, name, answer.Body)
				}
			case answer.Status != http.StatusForbidden || answer.Code() != "forbidden":
				t.Errorf("%s may not %s and was answered %d %q", role, name, answer.Status, answer.Code())
			}
		}
		for who, user := range map[string]testkit.User{"the buyer": s.Buyer, "the seller": s.Seller, "the runner-up": s.RunnerUp} {
			if answer := operation.ask(h.SignIn(t, user)); answer.Status != http.StatusForbidden || answer.Code() != "forbidden" {
				t.Errorf("%s was answered %d %q when they tried to %s", who, answer.Status, answer.Code(), name)
			}
		}
		if answer := operation.ask(h.NewClient()); answer.Status != http.StatusUnauthorized {
			t.Errorf("a visitor was answered %d when they tried to %s", answer.Status, name)
		}
		// The role without the second factor is not enough.
		unverified := h.Staff(t, authz.RoleFinance)
		client := h.SignIn(t, unverified)
		exec(t, h, `UPDATE sessions SET mfa_verified_at = NULL, mfa_method = NULL WHERE user_id = $1`, unverified.ID)
		if name != "list settlements" && name != "read a settlement" {
			requireProblem(t, operation.ask(client), http.StatusForbidden, "mfa_required")
		} else if answer := operation.ask(client); answer.Code() != "mfa_required" {
			t.Errorf("%s without a second factor: %d %q", name, answer.Status, answer.Code())
		}
	}
	if sandboxRefunded(t, h, orderID) != 0 {
		t.Fatal("money was returned by a request that should have been refused")
	}
}

// What a role does not need is withheld and named, and every reading of a
// settlement by staff leaves an entry in the audit log.
func TestStaffReadsWithholdAndAreAudited(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	pay(t, h, s)
	agreePickup(t, h, s)
	address := one[string](t, h, `SELECT pickup_address_private FROM listings WHERE id = $1`, s.Auction.ListingID)
	last4 := one[string](t, h, `SELECT iban_last4 FROM payout_destinations WHERE seller_user_id = $1`, s.Seller.ID)

	reads := 0
	for role, private := range map[string]bool{
		authz.RoleSupport: false, authz.RoleFinance: true, authz.RoleCompliance: true, authz.RoleAdmin: true,
	} {
		staff := h.Staff(t, role)
		client := h.SignIn(t, staff)
		answer := client.GET(t, adminPath(s.ID)).RequireStatus(t, http.StatusOK)
		reads++
		view, body := object(t, answer), string(answer.Body)
		withheld := view["withheld"].([]any)
		if private {
			if len(withheld) != 0 || text(t, view, "pickup", "listed_address") != address ||
				text(t, view, "pickup", "location") == "" || text(t, view, "payout", "destination", "iban_last4") != last4 {
				t.Errorf("%s: withheld %v, pickup %v, destination %v", role, withheld, view["pickup"], at(t, view, "payout", "destination"))
			}
		} else {
			if !reflect.DeepEqual(withheld, []any{"payout_destination", "pickup_address"}) ||
				at(t, view, "pickup", "listed_address") != nil || at(t, view, "pickup", "location") != nil || at(t, view, "payout", "destination") != nil {
				t.Errorf("%s: withheld %v, pickup %v, destination %v", role, withheld, view["pickup"], at(t, view, "payout", "destination"))
			}
			for _, secret := range []string{address, "House 27", "Test Bank Limited"} {
				if strings.Contains(body, secret) {
					t.Errorf("%s can read %q", role, secret)
				}
			}
		}
		// Nobody reads the account number in full.
		if strings.Contains(body, "PK36ALDR") {
			t.Errorf("%s can read the account number", role)
		}
		if n := one[int](t, h, `
			SELECT count(*) FROM audit_log
			WHERE action = 'record.viewed' AND target_type = 'settlement' AND target_id = $1 AND actor_user_id = $2 AND actor_roles = ARRAY[$3]`,
			s.ID.String(), staff.ID, role); n != 1 {
			t.Errorf("%s read the settlement once and left %d audit entries", role, n)
		}
	}
	if n := audited(t, h, "record.viewed", s.ID.String()); n != reads {
		t.Errorf("%d reads left %d entries", reads, n)
	}
}

// The losing bidder learns the public result and nothing else: not who won, not
// what the winner pays, not that a settlement exists or how it goes.
func TestTheRunnerUpLearnsOnlyThePublicResult(t *testing.T) {
	t.Parallel()
	h := newApp(t)
	s := newSale(t, h)
	pay(t, h, s)
	caseID := dispute(t, h, h.SignIn(t, s.Seller), s.ID)
	invoice := one[string](t, h, `SELECT number FROM invoices WHERE settlement_id = $1 AND kind = 'buyer_invoice'`, s.ID)

	runnerUp := h.SignIn(t, s.RunnerUp)
	pages := []string{
		"/v1/lots/" + strconv.Itoa(s.Auction.LotNumber), "/v1/auctions/" + s.Auction.ID.String() + "/state",
		"/v1/auctions/" + s.Auction.ID.String() + "/bids", "/v1/auctions/" + s.Auction.ID.String() + "/me",
		"/v1/me/bids", "/v1/me/overview", "/v1/me/wins", "/v1/seller/sales", "/v1/me/notifications", "/v1/home", "/v1/auctions?phase=closed",
	}
	secrets := []string{
		s.ID.String(), s.Buyer.ID.String(), s.Buyer.DisplayName, s.Buyer.Email, s.Buyer.Phone,
		s.Seller.Email, s.Seller.Phone, caseID.String(), invoice,
		"8559750", "8302500", "in_handover", "disputed",
	}
	h.RunJobs(t)
	for _, page := range pages {
		answer := runnerUp.GET(t, page)
		if answer.Status != http.StatusOK {
			t.Errorf("GET %s = %d: %s", page, answer.Status, answer.Body)
			continue
		}
		for _, secret := range secrets {
			if strings.Contains(string(answer.Body), secret) {
				t.Errorf("GET %s tells the runner-up %q", page, secret)
			}
		}
	}
	if got := notices(t, h, s.RunnerUp); len(got) != 0 {
		t.Errorf("the sale sent the runner-up %v", got)
	}
	if n := caseCount(t, h, s.ID, casework.TypeDispute); n != 1 {
		t.Fatalf("%d disputes", n)
	}
}
