package fees

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/money"
)

// What a tax is charged on.
const (
	BaseHammer           = "hammer"
	BaseBuyerFee         = "buyer_fee"
	BaseSellerCommission = "seller_commission"
)

// maxBps is 100%.
const maxBps = money.BpsScale

// ErrInvalidSchedule wraps every problem found by Schedule.Validate.
var ErrInvalidSchedule = errors.New("fees: invalid fee schedule")

// Tax is a tax charged on a fee or on the hammer price, as stored in the
// buyer_taxes and seller_taxes columns.
type Tax struct {
	Code    string `json:"code"`
	Label   string `json:"label"`
	Base    string `json:"base"`
	RateBps int    `json:"rate_bps"`
}

// FixedFee is a flat charge to the seller, as stored in seller_fixed_fees.
type FixedFee struct {
	Code        string `json:"code"`
	Label       string `json:"label"`
	AmountMinor int64  `json:"amount_minor"`
}

// Schedule is one version of the fee rules: a row of fee_schedules. Rates are in
// basis points (100 = 1%) and amounts in minor units of Currency.
type Schedule struct {
	ID       uuid.UUID
	Code     string
	Version  int
	Label    string
	Currency string

	BuyerFeeBps      int
	BuyerFeeMinMinor int64
	BuyerFeeMaxMinor *int64 // nil means no maximum
	BuyerTaxes       []Tax

	SellerCommissionBps      int
	SellerCommissionMinMinor int64
	SellerCommissionMaxMinor *int64 // nil means no maximum
	SellerFixedFees          []FixedFee
	SellerTaxes              []Tax

	// RoundingUnitMinor is the unit every computed charge is rounded to, half-up.
	RoundingUnitMinor  int64
	PaymentWindowHours int

	DepositEnabled       bool
	DepositMinor         int64  // zero unless DepositEnabled
	DepositRulesMarkdown string // empty unless DepositEnabled

	// ExcludedCosts are costs outside the platform total, shown next to it.
	ExcludedCosts []string
	// IsSample marks a schedule that is for demonstration, not a commercial offer.
	IsSample bool
}

// ParseTaxes decodes a buyer_taxes or seller_taxes column. NULL and empty input
// give an empty list.
func ParseTaxes(raw []byte) ([]Tax, error) {
	return parseList[Tax](raw, "taxes")
}

// ParseFixedFees decodes the seller_fixed_fees column.
func ParseFixedFees(raw []byte) ([]FixedFee, error) {
	return parseList[FixedFee](raw, "fixed fees")
}

// ParseExcludedCosts decodes the excluded_costs column.
func ParseExcludedCosts(raw []byte) ([]string, error) {
	return parseList[string](raw, "excluded costs")
}

// parseList decodes a JSON array strictly: a misspelt key in stored fee rules must
// fail loudly instead of silently becoming a zero rate.
func parseList[T any](raw []byte, what string) ([]T, error) {
	items := []T{}
	if len(bytes.TrimSpace(raw)) == 0 {
		return items, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&items); err != nil {
		return nil, fmt.Errorf("fees: decoding %s: %w", what, err)
	}
	if items == nil { // JSON null
		items = []T{}
	}
	return items, nil
}

// Validate reports every way the schedule breaks the rules the calculator relies
// on. The error wraps ErrInvalidSchedule.
func (s Schedule) Validate() error {
	var problems []error
	add := func(format string, args ...any) {
		problems = append(problems, fmt.Errorf(format, args...))
	}

	if !money.Known(s.Currency) {
		add("currency %q is not registered", s.Currency)
	}
	if s.RoundingUnitMinor <= 0 {
		add("rounding unit must be positive, got %d", s.RoundingUnitMinor)
	}
	if s.PaymentWindowHours <= 0 {
		add("payment window must be positive, got %d hours", s.PaymentWindowHours)
	}
	checkRate(add, "buyer fee", s.BuyerFeeBps, s.BuyerFeeMinMinor, s.BuyerFeeMaxMinor)
	checkRate(add, "seller commission", s.SellerCommissionBps, s.SellerCommissionMinMinor, s.SellerCommissionMaxMinor)
	checkTaxes(add, "buyer", s.BuyerTaxes, BaseBuyerFee)
	checkTaxes(add, "seller", s.SellerTaxes, BaseSellerCommission)

	seen := make(map[string]bool)
	for _, fee := range s.SellerFixedFees {
		switch {
		case fee.Code == "" || fee.Label == "":
			add("a seller fixed fee needs a code and a label")
		case seen[fee.Code]:
			add("seller fixed fee %q is listed twice", fee.Code)
		case fee.AmountMinor < 0:
			add("seller fixed fee %q has a negative amount", fee.Code)
		}
		seen[fee.Code] = true
	}
	if s.DepositEnabled && (s.DepositMinor <= 0 || s.DepositRulesMarkdown == "") {
		add("an enabled deposit needs a positive amount and published rules")
	}
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("%w %s v%d: %w", ErrInvalidSchedule, s.Code, s.Version, errors.Join(problems...))
}

func checkRate(add func(string, ...any), what string, bps int, minimum int64, maximum *int64) {
	if bps < 0 || bps > maxBps {
		add("%s rate must be between 0 and %d basis points, got %d", what, maxBps, bps)
	}
	if minimum < 0 {
		add("%s minimum must not be negative", what)
	}
	if maximum != nil && *maximum < minimum {
		add("%s maximum is below its minimum", what)
	}
}

// checkTaxes validates one side's taxes. feeBase is the fee that side's taxes may
// be charged on, besides the hammer price.
func checkTaxes(add func(string, ...any), side string, taxes []Tax, feeBase string) {
	seen := make(map[string]bool)
	for _, tax := range taxes {
		switch {
		case tax.Code == "" || tax.Label == "":
			add("a %s tax needs a code and a label", side)
		case seen[tax.Code]:
			add("%s tax %q is listed twice", side, tax.Code)
		case tax.Base != BaseHammer && tax.Base != feeBase:
			add("%s tax %q has base %q, want %q or %q", side, tax.Code, tax.Base, feeBase, BaseHammer)
		case tax.RateBps < 0 || tax.RateBps > maxBps:
			add("%s tax %q rate must be between 0 and %d basis points, got %d", side, tax.Code, maxBps, tax.RateBps)
		}
		seen[tax.Code] = true
	}
}
