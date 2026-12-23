package vehicles

import "strings"

// normaliseIBAN returns the electronic form of an IBAN (upper case, no spaces)
// when it is well formed and its check digits are right: two letters, two digits
// and 11 to 30 letters or digits whose ISO 7064 mod 97-10 remainder is 1.
func normaliseIBAN(raw string) (string, bool) {
	iban := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(raw), " ", ""))
	if len(iban) < 15 || len(iban) > 34 {
		return "", false
	}
	for i := range len(iban) {
		c := iban[i]
		letter, digit := 'A' <= c && c <= 'Z', '0' <= c && c <= '9'
		switch {
		case i < 2 && !letter, i >= 2 && i < 4 && !digit, !letter && !digit:
			return "", false
		}
	}
	// The remainder is computed digit by digit over the rearranged number, with
	// letters standing for 10 to 35, so no big integer is needed.
	remainder := 0
	for _, c := range iban[4:] + iban[:4] {
		if c >= 'A' {
			remainder = (remainder*100 + int(c-'A') + 10) % 97
		} else {
			remainder = (remainder*10 + int(c-'0')) % 97
		}
	}
	if remainder != 1 {
		return "", false
	}
	return iban, true
}
