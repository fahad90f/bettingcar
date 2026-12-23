package vehicles

import (
	"regexp"
	"strings"
)

// Contact details have no place in text that is published on a lot page: buyers
// and sellers deal through the platform until a sale is settled, which is what the
// audit trail, the fees and the dispute process rest on. Submission is refused
// while a public text contains one, and a reviewer is shown the same finding as a
// blocker (docs/ARCHITECTURE.md, section 10).
//
// The check looks for three things and reports which it found:
//
//   - an email address;
//   - a web address: a scheme, "www." or a bare host under a common domain;
//   - a telephone number: ten or more digits in a row, or nine or more digits
//     written in groups that begin with "+" or "0", the way local and
//     international numbers are written.
//
// It errs towards letting ordinary writing through: mileages, years, prices with
// thousands separators, dates and engine sizes are not telephone numbers.
var (
	emailPattern = regexp.MustCompile(`(?i)[a-z0-9._%+-]+\s*@\s*[a-z0-9-]+(\.[a-z0-9-]+)*\.[a-z]{2,}`)
	urlPattern   = regexp.MustCompile(`(?i)\b(https?://|www\.)\S+|\b[a-z0-9][a-z0-9-]*(\.[a-z0-9-]+)*\.(com|net|org|pk|io|co|me|info|biz|app|ly|link|xyz|online|site|shop|store)\b(/\S*)?`)
	// digitRun finds candidates: digits, possibly grouped by single separators.
	digitRun = regexp.MustCompile(`\+?\(?\d[\d().\-\s]{5,}\d`)
)

// Kinds of contact detail, as reported to the seller and the reviewer.
const (
	contactEmail = "an email address"
	contactURL   = "a web address"
	contactPhone = "a telephone number"
)

// contactDetail returns what kind of contact detail text contains, or "".
func contactDetail(text string) string {
	if text == "" {
		return ""
	}
	if emailPattern.MatchString(text) {
		return contactEmail
	}
	if urlPattern.MatchString(text) {
		return contactURL
	}
	for _, candidate := range digitRun.FindAllString(text, -1) {
		if looksLikePhone(candidate) {
			return contactPhone
		}
	}
	return ""
}

// looksLikePhone judges one run of digits and separators.
func looksLikePhone(candidate string) bool {
	digits, longest, run := 0, 0, 0
	for _, r := range candidate {
		if r >= '0' && r <= '9' {
			digits++
			run++
			longest = max(longest, run)
			continue
		}
		run = 0
	}
	if longest >= 10 {
		return true
	}
	// Written in groups: only a number that starts the way telephone numbers do.
	// A list of years or a part number in groups starts with neither.
	start := strings.TrimLeft(candidate, "(")
	return digits >= 9 && (strings.HasPrefix(start, "+") || strings.HasPrefix(start, "0"))
}

// publicText is one free-text field of a listing that the lot page publishes.
type publicText struct {
	// section and field name it as the listing form and a validation error do.
	section, field string
	// label names it in a sentence.
	label string
	value *string
}

// contactFinding is a public text that contains a contact detail.
type contactFinding struct {
	publicText
	kind string
}

// findContactDetails checks the given public texts.
func findContactDetails(texts []publicText) []contactFinding {
	var found []contactFinding
	for _, text := range texts {
		if text.value == nil {
			continue
		}
		if kind := contactDetail(*text.value); kind != "" {
			found = append(found, contactFinding{publicText: text, kind: kind})
		}
	}
	return found
}
