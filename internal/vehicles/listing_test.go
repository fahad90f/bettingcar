package vehicles_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

func TestCreateSellerListing(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedUser(t)
	seller := h.SignIn(t, user)

	h.POST(t, "/v1/seller/listings", nil).RequireStatus(t, http.StatusUnauthorized)
	requireCode(t, seller.POST(t, "/v1/seller/listings", nil, testkit.WithoutCSRF()), http.StatusForbidden, "csrf_invalid")

	created := seller.POST(t, "/v1/seller/listings", nil).RequireStatus(t, http.StatusCreated)
	if got := str(t, created.JSON, "status"); got != "draft" {
		t.Errorf("status = %q, want draft", got)
	}
	if num(t, created.JSON, "version") != 1 || num(t, created.JSON, "revision") != 0 {
		t.Errorf("a new draft has version 1 and revision 0, got %s", created.Body)
	}
	if at(t, created.JSON, "title") != nil || at(t, created.JSON, "auction") != nil {
		t.Errorf("a new draft has no title and no auction: %s", created.Body)
	}
	if at(t, created.JSON, "completeness", "complete") != false {
		t.Errorf("an empty draft is not complete: %s", created.Body)
	}
	actions := at(t, created.JSON, "actions").(map[string]any)
	if actions["edit"] != true || actions["delete"] != true || actions["submit"] != true || actions["withdraw"] != false {
		t.Errorf("actions of a draft = %v", actions)
	}
	id := uuid.MustParse(str(t, created.JSON, "id"))
	if got := auditActions(t, h, "listing", id); !contains(got, "listing.created") {
		t.Errorf("audit log for the new draft = %v, want listing.created", got)
	}
}

func TestCreateSellerListing_SuspendedSeller(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	exec(t, h, `UPDATE seller_profiles SET status = 'suspended' WHERE user_id = $1`, user.ID)
	seller := h.SignIn(t, user)
	requireCode(t, seller.POST(t, "/v1/seller/listings", nil), http.StatusForbidden, "forbidden")
}

func TestCreateSellerListing_DraftLimit(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedUser(t)
	seller := h.SignIn(t, user)
	// One short of the limit by SQL, the last one through the API.
	exec(t, h, `INSERT INTO listings (seller_user_id) SELECT $1 FROM generate_series(1, 19)`, user.ID)
	seller.POST(t, "/v1/seller/listings", nil).RequireStatus(t, http.StatusCreated)
	requireCode(t, seller.POST(t, "/v1/seller/listings", nil), http.StatusConflict, "draft_limit_reached")
}

func TestUpdateSellerListing_Autosave(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedUser(t)
	seller := h.SignIn(t, user)
	d := newDraft(t, seller)

	saved := d.save(t, seller, map[string]any{
		"draft_step":    "specification",
		"specification": map[string]any{"make": "  Honda ", "model": "Civic", "year": 2022, "mileage_km": 38400},
	})
	if d.Version != 2 {
		t.Fatalf("version after the first save = %d, want 2", d.Version)
	}
	missing := list(t, saved.JSON, "completeness", "sections", "specification", "missing")
	if len(missing) != 4 { // body_type, fuel_type, transmission, exterior_color
		t.Errorf("specification still lacks %v, want four things", missing)
	}

	// Only what is sent changes; null clears.
	d.save(t, seller, map[string]any{"specification": map[string]any{"trim": "RS", "mileage_km": nil}})
	got := seller.GET(t, d.Path).RequireStatus(t, http.StatusOK)
	if str(t, got.JSON, "specification", "make") != "Honda" || str(t, got.JSON, "specification", "trim") != "RS" {
		t.Errorf("specification = %v", at(t, got.JSON, "specification"))
	}
	if at(t, got.JSON, "specification", "mileage_km") != nil {
		t.Errorf("mileage was cleared with null, got %v", at(t, got.JSON, "specification", "mileage_km"))
	}
	if str(t, got.JSON, "title") != "2022 Honda Civic RS" || str(t, got.JSON, "draft_step") != "specification" {
		t.Errorf("title and step = %v, %v", at(t, got.JSON, "title"), at(t, got.JSON, "draft_step"))
	}
	if got.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got.Header.Get("Cache-Control"))
	}
}

func TestUpdateSellerListing_VersionConflict(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	seller := h.SignIn(t, h.VerifiedUser(t))
	d := newDraft(t, seller)
	d.save(t, seller, map[string]any{"specification": map[string]any{"make": "Honda"}})

	// A second tab still holds version 1.
	stale := seller.PATCH(t, d.Path, map[string]any{"version": 1, "specification": map[string]any{"make": "Toyota"}})
	requireCode(t, stale, http.StatusConflict, "version_conflict")
	if num(t, stale.JSON, "current", "version") != 2 || str(t, stale.JSON, "current", "specification", "make") != "Honda" {
		t.Errorf("the conflict carries the listing as it stands: %s", stale.Body)
	}
	if got := seller.GET(t, d.Path); str(t, got.JSON, "specification", "make") != "Honda" {
		t.Errorf("nothing is saved on a conflict, got %v", at(t, got.JSON, "specification", "make"))
	}
	// The evidence replacements share the same version.
	requireCode(t, seller.PUT(t, d.Path+"/disclosures", map[string]any{"version": 1, "disclosures": []any{}}),
		http.StatusConflict, "version_conflict")
}

func TestUpdateSellerListing_Validation(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	seller := h.SignIn(t, h.VerifiedUser(t))
	d := newDraft(t, seller)

	invalid := seller.PATCH(t, d.Path, map[string]any{
		"version":        d.Version,
		"draft_step":     "Not A Step",
		"authority":      map[string]any{"authority_to_sell": "thief", "owners_count": 0},
		"identification": map[string]any{"chassis_number": "ABC-1", "registration_number": "!", "registration_year": 1800},
		"specification":  map[string]any{"mileage_km": -5, "year": 3000, "body_type": "spaceship", "make": ""},
		"collection":     map[string]any{"viewing_available": nil},
		"reserve":        map[string]any{"reserve": "0", "proposed_opening_bid": "12.345", "proposed_start_at": "tomorrow", "proposed_duration_days": 31},
	})
	requireCode(t, invalid, http.StatusBadRequest, "validation_failed")
	got := fieldErrors(t, invalid)
	for _, field := range []string{
		"draft_step", "authority.authority_to_sell", "authority.owners_count",
		"identification.chassis_number", "identification.registration_number", "identification.registration_year",
		"specification.mileage_km", "specification.year", "specification.body_type", "specification.make",
		"collection.viewing_available",
		"reserve.reserve", "reserve.proposed_opening_bid", "reserve.proposed_start_at", "reserve.proposed_duration_days",
	} {
		if _, reported := got[field]; !reported {
			t.Errorf("no error for %s in %v", field, got)
		}
	}
	// A property the contract does not have is refused, at any depth.
	unknown := seller.PATCH(t, d.Path, map[string]any{"version": d.Version, "specification": map[string]any{"colour": "red"}})
	requireCode(t, unknown, http.StatusBadRequest, "validation_failed")
	if _, reported := fieldErrors(t, unknown)["specification.colour"]; !reported {
		t.Errorf("unknown nested field: %s", unknown.Body)
	}
	requireCode(t, seller.PATCH(t, d.Path, map[string]any{"version": d.Version, "status": "approved"}),
		http.StatusBadRequest, "validation_failed")
	requireCode(t, seller.PATCH(t, d.Path, map[string]any{"specification": map[string]any{"make": "Honda"}}),
		http.StatusBadRequest, "validation_failed")
	requireCode(t, seller.PATCH(t, "/v1/seller/listings/not-a-uuid", map[string]any{"version": 1}),
		http.StatusBadRequest, "validation_failed")

	// Nothing of the refused request was stored.
	if stored := seller.GET(t, d.Path); num(t, stored.JSON, "version") != 1 || at(t, stored.JSON, "authority", "authority_to_sell") != nil {
		t.Errorf("a refused save stored something: %s", stored.Body)
	}
}

func TestUpdateSellerListing_ReserveChoice(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedUser(t)
	seller := h.SignIn(t, user)
	d := newDraft(t, seller)

	d.save(t, seller, map[string]any{"reserve": map[string]any{"reserve_choice": "reserve", "reserve": sentinelReserve}})
	got := seller.GET(t, d.Path)
	if str(t, got.JSON, "reserve", "reserve", "amount") != sentinelReserve || str(t, got.JSON, "reserve", "reserve", "currency") != "PKR" {
		t.Errorf("the seller reads their own reserve, got %v", at(t, got.JSON, "reserve"))
	}

	// A reserve cannot travel with "no reserve" ...
	contradiction := seller.PATCH(t, d.Path, map[string]any{
		"version": d.Version, "reserve": map[string]any{"reserve_choice": "no_reserve", "reserve": "5000000"},
	})
	requireCode(t, contradiction, http.StatusBadRequest, "validation_failed")
	// ... and choosing "no reserve" clears the stored one.
	d.save(t, seller, map[string]any{"reserve": map[string]any{"reserve_choice": "no_reserve"}})
	if at(t, seller.GET(t, d.Path).JSON, "reserve", "reserve") != nil {
		t.Error("choosing no_reserve did not clear the stored reserve")
	}
	var stored *int64
	scan(t, h, `SELECT reserve_minor FROM listings WHERE id = $1`, []any{d.ID}, &stored)
	if stored != nil {
		t.Errorf("reserve_minor = %d after choosing no_reserve", *stored)
	}
}

func TestSellerListing_IdentifiersAreStoredEncryptedAndReadMasked(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedUser(t)
	seller := h.SignIn(t, user)
	d := newDraft(t, seller)

	saved := d.save(t, seller, map[string]any{"identification": map[string]any{
		"chassis_number": "sentnl-vin7q9 x2zk4", "registration_number": "sntl 9473",
	}})
	absent(t, "the autosave answer", saved.Body, sentinelChassis, sentinelRegistration, sentinelRegistrationStored)

	got := seller.GET(t, d.Path).RequireStatus(t, http.StatusOK)
	if str(t, got.JSON, "identification", "chassis_number_masked") != "******9X2ZK4" {
		t.Errorf("chassis_number_masked = %v", at(t, got.JSON, "identification", "chassis_number_masked"))
	}
	if str(t, got.JSON, "identification", "registration_number_masked") != "****473" {
		t.Errorf("registration_number_masked = %v", at(t, got.JSON, "identification", "registration_number_masked"))
	}
	absent(t, "the seller's own listing", got.Body, sentinelChassis, sentinelRegistration, sentinelRegistrationStored)

	// At rest: ciphertext bound to the row, a blind index, the six-character suffix.
	var vin, vinIndex, registration, registrationIndex []byte
	var last6 string
	scan(t, h, `SELECT vin_encrypted, vin_hmac, vin_last6, registration_no_encrypted, registration_no_hmac FROM listings WHERE id = $1`,
		[]any{d.ID}, &vin, &vinIndex, &last6, &registration, &registrationIndex)
	if strings.Contains(string(vin), sentinelChassis) || strings.Contains(string(registration), sentinelRegistrationStored) {
		t.Fatal("an identifier is stored in clear")
	}
	plain, err := h.Keyring.Decrypt(vin, testkit.FieldAAD("listings", "vin", d.ID))
	if err != nil || string(plain) != sentinelChassis {
		t.Errorf("the chassis number decrypts to %q (%v), want the normalised number", plain, err)
	}
	plain, err = h.Keyring.Decrypt(registration, testkit.FieldAAD("listings", "registration_no", d.ID))
	if err != nil || string(plain) != sentinelRegistrationStored {
		t.Errorf("the registration number decrypts to %q (%v)", plain, err)
	}
	if _, err := h.Keyring.Decrypt(vin, testkit.FieldAAD("listings", "vin", uuid.New())); err == nil {
		t.Error("the chassis ciphertext is not bound to its row")
	}
	if string(vinIndex) != string(h.Keyring.BlindIndex("vin", sentinelChassis)) || last6 != "9X2ZK4" {
		t.Errorf("blind index or suffix do not match the normalised chassis number (suffix %q)", last6)
	}
	if string(registrationIndex) != string(h.Keyring.BlindIndex("registration_no", sentinelRegistration)) {
		t.Error("the registration blind index does not match")
	}

	// null clears, leaving it out keeps.
	d.save(t, seller, map[string]any{"identification": map[string]any{"registration_region": "Punjab"}})
	if at(t, seller.GET(t, d.Path).JSON, "identification", "chassis_number_masked") == nil {
		t.Error("leaving the chassis number out of a save cleared it")
	}
	d.save(t, seller, map[string]any{"identification": map[string]any{"chassis_number": nil, "registration_number": nil}})
	cleared := seller.GET(t, d.Path)
	if at(t, cleared.JSON, "identification", "chassis_number_masked") != nil || at(t, cleared.JSON, "identification", "registration_number_masked") != nil {
		t.Errorf("null did not clear the identifiers: %v", at(t, cleared.JSON, "identification"))
	}
}

// Every operation on a listing answers 404 for a listing that is another
// seller's, exactly as for one that does not exist.
func TestSellerListing_AnotherSellersListingIsNotFound(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	ownerUser := h.VerifiedSeller(t)
	owner := h.SignIn(t, ownerUser)
	d := completeDraft(t, h, ownerUser, owner, sentinelChassis, sentinelRegistration)
	ended := h.Listing(t, ownerUser, testkit.ListingOptions{Status: testkit.ListingRejected})

	other := h.SignIn(t, h.VerifiedSeller(t))
	unknown := "/v1/seller/listings/" + uuid.NewString()
	terms := sellerTermsVersion(t, h)
	for _, path := range []string{d.Path, unknown} {
		requests := map[string]func() *testkit.Response{
			"get":    func() *testkit.Response { return other.GET(t, path) },
			"patch":  func() *testkit.Response { return other.PATCH(t, path, map[string]any{"version": d.Version}) },
			"delete": func() *testkit.Response { return other.DELETE(t, path) },
			"findings": func() *testkit.Response {
				return other.PUT(t, path+"/findings", map[string]any{"version": d.Version, "findings": []any{}})
			},
			"service records": func() *testkit.Response {
				return other.PUT(t, path+"/service-records", map[string]any{"version": d.Version, "service_records": []any{}})
			},
			"disclosures": func() *testkit.Response {
				return other.PUT(t, path+"/disclosures", map[string]any{"version": d.Version, "disclosures": []any{}})
			},
			"media": func() *testkit.Response { return other.GET(t, path+"/media") },
			"estimate": func() *testkit.Response {
				return other.POST(t, path+"/proceeds-estimate", map[string]any{"sale_price": "8475000"})
			},
			"preview": func() *testkit.Response { return other.GET(t, path+"/preview") },
			"submit": func() *testkit.Response {
				return other.POST(t, path+"/submit", map[string]any{"version": d.Version, "accept_seller_terms_version": terms})
			},
			"resubmit": func() *testkit.Response {
				return other.POST(t, path+"/resubmit", map[string]any{"version": d.Version, "accept_seller_terms_version": terms})
			},
			"withdraw": func() *testkit.Response { return other.POST(t, path+"/withdraw", nil) },
			"relist":   func() *testkit.Response { return other.POST(t, path+"/relist", nil) },
		}
		for name, send := range requests {
			response := send()
			if response.Status != http.StatusNotFound || response.Code() != "not_found" {
				t.Errorf("%s on %s: got %d %q, want 404 not_found", name, path, response.Status, response.Code())
			}
			absent(t, name+" on another seller's listing", response.Body, sentinelChassis, sentinelReserve, sentinelPickupAddress)
		}
	}
	requireCode(t, other.POST(t, "/v1/seller/listings/"+ended.ID.String()+"/relist", nil), http.StatusNotFound, "not_found")

	// Nothing changed for the owner, and the other seller's own list is empty.
	if got := owner.GET(t, d.Path).RequireStatus(t, http.StatusOK); str(t, got.JSON, "status") != "draft" {
		t.Errorf("the owner's draft changed: %s", got.Body)
	}
	if listed := other.GET(t, "/v1/seller/listings"); len(list(t, listed.JSON, "items")) != 0 {
		t.Errorf("another seller's listings appear in the list: %s", listed.Body)
	}
}

func TestDeleteSellerListing(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)
	d := completeDraft(t, h, user, seller, randomChassis(), "LEA-1234")
	seller.PUT(t, d.Path+"/disclosures", map[string]any{"version": d.Version, "disclosures": []any{
		map[string]any{"kind": "repaint", "description": "Rear bumper refinished in 2024."},
	}}).RequireStatus(t, http.StatusOK)

	seller.DELETE(t, d.Path).RequireStatus(t, http.StatusOK)
	requireCode(t, seller.GET(t, d.Path), http.StatusNotFound, "not_found")
	if n := count(t, h, `SELECT count(*) FROM disclosures WHERE listing_id = $1`, d.ID); n != 0 {
		t.Errorf("%d disclosures outlived their draft", n)
	}
	// The uploads are withdrawn, not erased: their files are purged on a schedule.
	if n := count(t, h, `SELECT count(*) FROM media_assets WHERE owner_user_id = $1 AND status = 'removed' AND listing_id IS NULL`, user.ID); n != len(requiredSlots(h))+1 {
		t.Errorf("%d uploads were withdrawn, want every upload of the draft", n)
	}
	if got := auditActions(t, h, "listing", d.ID); !contains(got, "listing.deleted") {
		t.Errorf("audit log = %v, want listing.deleted", got)
	}

	// A listing that was submitted is a record and cannot be deleted.
	submitted := h.Listing(t, user, testkit.ListingOptions{Status: testkit.ListingSubmitted})
	requireCode(t, seller.DELETE(t, "/v1/seller/listings/"+submitted.ID.String()), http.StatusConflict, "listing_not_deletable")
}

func TestReplaceListingFindings(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)
	d := newDraft(t, seller)
	closeup := insertAsset(t, h, user.ID, d.ID, asset{Category: "faults"})
	wide := insertAsset(t, h, user.ID, d.ID, asset{Slot: "left_side"})
	document := insertAsset(t, h, user.ID, d.ID, asset{Purpose: "ownership_document"})
	elsewhere := insertAsset(t, h, user.ID, newDraft(t, seller).ID, asset{Category: "faults"})

	// A photograph of another listing, a document, a marker without its picture.
	invalid := seller.PUT(t, d.Path+"/findings", map[string]any{"version": d.Version, "findings": []any{
		map[string]any{"area": "Boot", "finding": "Dent", "severity": "minor", "closeup_asset_id": elsewhere},
		map[string]any{"area": "Roof", "finding": "Scratch", "severity": "minor", "context_asset_id": document},
		map[string]any{"area": "Door", "finding": "Chip", "severity": "terrible", "marker": map[string]any{"x": 0.5, "y": 0.5}},
		map[string]any{"finding": "No area", "severity": "info"},
	}})
	requireCode(t, invalid, http.StatusBadRequest, "validation_failed")
	got := fieldErrors(t, invalid)
	for _, field := range []string{"findings.2.severity", "findings.2.marker", "findings.3.area"} {
		if _, reported := got[field]; !reported {
			t.Errorf("no error for %s in %v", field, got)
		}
	}
	wrongAssets := seller.PUT(t, d.Path+"/findings", map[string]any{"version": d.Version, "findings": []any{
		map[string]any{"area": "Boot", "finding": "Dent", "severity": "minor", "closeup_asset_id": elsewhere},
		map[string]any{"area": "Roof", "finding": "Scratch", "severity": "minor", "context_asset_id": document},
	}})
	requireCode(t, wrongAssets, http.StatusBadRequest, "validation_failed")
	got = fieldErrors(t, wrongAssets)
	if got["findings.0.closeup_asset_id"] != "invalid_asset" || got["findings.1.context_asset_id"] != "invalid_asset" {
		t.Errorf("assets of another listing or kind must fail validation on their entry, got %v", got)
	}

	saved := seller.PUT(t, d.Path+"/findings", map[string]any{"version": d.Version, "findings": []any{
		map[string]any{"area": "Left rear door", "finding": "Paint scratch", "severity": "minor",
			"description": "About 12 cm, through the clear coat.", "closeup_asset_id": closeup, "context_asset_id": wide,
			"marker": map[string]any{"x": 0.62, "y": 0.55}},
		map[string]any{"area": "Boot", "finding": "Tool kit incomplete", "severity": "info"},
	}}).RequireStatus(t, http.StatusOK)
	if num(t, saved.JSON, "version") != d.Version+1 {
		t.Errorf("replacing the findings moves the listing's version on: %s", saved.Body)
	}
	d.Version = num(t, saved.JSON, "version")
	findings := list(t, saved.JSON, "findings")
	if len(findings) != 2 || num(t, findings[0], "seq") != 1 || num(t, findings[1], "seq") != 2 ||
		str(t, findings[0], "source") != "seller_statement" || at(t, findings[0], "editable") != true {
		t.Fatalf("findings = %s", saved.Body)
	}
	if at(t, findings[0], "marker", "x").(interface{ String() string }).String() != "0.62" {
		t.Errorf("marker = %v", at(t, findings[0], "marker"))
	}

	// Findings staff recorded from an inspection are not the seller's to change:
	// they stay, numbered after the seller's own.
	exec(t, h, `INSERT INTO condition_findings (listing_id, seq, area, finding, severity, source)
	            VALUES ($1, 3, 'Sill', 'Corrosion', 'moderate', 'independent_inspection')`, d.ID)
	replaced := seller.PUT(t, d.Path+"/findings", map[string]any{"version": d.Version, "findings": []any{
		map[string]any{"area": "Bonnet", "finding": "Stone chips", "severity": "minor"},
		map[string]any{"area": "Boot", "finding": "Tool kit incomplete", "severity": "info"},
		map[string]any{"area": "Wheel", "finding": "Kerb rash", "severity": "minor"},
	}}).RequireStatus(t, http.StatusOK)
	findings = list(t, replaced.JSON, "findings")
	if len(findings) != 4 {
		t.Fatalf("the index holds the seller's three and the inspection's one, got %s", replaced.Body)
	}
	last := findings[3]
	if num(t, last, "seq") != 4 || str(t, last, "source") != "independent_inspection" || at(t, last, "editable") != false || str(t, last, "finding") != "Corrosion" {
		t.Errorf("the inspection's finding should be fourth and not editable, got %v", last)
	}
	// An empty list removes the seller's own and renumbers the rest.
	emptied := seller.PUT(t, d.Path+"/findings", map[string]any{"version": d.Version + 1, "findings": []any{}}).RequireStatus(t, http.StatusOK)
	findings = list(t, emptied.JSON, "findings")
	if len(findings) != 1 || num(t, findings[0], "seq") != 1 || str(t, findings[0], "source") != "independent_inspection" {
		t.Errorf("after removing the seller's findings: %s", emptied.Body)
	}
}

func TestReplaceListingServiceRecordsAndDisclosures(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)
	d := newDraft(t, seller)
	invoice := insertAsset(t, h, user.ID, d.ID, asset{Purpose: "service_evidence"})
	photo := insertAsset(t, h, user.ID, d.ID, asset{Category: "faults"})

	invalid := seller.PUT(t, d.Path+"/service-records", map[string]any{"version": d.Version, "service_records": []any{
		map[string]any{"summary": "Oil change", "serviced_on": "2099-01-01"},
		map[string]any{"summary": "Brake pads", "evidence_asset_id": photo, "odometer_km": -1},
		map[string]any{"provider": "No summary"},
	}})
	requireCode(t, invalid, http.StatusBadRequest, "validation_failed")
	got := fieldErrors(t, invalid)
	for _, field := range []string{"service_records.1.odometer_km", "service_records.2.summary"} {
		if _, reported := got[field]; !reported {
			t.Errorf("no error for %s in %v", field, got)
		}
	}
	later := seller.PUT(t, d.Path+"/service-records", map[string]any{"version": d.Version, "service_records": []any{
		map[string]any{"summary": "Oil change", "serviced_on": "2099-01-01"},
		map[string]any{"summary": "Brake pads", "evidence_asset_id": photo},
	}})
	requireCode(t, later, http.StatusBadRequest, "validation_failed")
	got = fieldErrors(t, later)
	if got["service_records.0.serviced_on"] != "in_future" || got["service_records.1.evidence_asset_id"] != "invalid_asset" {
		t.Errorf("a future service and a photograph as evidence must be refused, got %v", got)
	}

	saved := seller.PUT(t, d.Path+"/service-records", map[string]any{"version": d.Version, "service_records": []any{
		map[string]any{"serviced_on": "2025-03-02", "odometer_km": 21000, "provider": "Authorised Honda dealer, Lahore", "summary": "Scheduled service."},
		map[string]any{"serviced_on": "2026-09-14", "odometer_km": 36900, "summary": "Engine oil, oil filter and cabin filter.", "evidence_asset_id": invoice},
	}}).RequireStatus(t, http.StatusOK)
	records := list(t, saved.JSON, "service_records")
	if len(records) != 2 || str(t, records[0], "serviced_on") != "2026-09-14" || str(t, records[0], "source") != "seller_statement" {
		t.Fatalf("service records come newest first as seller statements, got %s", saved.Body)
	}
	d.Version = num(t, saved.JSON, "version")

	// A record staff marked as seen in a document stays as it is.
	exec(t, h, `INSERT INTO service_records (listing_id, serviced_on, summary, source) VALUES ($1, '2024-01-10', 'First service.', 'document_seen')`, d.ID)
	replaced := seller.PUT(t, d.Path+"/service-records", map[string]any{"version": d.Version, "service_records": []any{}}).RequireStatus(t, http.StatusOK)
	records = list(t, replaced.JSON, "service_records")
	if len(records) != 1 || str(t, records[0], "source") != "document_seen" || at(t, records[0], "editable") != false {
		t.Errorf("after replacing with nothing: %s", replaced.Body)
	}
	d.Version = num(t, replaced.JSON, "version")

	badDisclosure := seller.PUT(t, d.Path+"/disclosures", map[string]any{"version": d.Version, "disclosures": []any{
		map[string]any{"kind": "curse", "description": "Haunted."},
		map[string]any{"kind": "repaint"},
	}})
	requireCode(t, badDisclosure, http.StatusBadRequest, "validation_failed")
	disclosed := seller.PUT(t, d.Path+"/disclosures", map[string]any{"version": d.Version, "disclosures": []any{
		map[string]any{"kind": "repaint", "description": "Rear bumper, right corner, refinished after a parking scrape in 2024."},
		map[string]any{"kind": "accident", "occurred_on": "2023-05-20", "description": "Low-speed collision, front bumper replaced."},
	}}).RequireStatus(t, http.StatusOK)
	disclosures := list(t, disclosed.JSON, "disclosures")
	if len(disclosures) != 2 || str(t, disclosures[0], "kind") != "accident" || at(t, disclosures[0], "editable") != true {
		t.Errorf("disclosures = %s", disclosed.Body)
	}
	full := seller.GET(t, d.Path).RequireStatus(t, http.StatusOK)
	if len(list(t, full.JSON, "disclosures")) != 2 || len(list(t, full.JSON, "service_records")) != 1 {
		t.Errorf("the listing holds its evidence: %s", full.Body)
	}
}

func TestGetListingMedia(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)
	d := newDraft(t, seller)
	ready := insertAsset(t, h, user.ID, d.ID, asset{Slot: "front_three_quarter"})
	processing := insertAsset(t, h, user.ID, d.ID, asset{Slot: "odometer", Category: "interior", Status: "processing"})
	insertAsset(t, h, user.ID, d.ID, asset{Slot: "left_side", Status: "removed"})
	rejected := insertAsset(t, h, user.ID, d.ID, asset{Slot: "left_side", Status: "rejected"})
	extra := insertAsset(t, h, user.ID, d.ID, asset{Category: "faults"})
	document := insertAsset(t, h, user.ID, d.ID, asset{Purpose: "ownership_document"})

	media := seller.GET(t, d.Path+"/media").RequireStatus(t, http.StatusOK)
	slots := list(t, media.JSON, "slots")
	if len(slots) != len(h.Market.PhotoSlots) {
		t.Fatalf("every guided slot appears: got %d, want %d", len(slots), len(h.Market.PhotoSlots))
	}
	bySlot := map[string][]any{}
	for i, slot := range slots {
		if str(t, slot, "slot", "code") != h.Market.PhotoSlots[i].Code {
			t.Errorf("slot %d is %s, want capture order", i, str(t, slot, "slot", "code"))
		}
		bySlot[str(t, slot, "slot", "code")] = list(t, slot, "assets")
	}
	front := bySlot["front_three_quarter"]
	if len(front) != 1 || str(t, front[0], "id") != ready.String() || str(t, front[0], "status") != "ready" {
		t.Fatalf("front_three_quarter = %v", front)
	}
	// A processed photograph that is not published is shown through signed,
	// short-lived links to the private renditions, in the widths the pipeline makes
	// of a picture 4000 pixels wide.
	sources := list(t, front[0], "preview", "sources")
	if len(sources) != 6 || num(t, sources[0], "width") != 320 || num(t, sources[0], "height") != 240 || num(t, sources[5], "width") != 1920 {
		t.Errorf("preview sources ascend by width: %v", sources)
	}
	if address := str(t, sources[0], "url"); !strings.Contains(address, "renditions/"+ready.String()+"/320.jpg") {
		t.Errorf("the preview must come from the private renditions of the upload, got %s", address)
	}
	if address := str(t, sources[0], "url"); !strings.Contains(address, "signature") && !strings.Contains(address, "sig") {
		t.Errorf("an unpublished rendition must be addressed by a signed link, got %s", address)
	}
	if got := bySlot["odometer"]; len(got) != 1 || str(t, got[0], "id") != processing.String() || at(t, got[0], "preview") != nil {
		t.Errorf("an upload that is still processing has no preview: %v", got)
	}
	if got := bySlot["left_side"]; len(got) != 1 || str(t, got[0], "id") != rejected.String() {
		t.Errorf("a removed upload is left out and a rejected one is shown: %v", got)
	}
	if others := list(t, media.JSON, "other_photos"); len(others) != 1 || str(t, others[0], "id") != extra.String() {
		t.Errorf("other_photos = %v", others)
	}
	documents := list(t, media.JSON, "documents")
	if len(documents) != 1 || str(t, documents[0], "id") != document.String() || at(t, documents[0], "preview") != nil {
		t.Errorf("documents = %v", documents)
	}
	// The storage location of an original never leaves the server.
	absent(t, "the listing's media", media.Body, "originals/")
}

func TestEstimateListingProceeds(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	seller := h.SignIn(t, h.VerifiedUser(t))
	d := newDraft(t, seller)

	estimate := seller.POST(t, d.Path+"/proceeds-estimate", map[string]any{"sale_price": "8475000"}).RequireStatus(t, http.StatusOK)
	for field, want := range map[string]string{
		"sale_price": "8475000.00", "commission": "169500.00", "fixed_fees": "3000.00", "taxes": "0.00", "net_proceeds": "8302500.00",
	} {
		if got := str(t, estimate.JSON, field, "amount"); got != want {
			t.Errorf("%s = %s, want %s", field, got, want)
		}
	}
	lines := list(t, estimate.JSON, "lines")
	if len(lines) != 3 || str(t, lines[1], "code") != "seller_commission" || str(t, lines[1], "detail") != "2% of the winning bid" ||
		str(t, lines[2], "code") != "fee:documentation" || str(t, lines[2], "amount", "amount") != "3000.00" || at(t, lines[0], "detail") != nil {
		t.Errorf("lines = %v", lines)
	}
	if str(t, estimate.JSON, "fee_schedule", "code") != "PK-SAMPLE" || at(t, estimate.JSON, "fee_schedule", "is_sample") != true {
		t.Errorf("fee_schedule = %v", at(t, estimate.JSON, "fee_schedule"))
	}
	// Nothing is stored by an estimate.
	if at(t, seller.GET(t, d.Path).JSON, "reserve", "estimate_sale_price") != nil {
		t.Error("the estimate stored its price on the draft")
	}

	// The commission minimum and the fixed fee can exceed a very low price.
	low := seller.POST(t, d.Path+"/proceeds-estimate", map[string]any{"sale_price": "10000"}).RequireStatus(t, http.StatusOK)
	if got := str(t, low.JSON, "net_proceeds", "amount"); got != "-13000.00" {
		t.Errorf("net proceeds of a PKR 10,000 sale = %s, want -13000.00", got)
	}
	for _, body := range []map[string]any{{"sale_price": "0"}, {"sale_price": "-5"}, {"sale_price": "1.234"}, {"sale_price": 8475000}, {}} {
		requireCode(t, seller.POST(t, d.Path+"/proceeds-estimate", body), http.StatusBadRequest, "validation_failed")
	}
}

func TestListSellerListings(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)
	complete := completeDraft(t, h, user, seller, randomChassis(), "LEB-2233")
	empty := newDraft(t, seller)
	changes := h.Listing(t, user, testkit.ListingOptions{Status: testkit.ListingChangesRequested})
	h.Listing(t, h.VerifiedSeller(t), testkit.ListingOptions{})

	all := seller.GET(t, "/v1/seller/listings").RequireStatus(t, http.StatusOK)
	items := list(t, all.JSON, "items")
	if len(items) != 3 || num(t, all.JSON, "page", "total") != 3 {
		t.Fatalf("the list holds the seller's own three listings, got %s", all.Body)
	}
	byID := map[string]any{}
	for _, item := range items {
		byID[str(t, item, "id")] = item
	}
	if item := byID[complete.ID.String()]; at(t, item, "complete") != true || str(t, item, "title") != "2022 Honda Civic RS" ||
		str(t, item, "cover", "slot") != "front_three_quarter" {
		t.Errorf("the complete draft: %v", item)
	}
	if item := byID[empty.ID.String()]; at(t, item, "complete") != false || at(t, item, "cover") != nil || at(t, item, "title") != nil {
		t.Errorf("the empty draft: %v", item)
	}
	if item := byID[changes.ID.String()]; num(t, item, "open_change_requests") != 1 || str(t, item, "status") != "changes_requested" {
		t.Errorf("the listing with a request for changes: %v", item)
	}

	// A vehicle shown in drawings is led by the drawing of its side, as on the public pages.
	exec(t, h, `UPDATE media_assets SET is_illustrative = true WHERE listing_id = $1`, complete.ID)
	for _, item := range list(t, seller.GET(t, "/v1/seller/listings").JSON, "items") {
		if str(t, item, "id") == complete.ID.String() && str(t, item, "cover", "slot") != "left_side" {
			t.Errorf("the cover of a vehicle shown in drawings: %v", at(t, item, "cover"))
		}
	}

	drafts := seller.GET(t, "/v1/seller/listings?status=draft,changes_requested&page_size=2").RequireStatus(t, http.StatusOK)
	if len(list(t, drafts.JSON, "items")) != 2 || num(t, drafts.JSON, "page", "total") != 3 || num(t, drafts.JSON, "page", "total_pages") != 2 {
		t.Errorf("filtered and paged: %s", drafts.Body)
	}
	if only := seller.GET(t, "/v1/seller/listings?status=changes_requested"); len(list(t, only.JSON, "items")) != 1 {
		t.Errorf("status filter: %s", only.Body)
	}
	requireCode(t, seller.GET(t, "/v1/seller/listings?status=sold"), http.StatusBadRequest, "validation_failed")
	requireCode(t, seller.GET(t, "/v1/seller/listings?page_size=500"), http.StatusBadRequest, "validation_failed")
	h.GET(t, "/v1/seller/listings").RequireStatus(t, http.StatusUnauthorized)
}
