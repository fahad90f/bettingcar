package auctions

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
)

// Questions and answers are published on the lot page, and a published text must
// not be a way for buyer and seller to find each other outside the auction
// (docs/ARCHITECTURE.md, section 10). A text that carries an email address, a web
// address or a phone number is therefore refused before it is stored.
//
// This is the first line only. It recognises the usual spellings and is tuned not
// to refuse an honest question that mentions years, mileages or prices ("is it
// between 8000000-8500000?"); a determined writer can spell a number out in words.
// Every question and answer is still read by a member of staff before it is
// published, and that review is the rule.
var (
	// name@host.tld, and the same with the @ written out in brackets.
	emailPattern      = regexp.MustCompile(`(?i)[a-z0-9._%+-]+@[a-z0-9-]+(\.[a-z0-9-]+)*\.[a-z]{2,}`)
	spelledOutAddress = regexp.MustCompile(`(?i)[a-z0-9._%+-]+\s*[(\[{]\s*at\s*[)\]}]\s*[a-z0-9-]+`)
	// A scheme, a www. prefix, a messaging short link, or a name under an ending
	// that is not also an everyday word: "fine.me" after a missing space is not an
	// address, "example.com" is.
	urlPattern = regexp.MustCompile(`(?i)(\bhttps?://|\bwww\.[a-z0-9-]|\b(wa|t)\.me\b|\b[a-z0-9-]+\.(com|net|org|pk|io|ly|gl|xyz|biz)\b)`)
	// Digits in groups joined by one space, dot or hyphen, with optional brackets:
	// the ways a phone number is written. A range such as "120000 - 130000" is two
	// runs.
	digitRun = regexp.MustCompile(`\+?\(?[0-9]+\)?(?:[ .\-]\(?[0-9]+\)?)*`)
)

// The shortest phone number worth recognising: a national number without its
// trunk prefix.
const minPhoneDigits = 9

// containsContactDetails reports whether text carries an email address, a web
// address or a phone number.
func containsContactDetails(text string) bool {
	if emailPattern.MatchString(text) || spelledOutAddress.MatchString(text) || urlPattern.MatchString(text) {
		return true
	}
	for _, run := range digitRun.FindAllString(text, -1) {
		if looksLikePhoneNumber(run) {
			return true
		}
	}
	return false
}

// looksLikePhoneNumber judges one run of grouped digits. A price, a mileage and a
// year are runs of digits too, so the run must also be written the way a phone
// number is: with an international prefix, with the leading zero of a national
// number (no price or mileage starts with one), as the market's country code
// followed by a national number, or as a bare ten-digit mobile number.
func looksLikePhoneNumber(run string) bool {
	groups := strings.FieldsFunc(run, func(r rune) bool { return !unicode.IsDigit(r) })
	digits := strings.Join(groups, "")
	switch {
	case len(digits) < minPhoneDigits:
		return false
	case strings.HasPrefix(run, "+"), strings.HasPrefix(digits, "0"):
		return true
	case strings.HasPrefix(digits, "92") && len(digits) == 12:
		return true
	case strings.HasPrefix(digits, "3") && len(digits) == 10 && len(groups) == 1:
		return true
	}
	return false
}

// publicText validates a text that will be published once staff approve it: what
// privateText checks, and that it holds no contact details. It returns the text as
// it is stored, without surrounding space.
func publicText(field, text string, minLength, maxLength int) (string, error) {
	trimmed, err := privateText(field, text, minLength, maxLength)
	if err != nil {
		return "", err
	}
	if containsContactDetails(trimmed) {
		return "", apperr.Validation(apperr.Field(field, "contact_details",
			"Remove phone numbers, email addresses and web addresses. They cannot be published."))
	}
	return trimmed, nil
}

// privateText validates a text that a person wrote for other people to read: its
// length in characters, and that it is text. It returns the text without
// surrounding space.
func privateText(field, text string, minLength, maxLength int) (string, error) {
	trimmed := strings.TrimSpace(text)
	switch {
	case utf8.RuneCountInString(trimmed) < minLength:
		return "", apperr.Validation(apperr.Field(field, "too_short", "Is too short."))
	case utf8.RuneCountInString(text) > maxLength:
		return "", apperr.Validation(apperr.Field(field, "too_long", "Is too long."))
	case !printable(trimmed):
		return "", apperr.Validation(apperr.Field(field, "invalid_characters", "Must be plain text."))
	}
	return trimmed, nil
}

// printable reports whether s is text a person typed: no control characters other
// than line breaks and tabs. A NUL in particular cannot be stored, and is refused
// here as invalid input instead of failing in the database.
func printable(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return false
		}
	}
	return true
}
