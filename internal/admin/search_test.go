package admin_test

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/fahad90f/bettingcar/internal/admin"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// searchWorld is a small marketplace to search in.
type searchWorld struct {
	h *testkit.Harness

	member    testkit.User
	legalName string

	sold    sale // a 2022 Honda Civic RS that sold
	invoice string
	corolla testkit.Listing // a 2019 Toyota Corolla Altis, approved and without a lot
	live    testkit.Auction // the Corolla's seller's other car, a live Suzuki Swift

	report  casework.Case
	dispute casework.Case
	// private lists values that must never appear in a search response.
	private []string
}

func newSearchWorld(t *testing.T) *searchWorld {
	t.Helper()
	h := testkit.NewApp(t)
	w := &searchWorld{h: h, legalName: "Zafarullah Chaudhry-Mirza", invoice: "INV-2026-000123"}

	w.member = h.VerifiedUser(t)
	exec(t, h, `UPDATE users SET legal_name = $2 WHERE id = $1`, w.member.ID, w.legalName)

	w.sold = soldLot(t, h)
	exec(t, h, `INSERT INTO invoices (settlement_id, kind, number, snapshot) VALUES ($1, 'buyer_invoice', $2, '{}')`,
		w.sold.SettlementID, w.invoice)

	seller := h.VerifiedSeller(t)
	w.corolla = h.Listing(t, seller, testkit.ListingOptions{Make: "Toyota", Model: "Corolla", Trim: "Altis", ModelYear: 2019, PickupCity: "Karachi"})
	swift := h.Listing(t, seller, testkit.ListingOptions{Make: "Suzuki", Model: "Swift", Trim: "GLX", ModelYear: 2021, ReserveMinor: 912_345_600})
	w.live = h.PublishedAuction(t, swift, testkit.AuctionOptions{})

	w.report = reportCase(t, h, w.live, "visitor@example.com")
	w.dispute = openCase(t, h, casework.OpenInput{
		Type: casework.TypeDispute, Title: "Dispute: the odometer reading differs", SettlementID: &w.sold.SettlementID,
	})

	w.private = []string{
		w.sold.Listing.VIN, w.corolla.VIN, swift.VIN,
		w.sold.Listing.RegistrationNo, w.corolla.RegistrationNo, swift.RegistrationNo,
		w.member.Phone, w.sold.Buyer.Phone, w.sold.Seller.Phone,
		w.legalName, "912345600", "9123456",
	}
	return w
}

// search runs a search and checks, whatever was asked, that nothing private came
// back with the results.
func (w *searchWorld) search(t *testing.T, client *testkit.Client, q string, more ...string) []map[string]any {
	t.Helper()
	query := url.Values{"q": {q}}
	for i := 0; i+1 < len(more); i += 2 {
		query.Set(more[i], more[i+1])
	}
	response := client.GET(t, "/v1/admin/search?"+query.Encode()).RequireStatus(t, http.StatusOK)
	for _, secret := range w.private {
		if strings.Contains(string(response.Body), secret) {
			t.Errorf("the results of %q carry a private value (%s): %s", q, secret, response.Body)
		}
	}
	return items(t, response)
}

// found lists results as "type:id", in order.
func found(results []map[string]any) []string {
	out := make([]string, len(results))
	for i, result := range results {
		out[i] = fmt.Sprintf("%v:%v", result["type"], result["id"])
	}
	return out
}

func TestSearchRecords(t *testing.T) {
	t.Parallel()
	w := newSearchWorld(t)
	h := w.h
	console := h.SignIn(t, h.Staff(t, authz.RoleAdmin))
	lot := w.sold.Auction.LotNumber

	t.Run("an account by its whole email address, and by nothing less", func(t *testing.T) {
		results := w.search(t, console, w.member.Email)
		if len(results) != 1 || results[0]["type"] != "user" || results[0]["id"] != w.member.ID.String() ||
			results[0]["title"] != w.member.DisplayName || results[0]["detail"] != w.member.Email || results[0]["status"] != "active" ||
			results[0]["link_path"] != "/admin/users/"+w.member.ID.String() {
			t.Fatalf("results = %v, want the member by name and address, with the page that shows the account", results)
		}
		// Upper case finds the same account; a part of the address finds nobody.
		if got := found(w.search(t, console, strings.ToUpper(w.member.Email))); !slices.Equal(got, []string{"user:" + w.member.ID.String()}) {
			t.Errorf("the address in capitals finds %v", got)
		}
		local, domain, _ := strings.Cut(w.member.Email, "@")
		for _, fragment := range []string{"@" + domain, domain, local + "@", "member-", "alder.example"} {
			for _, result := range w.search(t, console, fragment) {
				if result["type"] == "user" {
					t.Errorf("the fragment %q of an address finds an account: %v", fragment, result)
				}
			}
		}
	})

	t.Run("an account by its whole phone number, however it is written", func(t *testing.T) {
		national := "0" + strings.TrimPrefix(w.member.Phone, "+92")
		spaced := w.member.Phone[:3] + " " + w.member.Phone[3:6] + " " + w.member.Phone[6:]
		for _, q := range []string{w.member.Phone, national, spaced, strings.TrimPrefix(w.member.Phone, "+")} {
			if got := found(w.search(t, console, q)); !slices.Equal(got, []string{"user:" + w.member.ID.String()}) {
				t.Errorf("%q finds %v, want the member", q, got)
			}
		}
		for _, q := range []string{w.member.Phone[:9], w.member.Phone[4:], national[:8]} {
			if got := found(w.search(t, console, q, "types", "user")); len(got) != 0 {
				t.Errorf("part of a phone number (%q) finds %v", q, got)
			}
		}
	})

	t.Run("an account by part of a name, without the legal name coming back", func(t *testing.T) {
		// Two words: a fragment of digits alone would be read as a lot number.
		tag := strings.TrimPrefix(w.member.DisplayName, "Test ")
		if got := found(w.search(t, console, tag)); !slices.Equal(got, []string{"user:" + w.member.ID.String()}) {
			t.Errorf("part of the display name finds %v, want the member", got)
		}
		results := w.search(t, console, "chaudhry-mir")
		if len(results) != 1 || results[0]["id"] != w.member.ID.String() || results[0]["title"] != w.member.DisplayName {
			t.Errorf("part of the legal name finds %v, want the member under the display name", results)
		}
	})

	t.Run("a listing by its whole chassis number or its last six characters", func(t *testing.T) {
		vin := w.corolla.VIN
		want := []string{"listing:" + w.corolla.ID.String()}
		for _, q := range []string{vin, strings.ToLower(vin), vin[:5] + "-" + vin[5:], vin[len(vin)-6:]} {
			if got := found(w.search(t, console, q)); !slices.Equal(got, want) {
				t.Errorf("%q finds %v, want the Corolla's listing", q, got)
			}
		}
		// The middle of a chassis number, or all but its first character, finds nothing.
		for _, q := range []string{vin[3:12], vin[1:], vin[:16], w.corolla.RegistrationNo} {
			if got := found(w.search(t, console, q)); len(got) != 0 {
				t.Errorf("%q finds %v, want nothing", q, got)
			}
		}
		result := w.search(t, console, vin)[0]
		if result["title"] != "2019 Toyota Corolla Altis" || result["status"] != "approved" || result["lot_number"] != nil ||
			!strings.HasSuffix(result["detail"].(string), ", Karachi") {
			t.Errorf("the listing = %v, want it named as a vehicle with its seller and city", result)
		}
	})

	t.Run("a lot by its number, in every way people write it", func(t *testing.T) {
		want := []string{
			"listing:" + w.sold.Listing.ID.String(),
			"auction:" + w.sold.Auction.ID.String(),
			"settlement:" + w.sold.SettlementID.String(),
		}
		for _, q := range []string{fmt.Sprint(lot), fmt.Sprintf("%03d", lot), fmt.Sprintf("Lot %d", lot), fmt.Sprintf("lot %03d", lot), fmt.Sprintf("#%d", lot)} {
			if len(q) < 2 {
				continue // one character is not a search: a lot below ten is "07" or "Lot 7"
			}
			results := w.search(t, console, q)
			if got := found(results); !slices.Equal(got, want) {
				t.Fatalf("%q finds %v, want the lot's listing, auction and settlement in that order", q, got)
			}
			pages := []string{
				"/admin/reviews/listings/" + w.sold.Listing.ID.String(),
				"/admin/auctions/" + w.sold.Auction.ID.String(),
				"/admin/settlements/" + w.sold.SettlementID.String(),
			}
			for i, result := range results {
				if number(t, result["lot_number"]) != int64(lot) || result["title"] != "2022 Honda Civic RS" || result["link_path"] != pages[i] {
					t.Errorf("%q: result = %v, want the Civic with its lot number and the page %s", q, result, pages[i])
				}
			}
		}
		auction := w.search(t, console, fmt.Sprintf("%03d", lot), "types", "auction")
		if len(auction) != 1 || auction[0]["status"] != "closed" || auction[0]["detail"] != "Seller "+w.sold.Seller.DisplayName+", Lahore" {
			t.Errorf("the auction = %v, want it closed, with its seller and city", auction)
		}
		settlement := w.search(t, console, fmt.Sprintf("%03d", lot), "types", "settlement")
		if len(settlement) != 1 || settlement[0]["status"] != "awaiting_payment" || settlement[0]["detail"] != "Buyer "+w.sold.Buyer.DisplayName {
			t.Errorf("the settlement = %v, want it awaiting payment, with its buyer", settlement)
		}
	})

	t.Run("vehicles by words, grouped by type and newest first", func(t *testing.T) {
		got := found(w.search(t, console, "suzuki swift"))
		want := []string{"listing:" + w.live.ListingID.String(), "auction:" + w.live.ID.String()}
		if !slices.Equal(got, want) {
			t.Errorf("\"suzuki swift\" finds %v, want the Swift's listing and then its auction", got)
		}
		if got := found(w.search(t, console, "SWIFT", "types", "auction,case")); !slices.Equal(got, want[1:]) {
			t.Errorf("types=auction,case finds %v, want the auction alone", got)
		}
		if got := found(w.search(t, console, "100%")); len(got) != 0 {
			t.Errorf("a wildcard character finds %v, want nothing", got)
		}
		page2 := h.SignIn(t, h.Staff(t, authz.RoleAdmin)).
			GET(t, "/v1/admin/search?q=suzuki&page=2&page_size=1").RequireStatus(t, http.StatusOK)
		if got := found(items(t, page2)); !slices.Equal(got, want[1:]) || number(t, object(t, page2)["page"].(map[string]any)["total"]) != 2 {
			t.Errorf("page 2 of 1 = %s, want the auction, second of two", page2.Body)
		}
		beyond := console.GET(t, "/v1/admin/search?q=suzuki&page=7&page_size=1").RequireStatus(t, http.StatusOK)
		if len(items(t, beyond)) != 0 || number(t, object(t, beyond)["page"].(map[string]any)["total"]) != 2 {
			t.Errorf("a page past the end = %s, want no items and the true total", beyond.Body)
		}
	})

	t.Run("a settlement by its whole invoice number", func(t *testing.T) {
		want := []string{"settlement:" + w.sold.SettlementID.String()}
		for _, q := range []string{w.invoice, strings.ToLower(w.invoice)} {
			if got := found(w.search(t, console, q)); !slices.Equal(got, want) {
				t.Errorf("%q finds %v, want the settlement", q, got)
			}
		}
		if got := found(w.search(t, console, w.invoice[:8])); len(got) != 0 {
			t.Errorf("part of an invoice number finds %v", got)
		}
	})

	t.Run("a case by its number or its title", func(t *testing.T) {
		byNumber := w.search(t, console, fmt.Sprintf("case %d", w.dispute.Number), "types", "case")
		if len(byNumber) != 1 || byNumber[0]["id"] != w.dispute.ID.String() || number(t, byNumber[0]["case_number"]) != int64(w.dispute.Number) ||
			byNumber[0]["detail"] != "Dispute" || byNumber[0]["status"] != "open" || byNumber[0]["lot_number"] != nil ||
			byNumber[0]["link_path"] != "/admin/cases/"+w.dispute.ID.String() {
			t.Errorf("results = %v, want the dispute by its number", byNumber)
		}
		if got := found(w.search(t, console, "odometer reading")); !slices.Equal(got, []string{"case:" + w.dispute.ID.String()}) {
			t.Errorf("words of the title find %v, want the dispute", got)
		}
	})

	t.Run("what is sent is checked", func(t *testing.T) {
		for _, query := range []string{
			"", "q=", "q=a", "q=%20a%20", "q=" + strings.Repeat("x", 81), "q=" + strings.Repeat("x", 70) + strings.Repeat("+", 11),
			"q=civic%00", "q=ci%0Avic", "q=%ff%fe",
			"q=civic&types=bid", "q=civic&types=user,listing,auction,settlement,case,user",
			"q=civic&page=0", "q=civic&page_size=61",
		} {
			requireProblem(t, console.GET(t, "/v1/admin/search?"+query), http.StatusBadRequest, "validation_failed")
		}
	})
}

// TestSearchReachesOnlyWhatTheRoleMaySee: a result links to a record, and a role is
// never shown a record whose own endpoint would refuse it.
func TestSearchReachesOnlyWhatTheRoleMaySee(t *testing.T) {
	t.Parallel()
	w := newSearchWorld(t)
	h := w.h
	support := h.SignIn(t, h.Staff(t, authz.RoleSupport))
	compliance := h.SignIn(t, h.Staff(t, authz.RoleCompliance))
	dispute, report := fmt.Sprint(w.dispute.Number), fmt.Sprint(w.report.Number)

	// Support works reports, not disputes; compliance the other way round.
	if got := found(w.search(t, support, report, "types", "case")); !slices.Equal(got, []string{"case:" + w.report.ID.String()}) {
		t.Errorf("support finds %v for the report's number, want the report", got)
	}
	for _, q := range []string{dispute, "odometer"} {
		if got := found(w.search(t, support, q)); len(got) != 0 {
			t.Errorf("support finds %v for %q, want nothing of the dispute", got, q)
		}
	}
	if got := found(w.search(t, compliance, dispute, "types", "case")); !slices.Equal(got, []string{"case:" + w.dispute.ID.String()}) {
		t.Errorf("compliance finds %v for the dispute's number, want the dispute", got)
	}
	if got := found(w.search(t, compliance, report, "types", "case")); len(got) != 0 {
		t.Errorf("compliance finds %v for the report's number, want nothing", got)
	}

	// Roles without records.view cannot search at all, whatever else they hold.
	for _, role := range []string{authz.RoleReviewer, authz.RoleAuctionManager, authz.RoleFinance} {
		requireProblem(t, h.SignIn(t, h.Staff(t, role)).GET(t, "/v1/admin/search?q=civic"), http.StatusForbidden, "forbidden")
	}

	// Accounts need users.view on top of records.view. Every role of today's table
	// that holds one holds the other, so the rule is checked where it is decided.
	only := func(granted ...authz.Permission) func(authz.Permission) bool {
		return func(p authz.Permission) bool { return slices.Contains(granted, p) }
	}
	types, caseTypes := admin.SearchScope(only(authz.ViewRecords), nil)
	if !slices.Equal(types, []string{"listing", "auction", "settlement"}) || len(caseTypes) != 0 {
		t.Errorf("records.view alone reaches %v and the case types %v, want vehicles and sales only", types, caseTypes)
	}
	types, _ = admin.SearchScope(only(authz.ViewRecords), []string{"user", "case"})
	if len(types) != 0 {
		t.Errorf("asking for users and cases without their permissions reaches %v, want nothing", types)
	}
	types, caseTypes = admin.SearchScope(only(authz.ViewRecords, authz.ViewUsers, authz.ManageSettlements), nil)
	if !slices.Equal(types, []string{"user", "listing", "auction", "settlement", "case"}) ||
		!slices.Equal(caseTypes, []string{"settlement_exception", "default_review"}) {
		t.Errorf("scope = %v with the case types %v", types, caseTypes)
	}
	types, _ = admin.SearchScope(only(authz.ViewRecords, authz.ViewUsers), []string{"auction"})
	if !slices.Equal(types, []string{"auction"}) {
		t.Errorf("asking for auctions reaches %v", types)
	}
}

// TestSearchLeavesNoTraceOfTheQuery: a chassis number, an address or a phone number
// typed into the search goes into the audit log as the kind of query it was, and
// into the application log not at all.
func TestSearchLeavesNoTraceOfTheQuery(t *testing.T) {
	t.Parallel()
	w := newSearchWorld(t)
	h := w.h
	officer := h.Staff(t, authz.RoleSupport)
	console := h.SignIn(t, officer)

	queries := []struct{ q, kind string }{
		{w.corolla.VIN, "identifier"},
		{w.member.Email, "email"},
		{w.member.Phone, "phone"},
		{w.invoice, "identifier"},
		{fmt.Sprintf("Lot %03d", w.sold.Auction.LotNumber), "number"},
		{"zafarullah chaudhry", "text"},
	}
	for _, query := range queries {
		w.search(t, console, query.q)
	}

	entries := auditEntries(t, h, "records.searched", "")
	if len(entries) != len(queries) {
		t.Fatalf("%d audit entries for %d searches", len(entries), len(queries))
	}
	for i, entry := range entries {
		if entry.Actor == nil || *entry.Actor != officer.ID || entry.Metadata["query_kind"] != queries[i].kind {
			t.Errorf("search %d was recorded as %v by %v, want the kind %q by the member of staff", i, entry.Metadata, entry.Actor, queries[i].kind)
		}
	}
	// Nothing typed is anywhere in the audit log: not in a reason, not in metadata.
	for _, query := range queries {
		if query.kind == "number" {
			continue // a lot number is not private, and digits occur in ids
		}
		n := scalar[int](t, h, `
			SELECT count(*) FROM audit_log
			WHERE position(lower($1) in lower(metadata::text)) > 0
			   OR position(lower($1) in lower(coalesce(reason, ''))) > 0
			   OR position(lower($1) in lower(target_id)) > 0`, query.q)
		if n != 0 {
			t.Errorf("the audit log holds the query %q in %d entries", query.q, n)
		}
	}

	// The application log, read from a router of its own with a logger we can read.
	var log bytes.Buffer
	deps := h.Deps
	deps.Logger = slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	router := httpx.NewRouter(httpx.RouterOptions{Logger: deps.Logger, TrustedProxies: h.Config.TrustedProxies},
		httpx.RequestID, httpx.AccessLog, httpx.Recover, deps.Auth.Authenticate, authn.VerifyCSRF)
	admin.New(deps).Register(router)
	server := httptest.NewServer(router)
	defer server.Close()

	token, _, err := h.Deps.Auth.Sessions.Create(testContext(t), h.Pool, authn.CreateParams{
		UserID: officer.ID, Method: authn.MethodPassword, MFAMethod: authn.MFATOTP,
	})
	if err != nil {
		t.Fatal(err)
	}
	get := func(rawQuery string) int {
		t.Helper()
		request, err := http.NewRequest(http.MethodGet, server.URL+"/v1/admin/search?"+rawQuery, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Cookie", h.Config.SessionCookieName+"="+token)
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = response.Body.Close() }()
		_, _ = io.Copy(io.Discard, response.Body)
		return response.StatusCode
	}
	for _, query := range queries {
		if status := get(url.Values{"q": {query.q}}.Encode()); status != http.StatusOK {
			t.Fatalf("searching through the private router answered %d", status)
		}
		// A request that is refused says no more about what was typed.
		if status := get(url.Values{"q": {query.q}, "types": {"bid"}}.Encode()); status != http.StatusBadRequest {
			t.Fatalf("an invalid search through the private router answered %d", status)
		}
	}
	logged := log.String()
	if !strings.Contains(logged, "/v1/admin/search") {
		t.Fatalf("the log has no line for the searches, so it proves nothing:\n%s", logged)
	}
	for _, query := range queries {
		if query.kind == "number" {
			continue
		}
		for _, form := range []string{query.q, url.QueryEscape(query.q), strings.ToLower(query.q)} {
			if strings.Contains(strings.ToLower(logged), strings.ToLower(form)) {
				t.Errorf("the log holds the query %q:\n%s", form, logged)
			}
		}
	}
}

// TestQueryClassification checks the sorting of queries, which decides both how a
// query may match and what the audit log is told.
func TestQueryClassification(t *testing.T) {
	t.Parallel()
	db := testkit.NewDB(t)

	kinds := map[string]string{
		"ayesha@example.com":      "email",
		"Ayesha.Khan@Example.COM": "email",
		"ayesha@":                 "text",
		"+923001234567":           "phone",
		"0300 1234567":            "phone",
		"0300-123-4567":           "phone",
		"923001234567":            "phone",
		"24":                      "number",
		"024":                     "number",
		"Lot 24":                  "number",
		"case 1042":               "number",
		"#1042":                   "number",
		"123456":                  "number",
		"JHMFC1F30KX012345":       "identifier",
		"NZE170-1234567":          "identifier",
		"INV-2026-000123":         "identifier",
		"X5":                      "identifier",
		"civic":                   "text",
		"honda civic 2022":        "text",
		"lotus":                   "text",
		"lot":                     "text",
		"0":                       "number",
		"000":                     "number",
		"toyota":                  "text",
	}
	for q, want := range kinds {
		if got := admin.QueryKind(q, db.Keyring); got != want {
			t.Errorf("QueryKind(%q) = %q, want %q", q, got, want)
		}
	}

	numbers := map[string]int32{"24": 24, "024": 24, "Lot 24": 24, "LOT024": 24, "lot #24": 24, "#7": 7, "case 1042": 1042, " 9 ": 9}
	for q, want := range numbers {
		if got, ok := admin.RecordNumber(q); !ok || got != want {
			t.Errorf("RecordNumber(%q) = %d, %v, want %d", q, got, ok, want)
		}
	}
	for _, q := range []string{"", "0", "000", "lot", "lotus", "24a", "-24", "2 4", "9999999999", "lot 24 b"} {
		if got, ok := admin.RecordNumber(q); ok {
			t.Errorf("RecordNumber(%q) = %d, want no number", q, got)
		}
	}

	phones := map[string][]string{
		"+923001234567":  {"+923001234567"},
		"00923001234567": {"+923001234567"},
		"0300 1234567":   {"+923001234567"},
		"3001234567":     {"+3001234567", "+923001234567"},
	}
	for q, want := range phones {
		if got := admin.PhoneCandidates(q, db.Keyring); !slices.Equal(got, want) {
			t.Errorf("PhoneCandidates(%q) = %v, want %v", q, got, want)
		}
	}
}
