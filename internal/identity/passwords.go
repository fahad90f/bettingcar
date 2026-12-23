package identity

import (
	"context"
	"crypto/rand"
	_ "embed"
	"runtime"
	"strings"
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

// isCommonPassword reports whether a password is on the embedded list. Letter case
// is ignored: "Password1234" is no better than "password1234".
func isCommonPassword(password string) bool {
	_, common := commonPasswords[strings.ToLower(password)]
	return common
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
