package auctions_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

const cachePublic = "public, max-age=300"

func TestMeta(t *testing.T) {
	t.Parallel()
	w := newWorld(t)

	response := w.GET(t, "/v1/meta").RequireStatus(t, http.StatusOK)
	if got := response.Header.Get("Cache-Control"); got != cachePublic {
		t.Errorf("Cache-Control = %q, want %q", got, cachePublic)
	}
	meta := object(t, response)

	// The brand and the market come from config/market.json, not from the code.
	brand, market := meta["brand"].(map[string]any), meta["market"].(map[string]any)
	if brand["name"] != w.Market.Brand.Name || brand["support_email"] != w.Market.Brand.SupportEmail ||
		brand["is_working_name"] != w.Market.Brand.IsWorkingName {
		t.Errorf("brand = %v", brand)
	}
	if market["currency"] != "PKR" || market["time_zone"] != "Asia/Karachi" || market["distance_unit"] != "km" ||
		market["code"] != "PK" || len(market["cities"].([]any)) != len(w.Market.Market.Cities) {
		t.Errorf("market = %v", market)
	}

	// The bidding rules are the market's, with money as decimal strings.
	bidding := meta["bidding"].(map[string]any)
	if number(t, bidding["extension_window_seconds"]) != w.Market.Bidding.ExtensionWindowSeconds ||
		number(t, bidding["quote_ttl_seconds"]) != w.Market.Bidding.QuoteTTLSeconds {
		t.Errorf("bidding = %v", bidding)
	}
	if unit := bidding["bid_unit"].(map[string]any); unit["amount"] != "1.00" || unit["currency"] != "PKR" {
		t.Errorf("bid unit = %v, want PKR 1.00", unit)
	}
	ladder := objects(t, bidding["default_increment_ladder"])
	if len(ladder) != len(w.Market.Bidding.DefaultIncrementLadder) ||
		ladder[0]["up_to"].(map[string]any)["amount"] != "1000000.00" ||
		ladder[0]["increment"].(map[string]any)["amount"] != "5000.00" || ladder[len(ladder)-1]["up_to"] != nil {
		t.Errorf("increment ladder = %v", ladder)
	}

	// Features say what is really available. The test configuration captures
	// email and SMS locally, so neither is available; nothing is pretended.
	features := meta["features"].(map[string]any)
	if features["email_available"] != false || features["sms_available"] != false || features["deposits_enabled"] != false ||
		features["passkeys"] != true {
		t.Errorf("features = %v", features)
	}
	payments := features["payments"].(map[string]any)
	if payments["provider"] != "sandbox" || payments["available"] != true || payments["live_enabled"] != false {
		t.Errorf("payments = %v, want the sandbox, available and not live", payments)
	}
	environment := meta["environment"].(map[string]any)
	if environment["kind"] != "production" || environment["demo_mode"] != w.Config.DemoEnabled() {
		t.Errorf("environment = %v on a database without demo records", environment)
	}

	if got, want := len(objects(t, meta["verification_labels"])), len(w.Market.VerificationLabels); got != want {
		t.Errorf("%d verification labels, want %d", got, want)
	}
	slots := objects(t, meta["photo_slots"])
	if len(slots) != len(w.Market.PhotoSlots) || slots[0]["code"] != "front_three_quarter" || slots[0]["required"] != true {
		t.Errorf("photo slots = %v", slots)
	}
}

func TestMetaReportsWhatIsConfigured(t *testing.T) {
	t.Parallel()
	// No payment provider and no SMS provider at all.
	w := newWorld(t, testkit.WithConfig(func(cfg *config.Config) {
		cfg.PaymentsProvider = config.PaymentsNone
		cfg.SMSDriver = config.SMSNone
		cfg.DemoMode = false
	}))
	// The seed marks a database that holds demo records.
	w.exec(t, `INSERT INTO system_settings (key, value) VALUES ('environment_kind', '"demo"')`)

	meta := object(t, w.GET(t, "/v1/meta").RequireStatus(t, http.StatusOK))
	features := meta["features"].(map[string]any)
	payments := features["payments"].(map[string]any)
	if payments["provider"] != "none" || payments["available"] != false || payments["live_enabled"] != false {
		t.Errorf("payments = %v, want none and unavailable", payments)
	}
	if features["sms_available"] != false || features["email_available"] != false {
		t.Errorf("features = %v", features)
	}
	environment := meta["environment"].(map[string]any)
	if environment["kind"] != "demo" || environment["demo_mode"] != false {
		t.Errorf("environment = %v, want a demo database without demo facilities", environment)
	}
}

func TestTerms(t *testing.T) {
	t.Parallel()
	w := newWorld(t)

	// A newer version of the buyer terms supersedes the bootstrapped one, and a
	// draft of the next is being written.
	const newBody = "# Buyer Terms\n\nSecond edition.\n"
	w.exec(t, `UPDATE terms_versions SET status = 'superseded' WHERE kind = 'buyer_terms' AND status = 'published'`)
	w.exec(t, `
		INSERT INTO terms_versions (kind, version, title, body_markdown, content_sha256, needs_legal_review, status, published_at)
		VALUES ('buyer_terms', '1.0', 'Buyer Terms', $1, sha256(convert_to($1, 'UTF8')), false, 'published', now()),
		       ('buyer_terms', '2.0-draft', 'Buyer Terms', 'DRAFTTEXT not for anyone', sha256('x'), true, 'draft', NULL)`, newBody)

	cacheable := func(path string) *testkit.Response {
		t.Helper()
		response := w.GET(t, path).RequireStatus(t, http.StatusOK)
		if got := response.Header.Get("Cache-Control"); got != cachePublic {
			t.Errorf("GET %s: Cache-Control = %q, want %q", path, got, cachePublic)
		}
		if strings.Contains(string(response.Body), "DRAFTTEXT") || strings.Contains(string(response.Body), "2.0-draft") {
			t.Errorf("GET %s serves the draft: %s", path, response.Body)
		}
		return response
	}
	describe := func(entries []map[string]any) []string {
		var out []string
		for _, entry := range entries {
			out = append(out, fmt.Sprintf("%v %v %v review=%v", entry["kind"], entry["version"], entry["status"], entry["needs_legal_review"]))
		}
		return out
	}

	// The current documents, in the order of the contract's enumeration.
	current := cacheable("/v1/terms")
	want := []string{
		"buyer_terms 1.0 published review=false",
		"seller_terms 0.1-draft published review=true",
		"auction_rules 0.1-draft published review=true",
		"privacy_notice 0.1-draft published review=true",
	}
	if got := describe(items(t, current)); !slices.Equal(got, want) {
		t.Errorf("current documents:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
	for _, entry := range items(t, current) {
		if _, hasBody := entry["body_markdown"]; hasBody {
			t.Error("the list carries the body text")
		}
		if published, err := time.Parse(time.RFC3339Nano, fmt.Sprint(entry["published_at"])); err != nil || published.IsZero() {
			t.Errorf("published_at = %v", entry["published_at"])
		}
	}
	if got := describe(items(t, cacheable("/v1/terms"+query("page_size", "3", "page", "2")))); !slices.Equal(got, want[3:]) {
		t.Errorf("the second page of three = %v", got)
	}

	// The current version of a kind, with its text and the hash of exactly that text.
	document := object(t, cacheable("/v1/terms/buyer_terms"))
	digest := sha256.Sum256([]byte(newBody))
	if document["version"] != "1.0" || document["status"] != "published" || document["body_markdown"] != newBody ||
		document["content_sha256"] != hex.EncodeToString(digest[:]) || document["needs_legal_review"] != false {
		t.Errorf("current buyer terms = %v", document)
	}
	// The bootstrapped drafts say that counsel has not approved them.
	seller := object(t, cacheable("/v1/terms/seller_terms"))
	body := fmt.Sprint(seller["body_markdown"])
	bodyDigest := sha256.Sum256([]byte(body))
	if seller["needs_legal_review"] != true || seller["content_sha256"] != hex.EncodeToString(bodyDigest[:]) || len(body) < 100 {
		t.Errorf("seller terms: review=%v, hash %v, %d characters", seller["needs_legal_review"], seller["content_sha256"], len(body))
	}

	// Every published version, newest first, never the draft.
	versions := cacheable("/v1/terms/buyer_terms/versions")
	if got, want := describe(items(t, versions)), []string{"buyer_terms 1.0 published review=false", "buyer_terms 0.1-draft superseded review=true"}; !slices.Equal(got, want) {
		t.Errorf("versions = %v, want %v", got, want)
	}
	if total(t, versions) != 2 {
		t.Errorf("total = %d, want 2", total(t, versions))
	}
	if got := describe(items(t, cacheable("/v1/terms/buyer_terms/versions"+query("page_size", "1", "page", "2")))); !slices.Equal(got, []string{"buyer_terms 0.1-draft superseded review=true"}) {
		t.Errorf("the second version page = %v", got)
	}

	// A superseded version stays readable: auctions published under it refer to it.
	old := object(t, cacheable("/v1/terms/buyer_terms/versions/0.1-draft"))
	if old["status"] != "superseded" || old["version"] != "0.1-draft" || !strings.Contains(fmt.Sprint(old["body_markdown"]), "Buyer Terms") {
		t.Errorf("the superseded version = %v %v", old["version"], old["status"])
	}
	if got := object(t, cacheable("/v1/terms/buyer_terms/versions/1.0")); got["body_markdown"] != newBody {
		t.Errorf("version 1.0 = %v", got["body_markdown"])
	}

	// A draft does not exist for the public, nor does an unknown version.
	for _, path := range []string{"/v1/terms/buyer_terms/versions/2.0-draft", "/v1/terms/buyer_terms/versions/9.9", "/v1/terms/seller_terms/versions/1.0"} {
		refused := w.GET(t, path)
		requireProblem(t, refused, http.StatusNotFound, "not_found")
		if strings.Contains(refused.Header.Get("Cache-Control"), "public") {
			t.Errorf("GET %s: a refusal is marked cacheable", path)
		}
	}
	requireInvalid(t, w.GET(t, "/v1/terms/cookie_policy"), "kind")
	requireInvalid(t, w.GET(t, "/v1/terms/cookie_policy/versions"), "kind")
	requireInvalid(t, w.GET(t, "/v1/terms/cookie_policy/versions/1.0"), "kind")
	requireInvalid(t, w.GET(t, "/v1/terms/buyer_terms/versions/"+strings.Repeat("9", 33)), "version")
	requireInvalid(t, w.GET(t, "/v1/terms/buyer_terms/versions/-1"), "version")
	requireInvalid(t, w.GET(t, "/v1/terms"+query("page_size", "0")), "page_size")

	// A kind without a published version is not found.
	w.exec(t, `UPDATE terms_versions SET status = 'superseded' WHERE kind = 'auction_rules'`)
	requireProblem(t, w.GET(t, "/v1/terms/auction_rules"), http.StatusNotFound, "not_found")
	if got := len(items(t, cacheable("/v1/terms"))); got != 3 {
		t.Errorf("%d current documents after one was superseded without a successor, want 3", got)
	}
}

func TestFeeSchedule(t *testing.T) {
	t.Parallel()
	w := newWorld(t)

	response := w.GET(t, "/v1/fees/schedule").RequireStatus(t, http.StatusOK)
	requireNoStore(t, "GET /v1/fees/schedule", response)
	schedule := object(t, response)

	summary := schedule["summary"].(map[string]any)
	if summary["code"] != "PK-SAMPLE" || number(t, summary["version"]) != 1 || summary["is_sample"] != true ||
		summary["currency"] != "PKR" || number(t, summary["buyer_fee_rate_bps"]) != 100 ||
		summary["buyer_fee_description"] != "1% of the winning bid" || number(t, summary["payment_window_hours"]) != 72 {
		t.Errorf("summary = %v", summary)
	}
	// Transfer costs are named as outside every total.
	excluded := fmt.Sprint(summary["excluded_costs"])
	if !strings.Contains(excluded, "Transfer fee") {
		t.Errorf("excluded costs = %v", excluded)
	}
	seller := schedule["seller"].(map[string]any)
	if number(t, seller["commission_rate_bps"]) != 200 ||
		seller["commission_description"] != "2% of the winning bid, minimum PKR 20,000, maximum PKR 250,000" {
		t.Errorf("seller terms = %v", seller)
	}
	fixed := objects(t, seller["fixed_fees"])
	if len(fixed) != 1 || fixed[0]["code"] != "documentation" || fixed[0]["amount"].(map[string]any)["amount"] != "3000.00" {
		t.Errorf("fixed fees = %v", fixed)
	}
	if _, err := time.Parse(time.RFC3339Nano, fmt.Sprint(schedule["published_at"])); err != nil {
		t.Errorf("published_at = %v", schedule["published_at"])
	}
	// Only the published summary: no row id and nothing of a draft.
	for _, private := range []string{"\"id\"", "status", "created_at", "deposit_minor"} {
		if strings.Contains(string(response.Body), private) {
			t.Errorf("the fee schedule exposes %s: %s", private, response.Body)
		}
	}

	// A draft of the next schedule changes nothing; publishing it does.
	w.exec(t, `
		INSERT INTO fee_schedules (code, version, label, currency, buyer_fee_bps, seller_commission_bps, rounding_unit_minor,
		                           payment_window_hours, status)
		VALUES ('PK-SAMPLE', 2, 'DRAFTSCHEDULE', 'PKR', 900, 900, 100, 48, 'draft')`)
	if got := object(t, w.GET(t, "/v1/fees/schedule"))["summary"].(map[string]any); number(t, got["version"]) != 1 {
		t.Errorf("a draft schedule is served: %v", got)
	}

	// Without a published schedule there is nothing to show, and nothing is invented.
	w.exec(t, `UPDATE fee_schedules SET status = 'retired' WHERE status = 'published'`)
	requireProblem(t, w.GET(t, "/v1/fees/schedule"), http.StatusNotFound, "not_found")
	requireProblem(t, w.POST(t, "/v1/fees/buyer-estimate", map[string]any{"amount": "8475000"}), http.StatusNotFound, "not_found")
	requireProblem(t, w.POST(t, "/v1/fees/seller-estimate", map[string]any{"sale_price": "8475000"}), http.StatusNotFound, "not_found")
}

// The example of the product brief, to the rupee: a bid of PKR 8,475,000 with a 1%
// buyer fee costs PKR 84,750 in fees and PKR 8,559,750 in all, and transfer costs
// are listed as excluded.
func TestBuyerEstimate(t *testing.T) {
	t.Parallel()
	w := newWorld(t)

	money := func(value any) string {
		m := value.(map[string]any)
		return fmt.Sprintf("%v %v", m["currency"], m["amount"])
	}
	for _, amount := range []string{"8475000", "8475000.0", "8475000.00"} {
		response := w.POST(t, "/v1/fees/buyer-estimate", map[string]any{"amount": amount}).RequireStatus(t, http.StatusOK)
		requireNoStore(t, "the buyer estimate", response)
		estimate := object(t, response)
		got := []string{money(estimate["amount"]), money(estimate["buyer_fee"]), money(estimate["taxes"]), money(estimate["total"])}
		want := []string{"PKR 8475000.00", "PKR 84750.00", "PKR 0.00", "PKR 8559750.00"}
		if !slices.Equal(got, want) {
			t.Errorf("estimate for %s: amount, fee, taxes, total = %v, want %v", amount, got, want)
		}
		var lines []string
		for _, line := range objects(t, estimate["lines"]) {
			lines = append(lines, fmt.Sprintf("%v %v %s (%v)", line["direction"], line["code"], money(line["amount"]), line["detail"]))
		}
		wantLines := []string{"add hammer PKR 8475000.00 (<nil>)", "add buyer_fee PKR 84750.00 (1% of the winning bid)"}
		if !slices.Equal(lines, wantLines) {
			t.Errorf("lines = %v, want %v", lines, wantLines)
		}
		excluded := estimate["excluded_costs"].([]any)
		if len(excluded) == 0 || !strings.Contains(fmt.Sprint(excluded[0]), "Transfer fee") {
			t.Errorf("excluded costs = %v, want the transfer costs listed", excluded)
		}
		ref := estimate["fee_schedule"].(map[string]any)
		if ref["code"] != "PK-SAMPLE" || number(t, ref["version"]) != 1 || ref["is_sample"] != true {
			t.Errorf("fee schedule = %v", ref)
		}
	}

	// A signed-in caller gets the same answer; the session's CSRF token is needed
	// like on any POST.
	member := w.SignIn(t, w.VerifiedUser(t))
	signedIn := object(t, member.POST(t, "/v1/fees/buyer-estimate", map[string]any{"amount": "8475000"}).RequireStatus(t, http.StatusOK))
	if money(signedIn["total"]) != "PKR 8559750.00" {
		t.Errorf("a member is quoted %v", signedIn["total"])
	}
	requireProblem(t, member.POST(t, "/v1/fees/buyer-estimate", map[string]any{"amount": "8475000"}, testkit.WithoutCSRF()),
		http.StatusForbidden, "csrf_invalid")

	// An amount is validated as a bid would be: more than zero and a whole number
	// of bid units (PKR 1).
	for _, tc := range []struct {
		body  any
		field string
	}{
		{map[string]any{"amount": "8475000.50"}, "amount"},
		{map[string]any{"amount": "8475000.01"}, "amount"},
		{map[string]any{"amount": "0.99"}, "amount"},
		{map[string]any{"amount": "0"}, "amount"},
		{map[string]any{"amount": "0.00"}, "amount"},
		{map[string]any{"amount": "-8475000"}, "amount"},
		{map[string]any{"amount": "8,475,000"}, "amount"},
		{map[string]any{"amount": "8475000.000"}, "amount"},
		{map[string]any{"amount": "PKR 8475000"}, "amount"},
		{map[string]any{"amount": ""}, "amount"},
		{map[string]any{"amount": "1234567890123456"}, "amount"},
		{map[string]any{"amount": 8475000}, "amount"},
		{map[string]any{}, "amount"},
		{map[string]any{"amount": "8475000", "auction_id": "not-a-uuid"}, "auction_id"},
		{map[string]any{"amount": "8475000", "currency": "USD"}, "currency"},
	} {
		requireInvalid(t, w.POST(t, "/v1/fees/buyer-estimate", tc.body), tc.field)
	}
	if codes := fieldCodes(t, w.POST(t, "/v1/fees/buyer-estimate", map[string]any{"amount": "8475000.50"})); !slices.Contains(codes, "amount:not_a_bid_unit") {
		t.Errorf("an amount off the bid unit is refused as %v, want amount:not_a_bid_unit", codes)
	}
	requireProblem(t, w.POST(t, "/v1/fees/buyer-estimate", testkit.RawBody{ContentType: "text/plain", Data: []byte(`{"amount":"1"}`)}),
		http.StatusUnsupportedMediaType, "unsupported_media_type")
	requireProblem(t, w.POST(t, "/v1/fees/buyer-estimate", testkit.RawBody{ContentType: "application/json", Data: []byte(`{"amount":`)}),
		http.StatusBadRequest, "invalid_json")
}

// An auction keeps the fee schedule it was published with: its estimate does not
// move when a new schedule is published.
func TestBuyerEstimateUsesTheScheduleFrozenOnTheAuction(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seller := w.VerifiedSeller(t)
	published := w.lot(t, seller, spec{})
	draft := w.lot(t, seller, spec{Draft: true})

	w.exec(t, `
		INSERT INTO fee_schedules (code, version, label, currency, buyer_fee_bps, buyer_fee_min_minor, seller_commission_bps,
		                           rounding_unit_minor, payment_window_hours, excluded_costs, status, published_at)
		VALUES ('PK-TEST', 2, 'Second schedule', 'PKR', 250, 0, 300, 100, 48, '["Nothing at all"]', 'published', now())`)
	later := w.lot(t, seller, spec{})

	estimate := func(body map[string]any) (fee, total, schedule string) {
		t.Helper()
		e := object(t, w.POST(t, "/v1/fees/buyer-estimate", body).RequireStatus(t, http.StatusOK))
		ref := e["fee_schedule"].(map[string]any)
		return fmt.Sprint(e["buyer_fee"].(map[string]any)["amount"]), fmt.Sprint(e["total"].(map[string]any)["amount"]),
			fmt.Sprintf("%v v%v", ref["code"], ref["version"])
	}
	// Without an auction: the current schedule, 2.5%.
	if fee, total, schedule := estimate(map[string]any{"amount": "8475000"}); fee != "211875.00" || total != "8686875.00" || schedule != "PK-TEST v2" {
		t.Errorf("current schedule: fee %s, total %s under %s", fee, total, schedule)
	}
	// The lot published before the change keeps 1%.
	if fee, total, schedule := estimate(map[string]any{"amount": "8475000", "auction_id": published.Auction.ID}); fee != "84750.00" || total != "8559750.00" || schedule != "PK-SAMPLE v1" {
		t.Errorf("the earlier lot: fee %s, total %s under %s", fee, total, schedule)
	}
	if fee, _, schedule := estimate(map[string]any{"amount": "8475000", "auction_id": later.Auction.ID}); fee != "211875.00" || schedule != "PK-TEST v2" {
		t.Errorf("the later lot: fee %s under %s", fee, schedule)
	}
	// The lot page of each names the schedule its estimate uses.
	lotPage := object(t, w.GET(t, fmt.Sprintf("/v1/lots/%d", published.Auction.LotNumber)))
	if got := lotPage["terms"].(map[string]any)["fee_schedule"].(map[string]any); got["code"] != "PK-SAMPLE" {
		t.Errorf("the earlier lot's page names %v", got)
	}

	// A draft, and an auction that does not exist, cannot be priced.
	requireProblem(t, w.POST(t, "/v1/fees/buyer-estimate", map[string]any{"amount": "8475000", "auction_id": draft.Auction.ID}),
		http.StatusNotFound, "not_found")
	requireProblem(t, w.POST(t, "/v1/fees/buyer-estimate", map[string]any{"amount": "8475000", "auction_id": uuid.New()}),
		http.StatusNotFound, "not_found")
}

func TestSellerEstimate(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	amount := func(value any) string { return fmt.Sprint(value.(map[string]any)["amount"]) }

	response := w.POST(t, "/v1/fees/seller-estimate", map[string]any{"sale_price": "8475000"}).RequireStatus(t, http.StatusOK)
	requireNoStore(t, "the seller estimate", response)
	estimate := object(t, response)
	got := []string{amount(estimate["sale_price"]), amount(estimate["commission"]), amount(estimate["fixed_fees"]),
		amount(estimate["taxes"]), amount(estimate["net_proceeds"])}
	if want := []string{"8475000.00", "169500.00", "3000.00", "0.00", "8302500.00"}; !slices.Equal(got, want) {
		t.Errorf("sale price, commission, fixed fees, taxes, net = %v, want %v", got, want)
	}
	var lines []string
	for _, line := range objects(t, estimate["lines"]) {
		lines = append(lines, fmt.Sprintf("%v %v %s", line["direction"], line["code"], amount(line["amount"])))
	}
	if want := []string{"add hammer 8475000.00", "subtract seller_commission 169500.00", "subtract fee:documentation 3000.00"}; !slices.Equal(lines, want) {
		t.Errorf("lines = %v, want %v", lines, want)
	}
	if excluded := estimate["excluded_costs"].([]any); len(excluded) != 4 {
		t.Errorf("excluded costs = %v", excluded)
	}

	// The commission has a minimum (PKR 20,000) and a maximum (PKR 250,000), and a
	// very low price leaves the seller owing: the balance is negative, not hidden.
	for price, want := range map[string][2]string{
		"10000":    {"20000.00", "-13000.00"},
		"1000000":  {"20000.00", "977000.00"},
		"20000000": {"250000.00", "19747000.00"},
	} {
		e := object(t, w.POST(t, "/v1/fees/seller-estimate", map[string]any{"sale_price": price}).RequireStatus(t, http.StatusOK))
		if commission, net := amount(e["commission"]), amount(e["net_proceeds"]); commission != want[0] || net != want[1] {
			t.Errorf("a sale at %s: commission %s and net %s, want %s and %s", price, commission, net, want[0], want[1])
		}
	}

	for _, body := range []map[string]any{
		{"sale_price": "8475000.50"}, {"sale_price": "0"}, {"sale_price": "-1"}, {"sale_price": "eight million"},
		{"sale_price": 8475000}, {},
	} {
		requireInvalid(t, w.POST(t, "/v1/fees/seller-estimate", body), "sale_price")
	}
	requireInvalid(t, w.POST(t, "/v1/fees/seller-estimate", map[string]any{"sale_price": "1", "amount": "1"}), "amount")
}
