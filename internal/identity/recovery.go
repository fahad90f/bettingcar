package identity

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/identity/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/ratelimit"
	"github.com/fahad90f/bettingcar/internal/platform/secrets"
)

type recoveryStartInput struct {
	Email string `json:"email"`
}

// recoveryEmailJob is the payload of jobRecoveryEmail. UserID is nil when the
// address asked about has no active account: the job is enqueued all the same and
// does nothing.
type recoveryEmailJob struct {
	UserID    *uuid.UUID `json:"user_id"`
	ExpiresAt time.Time  `json:"expires_at"`
}

// startPasswordRecovery always gives the same answer in the same time, whether or
// not the address belongs to an account.
//
// The request itself does the same work either way: one lookup by address, one
// event and one job. Whether a link is made and sent is decided by the job, after
// the answer has gone out, so neither the body nor the duration of the response
// depends on the account.
func (m *Module) startPasswordRecovery(w http.ResponseWriter, r *http.Request) error {
	var in recoveryStartInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	email, ok := normalizeEmail(in.Email)
	if !ok {
		return apperr.Validation(apperr.Field("email", "invalid", "Enter a valid email address."))
	}
	ctx := r.Context()
	if err := m.throttle(ctx, ratelimit.Recovery, "recovery:"+emailKey(email)); err != nil {
		return err
	}

	// The delivery describes this deployment's mail sender, never the account.
	out := dispatch{Channel: "email", Delivery: m.emailDelivery()}
	err := pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		account, err := q.GetCredentials(ctx, email)
		if err != nil && !isNotFound(err) {
			return fmt.Errorf("identity: reading the account: %w", err)
		}
		known := err == nil
		now, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}
		payload := recoveryEmailJob{ExpiresAt: now.Add(passwordResetTTL)}
		// Recovery goes to active accounts only.
		if known && account.Status == statusActive {
			payload.UserID = &account.ID
		}
		if out.Delivery != deliveryUnavailable {
			out.ExpiresAt = &payload.ExpiresAt
			if _, err := jobs.Enqueue(ctx, tx, jobRecoveryEmail, payload); err != nil {
				return fmt.Errorf("identity: queueing a recovery link: %w", err)
			}
		}
		return recordEvent(ctx, q, "password_reset_requested", nil, email, metaOf(r), nil)
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusAccepted, out)
}

// sendRecoveryEmail is the handler of jobRecoveryEmail: it makes the recovery
// link for an active account and queues the email that carries it. Running it
// twice replaces the first link with a second, which is harmless.
func (m *Module) sendRecoveryEmail(ctx context.Context, job jobs.Job) error {
	var payload recoveryEmailJob
	if err := job.Decode(&payload); err != nil {
		return err
	}
	if payload.UserID == nil {
		return nil
	}
	return pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		account, err := q.GetCredentialsByID(ctx, *payload.UserID)
		if isNotFound(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("identity: reading the account: %w", err)
		}
		now, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}
		// Suspended or closed since the request, or the job ran too late to be of use.
		if account.Status != statusActive || !payload.ExpiresAt.After(now) {
			return nil
		}
		if err := withdrawTokens(ctx, q, account.ID, purposePasswordReset); err != nil {
			return err
		}
		token, hash := secrets.NewToken(linkTokenBytes)
		err = q.CreateAuthTokenExpiringAt(ctx, store.CreateAuthTokenExpiringAtParams{
			ID: uuid.New(), UserID: account.ID, Purpose: purposePasswordReset, TokenHash: hash, ExpiresAt: payload.ExpiresAt,
		})
		if err != nil {
			return fmt.Errorf("identity: issuing a recovery link: %w", err)
		}
		return m.queueEmail(ctx, tx, m.passwordResetMessage(account.Email, account.DisplayName, account.ID, token))
	})
}

type recoveryCompleteInput struct {
	Token       string `json:"token"`
	NewPassword string `json:"new_password"`
}

// completePasswordRecovery sets a new password with the token of a recovery link
// and ends every session of the account. It never signs in past a second factor.
func (m *Module) completePasswordRecovery(w http.ResponseWriter, r *http.Request) error {
	var in recoveryCompleteInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	var invalid problems
	if !validTokenShape(in.Token) {
		invalid.add("token", "invalid", "This is not a recovery token.")
	}
	if fieldErr, ok := checkNewPassword("new_password", in.NewPassword); !ok {
		invalid = append(invalid, fieldErr)
	}
	if err := invalid.err(); err != nil {
		return err
	}
	ctx := r.Context()
	// Hashed before the token is looked at, so that a valid token is not told
	// from an invalid one by how long the answer takes.
	hash, err := m.hasher.Hash(ctx, in.NewPassword)
	if err != nil {
		return fmt.Errorf("identity: hashing a password: %w", err)
	}

	var (
		issued     issuedSession
		pending    string
		secondStep *authResult
		refusal    error
	)
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		token, state, err := findToken(ctx, q, in.Token, purposePasswordReset)
		if err != nil {
			return err
		}
		switch state {
		case tokenUnknown:
			refusal = errInvalidToken
			return nil
		case tokenExpired:
			refusal = errTokenExpired
			return nil
		}
		account, err := q.GetCredentialsByID(ctx, token.UserID)
		if err != nil {
			return fmt.Errorf("identity: reading the account: %w", err)
		}
		if _, err := consumeToken(ctx, q, token.ID); err != nil {
			return err
		}
		if err := q.SetPassword(ctx, store.SetPasswordParams{ID: account.ID, PasswordHash: &hash}); err != nil {
			return fmt.Errorf("identity: storing the password: %w", err)
		}
		if err := q.ClearLoginFailures(ctx, account.ID); err != nil {
			return fmt.Errorf("identity: clearing the sign-in throttle: %w", err)
		}
		if err := withdrawTokens(ctx, q, account.ID, purposePasswordReset, purposePendingSignIn); err != nil {
			return err
		}
		// Whoever was signed in with the forgotten, or stolen, password is out.
		if _, err := m.deps.Auth.Sessions.RevokeAllForUser(ctx, tx, account.ID, uuid.Nil, revokedRecovery); err != nil {
			return err
		}
		// The event also lifts the sign-in throttle of the address: see
		// RecentLoginFailures.
		if err := recordEvent(ctx, q, "password_reset_completed", &account.ID, account.Email, metaOf(r), nil); err != nil {
			return err
		}
		if err := notifySecurity(ctx, tx, account.ID, "password_reset", metaOf(r)); err != nil {
			return err
		}
		if account.TOTPEnabled {
			step := secondStepFor(account.HasPasskey)
			secondStep = &step
			pending, _, err = issueToken(ctx, q, account.ID, purposePendingSignIn, ptrTo(authn.MethodRecovery), nil, pendingSignInTTL)
			return err
		}
		// No credential was presented, so the session is not a fresh verification
		// (authn records that for the recovery method).
		issued, err = m.startSession(ctx, tx, r, account.ID, authn.MethodRecovery, "")
		return err
	})
	if err != nil {
		return err
	}
	if refusal != nil {
		return refusal
	}
	if secondStep != nil {
		// The session cookie the browser may still hold belongs to a revoked
		// session, or to somebody else's account.
		m.setPendingCookie(w, pending)
		return httpx.JSON(w, http.StatusOK, *secondStep)
	}
	m.clearPendingCookie(w, r)
	m.setSessionCookie(w, issued)
	return httpx.JSON(w, http.StatusOK, signedIn)
}
