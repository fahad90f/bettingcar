package money

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name     string
		in       string
		currency string
		want     Minor
		wantErr  error
	}{
		{"whole number", "8475000", "PKR", 847500000, nil},
		{"full fraction", "8475000.00", "PKR", 847500000, nil},
		{"short fraction is padded", "8475000.5", "PKR", 847500050, nil},
		{"smallest unit", "0.01", "PKR", 1, nil},
		{"zero", "0", "PKR", 0, nil},
		{"zero with fraction", "0.00", "PKR", 0, nil},
		{"leading zeros", "007.50", "PKR", 750, nil},
		{"no minor digits", "1500", "JPY", 1500, nil},
		{"three minor digits", "1.250", "KWD", 1250, nil},
		{"three minor digits, short", "1.2", "KWD", 1200, nil},
		{"largest representable", "92233720368547758.07", "PKR", math.MaxInt64, nil},

		{"empty", "", "PKR", 0, ErrInvalidAmount},
		{"only a point", ".", "PKR", 0, ErrInvalidAmount},
		{"missing integer part", ".50", "PKR", 0, ErrInvalidAmount},
		{"missing fraction", "12.", "PKR", 0, ErrInvalidAmount},
		{"negative", "-12.00", "PKR", 0, ErrInvalidAmount},
		{"explicit plus", "+12.00", "PKR", 0, ErrInvalidAmount},
		{"exponent", "1e6", "PKR", 0, ErrInvalidAmount},
		{"grouping separators", "8,475,000", "PKR", 0, ErrInvalidAmount},
		{"leading space", " 12", "PKR", 0, ErrInvalidAmount},
		{"trailing space", "12 ", "PKR", 0, ErrInvalidAmount},
		{"inner space", "12 000", "PKR", 0, ErrInvalidAmount},
		{"two points", "1.2.3", "PKR", 0, ErrInvalidAmount},
		{"currency symbol", "Rs12", "PKR", 0, ErrInvalidAmount},
		{"hexadecimal", "0x10", "PKR", 0, ErrInvalidAmount},
		{"underscore separator", "1_000", "PKR", 0, ErrInvalidAmount},
		{"non-ASCII digits", "١٢٣", "PKR", 0, ErrInvalidAmount},
		{"full-width digits", "１２３", "PKR", 0, ErrInvalidAmount},
		{"not a number", "NaN", "PKR", 0, ErrInvalidAmount},

		{"too many decimals", "1.234", "PKR", 0, ErrTooPrecise},
		{"fraction for a currency without one", "100.0", "JPY", 0, ErrTooPrecise},
		{"too many decimals, three digit currency", "1.2345", "KWD", 0, ErrTooPrecise},

		{"one past the largest", "92233720368547758.08", "PKR", 0, ErrOverflow},
		{"far too large", strings.Repeat("9", 40), "PKR", 0, ErrOverflow},
		{"too large once scaled", "9223372036854775807", "PKR", 0, ErrOverflow},

		{"unknown currency", "12.00", "XXX", 0, ErrUnknownCurrency},
		{"lower case currency", "12.00", "pkr", 0, ErrUnknownCurrency},
		{"empty currency", "12.00", "", 0, ErrUnknownCurrency},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(tt.in, tt.currency)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Parse(%q, %q) error = %v, want %v", tt.in, tt.currency, err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("Parse(%q, %q) = %d, want %d", tt.in, tt.currency, got, tt.want)
			}
		})
	}
}

func TestFormat(t *testing.T) {
	tests := []struct {
		minor    Minor
		currency string
		want     string
	}{
		{847500000, "PKR", "8475000.00"},
		{847500050, "PKR", "8475000.50"},
		{0, "PKR", "0.00"},
		{1, "PKR", "0.01"},
		{99, "PKR", "0.99"},
		{100, "PKR", "1.00"},
		{-1, "PKR", "-0.01"},
		{-847500000, "PKR", "-8475000.00"},
		{math.MaxInt64, "PKR", "92233720368547758.07"},
		{math.MinInt64, "PKR", "-92233720368547758.08"},
		{1500, "JPY", "1500"},
		{0, "JPY", "0"},
		{1250, "KWD", "1.250"},
		{5, "KWD", "0.005"},
	}
	for _, tt := range tests {
		if got := Format(tt.minor, tt.currency); got != tt.want {
			t.Errorf("Format(%d, %q) = %q, want %q", tt.minor, tt.currency, got, tt.want)
		}
	}
}

func TestDisplay(t *testing.T) {
	tests := []struct {
		minor    Minor
		currency string
		want     string
	}{
		{847500000, "PKR", "PKR 8,475,000"},
		{8475000, "PKR", "PKR 84,750"},
		{855975000, "PKR", "PKR 8,559,750"},
		{847500050, "PKR", "PKR 8,475,000.50"},
		{847500005, "PKR", "PKR 8,475,000.05"},
		{0, "PKR", "PKR 0"},
		{5, "PKR", "PKR 0.05"},
		{99900, "PKR", "PKR 999"},
		{100000, "PKR", "PKR 1,000"},
		{100000000, "PKR", "PKR 1,000,000"},
		{12345678900, "PKR", "PKR 123,456,789"},
		{-100000, "PKR", "-PKR 1,000"},
		{math.MaxInt64, "PKR", "PKR 92,233,720,368,547,758.07"},
		{math.MinInt64, "PKR", "-PKR 92,233,720,368,547,758.08"},
		{1234567, "JPY", "JPY 1,234,567"},
		{1250, "KWD", "KWD 1.250"},
		{1000, "KWD", "KWD 1"},
	}
	for _, tt := range tests {
		if got := Display(tt.minor, tt.currency); got != tt.want {
			t.Errorf("Display(%d, %q) = %q, want %q", tt.minor, tt.currency, got, tt.want)
		}
	}
}

func TestFormatAndParseRoundTrip(t *testing.T) {
	amounts := []Minor{0, 1, 99, 100, 101, 847500000, 123456789012345, math.MaxInt64}
	for currency := range minorDigits {
		for _, want := range amounts {
			got, err := Parse(Format(want, currency), currency)
			if err != nil || got != want {
				t.Errorf("%s: Parse(Format(%d)) = %d, %v", currency, want, got, err)
			}
		}
	}
}

func TestUnregisteredCurrencyIsNeverFormatted(t *testing.T) {
	calls := map[string]func(){
		"Format":    func() { Format(100, "XXX") },
		"Display":   func() { Display(100, "XXX") },
		"FromMinor": func() { FromMinor(100, "XXX") },
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("expected a panic instead of a guessed number of decimal places")
				}
			}()
			call()
		})
	}
}

func TestRegistry(t *testing.T) {
	if d, ok := Digits("PKR"); !ok || d != 2 {
		t.Errorf("Digits(PKR) = %d, %v; want 2, true", d, ok)
	}
	if d, ok := Digits("JPY"); !ok || d != 0 {
		t.Errorf("Digits(JPY) = %d, %v; want 0, true", d, ok)
	}
	if !Known("USD") || Known("usd") || Known("") || Known("PKRX") {
		t.Error("Known should accept only exact registered codes")
	}
}

func TestAmountJSON(t *testing.T) {
	got, err := json.Marshal(FromMinor(847500000, "PKR"))
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"amount":"8475000.00","currency":"PKR"}`; string(got) != want {
		t.Errorf("JSON = %s, want %s", got, want)
	}

	var decoded Amount
	if err := json.Unmarshal(got, &decoded); err != nil {
		t.Fatal(err)
	}
	minor, err := decoded.Minor()
	if err != nil || minor != 847500000 {
		t.Errorf("Minor() = %d, %v; want 847500000", minor, err)
	}
	if _, err := (Amount{Amount: "1,000", Currency: "PKR"}).Minor(); !errors.Is(err, ErrInvalidAmount) {
		t.Errorf("Minor() of a grouped amount: error = %v, want ErrInvalidAmount", err)
	}
}

func TestFromMinorPtr(t *testing.T) {
	if FromMinorPtr(nil, "PKR") != nil {
		t.Error("nil amount should stay nil")
	}
	v := Minor(2500000)
	got := FromMinorPtr(&v, "PKR")
	if got == nil || *got != (Amount{Amount: "25000.00", Currency: "PKR"}) {
		t.Errorf("FromMinorPtr = %v", got)
	}
}
