package vehicles_test

import (
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

func TestSubmitListing(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)
	d := completeDraft(t, h, user, seller, sentinelChassis, sentinelRegistration)
	terms := sellerTermsVersion(t, h)

	// The acceptance of the seller terms is part of the act of submitting.
	requireCode(t, seller.POST(t, d.Path+"/submit", map[string]any{"version": d.Version}, testkit.NoContract()),
		http.StatusUnprocessableEntity, "terms_acceptance_required")
	requireCode(t, seller.POST(t, d.Path+"/submit", map[string]any{"version": d.Version, "accept_seller_terms_version": "0.0-old"}),
		http.StatusUnprocessableEntity, "terms_version_mismatch")
	requireCode(t, seller.POST(t, d.Path+"/submit", map[string]any{"version": d.Version + 5, "accept_seller_terms_version": terms}),
		http.StatusConflict, "version_conflict")
	requireCode(t, seller.POST(t, d.Path+"/resubmit", map[string]any{"version": d.Version, "accept_seller_terms_version": terms}),
		http.StatusConflict, "listing_not_editable")

	submitted := d.submit(t, h, seller).RequireStatus(t, http.StatusOK)
	if str(t, submitted.JSON, "status") != "submitted" || num(t, submitted.JSON, "revision") != 1 {
		t.Fatalf("after submission: %s", submitted.Body)
	}
	if str(t, submitted.JSON, "terms", "accepted_version") != terms || at(t, submitted.JSON, "terms", "accepted_at") == nil ||
		at(t, submitted.JSON, "submitted_at") == nil {
		t.Errorf("the acceptance and the time of submission are on the listing: %s", submitted.Body)
	}
	actions := at(t, submitted.JSON, "actions").(map[string]any)
	if actions["edit"] != false || actions["submit"] != false || actions["withdraw"] != true || actions["delete"] != false {
		t.Errorf("actions of a submitted listing = %v", actions)
	}
	absent(t, "the submitted listing", submitted.Body, sentinelChassis, sentinelRegistration, sentinelRegistrationStored)

	// Recorded with its version and time, for the account.
	if n := count(t, h, `
		SELECT count(*) FROM terms_acceptances a JOIN terms_versions v ON v.id = a.terms_version_id
		WHERE a.user_id = $1 AND v.kind = 'seller_terms' AND v.version = $2 AND a.accepted_at IS NOT NULL`, user.ID, terms); n != 1 {
		t.Errorf("%d seller terms acceptances recorded, want 1", n)
	}
	if got := auditActions(t, h, "listing", d.ID); !contains(got, "listing.submitted") {
		t.Errorf("audit log = %v, want listing.submitted", got)
	}
	if notices(t, h, user.ID, "listing_submitted") != 1 {
		t.Error("the seller was not told that the listing was received")
	}

	// From here on the details are with staff.
	requireCode(t, seller.PATCH(t, d.Path, map[string]any{"version": d.Version, "specification": map[string]any{"make": "Toyota"}}),
		http.StatusConflict, "listing_not_editable")
	requireCode(t, seller.PUT(t, d.Path+"/findings", map[string]any{"version": d.Version, "findings": []any{}}),
		http.StatusConflict, "listing_not_editable")
	requireCode(t, seller.POST(t, d.Path+"/submit", map[string]any{"version": d.Version, "accept_seller_terms_version": terms}),
		http.StatusConflict, "listing_not_editable")
	requireCode(t, seller.DELETE(t, d.Path), http.StatusConflict, "listing_not_deletable")
}

func TestSubmitListing_IncompleteListsWhatIsMissing(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)
	d := newDraft(t, seller)
	// An agent selling a registered car that was in an accident, with a reserve
	// below the opening bid, one photograph still processing and none of the rest.
	d.save(t, seller, map[string]any{
		"authority":      map[string]any{"authority_to_sell": "authorised_agent"},
		"identification": map[string]any{"registration_status": "registered"},
		"specification":  map[string]any{"make": "Honda", "model": "Civic", "year": 2022},
		"history":        map[string]any{"accident_history": "declared", "lien_status": "none_declared"},
		"reserve":        map[string]any{"reserve_choice": "reserve", "reserve": "7000000", "proposed_opening_bid": "7900000"},
	})
	insertAsset(t, h, user.ID, d.ID, asset{Slot: "odometer", Category: "interior", Status: "processing"})
	insertAsset(t, h, user.ID, d.ID, asset{Slot: "dashboard", Category: "interior", Status: "rejected"})

	refused := d.submit(t, h, seller)
	requireCode(t, refused, http.StatusUnprocessableEntity, "listing_incomplete")
	got := fieldErrors(t, refused)
	want := map[string]string{
		"authority.ownership_document":       "required",
		"authority.authority_document":       "required",
		"identification.chassis_number":      "required",
		"identification.registration_number": "required",
		"specification.body_type":            "required",
		"specification.fuel_type":            "required",
		"specification.transmission":         "required",
		"specification.exterior_color":       "required",
		"specification.mileage_km":           "required",
		"history.disclosures.accident":       "required",
		"photos.front_three_quarter":         "required",
		"photos.odometer":                    "processing",
		"photos.dashboard":                   "required",
		"collection.pickup_city":             "required",
		"collection.pickup_address":          "required",
		"reserve.reserve":                    "below_opening_bid",
	}
	for field, code := range want {
		if got[field] != code {
			t.Errorf("errors[%s] = %q, want %q", field, got[field], code)
		}
	}
	if _, reported := got["specification.make"]; reported {
		t.Errorf("what is present is not reported: %v", got)
	}
	sections := at(t, refused.JSON, "completeness", "sections").(map[string]any)
	if at(t, refused.JSON, "completeness", "complete") != false || at(t, sections, "condition", "complete") != true ||
		at(t, sections, "reserve", "complete") != false || len(list(t, sections, "photos", "missing")) != len(requiredSlots(h)) {
		t.Errorf("completeness gives the same picture by section: %v", sections)
	}
	if got := seller.GET(t, d.Path); str(t, got.JSON, "status") != "draft" || num(t, got.JSON, "revision") != 0 {
		t.Errorf("a refused submission changes nothing: %s", got.Body)
	}
}

func TestSubmitListing_ContactDetailsRefused(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)
	d := completeDraft(t, h, user, seller, randomChassis(), "LEC-4455")

	for field, text := range map[string]string{
		"history.seller_description":      "Lovely car. Call me on 0300 1234567 for a quick deal.",
		"history.known_faults_summary":    "None. Details at www.example-cars.pk/civic",
		"history.service_history_summary": "Ask for the invoices: seller.direct@example.com",
		"authority.ownership_notes":       "WhatsApp +92 321 7654321 before bidding.",
		"collection.viewing_notes":        "Message me on wa.me/923001234567 to arrange.",
	} {
		section, property, _ := cut(field)
		original := at(t, seller.GET(t, d.Path).JSON, section, property)
		d.save(t, seller, map[string]any{section: map[string]any{property: text}})
		refused := d.submit(t, h, seller)
		requireCode(t, refused, http.StatusUnprocessableEntity, "listing_incomplete")
		if got := fieldErrors(t, refused); got[field] != "contact_details" || len(got) != 1 {
			t.Errorf("%s with %q: errors = %v, want the one field with contact_details", field, text, got)
		}
		if at(t, refused.JSON, "completeness", "sections", section, "complete") != false {
			t.Errorf("%s: the section is not complete while it carries contact details", field)
		}
		d.save(t, seller, map[string]any{section: map[string]any{property: original}})
	}
	// Ordinary writing with numbers in it is not a contact detail.
	d.save(t, seller, map[string]any{"history": map[string]any{
		"service_history_summary": "Serviced at 10,000 km, 20,000 km and 36,900 km in 2023, 2024 and 2026. 1.5 litre engine, invoice no. 48213.",
	}})
	d.submit(t, h, seller).RequireStatus(t, http.StatusOK)
}

// What is attached to a listing is published as well, so it follows the same rule;
// what an inspection found is not the seller's to correct and does not stop them.
func TestSubmitListing_ContactDetailsInEvidenceRefused(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)
	d := completeDraft(t, h, user, seller, randomChassis(), "LEC-4456")

	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.Pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, sql := range []string{`DELETE FROM condition_findings WHERE listing_id = $1`, `DELETE FROM service_records WHERE listing_id = $1`, `DELETE FROM disclosures WHERE listing_id = $1`} {
		exec(sql, d.ID)
	}
	exec(`INSERT INTO condition_findings (listing_id, seq, area, finding, severity, description, source) VALUES
		($1, 1, 'Bonnet', 'Stone chips', 'minor', 'Photographs from me: 0300 1234567', 'seller_statement')`, d.ID)
	exec(`INSERT INTO service_records (listing_id, provider, summary, source) VALUES
		($1, 'www.example-garage.pk', 'Oil change', 'seller_statement')`, d.ID)
	exec(`INSERT INTO disclosures (listing_id, kind, description, source) VALUES
		($1, 'modification', 'Ask seller.direct@example.com about the wheels', 'seller_statement')`, d.ID)

	refused := d.submit(t, h, seller)
	requireCode(t, refused, http.StatusUnprocessableEntity, "listing_incomplete")
	got := fieldErrors(t, refused)
	for _, field := range []string{"condition.findings.0.description", "history.service_records.0.provider", "history.disclosures.0.description"} {
		if got[field] != "contact_details" {
			t.Errorf("%s: %q, want contact_details (all: %v)", field, got[field], got)
		}
	}
	if len(got) != 3 {
		t.Errorf("errors = %v, want exactly three", got)
	}

	exec(`UPDATE condition_findings SET description = 'Two, on the leading edge' WHERE listing_id = $1`, d.ID)
	exec(`UPDATE service_records SET provider = 'Dealer workshop, Lahore' WHERE listing_id = $1`, d.ID)
	exec(`UPDATE disclosures SET description = 'Aftermarket wheels, 17 inch' WHERE listing_id = $1`, d.ID)
	d.submit(t, h, seller).RequireStatus(t, http.StatusOK)
}

// cut splits "section.property".
func cut(field string) (section, property string, ok bool) {
	for i := range len(field) {
		if field[i] == '.' {
			return field[:i], field[i+1:], true
		}
	}
	return field, "", false
}

func TestSubmitListing_NeedsVerifiedContactAndSellerProfile(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	terms := sellerTermsVersion(t, h)

	// Neither the email address nor the mobile number is verified.
	unverified := h.SignIn(t, h.User(t))
	u := newDraft(t, unverified)
	requireCode(t, unverified.POST(t, u.Path+"/submit", map[string]any{"version": u.Version, "accept_seller_terms_version": terms}),
		http.StatusForbidden, "verification_required")

	// Verified, but no seller profile was ever submitted.
	user := h.VerifiedUser(t)
	seller := h.SignIn(t, user)
	d := completeDraft(t, h, user, seller, randomChassis(), "LED-6677")
	requireCode(t, d.submit(t, h, seller), http.StatusConflict, "seller_profile_required")
	exec(t, h, `INSERT INTO seller_profiles (user_id, status) VALUES ($1, 'rejected')`, user.ID)
	requireCode(t, d.submit(t, h, seller), http.StatusConflict, "seller_profile_required")

	// A pending profile is enough to submit; approval waits for its verification.
	exec(t, h, `UPDATE seller_profiles SET status = 'pending', submitted_at = now() WHERE user_id = $1`, user.ID)
	d.submit(t, h, seller).RequireStatus(t, http.StatusOK)

	exec(t, h, `UPDATE seller_profiles SET status = 'suspended' WHERE user_id = $1`, user.ID)
	suspended := h.Listing(t, user, testkit.ListingOptions{Status: testkit.ListingChangesRequested})
	requireCode(t, seller.POST(t, "/v1/seller/listings/"+suspended.ID.String()+"/resubmit",
		map[string]any{"version": 1, "accept_seller_terms_version": terms}), http.StatusForbidden, "forbidden")
}

func TestSubmitListing_DuplicateVehicle(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	firstUser, secondUser := h.VerifiedSeller(t), h.VerifiedSeller(t)
	first, second := h.SignIn(t, firstUser), h.SignIn(t, secondUser)
	chassis := randomChassis()

	a := completeDraft(t, h, firstUser, first, chassis, "LEE-1001")
	// The same chassis number typed differently, under another account.
	b := completeDraft(t, h, secondUser, second, chassis[:5]+"-"+chassis[5:11]+" "+chassis[11:], "LEE-2002")
	a.submit(t, h, first).RequireStatus(t, http.StatusOK)

	refused := b.submit(t, h, second)
	requireCode(t, refused, http.StatusConflict, "duplicate_vehicle")
	absent(t, "the duplicate refusal", refused.Body, chassis, firstUser.Email, firstUser.DisplayName, a.ID.String())
	if got := second.GET(t, b.Path); str(t, got.JSON, "status") != "draft" {
		t.Errorf("the refused listing stays a draft: %s", got.Body)
	}

	// Once the first listing has ended, the vehicle can be listed again.
	first.POST(t, a.Path+"/withdraw", nil).RequireStatus(t, http.StatusOK)
	b.submit(t, h, second).RequireStatus(t, http.StatusOK)
}

// Two sellers submit the same vehicle at the same moment: exactly one listing
// becomes active, whichever request the database serves first.
func TestSubmitListing_DuplicateVehicle_Concurrent(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	chassis := randomChassis()
	const contenders = 6

	type contender struct {
		client *testkit.Client
		draft  draft
	}
	var all []contender
	for i := range contenders {
		user := h.VerifiedSeller(t)
		client := h.SignIn(t, user)
		all = append(all, contender{client, completeDraft(t, h, user, client, chassis, "LEF-"+string(rune('1'+i))+"000")})
	}
	terms := sellerTermsVersion(t, h)

	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make([]*testkit.Response, contenders)
	for i, c := range all {
		wg.Go(func() {
			<-start
			results[i] = c.client.POST(t, c.draft.Path+"/submit", map[string]any{
				"version": c.draft.Version, "accept_seller_terms_version": terms,
			})
		})
	}
	close(start)
	wg.Wait()

	accepted := 0
	for _, result := range results {
		switch {
		case result.Status == http.StatusOK:
			accepted++
		case result.Status == http.StatusConflict && result.Code() == "duplicate_vehicle":
		default:
			t.Errorf("a contender got %d %q: %s", result.Status, result.Code(), result.Body)
		}
	}
	if accepted != 1 {
		t.Errorf("%d submissions were accepted, want exactly 1", accepted)
	}
	if n := count(t, h, `SELECT count(*) FROM listings WHERE vin_hmac = $1 AND status = 'submitted'`,
		h.Keyring.BlindIndex("vin", chassis)); n != 1 {
		t.Errorf("%d active listings of the vehicle, want 1", n)
	}
}

func TestResubmitListing(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)
	d := completeDraft(t, h, user, seller, randomChassis(), "LEG-3131")
	d.submit(t, h, seller).RequireStatus(t, http.StatusOK)
	terms := sellerTermsVersion(t, h)

	// Nothing to resubmit until a reviewer has asked for changes.
	requireCode(t, seller.POST(t, d.Path+"/resubmit", map[string]any{"version": d.Version, "accept_seller_terms_version": terms}),
		http.StatusConflict, "listing_not_editable")

	reviewer := h.SignIn(t, h.Staff(t, "reviewer"))
	reviewer.POST(t, "/v1/admin/listings/"+d.ID.String()+"/review", map[string]any{
		"decision": "changes_requested", "reason": "Two points need correcting before this can be approved.",
		"items": []any{
			map[string]any{"section": "photos", "message": "The odometer photograph is out of focus. Please retake it."},
			map[string]any{"section": "history", "message": "Please say whether the bumper repair involved structural work."},
		},
	}).RequireStatus(t, http.StatusOK)

	back := seller.GET(t, d.Path).RequireStatus(t, http.StatusOK)
	reviews := list(t, back.JSON, "reviews")
	if str(t, back.JSON, "status") != "changes_requested" || len(reviews) != 1 || len(list(t, reviews[0], "items")) != 2 ||
		str(t, reviews[0], "items", 0, "section") != "photos" || at(t, back.JSON, "actions", "resubmit") != true {
		t.Fatalf("the seller sees the request for changes by section: %s", back.Body)
	}
	if _, named := reviews[0].(map[string]any)["reviewer"]; named {
		t.Error("the reviewer is not named to the seller")
	}
	d.Version = num(t, back.JSON, "version")

	// The listing is the seller's to edit again, and goes back as a new revision.
	d.save(t, seller, map[string]any{"history": map[string]any{"known_faults_summary": "Front bumper replaced in 2023; no structural work."}})
	resubmitted := seller.POST(t, d.Path+"/resubmit", map[string]any{"version": d.Version, "accept_seller_terms_version": terms}).
		RequireStatus(t, http.StatusOK)
	if str(t, resubmitted.JSON, "status") != "submitted" || num(t, resubmitted.JSON, "revision") != 2 {
		t.Errorf("after resubmission: %s", resubmitted.Body)
	}
	if got := auditActions(t, h, "listing", d.ID); !contains(got, "listing.resubmitted") {
		t.Errorf("audit log = %v, want listing.resubmitted", got)
	}
}

func TestWithdrawListing(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)

	d := newDraft(t, seller)
	requireCode(t, seller.POST(t, d.Path+"/withdraw", nil), http.StatusConflict, "listing_not_withdrawable")

	for _, status := range []string{testkit.ListingSubmitted, testkit.ListingChangesRequested, testkit.ListingApproved} {
		listing := h.Listing(t, user, testkit.ListingOptions{Status: status})
		path := "/v1/seller/listings/" + listing.ID.String()
		withdrawn := seller.POST(t, path+"/withdraw", nil).RequireStatus(t, http.StatusOK)
		if str(t, withdrawn.JSON, "status") != "withdrawn" || at(t, withdrawn.JSON, "closed_reason") == nil ||
			at(t, withdrawn.JSON, "actions", "relist") != true {
			t.Errorf("withdrawing a %s listing: %s", status, withdrawn.Body)
		}
		if got := auditActions(t, h, "listing", listing.ID); !contains(got, "listing.withdrawn") {
			t.Errorf("audit log of the %s listing = %v, want listing.withdrawn", status, got)
		}
		requireCode(t, seller.POST(t, path+"/withdraw", nil), http.StatusConflict, "listing_not_withdrawable")
	}
}

func TestRelistListing(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)
	d := completeDraft(t, h, user, seller, sentinelChassis, sentinelRegistration)
	closeup := insertAsset(t, h, user.ID, d.ID, asset{Category: "faults"})
	saved := seller.PUT(t, d.Path+"/findings", map[string]any{"version": d.Version, "findings": []any{
		map[string]any{"area": "Left rear door", "finding": "Paint scratch", "severity": "minor", "closeup_asset_id": closeup},
	}}).RequireStatus(t, http.StatusOK)
	d.Version = num(t, saved.JSON, "version")
	saved = seller.PUT(t, d.Path+"/disclosures", map[string]any{"version": d.Version, "disclosures": []any{
		map[string]any{"kind": "repaint", "description": "Rear bumper refinished in 2024."},
	}}).RequireStatus(t, http.StatusOK)
	d.Version = num(t, saved.JSON, "version")

	// Only an ended listing can be relisted.
	requireCode(t, seller.POST(t, d.Path+"/relist", nil), http.StatusConflict, "listing_not_relistable")
	d.submit(t, h, seller).RequireStatus(t, http.StatusOK)
	requireCode(t, seller.POST(t, d.Path+"/relist", nil), http.StatusConflict, "listing_not_relistable")
	seller.POST(t, d.Path+"/withdraw", nil).RequireStatus(t, http.StatusOK)
	before := seller.GET(t, d.Path).RequireStatus(t, http.StatusOK)

	relisted := seller.POST(t, d.Path+"/relist", nil).RequireStatus(t, http.StatusCreated)
	newID := uuid.MustParse(str(t, relisted.JSON, "id"))
	if newID == d.ID || str(t, relisted.JSON, "status") != "draft" || num(t, relisted.JSON, "revision") != 0 ||
		str(t, relisted.JSON, "relisted_from_listing_id") != d.ID.String() {
		t.Fatalf("the relisting is a new draft linked to the old listing: %s", relisted.Body)
	}
	// The vehicle and the seller's own statements are carried over ...
	if str(t, relisted.JSON, "title") != "2022 Honda Civic RS" ||
		str(t, relisted.JSON, "identification", "chassis_number_masked") != "******9X2ZK4" ||
		str(t, relisted.JSON, "identification", "registration_number_masked") != "****473" ||
		str(t, relisted.JSON, "collection", "pickup_address") != sentinelPickupAddress ||
		len(list(t, relisted.JSON, "disclosures")) != 1 {
		t.Errorf("the vehicle's details were not carried over: %s", relisted.Body)
	}
	// ... the reserve, the schedule proposal and the terms acceptance are not.
	if at(t, relisted.JSON, "reserve", "reserve_choice") != nil || at(t, relisted.JSON, "reserve", "reserve") != nil ||
		at(t, relisted.JSON, "reserve", "proposed_opening_bid") != nil || at(t, relisted.JSON, "terms", "accepted_version") != nil {
		t.Errorf("what belonged to the old submission was carried over: %s", relisted.Body)
	}
	absent(t, "the relisted draft", relisted.Body, sentinelChassis, sentinelRegistration, sentinelRegistrationStored, sentinelReserve)

	// The numbers were sealed again for the new row.
	var vin []byte
	scan(t, h, `SELECT vin_encrypted FROM listings WHERE id = $1`, []any{newID}, &vin)
	if plain, err := h.Keyring.Decrypt(vin, testkit.FieldAAD("listings", "vin", newID)); err != nil || string(plain) != sentinelChassis {
		t.Errorf("the chassis number of the new draft decrypts to %q (%v)", plain, err)
	}

	// The uploads are copied, to be processed and reviewed again under their own ids,
	// and none names a public picture of the old listing.
	copied := count(t, h, `SELECT count(*) FROM media_assets WHERE listing_id = $1 AND status = 'processing' AND redaction_status = 'not_reviewed'
		AND published_at IS NULL AND derivatives = '[]'`, newID)
	if want := len(requiredSlots(h)) + 2; copied != want {
		t.Errorf("%d uploads were copied, want %d", copied, want)
	}
	finding := list(t, relisted.JSON, "findings")[0]
	newCloseup := str(t, finding, "closeup_asset_id")
	if newCloseup == closeup.String() || count(t, h, `SELECT count(*) FROM media_assets WHERE id = $1 AND listing_id = $2`, newCloseup, newID) != 1 {
		t.Errorf("the finding points at the copy of its photograph, got %s", newCloseup)
	}
	// These uploads are rows without files, so their processing is played by hand; the
	// media domain's tests run it.
	exec(t, h, `UPDATE media_assets SET status = 'ready', metadata_stripped = true WHERE listing_id = $1`, newID)
	processed := seller.GET(t, "/v1/seller/listings/"+newID.String()).RequireStatus(t, http.StatusOK)
	if at(t, processed.JSON, "completeness", "sections", "photos", "complete") != true {
		t.Errorf("the copied photographs fill the required slots: %v", at(t, processed.JSON, "completeness"))
	}

	// The old listing is a record and is not changed.
	after := seller.GET(t, d.Path).RequireStatus(t, http.StatusOK)
	if string(after.Body) != string(before.Body) {
		t.Errorf("relisting changed the old listing:\nbefore %s\nafter  %s", before.Body, after.Body)
	}
	if got := auditActions(t, h, "listing", d.ID); !contains(got, "listing.relisted") {
		t.Errorf("audit log of the old listing = %v, want listing.relisted", got)
	}
	if got := auditActions(t, h, "listing", newID); !contains(got, "listing.created") {
		t.Errorf("audit log of the new draft = %v, want listing.created", got)
	}

	// The new draft can go the whole way again.
	again := draft{ID: newID, Path: "/v1/seller/listings/" + newID.String(), Version: num(t, relisted.JSON, "version")}
	again.save(t, seller, map[string]any{"reserve": map[string]any{"reserve_choice": "no_reserve"}})
	again.submit(t, h, seller).RequireStatus(t, http.StatusOK)
}

func TestRelistListing_AfterAnAuction(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)

	// A lot that closed without a bid: the vehicle is still the seller's.
	unsold := h.Listing(t, user, testkit.ListingOptions{})
	closing := h.PublishedAuction(t, unsold, testkit.AuctionOptions{StartsIn: -2 * time.Hour, EndsIn: -time.Minute})
	h.CloseAuctionSQL(t, closing)
	exec(t, h, `UPDATE listings SET status = 'completed' WHERE id = $1`, unsold.ID)
	seller.POST(t, "/v1/seller/listings/"+unsold.ID.String()+"/relist", nil).RequireStatus(t, http.StatusCreated)

	// A lot that sold: the sale stands, and the vehicle has a new owner.
	sold := h.Listing(t, user, testkit.ListingOptions{})
	auction := h.PublishedAuction(t, sold, testkit.AuctionOptions{StartsIn: -2 * time.Hour, EndsIn: -time.Minute})
	bidder := h.ApprovedBidder(t)
	h.AcceptTerms(t, bidder, auction)
	h.PlaceBidSQLAt(t, auction, bidder, auction.OpeningMinor, time.Now().Add(-time.Hour))
	h.CloseAuctionSQL(t, h.LoadAuction(t, auction.ID))
	exec(t, h, `UPDATE listings SET status = 'completed' WHERE id = $1`, sold.ID)
	soldPath := "/v1/seller/listings/" + sold.ID.String()
	requireCode(t, seller.POST(t, soldPath+"/relist", nil), http.StatusConflict, "listing_not_relistable")
	if got := seller.GET(t, soldPath); at(t, got.JSON, "actions", "relist") != false {
		t.Errorf("a sold listing does not offer relisting: %v", at(t, got.JSON, "actions"))
	}

	// A listing whose auction is running has not ended.
	live := h.Listing(t, user, testkit.ListingOptions{})
	h.PublishedAuction(t, live, testkit.AuctionOptions{})
	requireCode(t, seller.POST(t, "/v1/seller/listings/"+live.ID.String()+"/relist", nil), http.StatusConflict, "listing_not_relistable")
}

// Once the auction is published the listing is frozen: the API refuses every
// change, and so does the database, whoever asks.
func TestListing_FrozenAfterPublication(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)
	listing := h.Listing(t, user, testkit.ListingOptions{ReserveMinor: 840_000_000})
	photos, _ := furnish(t, h, user.ID, listing.ID)
	publishPhotos(t, h, listing.ID)
	auction := h.PublishedAuction(t, listing, testkit.AuctionOptions{})
	path := "/v1/seller/listings/" + listing.ID.String()

	got := seller.GET(t, path).RequireStatus(t, http.StatusOK)
	if str(t, got.JSON, "status") != "in_auction" || at(t, got.JSON, "frozen_at") == nil {
		t.Fatalf("a published listing is in auction and frozen: %s", got.Body)
	}
	if num(t, got.JSON, "auction", "lot", "lot_number") != auction.LotNumber || str(t, got.JSON, "auction", "lot", "phase") != "live" ||
		str(t, got.JSON, "auction", "lot", "cover", "id") != photos["front_three_quarter"].String() {
		t.Errorf("the seller sees the public lot: %v", at(t, got.JSON, "auction"))
	}
	actions := at(t, got.JSON, "actions").(map[string]any)
	for name, allowed := range actions {
		if allowed != false {
			t.Errorf("a frozen listing offers the action %s", name)
		}
	}
	version := num(t, got.JSON, "version")
	terms := sellerTermsVersion(t, h)

	requireCode(t, seller.PATCH(t, path, map[string]any{"version": version, "specification": map[string]any{"mileage_km": 1000}}),
		http.StatusConflict, "listing_not_editable")
	requireCode(t, seller.PATCH(t, path, map[string]any{"version": version, "draft_step": "photos"}),
		http.StatusConflict, "listing_not_editable")
	requireCode(t, seller.PUT(t, path+"/findings", map[string]any{"version": version, "findings": []any{}}),
		http.StatusConflict, "listing_not_editable")
	requireCode(t, seller.PUT(t, path+"/service-records", map[string]any{"version": version, "service_records": []any{}}),
		http.StatusConflict, "listing_not_editable")
	requireCode(t, seller.PUT(t, path+"/disclosures", map[string]any{"version": version, "disclosures": []any{}}),
		http.StatusConflict, "listing_not_editable")
	requireCode(t, seller.POST(t, path+"/submit", map[string]any{"version": version, "accept_seller_terms_version": terms}),
		http.StatusConflict, "listing_not_editable")
	requireCode(t, seller.POST(t, path+"/withdraw", nil), http.StatusConflict, "listing_not_withdrawable")
	requireCode(t, seller.DELETE(t, path), http.StatusConflict, "listing_not_deletable")
	requireCode(t, seller.POST(t, path+"/relist", nil), http.StatusConflict, "listing_not_relistable")

	// Staff cannot change what bidders are bidding on either.
	reviewer := h.SignIn(t, h.Staff(t, "reviewer"))
	admin := "/v1/admin/listings/" + listing.ID.String()
	reason := "Trying to change a published listing."
	requireCode(t, reviewer.PUT(t, admin+"/verifications", map[string]any{"verifications": []any{}, "reason": reason}),
		http.StatusConflict, "listing_not_editable")
	requireCode(t, reviewer.PUT(t, admin+"/findings", map[string]any{"findings": []any{}, "reason": reason}),
		http.StatusConflict, "listing_not_editable")
	requireCode(t, reviewer.POST(t, admin+"/inspections", map[string]any{"source": "independent", "inspected_on": "2026-12-01", "reason": reason}),
		http.StatusConflict, "listing_not_editable")
	requireCode(t, reviewer.POST(t, admin+"/review", map[string]any{"decision": "rejected", "reason": reason}),
		http.StatusConflict, "decision_not_applicable")

	// The database is the backstop: material columns and evidence are immutable.
	_, err := h.Pool.Exec(ctxFor(t), `UPDATE listings SET mileage_km = 1000 WHERE id = $1`, listing.ID)
	if !pg.IsRestrictViolation(err) {
		t.Errorf("changing the mileage of a frozen listing in SQL: %v, want a restrict violation", err)
	}
	_, err = h.Pool.Exec(ctxFor(t), `INSERT INTO disclosures (listing_id, kind, description, source) VALUES ($1, 'other', 'Late addition.', 'seller_statement')`, listing.ID)
	if !pg.IsRestrictViolation(err) {
		t.Errorf("adding evidence to a frozen listing in SQL: %v, want a restrict violation", err)
	}
	// Only the lifecycle columns move.
	exec(t, h, `UPDATE listings SET draft_step = 'done' WHERE id = $1`, listing.ID)

	// The estimate uses the schedule the auction was published with.
	estimate := seller.POST(t, path+"/proceeds-estimate", map[string]any{"sale_price": "8475000"}).RequireStatus(t, http.StatusOK)
	if str(t, estimate.JSON, "net_proceeds", "amount") != "8302500.00" {
		t.Errorf("estimate for a published listing: %s", estimate.Body)
	}
}

func TestPreviewListing(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)
	d := newDraft(t, seller)

	// A draft that lacks what the public page requires cannot be previewed.
	d.save(t, seller, map[string]any{"specification": map[string]any{"make": "Honda", "model": "Civic"}})
	lacking := seller.GET(t, d.Path+"/preview")
	requireCode(t, lacking, http.StatusConflict, "listing_incomplete")
	got := fieldErrors(t, lacking)
	if got["specification.year"] != "required" || got["collection.pickup_city"] != "required" || got["history.lien_status"] != "required" {
		t.Errorf("the preview names what the page lacks: %v", got)
	}
	if _, reported := got["photos.odometer"]; reported {
		t.Errorf("a preview asks for less than a submission does: %v", got)
	}
	if at(t, lacking.JSON, "completeness", "complete") != false {
		t.Errorf("completeness travels with the refusal: %s", lacking.Body)
	}

	d.save(t, seller, completeDetails(d.Version, sentinelChassis, sentinelRegistration))
	photos, _ := furnish(t, h, user.ID, d.ID)
	publishPhotos(t, h, d.ID, photos["front_three_quarter"])

	preview := seller.GET(t, d.Path+"/preview").RequireStatus(t, http.StatusOK)
	for _, property := range []string{"auction_id", "lot_number", "slug", "state", "canonical_path"} {
		if at(t, preview.JSON, property) != nil {
			t.Errorf("%s is null until an auction is published, got %v", property, at(t, preview.JSON, property))
		}
	}
	if str(t, preview.JSON, "title") != "2022 Honda Civic RS" || str(t, preview.JSON, "vehicle", "chassis_number_masked") != "******9X2ZK4" ||
		str(t, preview.JSON, "vehicle", "pickup_city") != "Lahore" {
		t.Errorf("preview = %s", preview.Body)
	}
	// Only published images are in the gallery; the rest are counted.
	if num(t, preview.JSON, "media", "total") != 1 || num(t, preview.JSON, "images_awaiting_review") != len(requiredSlots(h))-1 {
		t.Errorf("gallery of the preview: total %v, awaiting %v", at(t, preview.JSON, "media", "total"), at(t, preview.JSON, "images_awaiting_review"))
	}
	// The preview shows nothing the public page would not. The registration number
	// is looked for in its masked form and by its field name: its last digits alone
	// also occur in random identifiers.
	absent(t, "the preview", preview.Body, sentinelChassis, sentinelRegistration, sentinelRegistrationStored, "*473", "registration_number",
		sentinelReserve, "8431337", sentinelPickupAddress, "originals/", "IMG_SECRET_FILE", user.Email, user.DisplayName)
	if preview.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", preview.Header.Get("Cache-Control"))
	}

	// Once the auction is published the preview is the public lot.
	approved := h.Listing(t, user, testkit.ListingOptions{})
	auction := h.PublishedAuction(t, approved, testkit.AuctionOptions{})
	live := seller.GET(t, "/v1/seller/listings/"+approved.ID.String()+"/preview").RequireStatus(t, http.StatusOK)
	if str(t, live.JSON, "auction_id") != auction.ID.String() || num(t, live.JSON, "lot_number") != auction.LotNumber ||
		str(t, live.JSON, "state", "phase") != "live" {
		t.Errorf("preview of a published listing: %s", live.Body)
	}
	absent(t, "the preview of a published listing", live.Body, approved.VIN, approved.RegistrationNo, "7 Fixture Lane")
}

// The race itself, made deterministic: another seller's submission of the same
// vehicle is in flight (its transaction is open) when this one arrives. The lookup
// sees nothing, the unique index makes the update wait, and when the first
// transaction commits the second is refused.
func TestSubmitListing_DuplicateVehicle_LosesTheRace(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	firstUser, secondUser := h.VerifiedSeller(t), h.VerifiedSeller(t)
	first, second := h.SignIn(t, firstUser), h.SignIn(t, secondUser)
	chassis := randomChassis()
	a := completeDraft(t, h, firstUser, first, chassis, "LEH-1001")
	b := completeDraft(t, h, secondUser, second, chassis, "LEH-2002")

	ctx := ctxFor(t)
	inFlight, err := h.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = inFlight.Rollback(ctx) }()
	if _, err := inFlight.Exec(ctx, `UPDATE listings SET status = 'submitted', revision = 1, submitted_at = now() WHERE id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}

	result := make(chan *testkit.Response, 1)
	go func() { result <- b.submit(t, h, second) }()
	select {
	case early := <-result:
		t.Fatalf("the second submission did not wait for the first: %d %s", early.Status, early.Body)
	case <-time.After(400 * time.Millisecond):
	}
	if err := inFlight.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	requireCode(t, <-result, http.StatusConflict, "duplicate_vehicle")
	if got := second.GET(t, b.Path); str(t, got.JSON, "status") != "draft" || num(t, got.JSON, "revision") != 0 {
		t.Errorf("the listing that lost the race is still a draft: %s", got.Body)
	}
	if n := count(t, h, `SELECT count(*) FROM terms_acceptances WHERE user_id = $1`, secondUser.ID); n != 0 {
		t.Errorf("the refused submission recorded %d terms acceptances", n)
	}
}
