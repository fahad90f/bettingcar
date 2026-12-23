package fees

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/fahad90f/bettingcar/internal/platform/money"
)

// Line directions.
const (
	DirectionAdd      = "add"
	DirectionSubtract = "subtract"
)

// Line codes. Tax and fixed fee lines append the configured code to their prefix.
const (
	CodeHammer           = "hammer"
	CodeBuyerFee         = "buyer_fee"
	CodeSellerCommission = "seller_commission"
	TaxCodePrefix        = "tax:"
	FeeCodePrefix        = "fee:"
)

// ErrHammerNotPositive is returned when the price to calculate on is zero or less.
var ErrHammerNotPositive = errors.New("fees: the winning bid must be greater than zero")

// Line is one row of an itemised statement. AmountMinor is never negative;
// Direction says whether it is added to or taken from the running total.
type Line struct {
	Code        string `json:"code"`
	Label       string `json:"label"`
	Detail      string `json:"detail"`
	Direction   string `json:"direction"`
	AmountMinor int64  `json:"amount_minor"`
}

// BuyerBreakdown is what the buyer pays for a hammer price:
// TotalMinor = HammerMinor + FeeMinor + TaxMinor.
type BuyerBreakdown struct {
	HammerMinor int64  `json:"hammer_minor"`
	FeeMinor    int64  `json:"fee_minor"`
	TaxMinor    int64  `json:"tax_minor"`
	TotalMinor  int64  `json:"total_minor"`
	Lines       []Line `json:"lines"`
	// ExcludedCosts are not part of TotalMinor and not collected by the platform.
	ExcludedCosts []string `json:"excluded_costs"`
}

// SellerBreakdown is what the seller receives for a hammer price:
// NetMinor = HammerMinor - CommissionMinor - FixedFeesMinor - TaxMinor. NetMinor is
// negative when the deductions exceed the hammer price.
type SellerBreakdown struct {
	HammerMinor     int64  `json:"hammer_minor"`
	CommissionMinor int64  `json:"commission_minor"`
	FixedFeesMinor  int64  `json:"fixed_fees_minor"`
	TaxMinor        int64  `json:"tax_minor"`
	NetMinor        int64  `json:"net_minor"`
	Lines           []Line `json:"lines"`
}

// Buyer returns the itemised cost of winning at hammerMinor under schedule s.
func Buyer(s Schedule, hammerMinor int64) (BuyerBreakdown, error) {
	if err := check(s, hammerMinor); err != nil {
		return BuyerBreakdown{}, err
	}
	fee, detail, err := percentageFee(s, hammerMinor, s.BuyerFeeBps, s.BuyerFeeMinMinor, s.BuyerFeeMaxMinor)
	if err != nil {
		return BuyerBreakdown{}, err
	}
	lines := []Line{
		{Code: CodeHammer, Label: "Winning bid", Direction: DirectionAdd, AmountMinor: hammerMinor},
		{Code: CodeBuyerFee, Label: "Buyer fee", Detail: detail, Direction: DirectionAdd, AmountMinor: fee},
	}
	taxLines, tax, err := taxes(s, s.BuyerTaxes, hammerMinor, fee, DirectionAdd)
	if err != nil {
		return BuyerBreakdown{}, err
	}
	total, err := money.Add(hammerMinor, fee, tax)
	if err != nil {
		return BuyerBreakdown{}, fmt.Errorf("fees: buyer total: %w", err)
	}
	return BuyerBreakdown{
		HammerMinor: hammerMinor,
		FeeMinor:    fee,
		TaxMinor:    tax,
		TotalMinor:  total,
		Lines:       append(lines, taxLines...),
		// A copy that is never nil, so that it is stored and served as [] when empty.
		ExcludedCosts: append([]string{}, s.ExcludedCosts...),
	}, nil
}

// Seller returns the itemised proceeds of selling at hammerMinor under schedule s.
func Seller(s Schedule, hammerMinor int64) (SellerBreakdown, error) {
	if err := check(s, hammerMinor); err != nil {
		return SellerBreakdown{}, err
	}
	commission, detail, err := percentageFee(s, hammerMinor, s.SellerCommissionBps, s.SellerCommissionMinMinor, s.SellerCommissionMaxMinor)
	if err != nil {
		return SellerBreakdown{}, err
	}
	lines := []Line{
		{Code: CodeHammer, Label: "Winning bid", Direction: DirectionAdd, AmountMinor: hammerMinor},
		{Code: CodeSellerCommission, Label: "Seller commission", Detail: detail, Direction: DirectionSubtract, AmountMinor: commission},
	}
	fixed := int64(0)
	for _, fee := range s.SellerFixedFees {
		lines = append(lines, Line{
			Code: FeeCodePrefix + fee.Code, Label: fee.Label, Detail: "Fixed amount",
			Direction: DirectionSubtract, AmountMinor: fee.AmountMinor,
		})
		if fixed, err = money.Add(fixed, fee.AmountMinor); err != nil {
			return SellerBreakdown{}, fmt.Errorf("fees: seller fixed fees: %w", err)
		}
	}
	taxLines, tax, err := taxes(s, s.SellerTaxes, hammerMinor, commission, DirectionSubtract)
	if err != nil {
		return SellerBreakdown{}, err
	}
	deductions, err := money.Add(commission, fixed, tax)
	if err != nil {
		return SellerBreakdown{}, fmt.Errorf("fees: seller deductions: %w", err)
	}
	return SellerBreakdown{
		HammerMinor:     hammerMinor,
		CommissionMinor: commission,
		FixedFeesMinor:  fixed,
		TaxMinor:        tax,
		// Both operands are zero or more, so the difference cannot overflow.
		NetMinor: hammerMinor - deductions,
		Lines:    append(lines, taxLines...),
	}, nil
}

func check(s Schedule, hammerMinor int64) error {
	if err := s.Validate(); err != nil {
		return err
	}
	if hammerMinor <= 0 {
		return ErrHammerNotPositive
	}
	return nil
}

// percentageFee applies a rate to the hammer price, rounds it and keeps it within
// the minimum and maximum. The detail says which of those rules set the amount.
func percentageFee(s Schedule, hammerMinor int64, bps int, minimum int64, maximum *int64) (fee int64, detail string, err error) {
	fee, err = money.MulBps(hammerMinor, int64(bps), s.RoundingUnitMinor)
	if err != nil {
		return 0, "", fmt.Errorf("fees: %w", err)
	}
	rate := formatRate(bps) + " of the winning bid"
	switch {
	case fee < minimum:
		fee = minimum
		detail = rate + ", with a minimum of " + money.Display(minimum, s.Currency)
		if bps == 0 {
			detail = "Fixed amount"
		}
	case maximum != nil && fee > *maximum:
		fee = *maximum
		detail = rate + ", capped at " + money.Display(*maximum, s.Currency)
	case bps == 0:
		detail = "Not charged"
	default:
		detail = rate
	}
	return fee, detail, nil
}

// taxes computes one side's taxes. feeMinor is that side's fee, the base for taxes
// that are not charged on the hammer price.
func taxes(s Schedule, list []Tax, hammerMinor, feeMinor int64, direction string) (lines []Line, total int64, err error) {
	for _, tax := range list {
		base, of := feeMinor, "the buyer fee"
		switch tax.Base {
		case BaseHammer:
			base, of = hammerMinor, "the winning bid"
		case BaseSellerCommission:
			of = "the seller commission"
		}
		amount, err := money.MulBps(base, int64(tax.RateBps), s.RoundingUnitMinor)
		if err != nil {
			return nil, 0, fmt.Errorf("fees: tax %q: %w", tax.Code, err)
		}
		if total, err = money.Add(total, amount); err != nil {
			return nil, 0, fmt.Errorf("fees: taxes: %w", err)
		}
		lines = append(lines, Line{
			Code: TaxCodePrefix + tax.Code, Label: tax.Label, Detail: formatRate(tax.RateBps) + " of " + of,
			Direction: direction, AmountMinor: amount,
		})
	}
	return lines, total, nil
}

// formatRate renders basis points as a percentage without trailing zeros:
// 100 is "1%", 250 is "2.5%", 125 is "1.25%".
func formatRate(bps int) string {
	whole, hundredths := bps/100, bps%100
	switch {
	case hundredths == 0:
		return strconv.Itoa(whole) + "%"
	case hundredths%10 == 0:
		return fmt.Sprintf("%d.%d%%", whole, hundredths/10)
	default:
		return fmt.Sprintf("%d.%02d%%", whole, hundredths)
	}
}
