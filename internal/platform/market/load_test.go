package market

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	marketfiles "github.com/fahad90f/bettingcar/config"
	"github.com/fahad90f/bettingcar/internal/fees"
	"github.com/fahad90f/bettingcar/internal/platform/money"
)

func mustLoad(t *testing.T) *Config {
	t.Helper()
	c, err := Load()
	if err != nil {
		t.Fatalf("the embedded configuration must load: %v", err)
	}
	return c
}

// variant returns the embedded configuration files with market.json rewritten by
// edit, which receives the document as generic JSON.
func variant(t *testing.T, edit func(doc map[string]any)) fstest.MapFS {
	t.Helper()
	files := fstest.MapFS{}
	err := fs.WalkDir(marketfiles.Files, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(marketfiles.Files, path)
		files[path] = &fstest.MapFile{Data: data}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	dec := json.NewDecoder(bytes.NewReader(files[configFile].Data))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		t.Fatal(err)
	}
	edit(doc)
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	files[configFile] = &fstest.MapFile{Data: data}
	return files
}

func section(doc map[string]any, name string) map[string]any { return doc[name].(map[string]any) }

func list(doc map[string]any, name string) []any { return doc[name].([]any) }

func item(doc map[string]any, name string, i int) map[string]any {
	return list(doc, name)[i].(map[string]any)
}

func TestLoadEmbeddedConfiguration(t *testing.T) {
	c := mustLoad(t)

	if c.Brand.Name == "" || c.Brand.ShortName == "" || !strings.Contains(c.Brand.SupportEmail, "@") {
		t.Errorf("brand = %+v", c.Brand)
	}
	m := c.Market
	if m.Currency != "PKR" || m.CurrencyMinorDigits != 2 || m.TimeZone != "Asia/Karachi" || m.Locale != "en-PK" || m.PhoneCountryCode != "+92" {
		t.Errorf("market = %+v", m)
	}
	if !slices.Contains(m.Cities, "Lahore") || !slices.Contains(m.RegistrationRegions, "Punjab") {
		t.Errorf("cities = %v, regions = %v", m.Cities, m.RegistrationRegions)
	}
	if len(c.VerificationLabels) == 0 || len(c.PhotoSlots) == 0 || len(c.Settlement.HandoverSteps) == 0 {
		t.Error("a catalogue section is empty")
	}
	if c.Settlement.PickupWindowDays <= 0 || c.Settlement.TransferWindowDays <= 0 {
		t.Errorf("settlement windows = %+v", c.Settlement)
	}
}

func TestLocationIsTheMarketTimeZone(t *testing.T) {
	c := mustLoad(t)
	// The acceptance listing closes at 18:00 market time, which is 13:00 UTC.
	closing := time.Date(2026, 12, 24, 13, 0, 0, 0, time.UTC).In(c.Location())
	if got := closing.Format("Mon 2 Jan 2006, 15:04") + " " + c.Market.TimeZoneLabel; got != "Thu 24 Dec 2026, 18:00 PKT" {
		t.Errorf("closing time shown as %q", got)
	}
}

func TestBiddingRules(t *testing.T) {
	c := mustLoad(t)
	b := c.Bidding
	if b.ExtensionWindow() != 2*time.Minute || b.Extension() != 2*time.Minute || b.QuoteTTL() != 2*time.Minute {
		t.Errorf("extension window %v, extension %v, quote TTL %v", b.ExtensionWindow(), b.Extension(), b.QuoteTTL())
	}
	if b.BidUnitMinor != 100 {
		t.Errorf("bid unit = %d, want whole rupees", b.BidUnitMinor)
	}

	rupees := func(n int64) int64 { return n * 100 }
	tests := []struct {
		price, increment int64
	}{
		{rupees(1), rupees(5_000)},
		{rupees(1_000_000), rupees(5_000)}, // the bound is inclusive
		{rupees(1_000_000) + 1, rupees(10_000)},
		{rupees(3_000_000), rupees(10_000)},
		{rupees(8_450_000), rupees(25_000)}, // the acceptance lot's increment
		{rupees(10_000_000), rupees(25_000)},
		{rupees(10_000_001), rupees(50_000)},
		{rupees(900_000_000), rupees(50_000)},
	}
	for _, tt := range tests {
		if got := c.DefaultIncrement(tt.price); got != tt.increment {
			t.Errorf("DefaultIncrement(%s) = %s, want %s", money.Display(tt.price, "PKR"),
				money.Display(got, "PKR"), money.Display(tt.increment, "PKR"))
		}
	}
}

func TestSampleFeeScheduleGivesTheAcceptanceExample(t *testing.T) {
	c := mustLoad(t)
	def := c.FeeSchedules[0]
	if def.Code != "PK-SAMPLE" || def.Version != 1 || !def.IsSample || def.Currency != "PKR" {
		t.Fatalf("first fee schedule = %s v%d (sample %v, %s)", def.Code, def.Version, def.IsSample, def.Currency)
	}
	schedule := def.Schedule()
	if err := schedule.Validate(); err != nil {
		t.Fatal(err)
	}
	buyer, err := fees.Buyer(schedule, 847_500_000)
	if err != nil {
		t.Fatal(err)
	}
	if money.Display(buyer.FeeMinor, "PKR") != "PKR 84,750" || money.Display(buyer.TotalMinor, "PKR") != "PKR 8,559,750" {
		t.Errorf("buyer fee %s, total %s", money.Display(buyer.FeeMinor, "PKR"), money.Display(buyer.TotalMinor, "PKR"))
	}
	if len(buyer.ExcludedCosts) == 0 {
		t.Error("the costs outside the platform total are not listed")
	}
	if schedule.PaymentWindowHours != 72 || schedule.RoundingUnitMinor != 100 || schedule.DepositEnabled {
		t.Errorf("schedule = %+v", schedule)
	}
}

func TestLegalDocumentsCarryTheirTextAndDigest(t *testing.T) {
	c := mustLoad(t)
	for _, kind := range []string{KindBuyerTerms, KindSellerTerms, KindAuctionRules, KindPrivacyNotice} {
		doc, ok := c.LegalDocument(kind)
		if !ok {
			t.Errorf("no %s document", kind)
			continue
		}
		raw, err := fs.ReadFile(marketfiles.Files, doc.File)
		if err != nil {
			t.Fatal(err)
		}
		if doc.Body != strings.ReplaceAll(string(raw), "\r\n", "\n") || strings.TrimSpace(doc.Body) == "" {
			t.Errorf("%s: body does not match %s", kind, doc.File)
		}
		want := sha256.Sum256([]byte(doc.Body))
		if !bytes.Equal(doc.SHA256(), want[:]) || len(doc.SHA256Hex()) != 64 {
			t.Errorf("%s: digest mismatch", kind)
		}
		if doc.Version == "" || doc.Title == "" {
			t.Errorf("%s: version %q, title %q", kind, doc.Version, doc.Title)
		}
	}
	if _, ok := c.LegalDocument("cookie_policy"); ok {
		t.Error("LegalDocument returned a document of an unknown kind")
	}
}

func TestCatalogueLookups(t *testing.T) {
	c := mustLoad(t)

	label, ok := c.VerificationLabel("ownership_document_seen")
	if !ok || label.Label == "" || label.Covers == "" || label.DoesNotCover == "" {
		t.Errorf("verification label = %+v, %v", label, ok)
	}
	if _, ok := c.VerificationLabel("fully_verified"); ok {
		t.Error("an undefined verification label was found")
	}

	slot, ok := c.PhotoSlot("odometer")
	if !ok || !slot.Required || slot.Category != "interior" || slot.Guidance == "" {
		t.Errorf("odometer slot = %+v, %v", slot, ok)
	}
	required := c.RequiredPhotoSlots()
	if len(required) == 0 || len(required) >= len(c.PhotoSlots) {
		t.Errorf("%d of %d slots required; expected some but not all", len(required), len(c.PhotoSlots))
	}
	for _, s := range required {
		if !s.Required {
			t.Errorf("RequiredPhotoSlots returned optional slot %q", s.Code)
		}
	}
	if required[0].Code != "front_three_quarter" {
		t.Errorf("required slots are not in capture order: first is %q", required[0].Code)
	}

	step, ok := c.HandoverStep("payout_released")
	if !ok || step.Responsible != "staff" {
		t.Errorf("payout step = %+v, %v", step, ok)
	}
	if _, ok := c.HandoverStep("celebration"); ok {
		t.Error("an undefined handover step was found")
	}
}

func TestLoadReturnsIndependentValues(t *testing.T) {
	a, b := mustLoad(t), mustLoad(t)
	a.Brand.Name = "Changed"
	a.FeeSchedules[0].BuyerFee.RateBps = 9999
	if b.Brand.Name == "Changed" || b.FeeSchedules[0].BuyerFee.RateBps == 9999 {
		t.Error("two calls to Load share state")
	}
}

func TestLoadNormalisesLineEndings(t *testing.T) {
	files := variant(t, func(map[string]any) {})
	unix := "# Buyer Terms\n\nFirst clause.\nSecond clause.\n"
	files["legal/buyer-terms.md"] = &fstest.MapFile{Data: []byte(unix)}
	fromUnix, err := LoadFS(files)
	if err != nil {
		t.Fatal(err)
	}
	files["legal/buyer-terms.md"] = &fstest.MapFile{Data: []byte(strings.ReplaceAll(unix, "\n", "\r\n"))}
	fromWindows, err := LoadFS(files)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := fromUnix.LegalDocument(KindBuyerTerms)
	b, _ := fromWindows.LegalDocument(KindBuyerTerms)
	if a.SHA256Hex() != b.SHA256Hex() || a.Body != unix {
		t.Error("the digest of a legal document depends on the checkout's line endings")
	}
}

func TestLoadRejectsInvalidConfigurations(t *testing.T) {
	tests := []struct {
		name string
		edit func(doc map[string]any)
		want string
	}{
		{"unknown top-level key", func(d map[string]any) { d["bidding_rules"] = map[string]any{} },
			`unknown field "bidding_rules"`},
		{"misspelt nested key", func(d map[string]any) { section(d, "bidding")["extention_seconds"] = 120 },
			`unknown field "extention_seconds"`},
		{"wrong type", func(d map[string]any) { section(d, "bidding")["bid_unit_minor"] = "100" },
			"parsing market.json"},
		{"missing brand name", func(d map[string]any) { section(d, "brand")["name"] = "" },
			"brand.name is required"},
		{"support address is not an address", func(d map[string]any) { section(d, "brand")["support_email"] = "support" },
			`brand.support_email "support" is not an email address`},
		{"unregistered currency", func(d map[string]any) { section(d, "market")["currency"] = "XXX" },
			`market.currency "XXX" is not a registered currency`},
		{"minor digits disagree with the currency", func(d map[string]any) { section(d, "market")["currency_minor_digits"] = 0 },
			"market.currency_minor_digits is 0, but PKR has 2"},
		{"unknown time zone", func(d map[string]any) { section(d, "market")["time_zone"] = "Asia/Lahore" },
			`market.time_zone "Asia/Lahore" is not a known time zone`},
		{"empty time zone", func(d map[string]any) { section(d, "market")["time_zone"] = "" },
			`market.time_zone "" is not a known time zone`},
		{"no cities", func(d map[string]any) { section(d, "market")["cities"] = []any{} },
			"market.cities must list at least one city"},

		{"zero quote lifetime", func(d map[string]any) { section(d, "bidding")["quote_ttl_seconds"] = 0 },
			"quote_ttl_seconds must be positive"},
		{"no check on high bids", func(d map[string]any) { delete(section(d, "bidding"), "high_bid") },
			"high_bid.from_minor and verified_within_seconds must be positive"},
		{"zero bid unit", func(d map[string]any) { section(d, "bidding")["bid_unit_minor"] = 0 },
			"bidding.bid_unit_minor must be positive"},
		{"increment that is not a whole bid unit", func(d map[string]any) {
			item(section(d, "bidding"), "default_increment_ladder", 0)["increment_minor"] = 500050
		}, "step 1: the increment must be a positive multiple of bid_unit_minor"},
		{"ladder without an open-ended last step", func(d map[string]any) {
			item(section(d, "bidding"), "default_increment_ladder", 3)["up_to_minor"] = 2000000000
		}, "the last step must have no upper bound"},
		{"open-ended step in the middle", func(d map[string]any) {
			item(section(d, "bidding"), "default_increment_ladder", 1)["up_to_minor"] = nil
		}, "step 2: only the last step may have no upper bound"},
		{"ladder out of order", func(d map[string]any) {
			item(section(d, "bidding"), "default_increment_ladder", 1)["up_to_minor"] = 100000000
		}, "step 2: up_to_minor must increase from step to step"},
		{"empty ladder", func(d map[string]any) { section(d, "bidding")["default_increment_ladder"] = []any{} },
			"default_increment_ladder must have at least one step"},

		{"no fee schedules", func(d map[string]any) { d["fee_schedules"] = []any{} },
			"fee_schedules must define at least one schedule"},
		{"fee above 100%", func(d map[string]any) {
			item(d, "fee_schedules", 0)["buyer_fee"].(map[string]any)["rate_bps"] = 10001
		}, "buyer fee rate must be between 0 and 10000 basis points"},
		{"unsupported rounding mode", func(d map[string]any) {
			item(d, "fee_schedules", 0)["rounding"].(map[string]any)["mode"] = "bankers"
		}, `rounding.mode must be "half_up", got "bankers"`},
		{"fee schedule version zero", func(d map[string]any) { item(d, "fee_schedules", 0)["version"] = 0 },
			"needs a code, a label and a version of 1 or more"},
		{"fee schedule defined twice", func(d map[string]any) {
			d["fee_schedules"] = append(list(d, "fee_schedules"), list(d, "fee_schedules")[0])
		}, "fee schedule PK-SAMPLE v1 is defined more than once"},
		{"no schedule in the market currency", func(d map[string]any) { item(d, "fee_schedules", 0)["currency"] = "USD" },
			"fee_schedules has no schedule in the market currency PKR"},
		{"deposit enabled", func(d map[string]any) {
			item(d, "fee_schedules", 0)["deposit"] = map[string]any{
				"enabled": true, "amount_minor": 5000000, "rules_markdown": "Refunded within three days of the close.",
			}
		}, "fee schedule PK-SAMPLE v1: deposit.enabled must be false, because deposits are not supported yet"},
		{"tax with an unknown base", func(d map[string]any) {
			item(d, "fee_schedules", 0)["buyer_taxes"] = []any{map[string]any{"code": "vat", "label": "VAT", "base": "total", "rate_bps": 1600}}
		}, `buyer tax "vat" has base "total"`},
		{"misspelt key inside a tax", func(d map[string]any) {
			item(d, "fee_schedules", 0)["buyer_taxes"] = []any{map[string]any{"code": "vat", "label": "VAT", "base": "hammer", "rate": 1600}}
		}, `unknown field "rate"`},

		{"unknown legal document kind", func(d map[string]any) { item(d, "legal_documents", 0)["kind"] = "cookie_policy" },
			`legal document kind "cookie_policy" is not one of`},
		{"a kind is missing", func(d map[string]any) { d["legal_documents"] = list(d, "legal_documents")[:3] },
			"legal_documents has no privacy_notice document"},
		{"a kind is configured twice", func(d map[string]any) { item(d, "legal_documents", 1)["kind"] = "buyer_terms" },
			`legal_documents lists "buyer_terms" more than once`},
		{"legal document without a version", func(d map[string]any) { item(d, "legal_documents", 0)["version"] = "" },
			`legal document "buyer_terms" needs a version and a title`},
		{"legal document file is missing", func(d map[string]any) { item(d, "legal_documents", 0)["file"] = "legal/nowhere.md" },
			`legal document "buyer_terms": reading "legal/nowhere.md"`},

		{"verification label without its limits", func(d map[string]any) { item(d, "verification_labels", 0)["does_not_cover"] = "" },
			"must say what it is, what it covers and what it does not cover"},
		{"duplicate photo slot", func(d map[string]any) { item(d, "photo_slots", 1)["code"] = "front_three_quarter" },
			`photo_slots lists "front_three_quarter" more than once`},
		{"handover step with an unknown party", func(d map[string]any) {
			item(section(d, "settlement"), "handover_steps", 0)["responsible"] = "courier"
		}, `handover step "payment" needs a label and a responsible party`},
		{"zero pickup window", func(d map[string]any) { section(d, "settlement")["pickup_window_days"] = 0 },
			"pickup_window_days and transfer_window_days must be positive"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := LoadFS(variant(t, tt.edit))
			if err == nil {
				t.Fatalf("the configuration was accepted: %+v", c.Brand)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v\nwant it to mention %q", err, tt.want)
			}
		})
	}
}

// Deposits are reserved (docs/ARCHITECTURE.md section 10): the embedded
// configuration ships with them off, and nothing loads with them on.
func TestLoadRefusesDeposits(t *testing.T) {
	for _, def := range mustLoad(t).FeeSchedules {
		if def.Deposit.Enabled || def.Schedule().DepositEnabled {
			t.Errorf("fee schedule %s v%d has deposits enabled", def.Code, def.Version)
		}
	}
	// A complete, otherwise valid deposit is refused as firmly as a broken one.
	_, err := LoadFS(variant(t, func(d map[string]any) {
		item(d, "fee_schedules", 0)["deposit"] = map[string]any{
			"enabled": true, "amount_minor": 5000000, "rules_markdown": "Refunded within three days of the close.",
		}
	}))
	if err == nil || !strings.Contains(err.Error(), "deposits are not supported yet") {
		t.Fatalf("error = %v, want the configuration refused because deposits are not supported", err)
	}
	// Switched off, the same schedule loads, with or without the leftover details.
	if _, err := LoadFS(variant(t, func(d map[string]any) {
		item(d, "fee_schedules", 0)["deposit"] = map[string]any{"enabled": false, "amount_minor": nil, "rules_markdown": nil}
	})); err != nil {
		t.Fatalf("a schedule without a deposit must load: %v", err)
	}
}

func TestLoadReportsEveryProblemTogether(t *testing.T) {
	_, err := LoadFS(variant(t, func(d map[string]any) {
		section(d, "brand")["name"] = ""
		section(d, "market")["currency"] = "XXX"
		section(d, "bidding")["bid_unit_minor"] = 0
	}))
	for _, want := range []string{"brand.name is required", "market.currency", "bidding.bid_unit_minor"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error = %v\nwant it to mention %q", err, want)
		}
	}
}

func TestLoadRejectsUnreadableFiles(t *testing.T) {
	if _, err := LoadFS(fstest.MapFS{}); err == nil || !strings.Contains(err.Error(), "reading market.json") {
		t.Errorf("empty file system: %v", err)
	}

	files := variant(t, func(map[string]any) {})
	files["legal/buyer-terms.md"] = &fstest.MapFile{Data: []byte(" \n\t\n")}
	if _, err := LoadFS(files); err == nil || !strings.Contains(err.Error(), `"legal/buyer-terms.md" is empty`) {
		t.Errorf("empty legal document: %v", err)
	}
	files["legal/buyer-terms.md"] = &fstest.MapFile{Data: []byte{0xff, 0xfe, 'x'}}
	if _, err := LoadFS(files); err == nil || !strings.Contains(err.Error(), "is not valid UTF-8") {
		t.Errorf("binary legal document: %v", err)
	}

	files = variant(t, func(map[string]any) {})
	files[configFile] = &fstest.MapFile{Data: append(files[configFile].Data, []byte(` {"brand":{}}`)...)}
	if _, err := LoadFS(files); err == nil || !strings.Contains(err.Error(), "content after the configuration object") {
		t.Errorf("two documents in one file: %v", err)
	}
}
