package lotview

import (
	"fmt"
	"strconv"

	"github.com/fahad90f/bettingcar/internal/fees"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/money"
)

// roundingHalfUp is the only rounding mode a fee schedule has.
const roundingHalfUp = "half_up"

// FeeSummary describes the buyer's side of a fee schedule as the contract's
// FeeScheduleSummary. It states the rules and computes no amount: what a buyer
// would pay for a given price is internal/fees' answer, never the reader's own
// arithmetic on these numbers.
//
// It returns the schedule's own validation error for a schedule the calculator
// would refuse, such as one in a currency that is not registered.
func FeeSummary(s fees.Schedule) (FeeScheduleSummary, error) {
	if err := s.Validate(); err != nil {
		return FeeScheduleSummary{}, err
	}
	summary := FeeScheduleSummary{
		Code:                s.Code,
		Version:             s.Version,
		Label:               s.Label,
		IsSample:            s.IsSample,
		Currency:            s.Currency,
		BuyerFeeRateBps:     s.BuyerFeeBps,
		BuyerFeeDescription: describeFee("buyer fee", s.BuyerFeeBps, s.BuyerFeeMinMinor, s.BuyerFeeMaxMinor, s.Currency),
		Taxes:               make([]FeeTaxRule, 0, len(s.BuyerTaxes)),
		Rounding:            FeeRounding{Mode: roundingHalfUp, Unit: money.FromMinor(s.RoundingUnitMinor, s.Currency)},
		PaymentWindowHours:  s.PaymentWindowHours,
		ExcludedCosts:       append([]string{}, s.ExcludedCosts...),
		Deposit:             FeeDeposit{Enabled: s.DepositEnabled},
	}
	for _, tax := range s.BuyerTaxes {
		summary.Taxes = append(summary.Taxes, FeeTaxRule{
			Code:        tax.Code,
			Label:       tax.Label,
			Base:        tax.Base,
			RateBps:     tax.RateBps,
			Description: percent(tax.RateBps) + " of " + taxBase(tax.Base),
		})
	}
	if s.DepositEnabled {
		amount := money.FromMinor(s.DepositMinor, s.Currency)
		rules := s.DepositRulesMarkdown
		summary.Deposit.Amount, summary.Deposit.RulesMarkdown = &amount, &rules
	}
	return summary, nil
}

// TermsRef identifies a version of a legal document without its text.
func TermsRef(t market.Terms) TermsDocumentRef {
	return TermsDocumentRef{
		Kind:             t.Kind,
		Version:          t.Version,
		Title:            t.Title,
		NeedsLegalReview: t.NeedsLegalReview,
	}
}

// describeFee puts a percentage charge with its limits into words:
// "2% of the winning bid, minimum PKR 20,000, maximum PKR 250,000". A schedule
// without a rate charges its minimum as a fixed amount, or nothing.
func describeFee(what string, bps int, minMinor int64, maxMinor *int64, currency string) string {
	if bps == 0 {
		if minMinor > 0 {
			return fmt.Sprintf("A fixed %s of %s", what, money.Display(minMinor, currency))
		}
		return fmt.Sprintf("No %s", what)
	}
	description := percent(bps) + " of the winning bid"
	if minMinor > 0 {
		description += ", minimum " + money.Display(minMinor, currency)
	}
	if maxMinor != nil {
		description += ", maximum " + money.Display(*maxMinor, currency)
	}
	return description
}

// taxBase names what a tax is charged on.
func taxBase(base string) string {
	switch base {
	case fees.BaseHammer:
		return "the winning bid"
	case fees.BaseSellerCommission:
		return "the seller commission"
	default:
		return "the buyer fee"
	}
}

// percent renders basis points as a percentage without trailing zeros: 100 is
// "1%", 250 is "2.5%", 125 is "1.25%". It matches the wording of the itemised
// lines internal/fees produces, so a schedule and a quote read the same.
func percent(bps int) string {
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
