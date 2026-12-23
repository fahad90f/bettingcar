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
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/secrets"
)

type tokenInput struct {
	Token string `json:"token"`
}

// validTokenShape reports whether s could be a token from one of our links, which
// spares the database a lookup for anything else.
func validTokenShape(s string) bool {
	if len(s) < 20 || len(s) > 256 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		ok := c == '-' || c == '_' || (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
		if !ok {
			return false
		}
	}
	return true
}

// verifyEmail consumes the token of a confirmation link. It needs no session and
// makes none: the token proves control of a mailbox, not of the account.
func (m *Module) verifyEmail(w http.ResponseWriter, r *http.Request) error {
	var in tokenInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if !validTokenShape(in.Token) {
		return apperr.Validation(apperr.Field("token", "invalid", "This is not a confirmation token."))
	}
	ctx := r.Context()

	var (
		result struct {
			Purpose string  `json:"purpose"`
			Email   string  `json:"email"`
			Next    *string `json:"next"`
		}
		refusal error
	)
	err := pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		token, state, err := findToken(ctx, q, in.Token, purposeEmailVerify, purposeEmailChange)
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
		if _, err := consumeToken(ctx, q, token.ID); err != nil {
			return err
		}
		address := deref(token.Target)
		result.Purpose, result.Email, result.Next = token.Purpose, address, token.ReturnPath
		// A stored path is validated again on the way out: it is about to become
		// a redirect in somebody's browser.
		if result.Next != nil && !validReturnPath(*result.Next) {
			result.Next = nil
		}

		if token.Purpose == purposeEmailVerify {
			confirmed, err := q.MarkEmailVerified(ctx, store.MarkEmailVerifiedParams{ID: token.UserID, Email: address})
			if err != nil {
				return fmt.Errorf("identity: confirming an email address: %w", err)
			}
			// The account has moved to another address since the link was sent.
			if confirmed == 0 {
				refusal = errInvalidToken
				return nil
			}
			return recordEvent(ctx, q, "email_verified", &token.UserID, address, metaOf(r), nil)
		}

		// Somebody else may have registered the address while the link waited.
		taken, err := q.EmailTaken(ctx, store.EmailTakenParams{Email: address, ExceptID: token.UserID})
		if err != nil {
			return fmt.Errorf("identity: checking an email address: %w", err)
		}
		if taken {
			refusal = errInvalidToken
			return nil
		}
		changed, err := q.ChangeEmail(ctx, store.ChangeEmailParams{ID: token.UserID, Email: address})
		if err != nil {
			return fmt.Errorf("identity: changing an email address: %w", err)
		}
		if changed == 0 {
			refusal = errInvalidToken
			return nil
		}
		// Links sent to the old address must not work for the account any more.
		if err := withdrawTokens(ctx, q, token.UserID, purposePasswordReset, purposeEmailVerify, purposeEmailChange); err != nil {
			return err
		}
		if err := recordEvent(ctx, q, "email_changed", &token.UserID, address, metaOf(r), nil); err != nil {
			return err
		}
		return notifySecurity(ctx, tx, token.UserID, "email_changed", metaOf(r))
	})
	// The address was taken between the check and the change.
	if pg.IsUniqueViolation(err, "users_email_key") {
		return errInvalidToken
	}
	if err != nil {
		return err
	}
	if refusal != nil {
		return refusal
	}
	return httpx.JSON(w, http.StatusOK, result)
}

// resendEmailVerification replaces the confirmation link of the signed-in account
// and keeps the return path of the one it replaces.
func (m *Module) resendEmailVerification(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	p := principal(r)
	if p.EmailVerified {
		return errAlreadyVerified
	}
	out := dispatch{Channel: "email", Delivery: m.emailDelivery()}
	if out.Delivery == deliveryUnavailable {
		return httpx.JSON(w, http.StatusAccepted, out)
	}
	err := pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		next, err := q.LatestReturnPath(ctx, store.LatestReturnPathParams{UserID: p.UserID, Purpose: purposeEmailVerify})
		if err != nil && !isNotFound(err) {
			return fmt.Errorf("identity: reading the stored return path: %w", err)
		}
		if err := withdrawTokens(ctx, q, p.UserID, purposeEmailVerify); err != nil {
			return err
		}
		token, expires, err := issueToken(ctx, q, p.UserID, purposeEmailVerify, &p.Email, next, emailVerifyTTL)
		if err != nil {
			return err
		}
		out.ExpiresAt = &expires
		return m.queueEmail(ctx, tx, m.verifyEmailMessage(p.Email, p.DisplayName, p.UserID, token))
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusAccepted, out)
}

type emailChangeInput struct {
	NewEmail string `json:"new_email"`
}

// requestEmailChange sends a confirmation link to a new address. Nothing changes
// until verifyEmail consumes its token.
func (m *Module) requestEmailChange(w http.ResponseWriter, r *http.Request) error {
	var in emailChangeInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	address, ok := normalizeEmail(in.NewEmail)
	if !ok {
		return apperr.Validation(apperr.Field("new_email", "invalid", "Enter a valid email address."))
	}
	ctx := r.Context()
	p := principal(r)
	if emailKey(address) == emailKey(p.Email) {
		return errEmailUnchanged
	}
	taken, err := m.q.EmailTaken(ctx, store.EmailTakenParams{Email: address, ExceptID: p.UserID})
	if err != nil {
		return fmt.Errorf("identity: checking an email address: %w", err)
	}
	if taken {
		return errEmailTaken
	}
	out := dispatch{Channel: "email", Delivery: m.emailDelivery()}
	if out.Delivery == deliveryUnavailable {
		return httpx.JSON(w, http.StatusAccepted, out)
	}
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		if err := withdrawTokens(ctx, q, p.UserID, purposeEmailChange); err != nil {
			return err
		}
		token, expires, err := issueToken(ctx, q, p.UserID, purposeEmailChange, &address, nil, emailChangeTTL)
		if err != nil {
			return err
		}
		out.ExpiresAt = &expires
		if err := m.queueEmail(ctx, tx, m.emailChangeMessage(address, p.DisplayName, p.UserID, token)); err != nil {
			return err
		}
		if err := m.queueEmail(ctx, tx, m.emailChangeNotice(p.Email, p.DisplayName, p.UserID)); err != nil {
			return err
		}
		return recordEvent(ctx, q, "email_change_requested", &p.UserID, "", metaOf(r), nil)
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusAccepted, out)
}

type phoneStartInput struct {
	Phone string `json:"phone"`
}

// startPhoneVerification sends a six-digit code to a mobile number.
func (m *Module) startPhoneVerification(w http.ResponseWriter, r *http.Request) error {
	var in phoneStartInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if !e164.MatchString(in.Phone) {
		return apperr.Validation(apperr.Field("phone", "invalid", "Enter the number with its country code, such as +923001234567."))
	}
	ctx := r.Context()
	p := principal(r)

	out := dispatch{Channel: "sms", Delivery: m.smsDelivery()}
	err := pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		account, err := q.GetAccount(ctx, p.UserID)
		if err != nil {
			return fmt.Errorf("identity: reading the account: %w", err)
		}
		// Replacing a verified number hands the account's second contact to
		// whoever holds the session: that takes a fresh proof.
		replacesVerified := account.PhoneVerifiedAt != nil && deref(account.PhoneE164) != in.Phone
		if replacesVerified && !p.FreshWithin(FreshWindow) {
			return errReauth
		}
		if err := q.SetUnverifiedPhone(ctx, store.SetUnverifiedPhoneParams{ID: p.UserID, Phone: &in.Phone}); err != nil {
			return fmt.Errorf("identity: storing the mobile number: %w", err)
		}
		if err := withdrawTokens(ctx, q, p.UserID, purposePhoneCode); err != nil {
			return err
		}
		if out.Delivery == deliveryUnavailable {
			return nil
		}
		// The code is too short to be stored as a plain hash, and is found by its
		// account rather than by its value: see shortCodeHash.
		id, code := uuid.New(), newDigits(6)
		expires, err := m.createPhoneCode(ctx, q, id, p.UserID, in.Phone, code)
		if err != nil {
			return err
		}
		out.ExpiresAt = &expires
		return m.queueSMS(ctx, tx, m.phoneCodeMessage(in.Phone, p.UserID, code))
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusAccepted, out)
}

// verifyPhone checks the code that was sent and marks the number verified.
func (m *Module) verifyPhone(w http.ResponseWriter, r *http.Request) error {
	var in oneTimeCodeInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if !isSixDigits(in.Code) {
		return apperr.Validation(apperr.Field("code", "invalid", "Enter the six-digit code."))
	}
	ctx := r.Context()
	p := principal(r)

	var refusal error
	err := pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		pending, err := q.GetActiveAuthToken(ctx, store.GetActiveAuthTokenParams{UserID: p.UserID, Purpose: purposePhoneCode})
		if isNotFound(err) {
			refusal = errCodeExpired
			return nil
		}
		if err != nil {
			return fmt.Errorf("identity: reading the phone code: %w", err)
		}
		if pending.Expired || pending.Attempts >= maxTokenAttempts {
			refusal = errCodeExpired
			_, err := consumeToken(ctx, q, pending.ID)
			return err
		}
		if !secrets.ConstantTimeEqual(string(pending.TokenHash), string(m.shortCodeHash(purposePhoneCode, pending.ID, in.Code))) {
			refusal = errInvalidCode
			attempts, err := q.CountAuthTokenAttempt(ctx, pending.ID)
			if err != nil {
				return fmt.Errorf("identity: counting a phone code attempt: %w", err)
			}
			if attempts >= maxTokenAttempts {
				_, err = consumeToken(ctx, q, pending.ID)
			}
			return err
		}
		if _, err := consumeToken(ctx, q, pending.ID); err != nil {
			return err
		}
		// The caller has proved control of the number; only now may they learn
		// that another account holds it.
		if err := q.SetVerifiedPhone(ctx, store.SetVerifiedPhoneParams{ID: p.UserID, Phone: pending.Target}); err != nil {
			return err
		}
		return recordEvent(ctx, q, "phone_verified", &p.UserID, "", metaOf(r), nil)
	})
	if pg.IsUniqueViolation(err, "users_verified_phone_key") {
		// The transaction is gone, and with it the consumption of the code: spend
		// it on its own so that it cannot be tried again.
		if err := m.q.WithdrawAuthTokens(ctx, store.WithdrawAuthTokensParams{UserID: p.UserID, Purposes: []string{purposePhoneCode}}); err != nil {
			return fmt.Errorf("identity: withdrawing a phone code: %w", err)
		}
		return errPhoneInUse
	}
	if err != nil {
		return err
	}
	if refusal != nil {
		return refusal
	}
	return httpx.OK(w)
}

// createPhoneCode stores the hash of a phone code and returns when it expires.
func (m *Module) createPhoneCode(ctx context.Context, q *store.Queries, id, userID uuid.UUID, phone, code string) (time.Time, error) {
	row, err := q.CreateAuthToken(ctx, store.CreateAuthTokenParams{
		ID: id, UserID: userID, Purpose: purposePhoneCode, TokenHash: m.shortCodeHash(purposePhoneCode, id, code),
		Target: &phone, Ttl: phoneCodeTTL,
	})
	if err != nil {
		return time.Time{}, fmt.Errorf("identity: issuing a phone code: %w", err)
	}
	return row.ExpiresAt, nil
}
