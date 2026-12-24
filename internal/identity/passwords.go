package identity

import (
	"cmp"
	"context"
	"crypto/rand"
	_ "embed"
	"runtime"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/alexedwards/argon2id"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/config"
)

// Password length limits, counted in characters. They are the contract's
// NewPassword schema: no composition rules, nothing trimmed, folded or truncated.
const (
	minPasswordLength = 12
	maxPasswordLength = 128
)

// commonPasswordList holds passwords that are refused because too many people have
// used them. Its origin and licence are in data/COMMON-PASSWORDS-NOTICE.txt.
//
//go:embed data/common-passwords.txt
var commonPasswordList string

var commonPasswords = func() map[string]struct{} {
	set := make(map[string]struct{}, 2200)
	for line := range strings.Lines(commonPasswordList) {
		if entry := strings.TrimSpace(line); entry != "" {
			set[entry] = struct{}{}
		}
	}
	return set
}()

// isCommonPassword reports whether a password is one that is guessed first: a word of
// the embedded list, also when digits or symbols were put around it to make it long
// enough ("password1234", "!Unbelievable2024"), a few characters repeated, or a run of
// digits. Letter case is ignored. A list alone would catch almost nothing here,
// because hardly any password on such lists has twelve characters.
func isCommonPassword(password string) bool {
	lower := strings.ToLower(password)
	word := strings.TrimFunc(lower, func(r rune) bool { return !unicode.IsLetter(r) })
	for _, candidate := range []string{lower, word} {
		if _, common := commonPasswords[candidate]; common {
			return true
		}
		// The same word twice or more is still that word.
		for n := 2; n <= len(candidate)/8; n++ {
			if part := candidate[:len(candidate)/n]; strings.Repeat(part, n) == candidate {
				if _, common := commonPasswords[part]; common {
					return true
				}
			}
		}
	}
	distinct := make(map[rune]bool)
	for _, r := range lower {
		distinct[r] = true
	}
	return len(distinct) < 5 || isDigitRun(lower)
}

// isDigitRun reports whether every character is the digit after the one before it, or
// before it: "123456789012", "987654321098".
func isDigitRun(s string) bool {
	up, down := true, true
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
		if i > 0 {
			up = up && (s[i]-s[i-1]+10)%10 == 1
			down = down && (s[i-1]-s[i]+10)%10 == 1
		}
	}
	return up || down
}

// contextWordList holds the words that are easy to guess on this marketplace.
//
//go:embed data/context-words.txt
var contextWordList string

// contextWords are the words of contextWordList, the longest first, so that "motors"
// goes before "motor".
var contextWords = func() []string {
	var words []string
	for line := range strings.Lines(contextWordList) {
		if word := strings.TrimSpace(line); word != "" && !strings.HasPrefix(word, "#") {
			words = append(words, word)
		}
	}
	slices.SortFunc(words, func(a, b string) int { return cmp.Or(len(b)-len(a), strings.Compare(a, b)) })
	return words
}()

// minLettersBesideContext is how many letters a password must have besides the words
// of the list. "Lahore-Civic-2024" has none; "carbon ladder 7" has plenty.
const minLettersBesideContext = 4

// isContextPassword reports whether a password consists of nothing but words that are
// easy to guess here, with digits and symbols around or between them.
func isContextPassword(password string) bool {
	rest := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, password)
	found := false
	for _, word := range contextWords {
		if strings.Contains(rest, word) {
			found = true
			// A space keeps the two sides from forming a word that was not there.
			rest = strings.ReplaceAll(rest, word, " ")
		}
	}
	return found && utf8.RuneCountInString(strings.ReplaceAll(rest, " ", "")) < minLettersBesideContext
}

// checkNewPassword applies the rules for a password that is being set and returns
// what to tell the person, if anything, under the given field name.
func checkNewPassword(field, password string) (apperr.FieldError, bool) {
	length := utf8.RuneCountInString(password)
	switch {
	case !utf8.ValidString(password):
		return apperr.Field(field, "invalid", "Use a password made of ordinary characters."), false
	case length < minPasswordLength:
		return apperr.Field(field, "too_short", "Use at least 12 characters."), false
	case length > maxPasswordLength:
		return apperr.Field(field, "too_long", "Use at most 128 characters."), false
	case isCommonPassword(password):
		return apperr.Field(field, "too_common", "This password is too common. Choose one that is harder to guess."), false
	case isContextPassword(password):
		return apperr.Field(field, "too_common", "Our name, a city or a make of car is easy to guess here. Choose a password made of other words."), false
	}
	return apperr.FieldError{}, true
}

// passwordHasher hashes and checks passwords with Argon2id at the configured cost.
type passwordHasher struct {
	params *argon2id.Params
	// slots bounds how many hashes run at once: each takes the configured memory,
	// and a burst of sign-ins must queue rather than exhaust the machine.
	slots chan struct{}
	// decoy is the hash of a password nobody knows. A sign-in for an address
	// without an account, or an account without a password, is checked against
	// it, so that it takes as long as any other.
	decoy string
}

func newPasswordHasher(cfg config.Config) (*passwordHasher, error) {
	h := &passwordHasher{
		params: &argon2id.Params{
			Memory:      uint32(cfg.PasswordHashMemoryKiB),
			Iterations:  uint32(cfg.PasswordHashIterations),
			Parallelism: uint8(cfg.PasswordHashParallelism),
			SaltLength:  16,
			KeyLength:   32,
		},
		slots: make(chan struct{}, max(2, runtime.NumCPU())),
	}
	decoy, err := argon2id.CreateHash(rand.Text(), h.params)
	if err != nil {
		return nil, err
	}
	h.decoy = decoy
	return h, nil
}

func (h *passwordHasher) acquire(ctx context.Context) error {
	select {
	case h.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Hash returns the PHC string to store for a password.
func (h *passwordHasher) Hash(ctx context.Context, password string) (string, error) {
	if err := h.acquire(ctx); err != nil {
		return "", err
	}
	defer func() { <-h.slots }()
	return argon2id.CreateHash(password, h.params)
}

// Verify reports whether password matches the stored hash. The comparison of the
// derived keys is constant-time (argon2id.CheckHash). A nil hash never matches,
// and costs the same as one that is checked.
func (h *passwordHasher) Verify(ctx context.Context, password string, stored *string) (bool, error) {
	if err := h.acquire(ctx); err != nil {
		return false, err
	}
	defer func() { <-h.slots }()

	hash := h.decoy
	if stored != nil {
		hash = *stored
	}
	match, _, err := argon2id.CheckHash(password, hash)
	if err != nil {
		// A stored value that is not a hash matches nothing; it is not a reason to
		// fail the request, and it must not make this account's answer faster.
		_, _, _ = argon2id.CheckHash(password, h.decoy)
		return false, nil
	}
	return match && stored != nil, nil
}

// Outdated reports whether a stored hash was made at a lower cost than the
// configured one, so that it can be replaced when its password is next presented.
func (h *passwordHasher) Outdated(stored string) bool {
	params, _, _, err := argon2id.DecodeHash(stored)
	if err != nil {
		return false
	}
	return params.Memory < h.params.Memory || params.Iterations < h.params.Iterations
}
