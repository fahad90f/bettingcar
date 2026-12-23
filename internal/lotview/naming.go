package lotview

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

const (
	// lotDigits is the least number of digits a lot number is written with: "024".
	lotDigits = 3
	// maxSlugLength keeps a slug short enough to read in an address bar. Words that
	// would take it past the limit are left off; the lot number alone finds the lot.
	maxSlugLength = 80
	// lotPathPrefix is the web route of a lot page.
	lotPathPrefix = "/lots/"
)

// slugPattern is the contract's pattern for a slug: the lot number, then words.
var slugPattern = regexp.MustCompile(`^[0-9]{3,}(-[a-z0-9]+)+$`)

// Alias is the name a bidder appears under in one auction: "Bidder 3". n is the
// bidder's auction_bidders.alias_no, which starts at 1.
func Alias(n int) string {
	return "Bidder " + strconv.Itoa(n)
}

// Title is the vehicle name, "2022 Honda Civic RS": year, make, model and trim,
// with whatever is missing (a zero year, a blank part) left out. It is empty when
// nothing is known.
func Title(year int, makeName, model, trim string) string {
	parts := make([]string, 0, 4)
	if year > 0 {
		parts = append(parts, strconv.Itoa(year))
	}
	for _, part := range []string{makeName, model, trim} {
		if part = strings.Join(strings.Fields(part), " "); part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, " ")
}

// Slug builds the slug of a lot, "024-2022-honda-civic-rs": the lot number padded
// to three digits, then the words of the vehicle name in lower-case ASCII joined
// by hyphens. Letters with diacritics lose them and anything else that is not a
// letter or a digit separates words.
//
// Call it once, when the auction is created, and store the result in
// auctions.slug: publication freezes that column, which is what keeps a lot's
// address stable. Everything this package returns carries the stored slug.
func Slug(lotNumber, year int, makeName, model, trim string) string {
	words := make([]string, 0, 8)
	if year > 0 {
		words = append(words, strconv.Itoa(year))
	}
	for _, part := range []string{makeName, model, trim} {
		words = append(words, slugWords(part)...)
	}
	return joinSlug(lotNumber, words)
}

// CanonicalPath is the one address of a lot's page, "/lots/024-2022-honda-civic-rs".
// The web route finds the lot by the number the slug starts with, so the path
// always starts with lotNumber, whatever slug says.
func CanonicalPath(lotNumber int, slug string) string {
	return lotPathPrefix + publicSlug(lotNumber, slug)
}

// publicSlug returns the stored slug of a lot when it has the contract's form and
// starts with the lot's own number, and rebuilds it from the stored words when it
// does not. The result depends only on frozen columns, so it is as stable as the
// stored slug, and a slug written by other code can neither break the contract
// nor send a visitor to another lot.
func publicSlug(lotNumber int, stored string) string {
	if slugPattern.MatchString(stored) && leadingNumber(stored) == lotNumber {
		return stored
	}
	words := slugWords(stored)
	if len(words) > 0 {
		if n, err := strconv.Atoi(words[0]); err == nil && n == lotNumber {
			words = words[1:]
		}
	}
	return joinSlug(lotNumber, words)
}

// joinSlug puts the lot number in front of the words. A slug needs at least one
// word after the number, so a vehicle without a usable name is called "lot".
func joinSlug(lotNumber int, words []string) string {
	var b strings.Builder
	number := strconv.Itoa(lotNumber)
	b.WriteString(strings.Repeat("0", max(lotDigits-len(number), 0)))
	b.WriteString(number)
	prefix := b.Len()
	for _, word := range words {
		room := maxSlugLength - b.Len() - 1
		if len(word) > room {
			if b.Len() > prefix || room <= 0 {
				break
			}
			// One word longer than a whole slug: keep what fits, so the lot is
			// still named.
			word = word[:room]
		}
		b.WriteByte('-')
		b.WriteString(word)
	}
	if b.Len() == prefix {
		b.WriteString("-lot")
	}
	return b.String()
}

// leadingNumber is the number a slug starts with, or -1.
func leadingNumber(slug string) int {
	digits, _, _ := strings.Cut(slug, "-")
	n, err := strconv.Atoi(digits)
	if err != nil {
		return -1
	}
	return n
}

// slugWords splits text into lower-case ASCII words.
func slugWords(text string) []string {
	var (
		words []string
		word  strings.Builder
	)
	flush := func() {
		if word.Len() > 0 {
			words = append(words, word.String())
			word.Reset()
		}
	}
	for _, r := range text {
		r = unicode.ToLower(r)
		switch {
		case 'a' <= r && r <= 'z', '0' <= r && r <= '9':
			word.WriteRune(r)
		default:
			if folded, ok := asciiFold[r]; ok {
				word.WriteString(folded)
			} else {
				flush()
			}
		}
	}
	flush()
	return words
}

// asciiFold maps the accented Latin letters of vehicle names (Citroën, Škoda) to
// plain ASCII. Letters of other scripts have no entry and separate words.
var asciiFold = map[rune]string{
	'à': "a", 'á': "a", 'â': "a", 'ã': "a", 'ä': "a", 'å': "a", 'ā': "a", 'ă': "a", 'ą': "a",
	'æ': "ae",
	'ç': "c", 'ć': "c", 'č': "c",
	'ď': "d", 'đ': "d",
	'è': "e", 'é': "e", 'ê': "e", 'ë': "e", 'ē': "e", 'ė': "e", 'ę': "e", 'ě': "e",
	'ğ': "g",
	'ì': "i", 'í': "i", 'î': "i", 'ï': "i", 'ī': "i", 'į': "i", 'ı': "i",
	'ł': "l", 'ľ': "l",
	'ñ': "n", 'ń': "n", 'ň': "n",
	'ò': "o", 'ó': "o", 'ô': "o", 'õ': "o", 'ö': "o", 'ø': "o", 'ō': "o", 'ő': "o",
	'œ': "oe",
	'ř': "r",
	'ś': "s", 'š': "s", 'ş': "s", 'ș': "s",
	'ß': "ss",
	'ť': "t", 'ţ': "t", 'ț': "t",
	'ù': "u", 'ú': "u", 'û': "u", 'ü': "u", 'ū': "u", 'ů': "u", 'ű': "u", 'ų': "u",
	'ý': "y", 'ÿ': "y",
	'ź': "z", 'ż': "z", 'ž': "z",
}
