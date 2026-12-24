package money

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Minor is an amount in the minor units of its currency.
type Minor = int64

var (
	ErrUnknownCurrency = errors.New("money: unknown currency")
	// ErrInvalidAmount means the text is not digits with an optional fraction.
	ErrInvalidAmount = errors.New("money: amount is not a plain decimal number")
	// ErrTooPrecise means the fraction has more digits than the currency has minor digits.
	ErrTooPrecise = errors.New("money: amount has too many decimal places")
	ErrOverflow   = errors.New("money: amount is out of range")
	// ErrNegative is returned by arithmetic that is only defined for amounts and rates of zero or more.
	ErrNegative = errors.New("money: amount and rate must not be negative")
	ErrBadUnit  = errors.New("money: rounding unit must be positive")
)

// minorDigits is the currency registry: ISO 4217 code to number of minor digits.
// Opening a market in another currency starts with adding its code here.
var minorDigits = map[string]int{
	"PKR": 2,
	"AED": 2,
	"EUR": 2,
	"GBP": 2,
	"INR": 2,
	"SAR": 2,
	"USD": 2,
	"JPY": 0,
	"BHD": 3,
	"KWD": 3,
	"OMR": 3,
}

// Digits returns the number of minor digits of a registered currency.
func Digits(currency string) (int, bool) {
	d, ok := minorDigits[currency]
	return d, ok
}

// Known reports whether currency is registered.
func Known(currency string) bool {
	_, ok := minorDigits[currency]
	return ok
}

// Parse converts a decimal string in major units to minor units. The string must be
// ASCII digits, optionally followed by a point and at most the currency's minor
// digits. Signs, exponents, spaces and separators are rejected.
func Parse(s, currency string) (Minor, error) {
	digits, ok := Digits(currency)
	if !ok {
		return 0, fmt.Errorf("%w %q", ErrUnknownCurrency, currency)
	}
	whole, frac, hasPoint := strings.Cut(s, ".")
	if whole == "" || !isDigits(whole) || (hasPoint && (frac == "" || !isDigits(frac))) {
		return 0, ErrInvalidAmount
	}
	if len(frac) > digits {
		return 0, ErrTooPrecise
	}
	frac += strings.Repeat("0", digits-len(frac))

	var minor Minor
	for _, c := range []byte(whole + frac) {
		d := Minor(c - '0')
		if minor > (math.MaxInt64-d)/10 {
			return 0, ErrOverflow
		}
		minor = minor*10 + d
	}
	return minor, nil
}

// Format returns the canonical API string: major units with exactly the currency's
// minor digits and no grouping, for example "8475000.00".
func Format(minor Minor, currency string) string {
	digits := mustDigits(currency)
	negative, magnitude := split(minor)
	s := strconv.FormatUint(magnitude, 10)
	if digits > 0 {
		if len(s) <= digits {
			s = strings.Repeat("0", digits-len(s)+1) + s
		}
		s = s[:len(s)-digits] + "." + s[len(s)-digits:]
	}
	if negative {
		return "-" + s
	}
	return s
}

// Display returns the form shown to people: the currency code, a space, the integer
// part grouped in thousands, and the fraction only when it is not zero. For example
// "PKR 8,475,000" and "PKR 8,475,000.50". A negative amount is "-PKR 1,000".
func Display(minor Minor, currency string) string {
	digits := mustDigits(currency)
	negative, magnitude := split(minor)
	scale := pow10(digits)

	var b strings.Builder
	if negative {
		b.WriteByte('-')
	}
	b.WriteString(currency)
	b.WriteByte(' ')
	b.WriteString(group(strconv.FormatUint(magnitude/scale, 10)))
	if frac := magnitude % scale; frac != 0 {
		fmt.Fprintf(&b, ".%0*d", digits, frac)
	}
	return b.String()
}

// Amount is money as it appears in API requests and responses.
type Amount struct {
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
}

// FromMinor builds the API representation of an amount.
func FromMinor(minor Minor, currency string) Amount {
	return Amount{Amount: Format(minor, currency), Currency: currency}
}

// FromMinorPtr is FromMinor for optional amounts; nil stays nil.
func FromMinorPtr(minor *Minor, currency string) *Amount {
	if minor == nil {
		return nil
	}
	a := FromMinor(*minor, currency)
	return &a
}

// Minor parses the amount back into minor units.
func (a Amount) Minor() (Minor, error) {
	return Parse(a.Amount, a.Currency)
}

func mustDigits(currency string) int {
	digits, ok := Digits(currency)
	if !ok {
		panic(fmt.Sprintf("money: currency %q is not registered", currency))
	}
	return digits
}

// split returns the sign and magnitude of v. The magnitude is unsigned so that the
// most negative int64 has one.
func split(v Minor) (negative bool, magnitude uint64) {
	if v < 0 {
		return true, -uint64(v)
	}
	return false, uint64(v)
}

func isDigits(s string) bool {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func pow10(n int) uint64 {
	p := uint64(1)
	for range n {
		p *= 10
	}
	return p
}

// group inserts a comma between every three digits, counted from the right.
func group(digits string) string {
	if len(digits) <= 3 {
		return digits
	}
	var b strings.Builder
	head := len(digits) % 3
	if head == 0 {
		head = 3
	}
	b.WriteString(digits[:head])
	for i := head; i < len(digits); i += 3 {
		b.WriteByte(',')
		b.WriteString(digits[i : i+3])
	}
	return b.String()
}
