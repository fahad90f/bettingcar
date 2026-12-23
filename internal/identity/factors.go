package identity

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/hotp"
	"github.com/pquerna/otp/totp"

	"github.com/fahad90f/bettingcar/internal/identity/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// Parameters of the time-based codes: what every authenticator app assumes.
const (
	totpPeriod = 30 * time.Second
	totpDigits = otp.DigitsSix
	// totpSkew is how many periods before and after the current one are accepted,
	// for phones whose clock is a little off.
	totpSkew = 1
)

var totpOptions = hotp.ValidateOpts{Digits: totpDigits, Algorithm: otp.AlgorithmSHA1}

// totpAAD binds the encrypted secret to its row, in the form the test kit's
// FieldAAD documents.
func totpAAD(userID uuid.UUID) []byte {
	return []byte("totp_factors.secret:" + userID.String())
}

// matchTOTP returns the time step whose code equals code, looking at the current
// step first and then at its neighbours.
func matchTOTP(secret, code string, now time.Time) (step int64, ok bool) {
	current := now.Unix() / int64(totpPeriod/time.Second)
	for _, offset := range []int64{0, -1, 1} {
		candidate := current + offset*totpSkew
		expected, err := hotp.GenerateCodeCustom(secret, uint64(candidate), totpOptions)
		if err != nil {
			return 0, false
		}
		if subtle.ConstantTimeCompare([]byte(expected), []byte(code)) == 1 {
			return candidate, true
		}
	}
	return 0, false
}

// verifyTOTP checks a code against the account's confirmed authenticator and
// spends the time step it belongs to, so that the same code is never accepted
// twice. The time is the database's.
func (m *Module) verifyTOTP(ctx context.Context, tx pgx.Tx, userID uuid.UUID, code string) (bool, error) {
	q := m.q.WithTx(tx)
	factor, err := q.GetTotpFactor(ctx, userID)
	if isNotFound(err) || (err == nil && factor.ConfirmedAt == nil) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("identity: reading the authenticator: %w", err)
	}
	secret, err := m.deps.Keyring.Decrypt(factor.SecretEncrypted, totpAAD(userID))
	if err != nil {
		return false, fmt.Errorf("identity: opening the authenticator secret: %w", err)
	}
	now, err := pg.ClockNow(ctx, tx)
	if err != nil {
		return false, err
	}
	step, ok := matchTOTP(string(secret), code, now)
	if !ok {
		return false, nil
	}
	spent, err := q.UseTotpStep(ctx, store.UseTotpStepParams{UserID: userID, Step: &step})
	if err != nil {
		return false, fmt.Errorf("identity: recording the authenticator code: %w", err)
	}
	return spent == 1, nil
}

// useRecoveryCode spends one of the account's recovery codes.
func (m *Module) useRecoveryCode(ctx context.Context, tx pgx.Tx, userID uuid.UUID, code string) (bool, error) {
	n, err := m.q.WithTx(tx).UseRecoveryCode(ctx, store.UseRecoveryCodeParams{
		UserID: userID, CodeHash: m.shortCodeHash("recovery_code", userID, code),
	})
	if err != nil {
		return false, fmt.Errorf("identity: using a recovery code: %w", err)
	}
	return n == 1, nil
}

// checkFactorChange is the rule for adding or removing a second factor. A staff
// account's second factor is what stands between a stolen password and the staff
// console, so once it has one, only a session that has passed a second factor may
// change the set. Without that rule a password alone could enrol a factor of the
// thief's own. An account with no factor yet enrols its first with a fresh
// verification, which the route requires.
func checkFactorChange(p authn.Principal, account store.GetCredentialsByIDRow) error {
	if account.IsStaff && (account.TOTPEnabled || account.HasPasskey) && !p.MFAVerified() {
		return errMFARequired
	}
	return nil
}

// enrollTOTP creates the secret of an authenticator app and shows it once.
func (m *Module) enrollTOTP(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	p := principal(r)
	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      m.deps.Market.Brand.Name,
		AccountName: p.Email,
		Period:      uint(totpPeriod / time.Second),
		SecretSize:  20,
		Digits:      totpDigits,
		Algorithm:   otp.AlgorithmSHA1,
	})
	if err != nil {
		return fmt.Errorf("identity: generating an authenticator secret: %w", err)
	}
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		account, err := q.GetCredentialsByID(ctx, p.UserID)
		if err != nil {
			return fmt.Errorf("identity: reading the account: %w", err)
		}
		if err := checkFactorChange(p, account); err != nil {
			return err
		}
		if account.TOTPEnabled {
			return errTOTPEnrolled
		}
		sealed := m.deps.Keyring.Encrypt([]byte(key.Secret()), totpAAD(p.UserID))
		saved, err := q.SavePendingTotp(ctx, store.SavePendingTotpParams{UserID: p.UserID, SecretEncrypted: sealed})
		if err != nil {
			return fmt.Errorf("identity: saving the authenticator secret: %w", err)
		}
		if saved == 0 {
			return errTOTPEnrolled
		}
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, struct {
		Secret     string `json:"secret"`
		OTPAuthURI string `json:"otpauth_uri"`
	}{key.Secret(), key.URL()})
}

// confirmTOTP turns the pending secret into the account's second factor once the
// app has shown it produces the right codes, and issues the recovery codes.
func (m *Module) confirmTOTP(w http.ResponseWriter, r *http.Request) error {
	var in oneTimeCodeInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if !isSixDigits(in.Code) {
		return apperr.Validation(apperr.Field("code", "invalid", "Enter the six-digit code."))
	}
	ctx := r.Context()
	p := principal(r)

	var (
		codes  []string
		issued issuedSession
	)
	err := pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		account, err := q.GetCredentialsByID(ctx, p.UserID)
		if err != nil {
			return fmt.Errorf("identity: reading the account: %w", err)
		}
		if err := checkFactorChange(p, account); err != nil {
			return err
		}
		factor, err := q.GetTotpFactor(ctx, p.UserID)
		if isNotFound(err) || (err == nil && factor.ConfirmedAt != nil) {
			return errTOTPNotPending
		}
		if err != nil {
			return fmt.Errorf("identity: reading the authenticator: %w", err)
		}
		secret, err := m.deps.Keyring.Decrypt(factor.SecretEncrypted, totpAAD(p.UserID))
		if err != nil {
			return fmt.Errorf("identity: opening the authenticator secret: %w", err)
		}
		now, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}
		step, ok := matchTOTP(string(secret), in.Code, now)
		if !ok {
			return errInvalidCode
		}
		// The step is spent at once: the code that confirms the app cannot also
		// complete a sign-in.
		confirmed, err := q.ConfirmTotp(ctx, store.ConfirmTotpParams{UserID: p.UserID, Step: &step})
		if err != nil {
			return fmt.Errorf("identity: confirming the authenticator: %w", err)
		}
		if confirmed != 1 {
			return errTOTPNotPending
		}

		hashes := make([][]byte, recoveryCodeCount)
		codes = make([]string, recoveryCodeCount)
		for i := range codes {
			codes[i] = newRecoveryCode()
			hashes[i] = m.shortCodeHash("recovery_code", p.UserID, codes[i])
		}
		if err := q.DeleteRecoveryCodes(ctx, p.UserID); err != nil {
			return fmt.Errorf("identity: replacing recovery codes: %w", err)
		}
		if err := q.InsertRecoveryCodes(ctx, store.InsertRecoveryCodesParams{UserID: p.UserID, CodeHashes: hashes}); err != nil {
			return fmt.Errorf("identity: storing recovery codes: %w", err)
		}
		if err := recordEvent(ctx, q, "totp_enabled", &p.UserID, "", metaOf(r), nil); err != nil {
			return err
		}
		if err := notifySecurity(ctx, tx, p.UserID, "mfa_enabled", metaOf(r)); err != nil {
			return err
		}
		// The session has just shown the second factor: it counts as verified, and
		// a session that gains something gets a new token.
		if err := m.deps.Auth.Sessions.MarkMFA(ctx, tx, p.SessionID, authn.MFATOTP); err != nil {
			return err
		}
		issued, err = m.rotateSession(ctx, tx, p.SessionID)
		return err
	})
	if err != nil {
		return err
	}
	m.setSessionCookie(w, issued)
	return httpx.JSON(w, http.StatusOK, struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}{codes})
}

// disableTOTP removes the authenticator app and its unused recovery codes.
func (m *Module) disableTOTP(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	p := principal(r)
	err := pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		account, err := q.GetCredentialsByID(ctx, p.UserID)
		if err != nil {
			return fmt.Errorf("identity: reading the account: %w", err)
		}
		if err := checkFactorChange(p, account); err != nil {
			return err
		}
		if account.IsStaff && account.TOTPEnabled && !account.HasPasskey {
			return errSecondFactorRequired
		}
		removed, err := q.DeleteTotp(ctx, p.UserID)
		if err != nil {
			return fmt.Errorf("identity: removing the authenticator: %w", err)
		}
		if err := q.DeleteRecoveryCodes(ctx, p.UserID); err != nil {
			return fmt.Errorf("identity: removing recovery codes: %w", err)
		}
		// Removing a factor that was never confirmed, or none at all, is not news.
		if removed == 0 || !account.TOTPEnabled {
			return nil
		}
		if err := recordEvent(ctx, q, "totp_disabled", &p.UserID, "", metaOf(r), nil); err != nil {
			return err
		}
		return notifySecurity(ctx, tx, p.UserID, "mfa_disabled", metaOf(r))
	})
	if err != nil {
		return err
	}
	return httpx.OK(w)
}
