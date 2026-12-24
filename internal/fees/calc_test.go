package fees

import (
	"encoding/json"
	"errors"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/fahad90f/bettingcar/internal/platform/money"
)

func ptr(v int64) *int64 { return &v }

// rupees converts whole PKR to minor units, to keep the tables readable.
func rupees(n int64) int64 { return n * 100 }

// sample is the fee schedule configured in config/market.json: 1% buyer fee, 2%
// seller commission between PKR 20,000 and PKR 250,000, a PKR 3,000 documentation
// fee, no taxes, amounts rounded to whole rupees.
func sample() Schedule {
	return Schedule{
		Code: "PK-SAMPLE", Version: 1, Label: "Sample fee schedule (demo)", Currency: "PKR",
		BuyerFeeBps:              100,
		SellerCommissionBps:      200,
		SellerCommissionMinMinor: rupees(20_000),
		SellerCommissionMaxMinor: ptr(rupees(250_000)),
		SellerFixedFees: []FixedFee{
			{Code: "documentation", Label: "Documentation and handover fee", AmountMinor: rupees(3_000)},
		},
		RoundingUnitMinor:  100,
		PaymentWindowHours: 72,
		ExcludedCosts:      []string{"Transfer fee, token tax and registration charges", "Transport"},
		IsSample:           true,
	}
}

// TestAcceptanceExample is the example from the product brief: a winning bid of
// PKR 8,475,000 with a 1% buyer fee and no taxes costs the buyer a fee of
// PKR 84,750 and PKR 8,559,750 in total.
func TestAcceptanceExample(t *testing.T) {
	got, err := Buyer(sample(), 847_500_000)
	if err != nil {
		t.Fatal(err)
	}
	if got.HammerMinor != 847_500_000 || got.FeeMinor != 8_475_000 || got.TaxMinor != 0 || got.TotalMinor != 855_975_000 {
		t.Errorf("breakdown = %+v", got)
	}
	shown := []string{
		money.Display(got.HammerMinor, "PKR"), money.Display(got.FeeMinor, "PKR"), money.Display(got.TotalMinor, "PKR"),
	}
	if want := []string{"PKR 8,475,000", "PKR 84,750", "PKR 8,559,750"}; !slices.Equal(shown, want) {
		t.Errorf("as shown to the buyer: %v, want %v", shown, want)
	}
	wantLines := []Line{
		{Code: "hammer", Label: "Winning bid", Detail: "", Direction: "add", AmountMinor: 847_500_000},
		{Code: "buyer_fee", Label: "Buyer fee", Detail: "1% of the winning bid", Direction: "add", AmountMinor: 8_475_000},
	}
	if !slices.Equal(got.Lines, wantLines) {
		t.Errorf("lines = %+v\nwant    %+v", got.Lines, wantLines)
	}
	if !slices.Equal(got.ExcludedCosts, sample().ExcludedCosts) {
		t.Errorf("excluded costs = %v", got.ExcludedCosts)
	}
}

func TestAcceptanceExampleSellerSide(t *testing.T) {
	got, err := Seller(sample(), 847_500_000)
	if err != nil {
		t.Fatal(err)
	}
	// 2% of 8,475,000 is 169,500; less the 3,000 documentation fee.
	want := SellerBreakdown{
		HammerMinor:     847_500_000,
		CommissionMinor: rupees(169_500),
		FixedFeesMinor:  rupees(3_000),
		TaxMinor:        0,
		NetMinor:        rupees(8_302_500),
		Lines: []Line{
			{Code: "hammer", Label: "Winning bid", Direction: "add", AmountMinor: 847_500_000},
			{Code: "seller_commission", Label: "Seller commission", Detail: "2% of the winning bid", Direction: "subtract", AmountMinor: rupees(169_500)},
			{Code: "fee:documentation", Label: "Documentation and handover fee", Detail: "Fixed amount", Direction: "subtract", AmountMinor: rupees(3_000)},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("breakdown = %+v\nwant        %+v", got, want)
	}
}

func TestMinimumAndMaximum(t *testing.T) {
	s := sample()
	s.BuyerFeeBps = 100
	s.BuyerFeeMinMinor = rupees(5_000)
	s.BuyerFeeMaxMinor = ptr(rupees(100_000))

	tests := []struct {
		name       string
		hammer     int64
		buyerFee   int64
		buyerNote  string
		commission int64
		sellerNote string
	}{
		{"below both minimums", rupees(300_000), rupees(5_000), "1% of the winning bid, with a minimum of PKR 5,000",
			rupees(20_000), "2% of the winning bid, with a minimum of PKR 20,000"},
		{"buyer fee exactly at its minimum", rupees(500_000), rupees(5_000), "1% of the winning bid",
			rupees(20_000), "2% of the winning bid, with a minimum of PKR 20,000"},
		{"commission exactly at its minimum", rupees(1_000_000), rupees(10_000), "1% of the winning bid",
			rupees(20_000), "2% of the winning bid"},
		{"between the limits", rupees(4_000_000), rupees(40_000), "1% of the winning bid",
			rupees(80_000), "2% of the winning bid"},
		{"buyer fee exactly at its maximum", rupees(10_000_000), rupees(100_000), "1% of the winning bid",
			rupees(200_000), "2% of the winning bid"},
		{"commission exactly at its maximum", rupees(12_500_000), rupees(100_000), "1% of the winning bid, capped at PKR 100,000",
			rupees(250_000), "2% of the winning bid"},
		{"above both maximums", rupees(40_000_000), rupees(100_000), "1% of the winning bid, capped at PKR 100,000",
			rupees(250_000), "2% of the winning bid, capped at PKR 250,000"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			buyer, err := Buyer(s, tt.hammer)
			if err != nil {
				t.Fatal(err)
			}
			if buyer.FeeMinor != tt.buyerFee || buyer.Lines[1].Detail != tt.buyerNote {
				t.Errorf("buyer fee = %d %q, want %d %q", buyer.FeeMinor, buyer.Lines[1].Detail, tt.buyerFee, tt.buyerNote)
			}
			if buyer.TotalMinor != tt.hammer+tt.buyerFee {
				t.Errorf("buyer total = %d", buyer.TotalMinor)
			}
			seller, err := Seller(s, tt.hammer)
			if err != nil {
				t.Fatal(err)
			}
			if seller.CommissionMinor != tt.commission || seller.Lines[1].Detail != tt.sellerNote {
				t.Errorf("commission = %d %q, want %d %q", seller.CommissionMinor, seller.Lines[1].Detail, tt.commission, tt.sellerNote)
			}
			if seller.NetMinor != tt.hammer-tt.commission-rupees(3_000) {
				t.Errorf("net = %d", seller.NetMinor)
			}
		})
	}
}

func TestRoundingAtTheHalf(t *testing.T) {
	// 1.25% with whole-rupee rounding: the fee on PKR 1,000 is 12.50, exactly half.
	s := sample()
	s.BuyerFeeBps = 125
	tests := []struct {
		name   string
		hammer int64
		unit   int64
		want   int64
	}{
		{"just below the half rounds down", 99_960, 100, 1_200},       // 1,249.50 minor
		{"exactly the half rounds up", 100_000, 100, 1_300},           // 1,250.00 minor
		{"just above the half rounds up", 100_040, 100, 1_300},        // 1,250.50 minor
		{"to the paisa: below the half", 39, 1, 0},                    // 0.4875 minor
		{"to the paisa: exactly the half", 40, 1, 1},                  // 0.5 minor
		{"to the paisa: one and a half", 120, 1, 2},                   // 1.5 minor
		{"to ten rupees: exactly the half", 360_000, 1_000, 5_000},    // 4,500 minor
		{"to ten rupees: just below the half", 359_920, 1_000, 4_000}, // 4,499 minor
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s.RoundingUnitMinor = tt.unit
			got, err := Buyer(s, tt.hammer)
			if err != nil {
				t.Fatal(err)
			}
			if got.FeeMinor != tt.want {
				t.Errorf("fee on %d = %d, want %d", tt.hammer, got.FeeMinor, tt.want)
			}
		})
	}
}

func TestFixedFees(t *testing.T) {
	s := sample()
	s.SellerFixedFees = []FixedFee{
		{Code: "documentation", Label: "Documentation and handover fee", AmountMinor: rupees(3_000)},
		{Code: "photography", Label: "Photography", AmountMinor: rupees(7_500)},
		{Code: "waived", Label: "Listing fee (waived)", AmountMinor: 0},
	}
	got, err := Seller(s, rupees(2_000_000))
	if err != nil {
		t.Fatal(err)
	}
	if got.FixedFeesMinor != rupees(10_500) || got.NetMinor != rupees(2_000_000-40_000-10_500) {
		t.Errorf("fixed fees = %d, net = %d", got.FixedFeesMinor, got.NetMinor)
	}
	codes := lineCodes(got.Lines)
	if want := []string{"hammer", "seller_commission", "fee:documentation", "fee:photography", "fee:waived"}; !slices.Equal(codes, want) {
		t.Errorf("line codes = %v, want %v in configured order", codes, want)
	}

	// Fixed fees never apply to the buyer.
	buyer, err := Buyer(s, rupees(2_000_000))
	if err != nil {
		t.Fatal(err)
	}
	if buyer.TotalMinor != rupees(2_020_000) {
		t.Errorf("buyer total = %d", buyer.TotalMinor)
	}
}

func TestTaxBases(t *testing.T) {
	s := sample()
	s.BuyerTaxes = []Tax{
		{Code: "sales_tax", Label: "Sales tax on the buyer fee", Base: BaseBuyerFee, RateBps: 1600},
		{Code: "levy", Label: "Transfer levy", Base: BaseHammer, RateBps: 50},
	}
	s.SellerTaxes = []Tax{
		{Code: "sales_tax", Label: "Sales tax on commission", Base: BaseSellerCommission, RateBps: 1600},
		{Code: "withholding", Label: "Withholding tax", Base: BaseHammer, RateBps: 100},
	}
	hammer := rupees(8_475_000)

	buyer, err := Buyer(s, hammer)
	if err != nil {
		t.Fatal(err)
	}
	// Fee 84,750. Sales tax 16% of the fee = 13,560. Levy 0.5% of the hammer = 42,375.
	wantBuyer := []Line{
		{Code: "hammer", Label: "Winning bid", Direction: "add", AmountMinor: hammer},
		{Code: "buyer_fee", Label: "Buyer fee", Detail: "1% of the winning bid", Direction: "add", AmountMinor: rupees(84_750)},
		{Code: "tax:sales_tax", Label: "Sales tax on the buyer fee", Detail: "16% of the buyer fee", Direction: "add", AmountMinor: rupees(13_560)},
		{Code: "tax:levy", Label: "Transfer levy", Detail: "0.5% of the winning bid", Direction: "add", AmountMinor: rupees(42_375)},
	}
	if !slices.Equal(buyer.Lines, wantBuyer) {
		t.Errorf("buyer lines = %+v\nwant          %+v", buyer.Lines, wantBuyer)
	}
	if buyer.TaxMinor != rupees(55_935) || buyer.TotalMinor != rupees(8_475_000+84_750+55_935) {
		t.Errorf("buyer tax = %d, total = %d", buyer.TaxMinor, buyer.TotalMinor)
	}

	seller, err := Seller(s, hammer)
	if err != nil {
		t.Fatal(err)
	}
	// Commission 169,500. Sales tax 16% of it = 27,120. Withholding 1% of the hammer = 84,750.
	wantSeller := []Line{
		{Code: "hammer", Label: "Winning bid", Direction: "add", AmountMinor: hammer},
		{Code: "seller_commission", Label: "Seller commission", Detail: "2% of the winning bid", Direction: "subtract", AmountMinor: rupees(169_500)},
		{Code: "fee:documentation", Label: "Documentation and handover fee", Detail: "Fixed amount", Direction: "subtract", AmountMinor: rupees(3_000)},
		{Code: "tax:sales_tax", Label: "Sales tax on commission", Detail: "16% of the seller commission", Direction: "subtract", AmountMinor: rupees(27_120)},
		{Code: "tax:withholding", Label: "Withholding tax", Detail: "1% of the winning bid", Direction: "subtract", AmountMinor: rupees(84_750)},
	}
	if !slices.Equal(seller.Lines, wantSeller) {
		t.Errorf("seller lines = %+v\nwant           %+v", seller.Lines, wantSeller)
	}
	if seller.TaxMinor != rupees(111_870) || seller.NetMinor != rupees(8_475_000-169_500-3_000-111_870) {
		t.Errorf("seller tax = %d, net = %d", seller.TaxMinor, seller.NetMinor)
	}
}

func TestTaxOnAClampedFeeUsesTheClampedAmount(t *testing.T) {
	s := sample()
	s.SellerTaxes = []Tax{{Code: "sales_tax", Label: "Sales tax", Base: BaseSellerCommission, RateBps: 1600}}
	// 2% of PKR 300,000 is 6,000; the minimum commission of 20,000 applies.
	got, err := Seller(s, rupees(300_000))
	if err != nil {
		t.Fatal(err)
	}
	if got.CommissionMinor != rupees(20_000) || got.TaxMinor != rupees(3_200) {
		t.Errorf("commission = %d, tax = %d; want the tax charged on the commission actually taken", got.CommissionMinor, got.TaxMinor)
	}
}

func TestZeroRates(t *testing.T) {
	s := sample()
	s.BuyerFeeBps = 0
	s.SellerCommissionBps = 0
	s.SellerCommissionMinMinor = 0
	s.SellerCommissionMaxMinor = nil
	s.SellerFixedFees = nil

	buyer, err := Buyer(s, rupees(1_000_000))
	if err != nil {
		t.Fatal(err)
	}
	if buyer.FeeMinor != 0 || buyer.TotalMinor != rupees(1_000_000) || buyer.Lines[1].Detail != "Not charged" {
		t.Errorf("buyer = %+v", buyer)
	}
	seller, err := Seller(s, rupees(1_000_000))
	if err != nil {
		t.Fatal(err)
	}
	if seller.CommissionMinor != 0 || seller.NetMinor != rupees(1_000_000) || seller.Lines[1].Detail != "Not charged" {
		t.Errorf("seller = %+v", seller)
	}

	// A flat fee is a zero rate with a minimum.
	s.BuyerFeeMinMinor = rupees(15_000)
	buyer, err = Buyer(s, rupees(1_000_000))
	if err != nil {
		t.Fatal(err)
	}
	if buyer.FeeMinor != rupees(15_000) || buyer.Lines[1].Detail != "Fixed amount" {
		t.Errorf("flat buyer fee = %d %q", buyer.FeeMinor, buyer.Lines[1].Detail)
	}
}

func TestHammerMustBePositive(t *testing.T) {
	for _, hammer := range []int64{0, -1, -847_500_000, math.MinInt64} {
		if _, err := Buyer(sample(), hammer); !errors.Is(err, ErrHammerNotPositive) {
			t.Errorf("Buyer(%d): error = %v, want ErrHammerNotPositive", hammer, err)
		}
		if _, err := Seller(sample(), hammer); !errors.Is(err, ErrHammerNotPositive) {
			t.Errorf("Seller(%d): error = %v, want ErrHammerNotPositive", hammer, err)
		}
	}
	// The smallest amount is still a valid price.
	if got, err := Buyer(sample(), 1); err != nil || got.TotalMinor != 1 || got.FeeMinor != 0 {
		t.Errorf("Buyer(1) = %+v, %v", got, err)
	}
}

func TestOverflowIsAnErrorNotAWrongNumber(t *testing.T) {
	huge := sample()
	huge.SellerCommissionMaxMinor = nil
	tests := []struct {
		name   string
		mutate func(*Schedule)
		hammer int64
	}{
		{"buyer total past the largest amount", nil, math.MaxInt64},
		{"buyer total just past the largest amount", nil, math.MaxInt64 - 1_000},
		{"tax on the hammer pushes the total over", func(s *Schedule) {
			s.BuyerFeeBps = 0
			s.BuyerTaxes = []Tax{{Code: "levy", Label: "Levy", Base: BaseHammer, RateBps: 10_000}}
		}, math.MaxInt64/2 + 1_000},
		{"several taxes together", func(s *Schedule) {
			s.BuyerFeeBps = 0
			s.BuyerTaxes = []Tax{
				{Code: "a", Label: "A", Base: BaseHammer, RateBps: 10_000},
				{Code: "b", Label: "B", Base: BaseHammer, RateBps: 10_000},
			}
		}, math.MaxInt64/2 + 1_000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := huge
			if tt.mutate != nil {
				tt.mutate(&s)
			}
			got, err := Buyer(s, tt.hammer)
			if !errors.Is(err, money.ErrOverflow) {
				t.Errorf("Buyer = %+v, %v; want money.ErrOverflow", got, err)
			}
		})
	}

	// Seller side: fixed fees and taxes that cannot be summed.
	s := huge
	s.SellerFixedFees = []FixedFee{
		{Code: "a", Label: "A", AmountMinor: math.MaxInt64},
		{Code: "b", Label: "B", AmountMinor: 1},
	}
	if _, err := Seller(s, rupees(1_000_000)); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("Seller with unsummable fixed fees: %v, want money.ErrOverflow", err)
	}

	// The largest price that still fits is calculated exactly.
	// hammer + 1% must fit; a multiple of 10,000 keeps the fee on a whole rupee.
	limit := int64(math.MaxInt64/101) / 10_000 * 10_000
	got, err := Buyer(huge, limit)
	if err != nil || got.TotalMinor != limit+limit/100 {
		t.Errorf("Buyer near the limit = %+v, %v", got, err)
	}
}

func TestNetCanBeNegativeForATinySale(t *testing.T) {
	// A PKR 10,000 sale against a PKR 20,000 minimum commission: the statement
	// must show the shortfall rather than hide it.
	got, err := Seller(sample(), rupees(10_000))
	if err != nil {
		t.Fatal(err)
	}
	if got.NetMinor != rupees(10_000-20_000-3_000) {
		t.Errorf("net = %d, want -13,000 rupees", got.NetMinor)
	}
	assertSellerAddsUp(t, got)
}

func TestInvalidScheduleIsRefused(t *testing.T) {
	s := sample()
	s.RoundingUnitMinor = 0
	if _, err := Buyer(s, rupees(1_000)); !errors.Is(err, ErrInvalidSchedule) {
		t.Errorf("Buyer: error = %v, want ErrInvalidSchedule", err)
	}
	if _, err := Seller(s, rupees(1_000)); !errors.Is(err, ErrInvalidSchedule) {
		t.Errorf("Seller: error = %v, want ErrInvalidSchedule", err)
	}
}

func TestBreakdownListsAreNeverNull(t *testing.T) {
	s := sample()
	s.ExcludedCosts = nil
	got, err := Buyer(s, rupees(1_000_000))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(got)
	if err != nil || !strings.Contains(string(raw), `"excluded_costs":[]`) {
		t.Errorf("JSON = %s, %v; want an empty list, not null", raw, err)
	}
}

func TestCalculationDoesNotAliasTheSchedule(t *testing.T) {
	s := sample()
	got, err := Buyer(s, rupees(1_000_000))
	if err != nil {
		t.Fatal(err)
	}
	got.ExcludedCosts[0] = "changed"
	if s.ExcludedCosts[0] == "changed" {
		t.Error("the breakdown shares its excluded costs with the schedule")
	}
}

func TestBreakdownJSON(t *testing.T) {
	// The breakdown is stored with each bid quote; its JSON form must stay stable.
	got, err := Buyer(sample(), 847_500_000)
	if err != nil {
		t.Fatal(err)
	}
	got.ExcludedCosts = []string{"Transport"}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"hammer_minor":847500000,"fee_minor":8475000,"tax_minor":0,"total_minor":855975000,` +
		`"lines":[{"code":"hammer","label":"Winning bid","detail":"","direction":"add","amount_minor":847500000},` +
		`{"code":"buyer_fee","label":"Buyer fee","detail":"1% of the winning bid","direction":"add","amount_minor":8475000}],` +
		`"excluded_costs":["Transport"]}`
	if string(raw) != want {
		t.Errorf("JSON = %s\nwant   %s", raw, want)
	}
	var back BuyerBreakdown
	if err := json.Unmarshal(raw, &back); err != nil || !reflect.DeepEqual(back, got) {
		t.Errorf("round trip = %+v, %v", back, err)
	}
}

func TestFormatRate(t *testing.T) {
	tests := map[int]string{
		0: "0%", 1: "0.01%", 5: "0.05%", 10: "0.1%", 50: "0.5%", 100: "1%", 125: "1.25%",
		150: "1.5%", 250: "2.5%", 1000: "10%", 1050: "10.5%", 1600: "16%", 1705: "17.05%", 10000: "100%",
	}
	for bps, want := range tests {
		if got := formatRate(bps); got != want {
			t.Errorf("formatRate(%d) = %q, want %q", bps, got, want)
		}
	}
}

// TestTotalsAlwaysEqualTheSumOfLines checks, over many random schedules and prices,
// the properties every statement relies on.
func TestTotalsAlwaysEqualTheSumOfLines(t *testing.T) {
	rng := rand.New(rand.NewPCG(8475000, 24))
	for i := range 20_000 {
		s := randomSchedule(rng)
		hammer := 1 + rng.Int64N(rupees(500_000_000))
		if rng.IntN(20) == 0 {
			hammer = 1 + rng.Int64N(10_000) // tiny prices exercise the minimums
		}

		buyer, err := Buyer(s, hammer)
		if err != nil {
			t.Fatalf("case %d: Buyer(%+v, %d): %v", i, s, hammer, err)
		}
		assertBuyerAddsUp(t, buyer)
		if buyer.HammerMinor != hammer || buyer.FeeMinor < s.BuyerFeeMinMinor ||
			(s.BuyerFeeMaxMinor != nil && buyer.FeeMinor > *s.BuyerFeeMaxMinor) {
			t.Fatalf("case %d: buyer fee %d outside [%d, %v]", i, buyer.FeeMinor, s.BuyerFeeMinMinor, s.BuyerFeeMaxMinor)
		}

		seller, err := Seller(s, hammer)
		if err != nil {
			t.Fatalf("case %d: Seller(%+v, %d): %v", i, s, hammer, err)
		}
		assertSellerAddsUp(t, seller)
		if seller.CommissionMinor < s.SellerCommissionMinMinor ||
			(s.SellerCommissionMaxMinor != nil && seller.CommissionMinor > *s.SellerCommissionMaxMinor) {
			t.Fatalf("case %d: commission %d outside its limits", i, seller.CommissionMinor)
		}

		// The same inputs must give the same statement: a quote is recomputed when
		// the bid is placed and compared with what the buyer confirmed.
		again, _ := Buyer(s, hammer)
		if !reflect.DeepEqual(buyer, again) {
			t.Fatalf("case %d: Buyer is not deterministic", i)
		}
		if t.Failed() {
			t.Fatalf("case %d failed: schedule %+v, hammer %d", i, s, hammer)
		}
	}
}

func assertBuyerAddsUp(t *testing.T, b BuyerBreakdown) {
	t.Helper()
	if sum := sumLines(t, b.Lines); sum != b.TotalMinor {
		t.Errorf("buyer lines sum to %d, total is %d", sum, b.TotalMinor)
	}
	if b.TotalMinor != b.HammerMinor+b.FeeMinor+b.TaxMinor {
		t.Errorf("buyer total %d != hammer %d + fee %d + tax %d", b.TotalMinor, b.HammerMinor, b.FeeMinor, b.TaxMinor)
	}
	if got := sumWithPrefix(b.Lines, TaxCodePrefix); got != b.TaxMinor {
		t.Errorf("buyer tax lines sum to %d, TaxMinor is %d", got, b.TaxMinor)
	}
	if b.Lines[0].Code != CodeHammer || b.Lines[1].Code != CodeBuyerFee || b.Lines[1].AmountMinor != b.FeeMinor {
		t.Errorf("buyer statement does not start with the hammer price and the fee: %+v", b.Lines)
	}
}

func assertSellerAddsUp(t *testing.T, s SellerBreakdown) {
	t.Helper()
	if sum := sumLines(t, s.Lines); sum != s.NetMinor {
		t.Errorf("seller lines sum to %d, net is %d", sum, s.NetMinor)
	}
	if s.NetMinor != s.HammerMinor-s.CommissionMinor-s.FixedFeesMinor-s.TaxMinor {
		t.Errorf("seller net %d does not follow from its parts", s.NetMinor)
	}
	if got := sumWithPrefix(s.Lines, FeeCodePrefix); got != s.FixedFeesMinor {
		t.Errorf("fixed fee lines sum to %d, FixedFeesMinor is %d", got, s.FixedFeesMinor)
	}
	if got := sumWithPrefix(s.Lines, TaxCodePrefix); got != s.TaxMinor {
		t.Errorf("seller tax lines sum to %d, TaxMinor is %d", got, s.TaxMinor)
	}
}

// sumLines adds and subtracts the lines and checks what every line must satisfy.
func sumLines(t *testing.T, lines []Line) int64 {
	t.Helper()
	var sum int64
	seen := make(map[string]bool)
	for _, line := range lines {
		if line.AmountMinor < 0 {
			t.Errorf("line %s has a negative amount", line.Code)
		}
		if seen[line.Code] {
			t.Errorf("line code %s appears twice; statement lines are unique per code", line.Code)
		}
		seen[line.Code] = true
		if line.Label == "" {
			t.Errorf("line %s has no label", line.Code)
		}
		switch line.Direction {
		case DirectionAdd:
			sum += line.AmountMinor
		case DirectionSubtract:
			sum -= line.AmountMinor
		default:
			t.Errorf("line %s has direction %q", line.Code, line.Direction)
		}
	}
	return sum
}

func sumWithPrefix(lines []Line, prefix string) int64 {
	var sum int64
	for _, line := range lines {
		if strings.HasPrefix(line.Code, prefix) {
			sum += line.AmountMinor
		}
	}
	return sum
}

func lineCodes(lines []Line) []string {
	codes := make([]string, len(lines))
	for i, line := range lines {
		codes[i] = line.Code
	}
	return codes
}

// randomSchedule returns a valid schedule with arbitrary rules.
func randomSchedule(rng *rand.Rand) Schedule {
	units := []int64{1, 5, 100, 500, 1_000, 10_000}
	s := Schedule{
		Code: "RANDOM", Version: 1, Label: "Random", Currency: "PKR",
		BuyerFeeBps:              rng.IntN(1_001),
		BuyerFeeMinMinor:         rng.Int64N(rupees(50_000)),
		SellerCommissionBps:      rng.IntN(1_501),
		SellerCommissionMinMinor: rng.Int64N(rupees(50_000)),
		RoundingUnitMinor:        units[rng.IntN(len(units))],
		PaymentWindowHours:       72,
	}
	if rng.IntN(2) == 0 {
		s.BuyerFeeMaxMinor = ptr(s.BuyerFeeMinMinor + rng.Int64N(rupees(500_000)))
	}
	if rng.IntN(2) == 0 {
		s.SellerCommissionMaxMinor = ptr(s.SellerCommissionMinMinor + rng.Int64N(rupees(500_000)))
	}
	for i := range rng.IntN(3) {
		base := []string{BaseBuyerFee, BaseHammer}[rng.IntN(2)]
		s.BuyerTaxes = append(s.BuyerTaxes, Tax{Code: string(rune('a' + i)), Label: "Buyer tax", Base: base, RateBps: rng.IntN(2_001)})
	}
	for i := range rng.IntN(3) {
		base := []string{BaseSellerCommission, BaseHammer}[rng.IntN(2)]
		s.SellerTaxes = append(s.SellerTaxes, Tax{Code: string(rune('a' + i)), Label: "Seller tax", Base: base, RateBps: rng.IntN(2_001)})
	}
	for i := range rng.IntN(4) {
		s.SellerFixedFees = append(s.SellerFixedFees, FixedFee{Code: string(rune('a' + i)), Label: "Fixed fee", AmountMinor: rng.Int64N(rupees(25_000))})
	}
	return s
}
