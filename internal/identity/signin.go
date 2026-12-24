package identity

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/identity/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/ratelimit"
)

// authResult is the contract's AuthResult.
type authResult struct {
	Status     string   `json:"status"`
	MFAMethods []string `json:"mfa_methods"`
}

var signedIn = authResult{Status: "ok", MFAMethods: []string{}}

// secondStepFor lists how a pending sign-in can be completed.
func secondStepFor(hasPasskey bool) authResult {
	methods := []string{authn.MFATOTP, authn.MFARecoveryCode}
	if hasPasskey {
		methods = append(methods, authn.MFAPasskey)
	}
	return authResult{Status: "mfa_required", MFAMethods: methods}
}

type signUpInput struct {
	Email       string  `json:"email"`
	Password    string  `json:"password"`
	DisplayName string  `json:"display_name"`
	Next        *string `json:"next"`
}

// signUp creates an account, signs the caller in to it and sends the link that
// confirms the address.
func (m *Module) signUp(w http.ResponseWriter, r *http.Request) error {
	var in signUpInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	var invalid problems
	email, ok := normalizeEmail(in.Email)
	if !ok {
		invalid.add("email", "invalid", "Enter a valid email address.")
	}
	if fieldErr, ok := checkNewPassword("password", in.Password); !ok {
		invalid = append(invalid, fieldErr)
	}
	name, ok := cleanName(in.DisplayName, 1, 80)
	if !ok {
		invalid.add("display_name", "invalid", "Enter a name of 1 to 80 characters.")
	}
	if in.Next != nil && !validReturnPath(*in.Next) {
		invalid.add("next", "invalid", "Must be a path on this site.")
	}
	if err := invalid.err(); err != nil {
		return err
	}

	ctx := r.Context()
	hash, err := m.hasher.Hash(ctx, in.Password)
	if err != nil {
		return fmt.Errorf("identity: hashing a password: %w", err)
	}

	var (
		user     store.CreateUserRow
		issued   issuedSession
		delivery = m.emailDelivery()
	)
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		var err error
		user, err = q.CreateUser(ctx, store.CreateUserParams{Email: email, PasswordHash: &hash, DisplayName: name})
		if pg.IsUniqueViolation(err, "users_email_key") {
			return errEmailTaken
		}
		if err != nil {
			return fmt.Errorf("identity: creating an account: %w", err)
		}
		// Without a mail sender there is no link, and none is pretended.
		if delivery != deliveryUnavailable {
			token, _, err := issueToken(ctx, q, user.ID, purposeEmailVerify, &user.Email, in.Next, emailVerifyTTL)
			if err != nil {
				return err
			}
			if err := m.queueEmail(ctx, tx, m.verifyEmailMessage(user.Email, user.DisplayName, user.ID, token)); err != nil {
				return err
			}
		}
		if err := recordEvent(ctx, q, "signed_up", &user.ID, user.Email, metaOf(r), nil); err != nil {
			return err
		}
		if err := q.NoteSuccessfulLogin(ctx, user.ID); err != nil {
			return fmt.Errorf("identity: recording the first sign-in: %w", err)
		}
		issued, err = m.startSession(ctx, tx, r, user.ID, authn.MethodPassword, "")
		return err
	})
	if err != nil {
		return err
	}
	m.setSessionCookie(w, issued)
	return httpx.JSON(w, http.StatusCreated, struct {
		User              sessionUser `json:"user"`
		VerificationEmail string      `json:"verification_email"`
	}{sessionUser{ID: user.ID, DisplayName: user.DisplayName, Email: user.Email}, delivery})
}

type signInInput struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// signIn checks an address and password.
//
// Nothing in its answer or its timing tells an address with an account from one
// without: both are throttled by the same counters (which are kept by address, in
// the rate limiter and in auth_events), both cost one password hash, and both are
// refused with the same words.
func (m *Module) signIn(w http.ResponseWriter, r *http.Request) error {
	var in signInInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	var invalid problems
	email, ok := normalizeEmail(in.Email)
	if !ok {
		invalid.add("email", "invalid", "Enter a valid email address.")
	}
	if n := utf8.RuneCountInString(in.Password); n < 1 || n > maxPasswordLength {
		invalid.add("password", "invalid", "Enter your password.")
	}
	if err := invalid.err(); err != nil {
		return err
	}

	ctx := r.Context()
	rm := metaOf(r)
	known, err := m.knownNetwork(ctx, email, rm)
	if err != nil {
		return err
	}
	bucket := "sign-in:" + emailKey(email)
	if known != nil {
		bucket += ":" + known.String()
	}
	if err := m.throttle(ctx, ratelimit.AuthAccount, bucket); err != nil {
		return err
	}
	if err := m.checkLockout(ctx, email, known); err != nil {
		return err
	}

	creds, err := m.q.GetCredentials(ctx, email)
	exists := err == nil
	if err != nil && !isNotFound(err) {
		return fmt.Errorf("identity: reading credentials: %w", err)
	}
	matches, err := m.hasher.Verify(ctx, in.Password, creds.PasswordHash)
	if err != nil {
		return err
	}
	// A closed account answers like an address nobody has.
	if !exists || !matches || creds.Status == statusClosed {
		if err := m.noteFailedSignIn(ctx, email, creds, exists, rm); err != nil {
			return err
		}
		return errInvalidCredentials
	}
	if creds.Status != statusActive {
		// Only the holder of the password learns that the account is suspended.
		if err := recordEvent(ctx, m.q, "login_refused_suspended", &creds.ID, email, rm, nil); err != nil {
			return err
		}
		return m.accountSuspended(creds.StatusReason)
	}

	var (
		issued  issuedSession
		pending string
	)
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		if err := q.NoteSuccessfulLogin(ctx, creds.ID); err != nil {
			return fmt.Errorf("identity: recording a sign-in: %w", err)
		}
		if err := recordEvent(ctx, q, "login_succeeded", &creds.ID, email, rm, map[string]any{"second_step": creds.TOTPEnabled}); err != nil {
			return err
		}
		if m.hasher.Outdated(*creds.PasswordHash) {
			// The password is in hand; store it at today's cost.
			if stronger, err := m.hasher.Hash(ctx, in.Password); err == nil {
				if err := q.SetPasswordHashOnly(ctx, store.SetPasswordHashOnlyParams{ID: creds.ID, PasswordHash: &stronger}); err != nil {
					return fmt.Errorf("identity: storing a stronger password hash: %w", err)
				}
			}
		}
		if creds.TOTPEnabled {
			var err error
			pending, _, err = issueToken(ctx, q, creds.ID, purposePendingSignIn, ptrTo(authn.MethodPassword), nil, pendingSignInTTL)
			return err
		}
		var err error
		issued, err = m.startSession(ctx, tx, r, creds.ID, authn.MethodPassword, "")
		return err
	})
	if err != nil {
		return err
	}
	if creds.TOTPEnabled {
		m.setPendingCookie(w, pending)
		return httpx.JSON(w, http.StatusOK, secondStepFor(creds.HasPasskey))
	}
	m.clearPendingCookie(w, r)
	m.setSessionCookie(w, issued)
	return httpx.JSON(w, http.StatusOK, signedIn)
}

// knownNetwork returns the network a request comes from if the account has been
// signed in to from there lately, and nil otherwise.
//
// Attempts from a known network are counted by themselves, under the same limits.
// Otherwise anyone who knows a bidder's address could keep them from signing in for
// as long as they cared to go on failing, in the last minutes of an auction say.
func (m *Module) knownNetwork(ctx context.Context, email string, rm requestMeta) (*netip.Prefix, error) {
	network, ok := rm.network()
	if !ok {
		return nil, nil
	}
	known, err := m.q.HasSignedInFrom(ctx, store.HasSignedInFromParams{
		Email: emailKey(email), Network: network, Lookback: knownNetworkFor,
	})
	if err != nil {
		return nil, fmt.Errorf("identity: reading where an account signs in from: %w", err)
	}
	if !known {
		return nil, nil
	}
	return &network, nil
}

// checkLockout refuses a sign-in for an address that has failed too often: from the
// known network it is tried from, or from anywhere if there is none. The count is
// kept by address, so it is the same for an address without an account.
func (m *Module) checkLockout(ctx context.Context, email string, known *netip.Prefix) error {
	state, err := m.q.RecentLoginFailures(ctx, store.RecentLoginFailuresParams{
		Lookback: lockoutWindow, Email: emailKey(email), Network: known, MaxFailures: lockoutThreshold,
	})
	if err != nil {
		return fmt.Errorf("identity: reading the sign-in throttle: %w", err)
	}
	if state.Failures < lockoutThreshold || state.RemainingSeconds <= 0 {
		return nil
	}
	wait := time.Duration(state.RemainingSeconds * float64(time.Second))
	return apperr.TooManyRequests(wait, "Too many unsuccessful sign-in attempts. Try again in "+waitText(wait)+
		", or set a new password with \"Forgot your password?\".")
}

// noteFailedSignIn records a refused password. The event carries the address
// that was tried, which is what the throttle counts.
func (m *Module) noteFailedSignIn(ctx context.Context, email string, creds store.GetCredentialsRow, known bool, rm requestMeta) error {
	return pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		var userID *uuid.UUID
		if known {
			userID = &creds.ID
			err := q.NoteFailedLogin(ctx, store.NoteFailedLoginParams{ID: creds.ID, Threshold: lockoutThreshold, LockFor: lockoutWindow})
			if err != nil {
				return fmt.Errorf("identity: recording a failed sign-in: %w", err)
			}
		}
		return recordEvent(ctx, q, "login_failed", userID, email, rm, nil)
	})
}

type oneTimeCodeInput struct {
	Code string `json:"code"`
}

type recoveryCodeInput struct {
	Code string `json:"code"`
}

// completeMFAWithTOTP is the second step of a sign-in, with a code from the
// authenticator app.
func (m *Module) completeMFAWithTOTP(w http.ResponseWriter, r *http.Request) error {
	var in oneTimeCodeInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if !isSixDigits(in.Code) {
		return apperr.Validation(apperr.Field("code", "invalid", "Enter the six-digit code."))
	}
	return m.completeMFA(w, r, authn.MFATOTP, func(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (bool, error) {
		return m.verifyTOTP(ctx, tx, userID, in.Code)
	})
}

// completeMFAWithRecoveryCode is the second step with one of the codes issued
// when the authenticator was confirmed.
func (m *Module) completeMFAWithRecoveryCode(w http.ResponseWriter, r *http.Request) error {
	var in recoveryCodeInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if n := utf8.RuneCountInString(in.Code); n < 8 || n > 64 {
		return apperr.Validation(apperr.Field("code", "invalid", "Enter one of your recovery codes."))
	}
	return m.completeMFA(w, r, authn.MFARecoveryCode, func(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (bool, error) {
		used, err := m.useRecoveryCode(ctx, tx, userID, in.Code)
		if err != nil || !used {
			return false, err
		}
		return true, notifySecurity(ctx, tx, userID, "recovery_code_used", metaOf(r))
	})
}

// completeMFA finishes the sign-in that the pending cookie names, once check has
// accepted the second factor. A refusal still commits what it counted: the
// attempt against the pending sign-in and the event.
func (m *Module) completeMFA(w http.ResponseWriter, r *http.Request, method string,
	check func(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (bool, error)) error {
	ctx := r.Context()
	token, ok := m.pendingToken(r)
	if !ok {
		return apperr.Unauthenticated()
	}

	var (
		issued  issuedSession
		refusal error
	)
	err := pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		pending, state, err := findToken(ctx, q, token, purposePendingSignIn)
		if err != nil {
			return err
		}
		if state != tokenLive {
			refusal = apperr.Unauthenticated()
			return nil
		}
		if err := m.throttle(ctx, ratelimit.AuthAccount, "second-step:"+pending.UserID.String()); err != nil {
			return err
		}
		accepted, err := check(ctx, tx, pending.UserID)
		if err != nil {
			return err
		}
		if !accepted {
			attempts, err := q.CountAuthTokenAttempt(ctx, pending.ID)
			if err != nil {
				return fmt.Errorf("identity: counting a second-step attempt: %w", err)
			}
			if attempts >= maxTokenAttempts {
				// The pending sign-in is spent: the next answer is "start again".
				if _, err := consumeToken(ctx, q, pending.ID); err != nil {
					return err
				}
			}
			refusal = errInvalidSignInCode
			return recordEvent(ctx, q, "mfa_failed", &pending.UserID, "", metaOf(r), map[string]any{"method": method})
		}
		if _, err := consumeToken(ctx, q, pending.ID); err != nil {
			return err
		}
		// The account may have been suspended since its password was accepted.
		creds, err := q.GetCredentialsByID(ctx, pending.UserID)
		if err != nil {
			return fmt.Errorf("identity: reading the account of a pending sign-in: %w", err)
		}
		if creds.Status != statusActive {
			refusal = apperr.Unauthenticated()
			if creds.Status == statusSuspended {
				refusal = m.accountSuspended(creds.StatusReason)
			}
			return nil
		}
		first := authn.MethodPassword
		if pending.Target != nil && *pending.Target == authn.MethodRecovery {
			first = authn.MethodRecovery
		}
		if err := recordEvent(ctx, q, "mfa_succeeded", &pending.UserID, "", metaOf(r), map[string]any{"method": method}); err != nil {
			return err
		}
		issued, err = m.startSession(ctx, tx, r, pending.UserID, first, method)
		return err
	})
	if err != nil {
		return err
	}
	if refusal != nil {
		if code := refusal.(*apperr.Error).Code; code != errInvalidSignInCode.Code {
			m.clearPendingCookie(w, r)
		}
		return refusal
	}
	m.clearPendingCookie(w, r)
	m.setSessionCookie(w, issued)
	return httpx.JSON(w, http.StatusOK, signedIn)
}

func isSixDigits(code string) bool {
	if len(code) != 6 {
		return false
	}
	for i := range len(code) {
		if code[i] < '0' || code[i] > '9' {
			return false
		}
	}
	return true
}
