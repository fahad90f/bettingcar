package audit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// Redacted replaces the value of a sensitive key.
	Redacted = "[redacted]"
	// Unencodable replaces a value that cannot be represented as JSON.
	Unencodable = "[unencodable]"

	// maxStringLength is the longest string kept in metadata. Anything longer is
	// content (a document, a request body, an encoded file), not a fact about an
	// action.
	maxStringLength = 512
)

// Redact returns a copy of metadata that is safe to store: values under
// sensitive keys are replaced by Redacted at any depth, overlong strings are
// dropped and every value is reduced to plain JSON data. The input is not
// modified. Record applies it to every entry; it is exported for code that
// writes similar data elsewhere, such as structured logs.
func Redact(metadata map[string]any) map[string]any {
	return redactObject(metadata)
}

// SensitiveKey reports whether a key names confidential data: a reserve value, a
// VIN, chassis or registration number, an IBAN or bank account number, a
// national identity number, a credential (password, token, secret, cookie,
// one-time or recovery code, key material) or the contents of a document.
//
// Keys are matched by their words, however they are written: reserve_minor,
// reserveMinor and "Reserve Minor" are the same key. Display forms ending in
// last4 or last6 and keys that only describe the state of a reserve (such as
// reserve_status) are not sensitive.
func SensitiveKey(key string) bool {
	words := keyWords(key)
	if len(words) == 0 {
		return false
	}
	last := words[len(words)-1]
	if last == "last4" || last == "last6" {
		return false
	}
	if reserveStateKeys[strings.Join(words, "_")] {
		return false
	}
	if contentWords[last] {
		return true
	}
	for i, word := range words {
		if sensitiveWords[word] {
			return true
		}
		for _, rule := range sensitivePairs {
			if rule.first[word] && containsAny(words[i+1:], rule.then) {
				return true
			}
		}
	}
	return false
}

// A key is sensitive when any of its words is one of these.
var sensitiveWords = wordSet(
	"reserve",
	"vin", "chassis", "plate",
	"iban",
	"cnic", "nic", "ssn", "passport",
	"password", "passwd", "pwd", "passphrase",
	"token", "tokens", "jwt", "bearer", "csrf", "authorization",
	"secret", "secrets", "credential", "credentials",
	"cookie", "cookies",
	"otp", "totp",
)

// A key is sensitive when a word of the first set is followed, anywhere later in
// the key, by a word of the second. This separates registration_no from
// registration_year and recovery_code from reason_code.
var sensitivePairs = []struct{ first, then map[string]bool }{
	{wordSet("registration", "reg"), wordSet("no", "number", "num")},
	{wordSet("national"), wordSet("id", "identity", "no", "number", "num")},
	{wordSet("identity", "id"), wordSet("no", "number", "num")},
	{wordSet("account"), wordSet("no", "number", "num")},
	{wordSet("bank"), wordSet("account")},
	{wordSet("recovery", "backup", "verification", "confirmation", "mfa", "auth", "security", "login", "reset"),
		wordSet("code", "codes")},
	{wordSet("api", "private", "signing", "encryption", "access", "master", "hmac"), wordSet("key", "keys")},
	{wordSet("document", "doc", "file", "attachment", "upload", "scan"),
		wordSet("content", "contents", "body", "data", "text", "bytes", "base64", "blob")},
}

// A key that ends in one of these holds content rather than a fact about it:
// document_content and request_body are sensitive, content_type is not.
var contentWords = wordSet("content", "contents", "body", "base64", "blob")

// Keys that mention the reserve without revealing its value. The public
// catalogue shows the same information.
var reserveStateKeys = wordSet(
	"reserve_status", "reserve_met", "reserve_not_met", "reserve_choice",
	"no_reserve", "declared_no_reserve", "has_reserve",
)

// A change is often recorded as {"field": "reserve_minor", "from": 1, "to": 2}.
// The sensitive name is then a value, so when one of these keys names a
// sensitive field the other values of the same object are redacted.
var fieldNameKeys = wordSet("field", "field_name", "column", "column_name", "attribute", "property", "key", "path")

// identifierPath matches what a field reference looks like, as opposed to free
// text or a storage path that merely contains a sensitive word.
var identifierPath = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*$`)

func redactObject(obj map[string]any) map[string]any {
	out := make(map[string]any, len(obj))
	hideSiblings := namesSensitiveField(obj)
	for key, value := range obj {
		switch {
		case SensitiveKey(key):
			out[key] = Redacted
		case hideSiblings && !isFieldNameKey(key):
			out[key] = Redacted
		default:
			out[key] = redactValue(value)
		}
	}
	return out
}

func redactValue(v any) any {
	switch x := v.(type) {
	case nil, bool, json.Number:
		return x
	case string:
		return clip(x)
	case map[string]any:
		return redactObject(x)
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = redactValue(item)
		}
		return out
	}
	// Structs, typed maps and slices, numbers, times, identifiers: reduce to plain
	// JSON data first, so that no key can hide behind a Go type.
	generic, err := plainJSON(v)
	if err != nil {
		return Unencodable
	}
	return redactValue(generic)
}

// plainJSON round-trips v through encoding/json. The result consists only of
// nil, bool, json.Number, string, []any and map[string]any.
func plainJSON(v any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber() // keep 64-bit integers exact
	var out any
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func namesSensitiveField(obj map[string]any) bool {
	for key, value := range obj {
		name, isString := value.(string)
		if isString && isFieldNameKey(key) && identifierPath.MatchString(name) && SensitiveKey(name) {
			return true
		}
	}
	return false
}

func isFieldNameKey(key string) bool {
	return fieldNameKeys[strings.Join(keyWords(key), "_")]
}

func clip(s string) string {
	if n := utf8.RuneCountInString(s); n > maxStringLength {
		return fmt.Sprintf("[omitted: %d characters]", n)
	}
	return s
}

// keyWords splits a key into lower-case words at punctuation and at camelCase
// boundaries: "reserveMinor", "reserve_minor" and "Reserve-Minor" all give
// [reserve minor], and "VINNumber" gives [vin number].
func keyWords(key string) []string {
	var words []string
	var word []rune
	flush := func() {
		if len(word) > 0 {
			words = append(words, strings.ToLower(string(word)))
			word = word[:0]
		}
	}
	runes := []rune(key)
	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush()
			continue
		}
		if unicode.IsUpper(r) && len(word) > 0 {
			prev := runes[i-1]
			endsAcronym := unicode.IsUpper(prev) && i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if !unicode.IsUpper(prev) || endsAcronym {
				flush()
			}
		}
		word = append(word, r)
	}
	flush()
	return words
}

func wordSet(words ...string) map[string]bool {
	set := make(map[string]bool, len(words))
	for _, w := range words {
		set[w] = true
	}
	return set
}

func containsAny(words []string, set map[string]bool) bool {
	for _, w := range words {
		if set[w] {
			return true
		}
	}
	return false
}
