package vehicles

import (
	"fmt"
	"regexp"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/secrets"
)

// The fixed masks of the contract. A masked number shows a constant-length mask
// and a short suffix, so it does not even reveal how long the number is.
const (
	chassisMask      = "******"
	registrationMask = "****"
)

// Encrypted columns, as they are named in a ciphertext's additional data.
const (
	columnVIN            = "vin"
	columnRegistrationNo = "registration_no"
	columnNationalID     = "national_id"
	columnIBAN           = "iban"
)

// fieldAAD binds a ciphertext to its row and column: "<table>.<column>:<primary
// key>". A value copied into another row or column then fails to decrypt, which is
// why a relisting re-encrypts the numbers it carries over.
func fieldAAD(table, column string, id uuid.UUID) []byte {
	return []byte(table + "." + column + ":" + id.String())
}

// seal encrypts a confidential value for one column of one row.
func (m *Module) seal(value, table, column string, id uuid.UUID) []byte {
	return m.deps.Keyring.Encrypt([]byte(value), fieldAAD(table, column, id))
}

// open decrypts what seal produced. The error names the column and the row, never
// the value.
func (m *Module) open(ciphertext []byte, table, column string, id uuid.UUID) (string, error) {
	plain, err := m.deps.Keyring.Decrypt(ciphertext, fieldAAD(table, column, id))
	if err != nil {
		return "", fmt.Errorf("vehicles: decrypting %s.%s of %s: %w", table, column, id, err)
	}
	return string(plain), nil
}

// maskedChassis is the form of a chassis number every reader may see: the mask
// and the stored six-character suffix.
func maskedChassis(last6 *string) *string {
	if last6 == nil || *last6 == "" {
		return nil
	}
	masked := chassisMask + *last6
	return &masked
}

// maskedRegistration shows at most the last three characters of a registration
// number, and never more than half of it: a short number must not be given away by
// its own mask.
func maskedRegistration(normalised string) string {
	length := utf8.RuneCountInString(normalised)
	keep := min(3, length/2)
	runes := []rune(normalised)
	return registrationMask + string(runes[length-keep:])
}

// alphanumeric reports whether s is made of ASCII letters and digits only, which
// is all a normalised identifier may contain.
func alphanumeric(s string) bool {
	for i := range len(s) {
		c := s[i]
		letter := 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z'
		if digit := '0' <= c && c <= '9'; !letter && !digit {
			return false
		}
	}
	return s != ""
}

// identifierPattern is how the contract lets an identifier be typed: letters and
// digits, with spaces and dashes between them.
var identifierPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 -]*[A-Za-z0-9]$`)

// normaliseIdentifier returns the canonical form of a chassis, registration or
// identity number as typed: upper case, without spaces or dashes. ok is false when
// it was not typed as the contract allows, or when fewer than minimum or more than
// maximum characters remain.
func normaliseIdentifier(raw string, minimum, maximum int) (normalised string, ok bool) {
	if !identifierPattern.MatchString(raw) {
		return "", false
	}
	normalised = secrets.Normalize(raw)
	if !alphanumeric(normalised) || len(normalised) < minimum || len(normalised) > maximum {
		return "", false
	}
	return normalised, true
}
