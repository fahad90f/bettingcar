package identity

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/identity/store"
	"github.com/fahad90f/bettingcar/internal/platform/secrets"
)

// Purposes of auth_tokens rows. A token is looked up together with the purposes
// the operation accepts, so a link made for one thing can never do another.
const (
	purposeEmailVerify   = "email_verify"
	purposeEmailChange   = "email_change"
	purposePasswordReset = "password_reset"
	purposePhoneCode     = "phone_otp"
	purposePendingSignIn = "mfa_login"
)

// linkTokenBytes is the entropy of a token that travels in a link or a cookie.
const linkTokenBytes = 32

// tokenState is what a presented token turned out to be.
type tokenState int

const (
	tokenLive tokenState = iota
	// tokenUnknown covers a token that never existed, one that was used and one
	// whose account is no longer active: the caller is told the same for each.
	tokenUnknown
	tokenExpired
)

// issueToken stores a new random token for the account and returns it. Only its
// SHA-256 is kept, so the value exists in the message or cookie that carries it
// and nowhere else.
func issueToken(ctx context.Context, q *store.Queries, userID uuid.UUID, purpose string, target, returnPath *string, ttl time.Duration) (string, time.Time, error) {
	token, hash := secrets.NewToken(linkTokenBytes)
	row, err := q.CreateAuthToken(ctx, store.CreateAuthTokenParams{
		ID: uuid.New(), UserID: userID, Purpose: purpose, TokenHash: hash, Target: target, ReturnPath: returnPath, Ttl: ttl,
	})
	if err != nil {
		return "", time.Time{}, fmt.Errorf("identity: issuing a %s token: %w", purpose, err)
	}
	return token, row.ExpiresAt, nil
}

// findToken looks a presented token up among the given purposes and locks its
// row. It must run in a transaction: the lock is what makes a token single use
// when two requests present it at once.
func findToken(ctx context.Context, q *store.Queries, token string, purposes ...string) (store.GetAuthTokenByHashRow, tokenState, error) {
	row, err := q.GetAuthTokenByHash(ctx, store.GetAuthTokenByHashParams{TokenHash: secrets.HashToken(token), Purposes: purposes})
	switch {
	case isNotFound(err):
		return row, tokenUnknown, nil
	case err != nil:
		return row, tokenUnknown, fmt.Errorf("identity: looking up a token: %w", err)
	case row.Consumed, row.UserStatus != statusActive:
		return row, tokenUnknown, nil
	case row.Expired:
		return row, tokenExpired, nil
	}
	return row, tokenLive, nil
}

// consumeToken marks a token used. It reports false when another request got
// there first.
func consumeToken(ctx context.Context, q *store.Queries, id uuid.UUID) (bool, error) {
	n, err := q.ConsumeAuthToken(ctx, id)
	if err != nil {
		return false, fmt.Errorf("identity: consuming a token: %w", err)
	}
	return n == 1, nil
}

// withdrawTokens ends the account's unused tokens of the given purposes.
func withdrawTokens(ctx context.Context, q *store.Queries, userID uuid.UUID, purposes ...string) error {
	if err := q.WithdrawAuthTokens(ctx, store.WithdrawAuthTokensParams{UserID: userID, Purposes: purposes}); err != nil {
		return fmt.Errorf("identity: withdrawing tokens: %w", err)
	}
	return nil
}

// newDigits returns n random decimal digits, each equally likely.
func newDigits(n int) string {
	limit := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil)
	value, err := rand.Int(rand.Reader, limit)
	if err != nil {
		panic("identity: the system random source failed: " + err.Error())
	}
	return fmt.Sprintf("%0*d", n, value)
}

// The alphabet of recovery codes: capitals and digits without the pairs people
// confuse (0 and O, 1 and I).
const recoveryAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// newRecoveryCode returns a code such as K7QMX-R2D9T: ten symbols of five bits
// each. Codes are guessed online only, against attempt limits, and stored under a
// keyed hash.
func newRecoveryCode() string {
	raw := make([]byte, 10)
	rand.Read(raw) // never fails; see crypto/rand
	code := make([]byte, 0, 11)
	for i, b := range raw {
		if i == 5 {
			code = append(code, '-')
		}
		code = append(code, recoveryAlphabet[int(b)%len(recoveryAlphabet)])
	}
	return string(code)
}

// shortCodeHash is how a code too short to resist guessing is stored: under the
// keyed hash of the blind index key, bound to the record it belongs to. A copy of
// the database alone cannot be searched for the code.
func (m *Module) shortCodeHash(kind string, owner uuid.UUID, code string) []byte {
	return m.deps.Keyring.BlindIndex(kind+":"+owner.String(), code)
}
