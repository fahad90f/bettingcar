package fees

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestParseTaxes(t *testing.T) {
	got, err := ParseTaxes([]byte(`[
		{"code":"sales_tax","label":"Sales tax on the buyer fee","base":"buyer_fee","rate_bps":1600},
		{"code":"levy","label":"Levy","base":"hammer","rate_bps":50}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	want := []Tax{
		{Code: "sales_tax", Label: "Sales tax on the buyer fee", Base: BaseBuyerFee, RateBps: 1600},
		{Code: "levy", Label: "Levy", Base: BaseHammer, RateBps: 50},
	}
	if !slices.Equal(got, want) {
		t.Errorf("taxes = %+v, want %+v", got, want)
	}
}

func TestParseFixedFeesAndExcludedCosts(t *testing.T) {
	fees, err := ParseFixedFees([]byte(`[{"code":"documentation","label":"Documentation and handover fee","amount_minor":300000}]`))
	if err != nil || !slices.Equal(fees, []FixedFee{{Code: "documentation", Label: "Documentation and handover fee", AmountMinor: 300000}}) {
		t.Errorf("fixed fees = %+v, %v", fees, err)
	}
	// Amounts beyond 2^53 must survive: they are integers, not JSON floats.
	big, err := ParseFixedFees([]byte(`[{"code":"big","label":"Big","amount_minor":9007199254740993}]`))
	if err != nil || big[0].AmountMinor != 9007199254740993 {
		t.Errorf("large amount = %+v, %v", big, err)
	}
	costs, err := ParseExcludedCosts([]byte(`["Transport or delivery from the pickup city","Insurance"]`))
	if err != nil || !slices.Equal(costs, []string{"Transport or delivery from the pickup city", "Insurance"}) {
		t.Errorf("excluded costs = %v, %v", costs, err)
	}
}

func TestParseEmptyColumns(t *testing.T) {
	for _, raw := range []string{"", "  ", "[]", "null"} {
		taxes, err := ParseTaxes([]byte(raw))
		if err != nil || taxes == nil || len(taxes) != 0 {
			t.Errorf("ParseTaxes(%q) = %v, %v; want an empty, non-nil list", raw, taxes, err)
		}
	}
	if fees, err := ParseFixedFees(nil); err != nil || fees == nil || len(fees) != 0 {
		t.Errorf("ParseFixedFees(nil) = %v, %v", fees, err)
	}
}

func TestParseRejectsMalformedRules(t *testing.T) {
	tests := []struct {
		name string
		raw  string
	}{
		{"misspelt key", `[{"code":"vat","label":"VAT","base":"buyer_fee","rate":1600}]`},
		{"rate as text", `[{"code":"vat","label":"VAT","base":"buyer_fee","rate_bps":"16%"}]`},
		{"fractional rate", `[{"code":"vat","label":"VAT","base":"buyer_fee","rate_bps":16.5}]`},
		{"object instead of a list", `{"code":"vat"}`},
		{"truncated", `[{"code":"vat"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, err := ParseTaxes([]byte(tt.raw)); err == nil {
				t.Errorf("ParseTaxes accepted %s as %+v", tt.raw, got)
			}
		})
	}
	if _, err := ParseFixedFees([]byte(`[{"code":"a","label":"A","amount":300000}]`)); err == nil {
		t.Error("ParseFixedFees accepted a misspelt amount key, which would make the fee zero")
	}
	if _, err := ParseFixedFees([]byte(`[{"code":"a","label":"A","amount_minor":3000.5}]`)); err == nil {
		t.Error("ParseFixedFees accepted a fractional amount")
	}
}

func TestValidateAcceptsTheSampleSchedule(t *testing.T) {
	if err := sample().Validate(); err != nil {
		t.Errorf("sample schedule: %v", err)
	}
	withDeposit := sample()
	withDeposit.DepositEnabled = true
	withDeposit.DepositMinor = rupees(50_000)
	withDeposit.DepositRulesMarkdown = "Refunded within three days when you do not win."
	if err := withDeposit.Validate(); err != nil {
		t.Errorf("schedule with a deposit: %v", err)
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Schedule)
		want   string
	}{
		{"unknown currency", func(s *Schedule) { s.Currency = "XXX" }, `currency "XXX" is not registered`},
		{"zero rounding unit", func(s *Schedule) { s.RoundingUnitMinor = 0 }, "rounding unit must be positive"},
		{"negative rounding unit", func(s *Schedule) { s.RoundingUnitMinor = -100 }, "rounding unit must be positive"},
		{"no payment window", func(s *Schedule) { s.PaymentWindowHours = 0 }, "payment window must be positive"},
		{"buyer fee above 100%", func(s *Schedule) { s.BuyerFeeBps = 10_001 }, "buyer fee rate must be between 0 and 10000 basis points, got 10001"},
		{"negative buyer fee", func(s *Schedule) { s.BuyerFeeBps = -1 }, "buyer fee rate must be between 0 and 10000 basis points"},
		{"negative buyer minimum", func(s *Schedule) { s.BuyerFeeMinMinor = -1 }, "buyer fee minimum must not be negative"},
		{"buyer maximum below minimum", func(s *Schedule) { s.BuyerFeeMinMinor = 500; s.BuyerFeeMaxMinor = ptr(499) }, "buyer fee maximum is below its minimum"},
		{"commission above 100%", func(s *Schedule) { s.SellerCommissionBps = 20_000 }, "seller commission rate must be between 0 and 10000 basis points"},
		{"commission maximum below minimum", func(s *Schedule) { s.SellerCommissionMaxMinor = ptr(1) }, "seller commission maximum is below its minimum"},
		{"buyer tax on the seller commission", func(s *Schedule) {
			s.BuyerTaxes = []Tax{{Code: "vat", Label: "VAT", Base: BaseSellerCommission, RateBps: 1600}}
		}, `buyer tax "vat" has base "seller_commission", want "buyer_fee" or "hammer"`},
		{"seller tax on the buyer fee", func(s *Schedule) {
			s.SellerTaxes = []Tax{{Code: "vat", Label: "VAT", Base: BaseBuyerFee, RateBps: 1600}}
		}, `seller tax "vat" has base "buyer_fee", want "seller_commission" or "hammer"`},
		{"tax without a base", func(s *Schedule) {
			s.BuyerTaxes = []Tax{{Code: "vat", Label: "VAT", RateBps: 1600}}
		}, `buyer tax "vat" has base ""`},
		{"tax rate above 100%", func(s *Schedule) {
			s.BuyerTaxes = []Tax{{Code: "vat", Label: "VAT", Base: BaseBuyerFee, RateBps: 10_001}}
		}, `buyer tax "vat" rate must be between 0 and 10000 basis points`},
		{"tax without a code", func(s *Schedule) {
			s.SellerTaxes = []Tax{{Label: "VAT", Base: BaseHammer, RateBps: 100}}
		}, "a seller tax needs a code and a label"},
		{"duplicate tax code", func(s *Schedule) {
			s.BuyerTaxes = []Tax{
				{Code: "vat", Label: "VAT", Base: BaseBuyerFee, RateBps: 1600},
				{Code: "vat", Label: "VAT again", Base: BaseHammer, RateBps: 100},
			}
		}, `buyer tax "vat" is listed twice`},
		{"duplicate fixed fee code", func(s *Schedule) {
			s.SellerFixedFees = append(s.SellerFixedFees, FixedFee{Code: "documentation", Label: "Again", AmountMinor: 1})
		}, `seller fixed fee "documentation" is listed twice`},
		{"negative fixed fee", func(s *Schedule) {
			s.SellerFixedFees = []FixedFee{{Code: "rebate", Label: "Rebate", AmountMinor: -1}}
		}, `seller fixed fee "rebate" has a negative amount`},
		{"fixed fee without a label", func(s *Schedule) {
			s.SellerFixedFees = []FixedFee{{Code: "x", AmountMinor: 1}}
		}, "a seller fixed fee needs a code and a label"},
		{"deposit without an amount", func(s *Schedule) { s.DepositEnabled = true; s.DepositRulesMarkdown = "rules" }, "an enabled deposit needs a positive amount and published rules"},
		{"deposit without rules", func(s *Schedule) { s.DepositEnabled = true; s.DepositMinor = 100 }, "an enabled deposit needs a positive amount and published rules"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := sample()
			tt.mutate(&s)
			err := s.Validate()
			if !errors.Is(err, ErrInvalidSchedule) {
				t.Fatalf("error = %v, want ErrInvalidSchedule", err)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v\nwant it to mention %q", err, tt.want)
			}
			if !strings.Contains(err.Error(), "PK-SAMPLE v1") {
				t.Errorf("error does not name the schedule: %v", err)
			}
		})
	}
}

func TestValidateReportsEveryProblem(t *testing.T) {
	s := sample()
	s.Currency = "XXX"
	s.RoundingUnitMinor = 0
	s.BuyerFeeBps = -5
	err := s.Validate()
	for _, want := range []string{"currency", "rounding unit", "buyer fee rate"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error = %v, want it to mention %q", err, want)
		}
	}
}

func TestSameTaxCodeOnBothSidesIsAllowed(t *testing.T) {
	// Statement lines are unique per party, so each side may have its own "vat".
	s := sample()
	s.BuyerTaxes = []Tax{{Code: "vat", Label: "VAT", Base: BaseBuyerFee, RateBps: 1600}}
	s.SellerTaxes = []Tax{{Code: "vat", Label: "VAT", Base: BaseSellerCommission, RateBps: 1600}}
	if err := s.Validate(); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}
