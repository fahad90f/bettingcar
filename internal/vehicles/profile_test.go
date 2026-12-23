package vehicles_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

func profileBody(document any) map[string]any {
	return map[string]any{
		"seller_type":          "individual",
		"legal_name":           "Sana Javed",
		"business_name":        nil,
		"national_id_number":   sentinelNationalID,
		"address_line":         "House 27, Street 4, Phase 5, DHA",
		"city":                 "Lahore",
		"id_document_asset_id": document,
	}
}

func TestSellerProfile_SaveAndSubmit(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedUser(t)
	seller := h.SignIn(t, user)

	h.GET(t, "/v1/seller/profile").RequireStatus(t, http.StatusUnauthorized)
	empty := seller.GET(t, "/v1/seller/profile").RequireStatus(t, http.StatusOK)
	if str(t, empty.JSON, "status") != "draft" || at(t, empty.JSON, "editable") != true || at(t, empty.JSON, "legal_name") != nil {
		t.Errorf("an account that saved nothing has an empty draft: %s", empty.Body)
	}

	// Nothing saved yet: everything is missing.
	nothing := seller.POST(t, "/v1/seller/profile/submit", nil)
	requireCode(t, nothing, http.StatusUnprocessableEntity, "profile_incomplete")
	if got := fieldErrors(t, nothing); len(got) != 5 || got["id_document_asset_id"] != "required" || got["national_id_number"] != "required" {
		t.Errorf("errors of an empty profile = %v", got)
	}

	// A draft may be incomplete.
	partial := seller.PUT(t, "/v1/seller/profile", map[string]any{
		"seller_type": "dealer", "legal_name": "Sana Javed", "business_name": nil,
		"address_line": nil, "city": nil, "id_document_asset_id": nil,
	}).RequireStatus(t, http.StatusOK)
	if str(t, partial.JSON, "seller_type") != "dealer" || at(t, partial.JSON, "national_id_last4") != nil {
		t.Errorf("partial draft = %s", partial.Body)
	}
	incomplete := seller.POST(t, "/v1/seller/profile/submit", nil)
	requireCode(t, incomplete, http.StatusUnprocessableEntity, "profile_incomplete")
	if got := fieldErrors(t, incomplete); got["business_name"] != "required" || got["city"] != "required" {
		t.Errorf("a dealer must give a business name: %v", got)
	}

	// The identity document must have passed its checks.
	document := insertAsset(t, h, user.ID, uuid.Nil, asset{Purpose: "identity_document", Status: "processing", Scan: "pending"})
	saved := seller.PUT(t, "/v1/seller/profile", profileBody(document)).RequireStatus(t, http.StatusOK)
	if str(t, saved.JSON, "national_id_last4") != "3218" || str(t, saved.JSON, "id_document_asset_id") != document.String() {
		t.Errorf("saved profile = %s", saved.Body)
	}
	absent(t, "the saved profile", saved.Body, sentinelNationalID, sentinelNationalIDStored)
	notReady := seller.POST(t, "/v1/seller/profile/submit", nil)
	requireCode(t, notReady, http.StatusUnprocessableEntity, "profile_incomplete")
	if got := fieldErrors(t, notReady); len(got) != 1 || got["id_document_asset_id"] != "not_ready" {
		t.Errorf("errors while the document is being checked = %v", got)
	}
	exec(t, h, `UPDATE media_assets SET status = 'ready', scan_status = 'clean' WHERE id = $1`, document)

	// Leaving the number out keeps the one stored.
	body := profileBody(document)
	delete(body, "national_id_number")
	if kept := seller.PUT(t, "/v1/seller/profile", body).RequireStatus(t, http.StatusOK); str(t, kept.JSON, "national_id_last4") != "3218" {
		t.Errorf("leaving the identity number out cleared it: %s", kept.Body)
	}

	submitted := seller.POST(t, "/v1/seller/profile/submit", nil).RequireStatus(t, http.StatusOK)
	if str(t, submitted.JSON, "status") != "pending" || at(t, submitted.JSON, "editable") != false || at(t, submitted.JSON, "submitted_at") == nil {
		t.Errorf("submitted profile = %s", submitted.Body)
	}
	absent(t, "the submitted profile", submitted.Body, sentinelNationalID, sentinelNationalIDStored)
	if got := auditActions(t, h, "seller_profile", user.ID); !contains(got, "seller.profile_submitted") {
		t.Errorf("audit log = %v", got)
	}

	// With staff, the profile is locked.
	requireCode(t, seller.PUT(t, "/v1/seller/profile", profileBody(document)), http.StatusConflict, "seller_profile_locked")
	requireCode(t, seller.POST(t, "/v1/seller/profile/submit", nil), http.StatusConflict, "seller_profile_locked")

	// At rest the number is ciphertext bound to the account, with a blind index.
	var encrypted, index []byte
	scan(t, h, `SELECT national_id_encrypted, national_id_hmac FROM seller_profiles WHERE user_id = $1`, []any{user.ID}, &encrypted, &index)
	if strings.Contains(string(encrypted), sentinelNationalIDStored) {
		t.Fatal("the identity number is stored in clear")
	}
	if plain, err := h.Keyring.Decrypt(encrypted, testkit.FieldAAD("seller_profiles", "national_id", user.ID)); err != nil || string(plain) != sentinelNationalIDStored {
		t.Errorf("the identity number decrypts to %q (%v)", plain, err)
	}
	if string(index) != string(h.Keyring.BlindIndex("national_id", sentinelNationalID)) {
		t.Error("the blind index does not match the normalised number")
	}
}

func TestSellerProfile_Validation(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedUser(t)
	seller := h.SignIn(t, user)
	other := h.VerifiedUser(t)

	// An upload of another account, of another kind, or none at all.
	theirs := insertAsset(t, h, other.ID, uuid.Nil, asset{Purpose: "identity_document"})
	listing := newDraft(t, seller)
	photo := insertAsset(t, h, user.ID, listing.ID, asset{Slot: "front"})
	for name, document := range map[string]any{"another account's": theirs, "a photograph": photo, "unknown": uuid.New()} {
		refused := seller.PUT(t, "/v1/seller/profile", profileBody(document))
		requireCode(t, refused, http.StatusBadRequest, "validation_failed")
		if got := fieldErrors(t, refused); got["id_document_asset_id"] != "invalid_asset" {
			t.Errorf("%s document: errors = %v", name, got)
		}
	}

	invalid := seller.PUT(t, "/v1/seller/profile", map[string]any{
		"seller_type": "broker", "legal_name": "S", "business_name": nil, "national_id_number": "12",
		"address_line": "x", "city": "", "id_document_asset_id": "not-a-uuid",
	})
	requireCode(t, invalid, http.StatusBadRequest, "validation_failed")
	got := fieldErrors(t, invalid)
	for _, field := range []string{"seller_type", "legal_name", "national_id_number", "address_line", "city", "id_document_asset_id"} {
		if _, reported := got[field]; !reported {
			t.Errorf("no error for %s in %v", field, got)
		}
	}
	// Every property but the identity number must be sent, even when null.
	missing := seller.PUT(t, "/v1/seller/profile", map[string]any{"seller_type": "individual"})
	requireCode(t, missing, http.StatusBadRequest, "validation_failed")
	if got := fieldErrors(t, missing); got["legal_name"] != "required" || got["id_document_asset_id"] != "required" {
		t.Errorf("errors for missing properties = %v", got)
	}
	requireCode(t, seller.PUT(t, "/v1/seller/profile", map[string]any{"status": "verified"}), http.StatusBadRequest, "validation_failed")
	if got := seller.GET(t, "/v1/seller/profile"); str(t, got.JSON, "status") != "draft" || at(t, got.JSON, "legal_name") != nil {
		t.Errorf("a refused save stored something: %s", got.Body)
	}
}

func TestSellerProfile_SubmitNeedsVerifiedContact(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	unverified := h.SignIn(t, h.User(t))
	requireCode(t, unverified.POST(t, "/v1/seller/profile/submit", nil), http.StatusForbidden, "verification_required")
}

func TestSellerProfile_RejectedIsCorrectedAsADraft(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	exec(t, h, `UPDATE seller_profiles SET status = 'rejected', decision_reason = 'The name does not match the document.' WHERE user_id = $1`, user.ID)
	seller := h.SignIn(t, user)

	rejected := seller.GET(t, "/v1/seller/profile").RequireStatus(t, http.StatusOK)
	if str(t, rejected.JSON, "status") != "rejected" || str(t, rejected.JSON, "decision_reason") != "The name does not match the document." ||
		at(t, rejected.JSON, "editable") != true {
		t.Errorf("a rejected profile shows the reason and can be edited: %s", rejected.Body)
	}
	requireCode(t, seller.POST(t, "/v1/seller/profile/submit", nil), http.StatusConflict, "seller_profile_locked")

	document := insertAsset(t, h, user.ID, uuid.Nil, asset{Purpose: "identity_document"})
	body := profileBody(document)
	delete(body, "national_id_number")
	saved := seller.PUT(t, "/v1/seller/profile", body).RequireStatus(t, http.StatusOK)
	if str(t, saved.JSON, "status") != "draft" || at(t, saved.JSON, "decision_reason") != nil || at(t, saved.JSON, "decided_at") != nil {
		t.Errorf("saving a rejected profile makes it a draft again: %s", saved.Body)
	}
	seller.POST(t, "/v1/seller/profile/submit", nil).RequireStatus(t, http.StatusOK)
}

// A verified or suspended profile cannot be edited by its owner.
func TestSellerProfile_LockedOnceDecided(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)
	requireCode(t, seller.PUT(t, "/v1/seller/profile", profileBody(nil)), http.StatusConflict, "seller_profile_locked")
	verified := seller.GET(t, "/v1/seller/profile").RequireStatus(t, http.StatusOK)
	// The reason given with a verification is staff's own note.
	if str(t, verified.JSON, "status") != "verified" || at(t, verified.JSON, "decision_reason") != nil {
		t.Errorf("a verified profile: %s", verified.Body)
	}
}
