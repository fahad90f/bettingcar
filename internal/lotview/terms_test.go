package lotview_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/fahad90f/bettingcar/internal/fees"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/money"
)

func int64Ptr(v int64) *int64 { return &v }

// sampleSchedule is the market's demonstration schedule, as the calculator holds it.
func sampleSchedule(t *testing.T) fees.Schedule {
	t.Helper()
	config, err := market.Load()
	if err != nil {
		t.Fatal(err)
	}
	return config.FeeSchedules[0].Schedule()
}

// The summary of the sample schedule is the contract's own example.
func TestFeeSummaryOfTheSampleSchedule(t *testing.T) {
	t.Parallel()
	summary, err := lotview.FeeSummary(sampleSchedule(t))
	if err != nil {
		t.Fatalf("FeeSummary: %v", err)
	}
	conform(t, "FeeScheduleSummary", summary)
	conform(t, "LotTerms", lotview.LotTerms{FeeSchedule: summary})
	want := lotview.FeeScheduleSummary{
		Code: "PK-SAMPLE", Version: 1, Label: "Sample fee schedule (demo)", IsSample: true, Currency: "PKR",
		BuyerFeeRateBps: 100, BuyerFeeDescription: "1% of the winning bid",
		Taxes:              []lotview.FeeTaxRule{},
		Rounding:           lotview.FeeRounding{Mode: "half_up", Unit: money.Amount{Amount: "1.00", Currency: "PKR"}},
		PaymentWindowHours: 72,
		ExcludedCosts: []string{
			"Transfer fee, token tax and any registration charges payable to the provincial excise authority",
			"Transport or delivery from the pickup city",
			"Insurance",
			"Any tax the buyer or seller owes directly to a tax authority",
		},
		Deposit: lotview.FeeDeposit{Enabled: false},
	}
	if !reflect.DeepEqual(summary, want) {
		t.Errorf("FeeSummary = %s\nwant %s", encode(t, summary), encode(t, want))
	}
	if got := string(encode(t, summary.Deposit)); got != `{"enabled":false,"amount":null,"rules_markdown":null}` {
		t.Errorf("a disabled deposit encodes as %s", got)
	}
}

func TestFeeSummaryPutsTheRulesIntoWords(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		bps      int
		min      int64
		max      *int64
		wantWord string
	}{
		{"a plain rate", 100, 0, nil, "1% of the winning bid"},
		{"a fractional rate", 250, 0, nil, "2.5% of the winning bid"},
		{"hundredths of a percent", 125, 0, nil, "1.25% of the winning bid"},
		{"with a minimum", 200, rupees(20_000), nil, "2% of the winning bid, minimum PKR 20,000"},
		{"with a maximum", 200, 0, int64Ptr(rupees(250_000)), "2% of the winning bid, maximum PKR 250,000"},
		{"with both", 200, rupees(20_000), int64Ptr(rupees(250_000)), "2% of the winning bid, minimum PKR 20,000, maximum PKR 250,000"},
		{"a fixed amount", 0, rupees(5_000), nil, "A fixed buyer fee of PKR 5,000"},
		{"nothing", 0, 0, nil, "No buyer fee"},
	}
	for _, tt := range tests {
		schedule := sampleSchedule(t)
		schedule.BuyerFeeBps, schedule.BuyerFeeMinMinor, schedule.BuyerFeeMaxMinor = tt.bps, tt.min, tt.max
		summary, err := lotview.FeeSummary(schedule)
		if err != nil {
			t.Fatalf("%s: FeeSummary: %v", tt.name, err)
		}
		conform(t, "FeeScheduleSummary", summary)
		if summary.BuyerFeeDescription != tt.wantWord || summary.BuyerFeeRateBps != tt.bps {
			t.Errorf("%s: %d bps described as %q, want %q", tt.name, summary.BuyerFeeRateBps, summary.BuyerFeeDescription, tt.wantWord)
		}
	}

	// Taxes on the buyer's side, and an enabled deposit.
	schedule := sampleSchedule(t)
	schedule.BuyerTaxes = []fees.Tax{
		{Code: "sales_tax", Label: "Sales tax on services", Base: fees.BaseBuyerFee, RateBps: 1600},
		{Code: "levy", Label: "Transfer levy", Base: fees.BaseHammer, RateBps: 50},
	}
	schedule.DepositEnabled, schedule.DepositMinor, schedule.DepositRulesMarkdown = true, rupees(100_000), "Refunded when the auction ends."
	summary, err := lotview.FeeSummary(schedule)
	if err != nil {
		t.Fatalf("FeeSummary: %v", err)
	}
	conform(t, "FeeScheduleSummary", summary)
	wantTaxes := []lotview.FeeTaxRule{
		{Code: "sales_tax", Label: "Sales tax on services", Base: "buyer_fee", RateBps: 1600, Description: "16% of the buyer fee"},
		{Code: "levy", Label: "Transfer levy", Base: "hammer", RateBps: 50, Description: "0.5% of the winning bid"},
	}
	if !reflect.DeepEqual(summary.Taxes, wantTaxes) {
		t.Errorf("taxes = %s\nwant %s", encode(t, summary.Taxes), encode(t, wantTaxes))
	}
	if d := summary.Deposit; !d.Enabled || d.Amount == nil || d.Amount.Amount != "100000.00" || d.RulesMarkdown == nil || *d.RulesMarkdown != "Refunded when the auction ends." {
		t.Errorf("deposit = %s", encode(t, d))
	}

	// The summary never shares a list with the schedule it describes.
	summary.ExcludedCosts[0] = "changed"
	if schedule.ExcludedCosts[0] == "changed" {
		t.Error("FeeSummary returned the schedule's own list of excluded costs")
	}
}

// A schedule the calculator would refuse is refused here too, instead of being
// rendered with a guessed number of decimal places.
func TestFeeSummaryRefusesAnInvalidSchedule(t *testing.T) {
	t.Parallel()
	schedule := sampleSchedule(t)
	schedule.Currency = "XTS"
	if _, err := lotview.FeeSummary(schedule); !errors.Is(err, fees.ErrInvalidSchedule) {
		t.Errorf("FeeSummary of a schedule in an unregistered currency: %v, want ErrInvalidSchedule", err)
	}
}

func TestTermsRef(t *testing.T) {
	t.Parallel()
	ref := lotview.TermsRef(market.Terms{
		Kind: market.KindBuyerTerms, Version: "0.1-draft", Title: "Buyer Terms",
		BodyMarkdown: "BODYTEXT that a reference does not carry", NeedsLegalReview: true,
	})
	encoded := conform(t, "TermsDocumentRef", ref)
	if want := `{"kind":"buyer_terms","version":"0.1-draft","title":"Buyer Terms","needs_legal_review":true}`; string(encoded) != want {
		t.Errorf("TermsRef encodes as %s, want %s", encoded, want)
	}
}
