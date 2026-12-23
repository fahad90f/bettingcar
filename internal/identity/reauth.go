package identity

import (
	"fmt"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/identity/store"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// freshAuth is the contract's FreshAuth.
type freshAuth struct {
	FreshUntil time.Time `json:"fresh_until"`
}

type reauthInput struct {
	Password string  `json:"password"`
	Code     *string `json:"code"`
}

// reauthenticate gives the session a fresh verification with the password. A
// password alone is enough only for an account without a confirmed authenticator
// app; with one, the app's code is part of the proof.
func (m *Module) reauthenticate(w http.ResponseWriter, r *http.Request) error {
	var in reauthInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	var invalid problems
	if n := utf8.RuneCountInString(in.Password); n < 1 || n > maxPasswordLength {
		invalid.add("password", "invalid", "Enter your password.")
	}
	if in.Code != nil && !isSixDigits(*in.Code) {
		invalid.add("code", "invalid", "Enter the six-digit code.")
	}
	if err := invalid.err(); err != nil {
		return err
	}
	ctx := r.Context()
	p := principal(r)

	account, err := m.q.GetCredentials(ctx, p.Email)
	if err != nil {
		return fmt.Errorf("identity: reading credentials: %w", err)
	}
	if account.PasswordHash == nil {
		return errPasswordNotSet
	}
	matches, err := m.hasher.Verify(ctx, in.Password, account.PasswordHash)
	if err != nil {
		return err
	}
	if !matches {
		if err := recordEvent(ctx, m.q, "reauth_failed", &p.UserID, "", metaOf(r), map[string]any{"factor": "password"}); err != nil {
			return err
		}
		return errWrongPassword
	}
	if account.TOTPEnabled && in.Code == nil {
		return errCodeRequired
	}

	var (
		issued  issuedSession
		refusal error
		now     time.Time
	)
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		if account.TOTPEnabled {
			accepted, err := m.verifyTOTP(ctx, tx, p.UserID, *in.Code)
			if err != nil {
				return err
			}
			if !accepted {
				refusal = errInvalidCode
				return recordEvent(ctx, q, "reauth_failed", &p.UserID, "", metaOf(r), map[string]any{"factor": "totp"})
			}
			// The code is a second factor as well as a fresh proof.
			if err := m.deps.Auth.Sessions.MarkMFA(ctx, tx, p.SessionID, authn.MFATOTP); err != nil {
				return err
			}
		} else if err := m.deps.Auth.Sessions.MarkReauthenticated(ctx, tx, p.SessionID); err != nil {
			return err
		}
		if now, err = pg.ClockNow(ctx, tx); err != nil {
			return err
		}
		issued, err = m.rotateSession(ctx, tx, p.SessionID)
		return err
	})
	if err != nil {
		return err
	}
	if refusal != nil {
		return refusal
	}
	m.setSessionCookie(w, issued)
	return httpx.JSON(w, http.StatusOK, freshAuth{FreshUntil: now.Add(FreshWindow)})
}

type changePasswordInput struct {
	CurrentPassword     string `json:"current_password"`
	NewPassword         string `json:"new_password"`
	RevokeOtherSessions *bool  `json:"revoke_other_sessions"`
}

// changePassword replaces the password of an account that knows its current one.
func (m *Module) changePassword(w http.ResponseWriter, r *http.Request) error {
	var in changePasswordInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	var invalid problems
	if n := utf8.RuneCountInString(in.CurrentPassword); n < 1 || n > maxPasswordLength {
		invalid.add("current_password", "invalid", "Enter your current password.")
	}
	if fieldErr, ok := checkNewPassword("new_password", in.NewPassword); !ok {
		invalid = append(invalid, fieldErr)
	} else if in.NewPassword == in.CurrentPassword {
		invalid.add("new_password", "unchanged", "Choose a password you are not using now.")
	}
	if err := invalid.err(); err != nil {
		return err
	}
	ctx := r.Context()
	p := principal(r)

	account, err := m.q.GetCredentials(ctx, p.Email)
	if err != nil {
		return fmt.Errorf("identity: reading credentials: %w", err)
	}
	if account.PasswordHash == nil {
		return errPasswordNotSet
	}
	matches, err := m.hasher.Verify(ctx, in.CurrentPassword, account.PasswordHash)
	if err != nil {
		return err
	}
	if !matches {
		if err := recordEvent(ctx, m.q, "password_change_refused", &p.UserID, "", metaOf(r), nil); err != nil {
			return err
		}
		return errWrongPassword
	}
	hash, err := m.hasher.Hash(ctx, in.NewPassword)
	if err != nil {
		return fmt.Errorf("identity: hashing a password: %w", err)
	}
	revokeOthers := in.RevokeOtherSessions == nil || *in.RevokeOtherSessions

	var issued issuedSession
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		if err := q.SetPassword(ctx, store.SetPasswordParams{ID: p.UserID, PasswordHash: &hash}); err != nil {
			return fmt.Errorf("identity: storing the password: %w", err)
		}
		// A recovery link or a half-finished sign-in made with the old password
		// must not outlive it.
		if err := withdrawTokens(ctx, q, p.UserID, purposePasswordReset, purposePendingSignIn); err != nil {
			return err
		}
		revoked := int64(0)
		if revokeOthers {
			var err error
			if revoked, err = m.deps.Auth.Sessions.RevokeAllForUser(ctx, tx, p.UserID, p.SessionID, revokedPassword); err != nil {
				return err
			}
		}
		if err := recordEvent(ctx, q, "password_changed", &p.UserID, "", metaOf(r), map[string]any{"other_sessions_revoked": revoked}); err != nil {
			return err
		}
		if err := notifySecurity(ctx, tx, p.UserID, "password_changed", metaOf(r)); err != nil {
			return err
		}
		var err error
		issued, err = m.rotateSession(ctx, tx, p.SessionID)
		return err
	})
	if err != nil {
		return err
	}
	m.setSessionCookie(w, issued)
	return httpx.OK(w)
}
