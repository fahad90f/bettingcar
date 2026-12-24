package money

import (
	"math"
	"math/bits"
)

// BpsScale is the number of basis points in one whole: 10,000 bps = 100%.
const BpsScale = 10_000

// MulBps returns minor × bps ÷ 10,000, rounded half-up to a multiple of roundingUnit.
// The product is carried in 128 bits, so no intermediate value can overflow; an
// error is returned only when the result itself does not fit.
func MulBps(minor Minor, bps int64, roundingUnit Minor) (Minor, error) {
	if minor < 0 || bps < 0 {
		return 0, ErrNegative
	}
	if roundingUnit <= 0 {
		return 0, ErrBadUnit
	}
	if roundingUnit > math.MaxInt64/BpsScale {
		return 0, ErrOverflow
	}
	divisor := uint64(roundingUnit) * BpsScale

	hi, lo := bits.Mul64(uint64(minor), uint64(bps))
	if hi >= divisor {
		return 0, ErrOverflow
	}
	units, remainder := bits.Div64(hi, lo, divisor)
	if units > math.MaxInt64 {
		return 0, ErrOverflow
	}
	// Half-up: round away when the remainder is at least half the divisor. Written
	// as a subtraction so that doubling the remainder cannot overflow.
	if remainder >= divisor-remainder {
		units++
	}
	overflow, result := bits.Mul64(units, uint64(roundingUnit))
	if overflow != 0 || result > math.MaxInt64 {
		return 0, ErrOverflow
	}
	return Minor(result), nil
}

// IsMultipleOf reports whether minor is a whole number of units. It is false when
// unit is not positive.
func IsMultipleOf(minor, unit Minor) bool {
	return unit > 0 && minor%unit == 0
}

// Add returns the sum of the amounts, or ErrOverflow when it does not fit.
func Add(amounts ...Minor) (Minor, error) {
	var sum Minor
	for _, a := range amounts {
		next := sum + a
		if (a > 0 && next < sum) || (a < 0 && next > sum) {
			return 0, ErrOverflow
		}
		sum = next
	}
	return sum, nil
}
