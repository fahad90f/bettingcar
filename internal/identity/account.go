package identity

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/identity/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/secrets"
)

type accountSecurity struct {
	HasPassword            bool       `json:"has_password"`
	PasswordChangedAt      *time.Time `json:"password_changed_at"`
	TOTPEnabled            bool       `json:"totp_enabled"`
	PasskeyCount           int64      `json:"passkey_count"`
	RecoveryCodesRemaining int64      `json:"recovery_codes_remaining"`
}

// accountView is the contract's Account: what the account holder, and nobody
// else, is told about their own account.
type accountView struct {
	ID            uuid.UUID       `json:"id"`
	Email         string          `json:"email"`
	EmailVerified bool            `json:"email_verified"`
	PendingEmail  *string         `json:"pending_email"`
	Phone         *string         `json:"phone"`
	PhoneVerified bool            `json:"phone_verified"`
	DisplayName   string          `json:"display_name"`
	LegalName     *string         `json:"legal_name"`
	City          *string         `json:"city"`
	Security      accountSecurity `json:"security"`
	CreatedAt     time.Time       `json:"created_at"`
}

func (m *Module) loadAccount(ctx context.Context, id uuid.UUID) (accountView, error) {
	row, err := m.q.GetAccount(ctx, id)
	if err != nil {
		return accountView{}, fmt.Errorf("identity: reading the account: %w", err)
	}
	return accountView{
		ID:            row.ID,
		Email:         row.Email,
		EmailVerified: row.EmailVerifiedAt != nil,
		PendingEmail:  row.PendingEmail,
		Phone:         row.PhoneE164,
		PhoneVerified: row.PhoneVerifiedAt != nil,
		DisplayName:   row.DisplayName,
		LegalName:     row.LegalName,
		City:          row.City,
		Security: accountSecurity{
			HasPassword:            row.HasPassword,
			PasswordChangedAt:      row.PasswordChangedAt,
			TOTPEnabled:            row.TOTPEnabled,
			PasskeyCount:           row.PasskeyCount,
			RecoveryCodesRemaining: row.RecoveryCodesRemaining,
		},
		CreatedAt: row.CreatedAt,
	}, nil
}

func (m *Module) getAccount(w http.ResponseWriter, r *http.Request) error {
	account, err := m.loadAccount(r.Context(), principal(r).UserID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, account)
}

type accountPatch struct {
	DisplayName optional[string] `json:"display_name"`
	LegalName   optional[string] `json:"legal_name"`
	City        optional[string] `json:"city"`
}

// updateAccount changes the name or the city. Only what was sent changes; null
// clears a value that may be empty.
func (m *Module) updateAccount(w http.ResponseWriter, r *http.Request) error {
	var in accountPatch
	if err := decode(w, r, &in); err != nil {
		return err
	}
	var invalid problems
	if !in.DisplayName.Set && !in.LegalName.Set && !in.City.Set {
		invalid.add("", "empty", "Send at least one property to change.")
	}
	params := store.UpdateAccountParams{
		ID:             principal(r).UserID,
		SetDisplayName: in.DisplayName.Set, SetLegalName: in.LegalName.Set, SetCity: in.City.Set,
	}
	if in.DisplayName.Set {
		name, ok := cleanName(in.DisplayName.Value, 1, 80)
		if in.DisplayName.Null || !ok {
			invalid.add("display_name", "invalid", "Enter a name of 1 to 80 characters.")
		}
		params.DisplayName = name
	}
	if in.LegalName.Set && !in.LegalName.Null {
		name, ok := cleanName(in.LegalName.Value, 1, 120)
		if !ok {
			invalid.add("legal_name", "invalid", "Enter a name of 1 to 120 characters, or null to clear it.")
		}
		params.LegalName = &name
	}
	if in.City.Set && !in.City.Null {
		city, ok := cleanName(in.City.Value, 1, 80)
		if !ok {
			invalid.add("city", "invalid", "Enter a city of 1 to 80 characters, or null to clear it.")
		}
		params.City = &city
	}
	if err := invalid.err(); err != nil {
		return err
	}
	if err := m.q.UpdateAccount(r.Context(), params); err != nil {
		return fmt.Errorf("identity: updating the account: %w", err)
	}
	account, err := m.loadAccount(r.Context(), params.ID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, account)
}

// Bidder profile statuses, as stored in bidder_profiles.status.
const (
	bidderDraft     = "draft"
	bidderPending   = "pending"
	bidderApproved  = "approved"
	bidderRejected  = "rejected"
	bidderSuspended = "suspended"
)

var errBidderProfileLocked = apperr.Conflict("bidder_profile_locked",
	"Your application has been submitted and can no longer be changed.")

// bidderProfileView is the contract's BidderProfile. It has no place for the
// identity number: only its last four characters are ever read back.
type bidderProfileView struct {
	Status            string        `json:"status"`
	LegalName         *string       `json:"legal_name"`
	NationalIDLast4   *string       `json:"national_id_last4"`
	AddressLine       *string       `json:"address_line"`
	City              *string       `json:"city"`
	IDDocumentAssetID *uuid.UUID    `json:"id_document_asset_id"`
	SubmittedAt       *time.Time    `json:"submitted_at"`
	DecidedAt         *time.Time    `json:"decided_at"`
	DecisionReason    *string       `json:"decision_reason"`
	BidLimit          *money.Amount `json:"bid_limit"`
	Editable          bool          `json:"editable"`
}

func (m *Module) bidderView(row store.GetBidderProfileRow, staff bool) bidderProfileView {
	view := bidderProfileView{
		Status:            row.Status,
		LegalName:         row.LegalName,
		NationalIDLast4:   row.NationalIDLast4,
		AddressLine:       row.AddressLine,
		City:              row.City,
		IDDocumentAssetID: row.IDDocumentAssetID,
		SubmittedAt:       row.SubmittedAt,
		DecidedAt:         row.DecidedAt,
		BidLimit:          money.FromMinorPtr(row.BidLimitMinor, m.deps.Market.Market.Currency),
		Editable:          !staff && (row.Status == bidderDraft || row.Status == bidderRejected),
	}
	// The reason is for a decision that went against the applicant.
	if row.Status == bidderRejected || row.Status == bidderSuspended {
		view.DecisionReason = row.DecisionReason
	}
	return view
}

// getBidderProfile returns the caller's application to bid, or an empty draft
// when nothing was saved yet.
func (m *Module) getBidderProfile(w http.ResponseWriter, r *http.Request) error {
	p := principal(r)
	row, err := m.q.GetBidderProfile(r.Context(), p.UserID)
	if isNotFound(err) {
		row, err = store.GetBidderProfileRow{Status: bidderDraft}, nil
	}
	if err != nil {
		return fmt.Errorf("identity: reading the bidder profile: %w", err)
	}
	return httpx.JSON(w, http.StatusOK, m.bidderView(row, p.IsStaff))
}

type bidderProfileInput struct {
	LegalName         optional[string]    `json:"legal_name"`
	NationalIDNumber  *string             `json:"national_id_number"`
	AddressLine       optional[string]    `json:"address_line"`
	City              optional[string]    `json:"city"`
	IDDocumentAssetID optional[uuid.UUID] `json:"id_document_asset_id"`
}

// saveBidderProfile replaces the editable details of a draft. The identity number
// is encrypted as it arrives and is the one detail that an omission keeps.
func (m *Module) saveBidderProfile(w http.ResponseWriter, r *http.Request) error {
	var in bidderProfileInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	p := principal(r)
	// A staff account can never bid, so it has no application to fill in.
	if p.IsStaff {
		return errForbidden
	}

	var invalid problems
	text := func(field string, value optional[string], minLen, maxLen int) *string {
		if !value.Set {
			invalid.add(field, "required", "Send this property; use null for what is not known yet.")
			return nil
		}
		if value.Null {
			return nil
		}
		cleaned, ok := cleanName(value.Value, minLen, maxLen)
		if !ok {
			invalid.add(field, "invalid", fmt.Sprintf("Must be %d to %d characters.", minLen, maxLen))
			return nil
		}
		return &cleaned
	}
	params := store.SaveBidderProfileParams{
		UserID:      p.UserID,
		LegalName:   text("legal_name", in.LegalName, 2, 120),
		AddressLine: text("address_line", in.AddressLine, 5, 200),
		City:        text("city", in.City, 1, 80),
	}
	if !in.IDDocumentAssetID.Set {
		invalid.add("id_document_asset_id", "required", "Send this property; use null when no document is uploaded yet.")
	}
	params.IDDocumentAssetID = in.IDDocumentAssetID.ptr()

	if in.NationalIDNumber != nil {
		number := secrets.Normalize(*in.NationalIDNumber)
		if n := utf8.RuneCountInString(*in.NationalIDNumber); n < 5 || n > 32 || !identityNumberInput.MatchString(*in.NationalIDNumber) || !isIdentityNumber(number) {
			invalid.add("national_id_number", "invalid", "Enter the number as it appears on your identity document.")
		} else {
			params.SetNationalID = true
			// The additional data binds the ciphertext to this row and column.
			params.NationalIDEncrypted = m.deps.Keyring.Encrypt([]byte(number), nationalIDAAD(p.UserID))
			params.NationalIDHmac = m.deps.Keyring.BlindIndex(secrets.PurposeNationalID, number)
			params.NationalIDLast4 = ptrTo(secrets.Last4(number))
		}
	}
	if err := invalid.err(); err != nil {
		return err
	}

	ctx := r.Context()
	var saved store.GetBidderProfileRow
	err := pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		if err := q.EnsureBidderProfile(ctx, p.UserID); err != nil {
			return fmt.Errorf("identity: creating the bidder profile: %w", err)
		}
		current, err := q.LockBidderProfile(ctx, p.UserID)
		if err != nil {
			return fmt.Errorf("identity: reading the bidder profile: %w", err)
		}
		if current.Status != bidderDraft && current.Status != bidderRejected {
			return errBidderProfileLocked
		}
		if params.IDDocumentAssetID != nil {
			// Found only when the caller made the upload, as an identity document.
			_, err := q.GetOwnIdentityDocument(ctx, store.GetOwnIdentityDocumentParams{ID: *params.IDDocumentAssetID, OwnerUserID: p.UserID})
			if isNotFound(err) {
				return apperr.Validation(apperr.Field("id_document_asset_id", "invalid_asset",
					"Upload your identity document first, then use the upload it gives you."))
			}
			if err != nil {
				return fmt.Errorf("identity: reading the identity document: %w", err)
			}
		}
		if err := q.SaveBidderProfile(ctx, params); err != nil {
			return fmt.Errorf("identity: saving the bidder profile: %w", err)
		}
		after, err := q.LockBidderProfile(ctx, p.UserID)
		saved = store.GetBidderProfileRow(after)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, m.bidderView(saved, false))
}

// nationalIDAAD is the additional data of an encrypted identity number:
// "<table>.<column>:<primary key>", the form the test kit's FieldAAD documents.
func nationalIDAAD(userID uuid.UUID) []byte {
	return []byte("bidder_profiles.national_id:" + userID.String())
}

// identityNumberInput is the contract's pattern for an identity number as typed:
// letters and digits, with spaces and dashes between them.
var identityNumberInput = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 -]*[A-Za-z0-9]$`)

// isIdentityNumber accepts 5 to 32 letters and digits, which is what is left of
// an identity number once its spaces and dashes are gone.
func isIdentityNumber(normalized string) bool {
	if len(normalized) < 5 || len(normalized) > 32 {
		return false
	}
	for i := range len(normalized) {
		c := normalized[i]
		if (c < '0' || c > '9') && (c < 'A' || c > 'Z') {
			return false
		}
	}
	return true
}

// submitBidderProfile hands a complete draft to staff for a decision.
func (m *Module) submitBidderProfile(w http.ResponseWriter, r *http.Request) error {
	p := principal(r)
	if p.IsStaff {
		return errForbidden
	}
	// Applying to bid commits a person to pay: both contact details must be theirs.
	if missing := missingContact(p.EmailVerified, p.PhoneVerified); len(missing) > 0 {
		return verificationRequired(missing)
	}

	ctx := r.Context()
	var submitted store.GetBidderProfileRow
	err := pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		current, err := q.LockBidderProfile(ctx, p.UserID)
		if isNotFound(err) {
			// Nothing was saved: the draft is empty, and therefore incomplete.
			current, err = store.LockBidderProfileRow{Status: bidderDraft}, nil
		}
		if err != nil {
			return fmt.Errorf("identity: reading the bidder profile: %w", err)
		}
		if current.Status != bidderDraft {
			return errBidderProfileLocked
		}

		var incomplete problems
		if current.LegalName == nil {
			incomplete.add("legal_name", "required", "Enter your full name as on your identity document.")
		}
		if !current.HasNationalID {
			incomplete.add("national_id_number", "required", "Enter your national identity number.")
		}
		if current.AddressLine == nil {
			incomplete.add("address_line", "required", "Enter your address.")
		}
		if current.City == nil {
			incomplete.add("city", "required", "Enter your city.")
		}
		if current.IDDocumentAssetID == nil {
			incomplete.add("id_document_asset_id", "required", "Upload your identity document.")
		} else {
			document, err := q.GetOwnIdentityDocument(ctx, store.GetOwnIdentityDocumentParams{ID: *current.IDDocumentAssetID, OwnerUserID: p.UserID})
			switch {
			case isNotFound(err):
				incomplete.add("id_document_asset_id", "invalid_asset", "Upload your identity document again.")
			case err != nil:
				return fmt.Errorf("identity: reading the identity document: %w", err)
			case document.Status == "rejected" || document.Status == "removed" || document.ScanStatus == "infected":
				incomplete.add("id_document_asset_id", "rejected", "Your identity document was not accepted. Upload it again.")
			case document.Status != "ready" || (document.ScanStatus != "clean" && document.ScanStatus != "skipped_local"):
				incomplete.add("id_document_asset_id", "not_ready", "Your identity document is still being checked. Try again in a moment.")
			}
		}
		if len(incomplete) > 0 {
			refusal := apperr.Unprocessable("profile_incomplete", "Some details are missing from your application.")
			refusal.Fields = incomplete
			return refusal
		}

		if n, err := q.SubmitBidderProfile(ctx, p.UserID); err != nil || n != 1 {
			if err == nil {
				return errBidderProfileLocked
			}
			return fmt.Errorf("identity: submitting the bidder profile: %w", err)
		}
		err = audit.Record(ctx, tx, audit.Entry{
			ActorUserID: &p.UserID, ActorKind: audit.ActorUser, Action: "bidder.submitted",
			TargetType: audit.TargetBidderProfile, TargetID: p.UserID.String(),
			RequestID: httpx.RequestIDFrom(ctx), IP: httpx.ClientIPFrom(ctx),
		})
		if err != nil {
			return err
		}
		locked, err := q.LockBidderProfile(ctx, p.UserID)
		submitted = store.GetBidderProfileRow(locked)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, m.bidderView(submitted, false))
}

func missingContact(emailVerified, phoneVerified bool) []string {
	var missing []string
	if !emailVerified {
		missing = append(missing, "email")
	}
	if !phoneVerified {
		missing = append(missing, "phone")
	}
	return missing
}

// verificationRequired is the refusal authn gives for an unverified contact
// detail, worded for the application to bid.
func verificationRequired(missing []string) error {
	message := "Verify your email address and mobile number before you apply to bid."
	if len(missing) == 1 {
		switch missing[0] {
		case "email":
			message = "Verify your email address before you apply to bid."
		case "phone":
			message = "Verify your mobile number before you apply to bid."
		}
	}
	return apperr.Forbidden("verification_required", message).WithExtra("missing", missing)
}
