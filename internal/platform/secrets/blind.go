package secrets

import (
	"crypto/hmac"
	"crypto/sha256"
	"strings"
	"unicode"
)

// Blind index purposes. A purpose separates one kind of identifier from another, so
// equal strings of different kinds never produce the same index. Tables that must
// detect the same identifier across each other (a national id on a bidder profile
// and on a seller profile) use the same purpose.
const (
	PurposeVIN            = "vin"
	PurposeRegistrationNo = "registration_no"
	PurposeNationalID     = "national_id"
	PurposeIBAN           = "iban"
)

// BlindIndex returns a 32-byte keyed digest of value for equality lookups. The value
// is normalised first (see Normalize), so "pk36 scbl-0000" and "PK36SCBL0000" index
// the same. Without the blind index key the digest reveals nothing and cannot be
// tested against guesses.
func (k *Keyring) BlindIndex(purpose, value string) []byte {
	mac := hmac.New(sha256.New, k.blindKey)
	mac.Write([]byte(purpose))
	mac.Write([]byte{0}) // purposes are constants without NUL, so the split is unambiguous
	mac.Write([]byte(Normalize(value)))
	return mac.Sum(nil)
}

// Normalize returns the canonical form of an identifier: upper case with all
// whitespace and dashes removed.
func Normalize(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.Is(unicode.Pd, r) {
			return -1
		}
		return unicode.ToUpper(r)
	}, value)
}

// Last4 returns the last four characters of the normalised value, for display next
// to an encrypted column ("•••• 6702").
func Last4(value string) string { return lastN(value, 4) }

// Last6 returns the last six characters of the normalised value. It is the public
// suffix of a chassis number.
func Last6(value string) string { return lastN(value, 6) }

// lastN returns "" when the value has no more than n characters: a suffix must
// never be the whole value.
func lastN(value string, n int) string {
	runes := []rune(Normalize(value))
	if len(runes) <= n {
		return ""
	}
	return string(runes[len(runes)-n:])
}
