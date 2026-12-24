package secrets

import (
	"bytes"
	"encoding/hex"
	"testing"

	"github.com/fahad90f/bettingcar/internal/platform/config"
)

func TestNormalize(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"JHMFC1F39KX000001", "JHMFC1F39KX000001"},
		{"  jhmfc1f39kx000001\n", "JHMFC1F39KX000001"},
		{"35202-1234567-1", "3520212345671"},
		{"PK36 SCBL 0000 0011 2345 6702", "PK36SCBL0000001123456702"},
		{"pk36-scbl-0000-0011-2345-6702", "PK36SCBL0000001123456702"},
		{"LEA\t-\t1234", "LEA1234"},
		{"35202–1234567—1", "3520212345671"},         // en and em dashes pasted from a document
		{"PK36\u00a0SCBL\u20070000", "PK36SCBL0000"}, // no-break and figure spaces
		{"", ""},
		{" - ", ""},
	}
	for _, tt := range tests {
		if got := Normalize(tt.in); got != tt.want {
			t.Errorf("Normalize(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestBlindIndexMatchesEquivalentSpellings(t *testing.T) {
	k := testKeyring(t)
	groups := [][]string{
		{"PK36SCBL0000001123456702", "pk36 scbl 0000 0011 2345 6702", "PK36-SCBL-0000-0011-2345-6702", " PK36SCBL0000001123456702 "},
		{"35202-1234567-1", "3520212345671", "35202 1234567 1"},
		{"JHMFC1F39KX000001", "jhmfc1f39kx000001"},
	}
	for _, group := range groups {
		want := k.BlindIndex(PurposeIBAN, group[0])
		if len(want) != 32 {
			t.Fatalf("index is %d bytes, want 32", len(want))
		}
		for _, spelling := range group[1:] {
			if !bytes.Equal(k.BlindIndex(PurposeIBAN, spelling), want) {
				t.Errorf("%q and %q should index the same", group[0], spelling)
			}
		}
	}
	if bytes.Equal(k.BlindIndex(PurposeIBAN, groups[0][0]), k.BlindIndex(PurposeIBAN, groups[1][0])) {
		t.Error("different values produced the same index")
	}
}

func TestBlindIndexSeparatesPurposesAndKeys(t *testing.T) {
	k := testKeyring(t)
	value := "3520212345671"

	if bytes.Equal(k.BlindIndex(PurposeNationalID, value), k.BlindIndex(PurposeVIN, value)) {
		t.Error("the same value under two purposes must not produce the same index")
	}
	// The purpose and the value are separated, not concatenated.
	if bytes.Equal(k.BlindIndex("ab", "C"), k.BlindIndex("a", "BC")) {
		t.Error("purpose and value boundaries are ambiguous")
	}

	cfg := config.ForTest()
	cfg.BlindIndexKey = key(7)
	other, err := NewKeyring(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(k.BlindIndex(PurposeNationalID, value), other.BlindIndex(PurposeNationalID, value)) {
		t.Error("the index does not depend on the blind index key")
	}
}

func TestBlindIndexConstructionIsPinned(t *testing.T) {
	// Indexes are stored, so a change to the construction would silently break every
	// duplicate check. The expected value is HMAC-SHA256(key, "vin" || 0x00 || value)
	// under the fixed test key, computed independently of this package.
	const want = "54342cfae3974e00dac757c477812c42836d2474a3cb0fb7571079bc7d81e5c5"
	got := hex.EncodeToString(testKeyring(t).BlindIndex(PurposeVIN, "jhmfc1f39kx000001"))
	if got != want {
		t.Errorf("BlindIndex = %s, want %s", got, want)
	}
}

func TestDataKeysDoNotAffectTheBlindIndex(t *testing.T) {
	a := keyringWith(t, "a", map[string][]byte{"a": key(1)})
	b := keyringWith(t, "b", map[string][]byte{"b": key(2)})
	if !bytes.Equal(a.BlindIndex(PurposeVIN, "X1"), b.BlindIndex(PurposeVIN, "X1")) {
		t.Error("rotating data encryption keys must not change blind indexes")
	}
}

func TestMasks(t *testing.T) {
	tests := []struct {
		in           string
		last4, last6 string
	}{
		{"PK36 SCBL 0000 0011 2345 6702", "6702", "456702"},
		{"35202-1234567-1", "5671", "345671"},
		{"jhmfc1f39kx000001", "0001", "000001"},
		{"1234567", "4567", "234567"},
		{"123456", "3456", ""},
		{"12345", "2345", ""},
		{"1234", "", ""},
		{"12-34", "", ""},
		{"", "", ""},
	}
	for _, tt := range tests {
		if got := Last4(tt.in); got != tt.last4 {
			t.Errorf("Last4(%q) = %q, want %q", tt.in, got, tt.last4)
		}
		if got := Last6(tt.in); got != tt.last6 {
			t.Errorf("Last6(%q) = %q, want %q", tt.in, got, tt.last6)
		}
	}
}
