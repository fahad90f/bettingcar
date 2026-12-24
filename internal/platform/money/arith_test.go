package money

import (
	"errors"
	"math"
	"math/big"
	"math/rand/v2"
	"testing"
)

func TestMulBps(t *testing.T) {
	tests := []struct {
		name    string
		minor   Minor
		bps     int64
		unit    Minor
		want    Minor
		wantErr error
	}{
		{"acceptance example: 1% of PKR 8,475,000", 847500000, 100, 100, 8475000, nil},
		{"2% of PKR 8,475,000", 847500000, 200, 100, 16950000, nil},
		{"zero amount", 0, 100, 100, 0, nil},
		{"zero rate", 847500000, 0, 100, 0, nil},
		{"whole amount", 12345, BpsScale, 1, 12345, nil},

		// 1% of 149 minor is 1.49, of 150 is 1.50, of 151 is 1.51.
		{"just below the half rounds down", 149, 100, 1, 1, nil},
		{"exactly the half rounds up", 150, 100, 1, 2, nil},
		{"just above the half rounds up", 151, 100, 1, 2, nil},
		{"half of the smallest unit rounds up", 50, 100, 1, 1, nil},
		{"below half of the smallest unit rounds to zero", 49, 100, 1, 0, nil},

		// 1% of 1,234,949 / 1,234,950 minor against a unit of 100 minor (one rupee).
		{"unit 100: below the half", 1234949, 100, 100, 12300, nil},
		{"unit 100: exactly the half", 1235000, 100, 100, 12400, nil},
		{"unit 100: above the half", 1235001, 100, 100, 12400, nil},

		// With a unit of 7, 2453.5 is exactly 350.5 units.
		{"odd unit: below the half", 245349, 100, 7, 2450, nil},
		{"odd unit: exactly the half", 245350, 100, 7, 2457, nil},

		{"rate above 100%", 1000, 25000, 1, 2500, nil},
		{"largest amount at 100%", math.MaxInt64, BpsScale, 1, math.MaxInt64, nil},
		{"largest amount at 1%", math.MaxInt64, 100, 1, 92233720368547758, nil},

		{"result too large", math.MaxInt64, 2 * BpsScale, 1, 0, ErrOverflow},
		{"rounding up past the largest amount", math.MaxInt64, BpsScale, 1000, 0, ErrOverflow},
		{"product far too large", math.MaxInt64, math.MaxInt64, 1, 0, ErrOverflow},
		{"unit too large to scale", 100, 100, math.MaxInt64, 0, ErrOverflow},
		{"negative amount", -1, 100, 1, 0, ErrNegative},
		{"negative rate", 1, -100, 1, 0, ErrNegative},
		{"zero unit", 100, 100, 0, 0, ErrBadUnit},
		{"negative unit", 100, 100, -100, 0, ErrBadUnit},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := MulBps(tt.minor, tt.bps, tt.unit)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("MulBps(%d, %d, %d) error = %v, want %v", tt.minor, tt.bps, tt.unit, err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("MulBps(%d, %d, %d) = %d, want %d", tt.minor, tt.bps, tt.unit, got, tt.want)
			}
		})
	}
}

// mulBpsBig is the same calculation in arbitrary precision: the reference the
// 128-bit implementation is checked against.
func mulBpsBig(minor Minor, bps int64, unit Minor) (Minor, bool) {
	divisor := new(big.Int).Mul(big.NewInt(unit), big.NewInt(BpsScale))
	product := new(big.Int).Mul(big.NewInt(minor), big.NewInt(bps))
	// floor((2·product + divisor) / (2·divisor)) is round-half-up for values of zero or more.
	numerator := new(big.Int).Add(new(big.Int).Lsh(product, 1), divisor)
	units := new(big.Int).Quo(numerator, new(big.Int).Lsh(divisor, 1))
	result := units.Mul(units, big.NewInt(unit))
	if !result.IsInt64() {
		return 0, false
	}
	return result.Int64(), true
}

func TestMulBpsMatchesArbitraryPrecision(t *testing.T) {
	rng := rand.New(rand.NewPCG(20261224, 1800))
	units := []Minor{1, 2, 5, 7, 10, 100, 250, 1000, 99999}
	for range 200_000 {
		// Shifting by a random amount covers every magnitude, not only the large ones.
		minor := rng.Int64() >> rng.IntN(63)
		bps := rng.Int64N(3 * BpsScale)
		if rng.IntN(50) == 0 {
			bps = rng.Int64() >> rng.IntN(63)
		}
		unit := units[rng.IntN(len(units))]

		want, fits := mulBpsBig(minor, bps, unit)
		got, err := MulBps(minor, bps, unit)
		if fits != (err == nil) || got != want {
			t.Fatalf("MulBps(%d, %d, %d) = %d, %v; reference = %d (fits %v)", minor, bps, unit, got, err, want, fits)
		}
		if err == nil && !IsMultipleOf(got, unit) {
			t.Fatalf("MulBps(%d, %d, %d) = %d is not a multiple of the unit", minor, bps, unit, got)
		}
	}
}

func TestIsMultipleOf(t *testing.T) {
	tests := []struct {
		minor, unit Minor
		want        bool
	}{
		{847500000, 100, true},
		{847500050, 100, false},
		{0, 100, true},
		{2500000, 2500000, true},
		{2500001, 2500000, false},
		{-200, 100, true},
		{7, 1, true},
		{100, 0, false},
		{100, -100, false},
	}
	for _, tt := range tests {
		if got := IsMultipleOf(tt.minor, tt.unit); got != tt.want {
			t.Errorf("IsMultipleOf(%d, %d) = %v, want %v", tt.minor, tt.unit, got, tt.want)
		}
	}
}

func TestAdd(t *testing.T) {
	tests := []struct {
		name    string
		in      []Minor
		want    Minor
		wantErr error
	}{
		{"nothing", nil, 0, nil},
		{"hammer plus fee", []Minor{847500000, 8475000}, 855975000, nil},
		{"with a negative", []Minor{100, -30, 5}, 75, nil},
		{"up to the largest", []Minor{math.MaxInt64 - 1, 1}, math.MaxInt64, nil},
		{"down to the smallest", []Minor{math.MinInt64 + 1, -1}, math.MinInt64, nil},
		{"past the largest", []Minor{math.MaxInt64, 1}, 0, ErrOverflow},
		{"past the smallest", []Minor{math.MinInt64, -1}, 0, ErrOverflow},
		{"overflow in the middle", []Minor{math.MaxInt64, 1, -5}, 0, ErrOverflow},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Add(tt.in...)
			if !errors.Is(err, tt.wantErr) || got != tt.want {
				t.Errorf("Add(%v) = %d, %v; want %d, %v", tt.in, got, err, tt.want, tt.wantErr)
			}
		})
	}
}
