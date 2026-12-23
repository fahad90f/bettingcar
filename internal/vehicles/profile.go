package vehicles

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/secrets"
	"github.com/fahad90f/bettingcar/internal/vehicles/store"
)

// Seller profile statuses, as stored in seller_profiles.status.
const (
	sellerDraft     = "draft"
	sellerPending   = "pending"
	sellerVerified  = "verified"
	sellerRejected  = "rejected"
	sellerSuspended = "suspended"

	sellerIndividual = "individual"
	sellerDealer     = "dealer"
)

// sellerProfile is the contract's SellerProfile: the caller's own. The identity
// number appears as its last four characters only.
type sellerProfile struct {
	Status            string     `json:"status"`
	SellerType        string     `json:"seller_type"`
	LegalName         *string    `json:"legal_name"`
	BusinessName      *string    `json:"business_name"`
	NationalIDLast4   *string    `json:"national_id_last4"`
	AddressLine       *string    `json:"address_line"`
	City              *string    `json:"city"`
	IDDocumentAssetID *uuid.UUID `json:"id_document_asset_id"`
	SubmittedAt       *time.Time `json:"submitted_at"`
	DecidedAt         *time.Time `json:"decided_at"`
	DecisionReason    *string    `json:"decision_reason"`
	Editable          bool       `json:"editable"`
}

func sellerProfileOf(p store.SellerProfile) sellerProfile {
	doc := sellerProfile{
		Status: p.Status, SellerType: p.SellerType, LegalName: p.LegalName, BusinessName: p.BusinessName,
		NationalIDLast4: p.NationalIDLast4, AddressLine: p.AddressLine, City: p.City,
		IDDocumentAssetID: p.IDDocumentAssetID, SubmittedAt: p.SubmittedAt, DecidedAt: p.DecidedAt,
		Editable: p.Status == sellerDraft || p.Status == sellerRejected,
	}
	// The reason is for a refusal: one given with a verification is staff's own note.
	if p.Status == sellerRejected || p.Status == sellerSuspended {
		doc.DecisionReason = p.DecisionReason
	}
	return doc
}

// emptySellerProfile is what an account that has saved nothing is shown.
func emptySellerProfile() sellerProfile {
	return sellerProfile{Status: sellerDraft, SellerType: sellerIndividual, Editable: true}
}

func (m *Module) getSellerProfile(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	profile, err := store.New(m.deps.Pool).GetSellerProfile(r.Context(), who.UserID)
	if errors.Is(err, errNoRows) {
		return httpx.JSON(w, http.StatusOK, emptySellerProfile())
	}
	if err != nil {
		return fmt.Errorf("vehicles: reading the seller profile: %w", err)
	}
	return httpx.JSON(w, http.StatusOK, sellerProfileOf(profile))
}

// sellerProfileInput is the contract's SellerProfileInput.
type sellerProfileInput struct {
	SellerType        opt[string] `json:"seller_type"`
	LegalName         opt[string] `json:"legal_name"`
	BusinessName      opt[string] `json:"business_name"`
	NationalIDNumber  opt[string] `json:"national_id_number"`
	AddressLine       opt[string] `json:"address_line"`
	City              opt[string] `json:"city"`
	IDDocumentAssetID opt[string] `json:"id_document_asset_id"`
}

func (m *Module) saveSellerProfile(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	var in sellerProfileInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}

	var p problems
	required(&p, "seller_type", in.SellerType)
	required(&p, "legal_name", in.LegalName)
	required(&p, "business_name", in.BusinessName)
	required(&p, "address_line", in.AddressLine)
	required(&p, "city", in.City)
	required(&p, "id_document_asset_id", in.IDDocumentAssetID)

	sellerType := sellerIndividual
	if in.SellerType.set && in.SellerType.null {
		p.add("seller_type", "required", "Cannot be null.")
	} else if chosen := p.choice("seller_type", in.SellerType, sellerIndividual, sellerDealer); chosen != nil {
		sellerType = *chosen
	}
	params := store.UpsertSellerProfileDraftParams{
		UserID:            who.UserID,
		SellerType:        sellerType,
		LegalName:         p.text("legal_name", in.LegalName, 2, 120, false),
		BusinessName:      p.text("business_name", in.BusinessName, 2, 120, false),
		AddressLine:       p.text("address_line", in.AddressLine, 5, 200, false),
		City:              p.text("city", in.City, 1, 80, false),
		IDDocumentAssetID: p.id("id_document_asset_id", in.IDDocumentAssetID),
	}
	// A trading name belongs to a dealer.
	if sellerType == sellerIndividual {
		params.BusinessName = nil
	}
	nationalID := ""
	if usable(&p, "national_id_number", in.NationalIDNumber, false) {
		normalised, ok := normaliseIdentifier(in.NationalIDNumber.value, 5, 32)
		if !ok {
			p.add("national_id_number", "invalid_format", "Must be 5 to 32 letters and digits. Spaces and dashes are ignored.")
		}
		nationalID = normalised
	}
	if err := p.err(); err != nil {
		return err
	}

	var saved store.SellerProfile
	err = m.inTx(r.Context(), func(tx pgx.Tx) error {
		ctx, queries := r.Context(), store.New(tx)
		existing, err := queries.LockSellerProfile(ctx, who.UserID)
		switch {
		case errors.Is(err, errNoRows):
		case err != nil:
			return fmt.Errorf("vehicles: locking the seller profile: %w", err)
		case existing.Status != sellerDraft && existing.Status != sellerRejected:
			return errSellerProfileLocked
		}
		if params.IDDocumentAssetID != nil {
			if err := m.checkIdentityDocument(ctx, queries, *params.IDDocumentAssetID, who.UserID, false); err != nil {
				return err
			}
		}
		if saved, err = queries.UpsertSellerProfileDraft(ctx, params); err != nil {
			return fmt.Errorf("vehicles: saving the seller profile: %w", err)
		}
		if nationalID != "" {
			saved, err = queries.SetSellerNationalID(ctx, store.SetSellerNationalIDParams{
				UserID:              who.UserID,
				NationalIDEncrypted: m.seal(nationalID, "seller_profiles", columnNationalID, who.UserID),
				NationalIDHmac:      m.deps.Keyring.BlindIndex(secrets.PurposeNationalID, nationalID),
				NationalIDLast4:     ptr(secrets.Last4(nationalID)),
			})
			if err != nil {
				return fmt.Errorf("vehicles: storing the identity number: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, sellerProfileOf(saved))
}

// checkIdentityDocument makes sure the asset is an identity document the account
// uploaded itself. With passed it must also have finished its checks. The answer
// is a validation error on the property: an asset of another account is reported
// exactly like one that does not exist.
func (m *Module) checkIdentityDocument(ctx context.Context, queries *store.Queries, assetID, ownerID uuid.UUID, passed bool) error {
	asset, err := queries.GetOwnedAsset(ctx, store.GetOwnedAssetParams{ID: assetID, OwnerUserID: ownerID})
	invalid := apperr.Validation(apperr.Field("id_document_asset_id", "invalid_asset",
		"Must be an identity document you uploaded."))
	switch {
	case errors.Is(err, errNoRows):
		return invalid
	case err != nil:
		return fmt.Errorf("vehicles: reading the identity document: %w", err)
	case asset.Purpose != purposeIdentityDocument || asset.Status == assetRemoved || asset.Status == assetRejected:
		return invalid
	case passed && (asset.Status != assetReady || !scanPassed(asset.ScanStatus)):
		return errIdentityDocumentNotReady
	}
	return nil
}

// errIdentityDocumentNotReady is internal to this package: callers turn it into
// the answer their operation gives.
var errIdentityDocumentNotReady = errors.New("vehicles: the identity document has not passed its checks")

func (m *Module) submitSellerProfile(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	var submitted store.SellerProfile
	err = m.inTx(r.Context(), func(tx pgx.Tx) error {
		ctx, queries := r.Context(), store.New(tx)
		profile, err := queries.LockSellerProfile(ctx, who.UserID)
		switch {
		case errors.Is(err, errNoRows):
			// Nothing saved yet: an empty draft, and everything is missing.
			profile = store.SellerProfile{UserID: who.UserID, Status: sellerDraft, SellerType: sellerIndividual}
		case err != nil:
			return fmt.Errorf("vehicles: locking the seller profile: %w", err)
		case profile.Status != sellerDraft:
			return errSellerProfileLocked
		}

		var missing []apperr.FieldError
		need := func(field, code, message string) { missing = append(missing, apperr.Field(field, code, message)) }
		if profile.LegalName == nil {
			need("legal_name", "required", "Enter your full name as on your identity document.")
		}
		if profile.SellerType == sellerDealer && profile.BusinessName == nil {
			need("business_name", "required", "Enter the trading name of the dealership.")
		}
		if profile.NationalIDHmac == nil {
			need("national_id_number", "required", "Enter your national identity number.")
		}
		if profile.AddressLine == nil {
			need("address_line", "required", "Enter your address.")
		}
		if profile.City == nil {
			need("city", "required", "Enter your city.")
		}
		if profile.IDDocumentAssetID == nil {
			need("id_document_asset_id", "required", "Upload your identity document.")
		} else {
			err := m.checkIdentityDocument(ctx, queries, *profile.IDDocumentAssetID, who.UserID, true)
			switch {
			case errors.Is(err, errIdentityDocumentNotReady):
				need("id_document_asset_id", "not_ready", "Your identity document is still being checked, or was refused. Wait a moment, or upload it again.")
			case err != nil:
				if _, validation := apperr.As(err); !validation {
					return err
				}
				need("id_document_asset_id", "invalid_asset", "Upload your identity document again.")
			}
		}
		if len(missing) > 0 {
			return withFields(errProfileIncomplete, missing)
		}

		if submitted, err = queries.MarkSellerProfileSubmitted(ctx, who.UserID); err != nil {
			return fmt.Errorf("vehicles: submitting the seller profile: %w", err)
		}
		return who.audited(ctx, tx, actionSellerProfileSubmitted, audit.TargetSellerProfile, who.UserID.String(),
			map[string]any{"seller_type": submitted.SellerType})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, sellerProfileOf(submitted))
}

// sellerStanding reads where the account stands as a seller: its profile status,
// or "" when it has saved none.
func sellerStanding(ctx context.Context, q pg.DBTX, userID uuid.UUID) (string, error) {
	status, err := store.New(q).GetSellerStatus(ctx, userID)
	if errors.Is(err, errNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("vehicles: reading the seller profile status: %w", err)
	}
	return status, nil
}

// requireSubmittedProfile is the bar for handing anything to staff: the profile
// must have been submitted, and must not be suspended.
func requireSubmittedProfile(ctx context.Context, q pg.DBTX, userID uuid.UUID) error {
	status, err := sellerStanding(ctx, q, userID)
	switch {
	case err != nil:
		return err
	case status == sellerSuspended:
		return errSellerSuspended
	case status != sellerPending && status != sellerVerified:
		return errSellerProfileRequired
	}
	return nil
}

func ptr[T any](v T) *T { return &v }

// withFields returns a copy of a declared refusal that names what to correct.
func withFields(refusal *apperr.Error, fields []apperr.FieldError) *apperr.Error {
	named := refusal.Wrap(nil)
	named.Fields = fields
	return named
}
