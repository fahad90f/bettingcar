package vehicles_test

import (
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// submittedListing drives a complete listing with the sentinel values through
// the API until it waits for review.
func submittedListing(t testing.TB, h *testkit.Harness) (testkit.User, *testkit.Client, draft) {
	t.Helper()
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)
	d := completeDraft(t, h, user, seller, sentinelChassis, sentinelRegistration)
	d.submit(t, h, seller).RequireStatus(t, http.StatusOK)
	return user, seller, d
}

func adminPath(id uuid.UUID) string { return "/v1/admin/listings/" + id.String() }

func blockerCodes(t testing.TB, r *testkit.Response) []string {
	t.Helper()
	var codes []string
	for _, entry := range list(t, r.JSON, "blockers") {
		codes = append(codes, str(t, entry, "code"))
	}
	return codes
}

// Every staff operation of this domain is refused for a member, for staff whose
// roles do not grant its permission, and without a session.
func TestAdminListings_AccessControl(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	_, seller, d := submittedListing(t, h)
	path := adminPath(d.ID)
	reason := "Checking who may do this."

	type operation struct {
		name string
		send func(c *testkit.Client) *testkit.Response
	}
	reads := []operation{
		{"listAdminListings", func(c *testkit.Client) *testkit.Response { return c.GET(t, "/v1/admin/listings") }},
		{"getAdminListing", func(c *testkit.Client) *testkit.Response { return c.GET(t, path) }},
	}
	writes := []operation{
		{"reviewAdminListing", func(c *testkit.Client) *testkit.Response {
			return c.POST(t, path+"/review", map[string]any{"decision": "rejected", "reason": reason})
		}},
		{"setAdminListingVerifications", func(c *testkit.Client) *testkit.Response {
			return c.PUT(t, path+"/verifications", map[string]any{"verifications": []any{}, "reason": reason})
		}},
		{"createAdminListingInspection", func(c *testkit.Client) *testkit.Response {
			return c.POST(t, path+"/inspections", map[string]any{"source": "independent", "inspected_on": "2026-12-01", "reason": reason})
		}},
		{"setAdminListingFindings", func(c *testkit.Client) *testkit.Response {
			return c.PUT(t, path+"/findings", map[string]any{"findings": []any{}, "reason": reason})
		}},
	}

	for _, op := range slices.Concat(reads, writes) {
		if got := op.send(h.Client); got.Status != http.StatusUnauthorized {
			t.Errorf("%s without a session: %d", op.name, got.Status)
		}
		// The seller of the listing is a member like any other here.
		for name, client := range map[string]*testkit.Client{
			"the seller": seller, "a member": h.SignIn(t, h.VerifiedUser(t)), "finance": h.SignIn(t, h.Staff(t, "finance")),
			"compliance": h.SignIn(t, h.Staff(t, "compliance")),
		} {
			got := op.send(client)
			// Compliance holds records.view, which reads listings but changes nothing.
			if name == "compliance" && slices.ContainsFunc(reads, func(r operation) bool { return r.name == op.name }) {
				if got.Status != http.StatusOK {
					t.Errorf("%s by compliance: %d %q, want 200", op.name, got.Status, got.Code())
				}
				continue
			}
			if got.Status != http.StatusForbidden || got.Code() != "forbidden" {
				t.Errorf("%s by %s: %d %q, want 403 forbidden", op.name, name, got.Status, got.Code())
			}
			absent(t, op.name+" refused for "+name, got.Body, sentinelChassis, sentinelReserve, sentinelPickupAddress)
		}
	}
	// Roles that read listings do not review them.
	for _, role := range []string{"support", "auction_manager"} {
		client := h.SignIn(t, h.Staff(t, role))
		for _, op := range reads {
			if got := op.send(client); got.Status != http.StatusOK {
				t.Errorf("%s by %s: %d %q, want 200", op.name, role, got.Status, got.Code())
			}
		}
		for _, op := range writes {
			if got := op.send(client); got.Status != http.StatusForbidden || got.Code() != "forbidden" {
				t.Errorf("%s by %s: %d %q, want 403 forbidden", op.name, role, got.Status, got.Code())
			}
		}
	}
	// Staff without a verified second factor are sent to verify it.
	reviewerUser := h.Staff(t, "reviewer")
	reviewer := h.SignIn(t, reviewerUser)
	exec(t, h, `UPDATE sessions SET mfa_verified_at = NULL, mfa_method = NULL WHERE user_id = $1`, reviewerUser.ID)
	for _, op := range slices.Concat(reads, writes) {
		if got := op.send(reviewer); got.Status != http.StatusForbidden || got.Code() != "mfa_required" {
			t.Errorf("%s without a second factor: %d %q, want 403 mfa_required", op.name, got.Status, got.Code())
		}
	}
	// Nothing happened to the listing through any of it.
	if got := seller.GET(t, d.Path); str(t, got.JSON, "status") != "submitted" || len(list(t, got.JSON, "reviews")) != 0 {
		t.Errorf("a refused staff request changed the listing: %s", got.Body)
	}
}

// The four confidential fields go only to the roles that need them. For any
// other session the field is null and named in withheld.
func TestGetAdminListing_WithheldByRole(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user, _, d := submittedListing(t, h)
	path := adminPath(d.ID)

	cases := []struct {
		role     string
		withheld []string
	}{
		{"reviewer", []string{"reserve"}},
		{"auction_manager", []string{"chassis_number", "registration_number", "pickup_address"}},
		{"support", []string{"chassis_number", "registration_number", "pickup_address", "reserve"}},
		{"compliance", []string{"chassis_number", "registration_number", "pickup_address", "reserve"}},
		{"admin", []string{}},
	}
	for _, c := range cases {
		staff := h.Staff(t, c.role)
		got := h.SignIn(t, staff).GET(t, path).RequireStatus(t, http.StatusOK)
		var withheld []string
		for _, name := range list(t, got.JSON, "withheld") {
			withheld = append(withheld, name.(string))
		}
		if !slices.Equal(withheld, c.withheld) && (len(withheld) != 0 || len(c.withheld) != 0) {
			t.Errorf("%s: withheld = %v, want %v", c.role, withheld, c.withheld)
		}
		hidden := func(name string) bool { return slices.Contains(c.withheld, name) }

		// The full numbers: listings.review only.
		if hidden("chassis_number") {
			if at(t, got.JSON, "identification", "chassis_number") != nil || at(t, got.JSON, "identification", "registration_number") != nil {
				t.Errorf("%s was given a full number", c.role)
			}
			absent(t, "the listing as "+c.role+" sees it", got.Body, sentinelChassis, sentinelRegistration, sentinelRegistrationStored, sentinelPickupAddress)
		} else if str(t, got.JSON, "identification", "chassis_number") != sentinelChassis ||
			str(t, got.JSON, "identification", "registration_number") != sentinelRegistrationStored ||
			str(t, got.JSON, "collection", "pickup_address") != sentinelPickupAddress {
			t.Errorf("%s reviews listings and needs the full numbers and the address: %v", c.role, at(t, got.JSON, "identification"))
		}
		// The masked forms are for everyone.
		if str(t, got.JSON, "identification", "chassis_number_masked") != "******9X2ZK4" ||
			str(t, got.JSON, "identification", "registration_number_masked") != "****473" {
			t.Errorf("%s: masked numbers = %v", c.role, at(t, got.JSON, "identification"))
		}
		// The reserve: auctions.manage only. The choice itself is not confidential.
		if hidden("reserve") {
			if at(t, got.JSON, "reserve", "reserve") != nil {
				t.Errorf("%s was given the reserve", c.role)
			}
			absent(t, "the listing as "+c.role+" sees it", got.Body, sentinelReserve, "8431337")
		} else if str(t, got.JSON, "reserve", "reserve", "amount") != sentinelReserve {
			t.Errorf("%s manages auctions and needs the reserve: %v", c.role, at(t, got.JSON, "reserve"))
		}
		if str(t, got.JSON, "reserve", "reserve_choice") != "reserve" || str(t, got.JSON, "seller", "user", "email") != user.Email {
			t.Errorf("%s: %s", c.role, got.Body)
		}
		// Files are named, never located.
		absent(t, "the listing as "+c.role+" sees it", got.Body, "originals/")
		if got.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("Cache-Control = %q", got.Header.Get("Cache-Control"))
		}

		// Reading a listing is recorded, with what was withheld and no values.
		var actions int
		var metadata string
		scan(t, h, `SELECT count(*), coalesce(max(metadata::text), '') FROM audit_log
		            WHERE action = 'record.viewed' AND target_type = 'listing' AND target_id = $1 AND actor_user_id = $2 AND actor_kind = 'staff'`,
			[]any{d.ID.String(), staff.ID}, &actions, &metadata)
		if actions != 1 {
			t.Errorf("%s: %d record.viewed entries, want 1", c.role, actions)
		}
		absent(t, "the audit entry of the read", []byte(metadata), sentinelChassis, sentinelRegistrationStored, sentinelReserve, sentinelPickupAddress)
	}

	requireCode(t, h.SignIn(t, h.Staff(t, "reviewer")).GET(t, adminPath(uuid.New())), http.StatusNotFound, "not_found")
	requireCode(t, h.SignIn(t, h.Staff(t, "reviewer")).GET(t, "/v1/admin/listings/nope"), http.StatusBadRequest, "validation_failed")
}

func TestListAdminListings(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user, _, first := submittedListing(t, h)
	exec(t, h, `UPDATE listings SET submitted_at = now() - interval '2 hours' WHERE id = $1`, first.ID)
	other := h.VerifiedSeller(t)
	swift := h.Listing(t, other, testkit.ListingOptions{Status: testkit.ListingSubmitted, Make: "Suzuki", Model: "Swift", Trim: "GLX", ModelYear: 2021})
	approved := h.Listing(t, other, testkit.ListingOptions{})
	h.DraftAuction(t, approved, testkit.AuctionOptions{})
	h.Listing(t, other, testkit.ListingOptions{Status: testkit.ListingDraft})
	// An earlier listing of the first vehicle, by another seller.
	earlier := h.Listing(t, other, testkit.ListingOptions{Status: testkit.ListingRejected})
	exec(t, h, `UPDATE listings SET vin_hmac = $2 WHERE id = $1`, earlier.ID, h.Keyring.BlindIndex("vin", sentinelChassis))
	insertAsset(t, h, user.ID, first.ID, asset{Category: "faults", Redaction: "not_reviewed"})

	reviewer := h.SignIn(t, h.Staff(t, "reviewer"))
	queue := reviewer.GET(t, "/v1/admin/listings?status=submitted").RequireStatus(t, http.StatusOK)
	items := list(t, queue.JSON, "items")
	if len(items) != 2 || str(t, items[0], "id") != first.ID.String() || str(t, items[1], "id") != swift.ID.String() {
		t.Fatalf("the review queue is oldest submission first: %s", queue.Body)
	}
	if at(t, items[0], "duplicate_vehicle") != true || num(t, items[0], "media_awaiting_redaction_review") != 1 ||
		str(t, items[0], "title") != "2022 Honda Civic RS" || str(t, items[0], "seller", "email") != user.Email ||
		at(t, items[0], "lot_number") != nil {
		t.Errorf("the first listing in the queue: %v", items[0])
	}
	absent(t, "the review queue", queue.Body, sentinelChassis, sentinelRegistration, sentinelRegistrationStored, sentinelReserve, sentinelPickupAddress)

	// Without a status: everything that was ever submitted, drafts left out.
	all := reviewer.GET(t, "/v1/admin/listings").RequireStatus(t, http.StatusOK)
	if num(t, all.JSON, "page", "total") != 4 {
		t.Errorf("every listing but the draft: %s", all.Body)
	}
	waiting := reviewer.GET(t, "/v1/admin/listings?status=approved").RequireStatus(t, http.StatusOK)
	if items := list(t, waiting.JSON, "items"); len(items) != 1 || at(t, items[0], "lot_number") == nil {
		t.Errorf("approved listings with their drafted lot: %s", waiting.Body)
	}
	for query, want := range map[string]int{"q=swift": 1, "q=SUZUKI+sw": 1, "q=" + other.Email: 3, "q=%25": 0, "q=nothing-like-this": 0, "q=+": 4} {
		if found := reviewer.GET(t, "/v1/admin/listings?"+query); num(t, found.JSON, "page", "total") != want {
			t.Errorf("search %q found %d listings, want %d", query, num(t, found.JSON, "page", "total"), want)
		}
	}
	requireCode(t, reviewer.GET(t, "/v1/admin/listings?status=sold"), http.StatusBadRequest, "validation_failed")
	requireCode(t, reviewer.GET(t, "/v1/admin/listings?page=0"), http.StatusBadRequest, "validation_failed")

	// The listing itself says which number it shares, and with whom.
	detail := reviewer.GET(t, adminPath(first.ID)).RequireStatus(t, http.StatusOK)
	duplicates := list(t, detail.JSON, "duplicate_vehicles")
	if len(duplicates) != 1 || str(t, duplicates[0], "listing_id") != earlier.ID.String() || at(t, duplicates[0], "same_seller") != false ||
		str(t, duplicates[0], "matched_on", 0) != "chassis_number" || str(t, duplicates[0], "status") != "rejected" {
		t.Errorf("duplicate_vehicles = %v", duplicates)
	}
}

func TestReviewAdminListing_Approve(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user, seller, d := submittedListing(t, h)
	reviewerUser := h.Staff(t, "reviewer")
	reviewer := h.SignIn(t, reviewerUser)
	path := adminPath(d.ID)
	approve := map[string]any{"decision": "approved", "reason": "Photographs and documents agree with the description."}

	// Everything that stands in the way is listed at once.
	exec(t, h, `UPDATE seller_profiles SET status = 'pending' WHERE user_id = $1`, user.ID)
	processing := insertAsset(t, h, user.ID, d.ID, asset{Category: "faults", Status: "processing"})
	unreviewed := insertAsset(t, h, user.ID, d.ID, asset{Category: "interior", Redaction: "not_reviewed"})
	pending := insertAsset(t, h, user.ID, d.ID, asset{Category: "exterior", Redaction: "required"})
	var odometer uuid.UUID
	scan(t, h, `SELECT id FROM media_assets WHERE listing_id = $1 AND slot = 'odometer'`, []any{d.ID}, &odometer)
	exec(t, h, `UPDATE media_assets SET status = 'rejected', reject_reason = 'Out of focus.' WHERE id = $1`, odometer)
	exec(t, h, `UPDATE listings SET viewing_notes = 'Call 0300 1234567 to view.' WHERE id = $1`, d.ID)
	// Another active listing with the same registration number: the chassis index
	// cannot see it.
	twin := h.Listing(t, h.VerifiedSeller(t), testkit.ListingOptions{Status: testkit.ListingSubmitted})
	exec(t, h, `UPDATE listings SET registration_no_hmac = $2 WHERE id = $1`, twin.ID, h.Keyring.BlindIndex("registration_no", sentinelRegistration))
	exec(t, h, `INSERT INTO listing_verifications (listing_id, code, verified_by) VALUES ($1, 'independent_inspection', $2)`, d.ID, reviewerUser.ID)

	blocked := reviewer.POST(t, path+"/review", approve)
	requireCode(t, blocked, http.StatusUnprocessableEntity, "listing_not_approvable")
	codes := blockerCodes(t, blocked)
	for _, want := range []string{
		"seller_not_verified", "media_not_ready", "media_redaction_unreviewed", "media_redaction_pending",
		"required_photo_missing", "contact_details", "duplicate_vehicle", "verification_evidence_missing",
	} {
		if !slices.Contains(codes, want) {
			t.Errorf("blockers %v lack %s", codes, want)
		}
	}
	byAsset := map[string]string{}
	for _, entry := range list(t, blocked.JSON, "blockers") {
		if id, ok := at(t, entry, "asset_id").(string); ok {
			byAsset[id] = str(t, entry, "code")
		}
	}
	if byAsset[processing.String()] != "media_not_ready" || byAsset[unreviewed.String()] != "media_redaction_unreviewed" ||
		byAsset[pending.String()] != "media_redaction_pending" {
		t.Errorf("a blocker about one file names it: %v", byAsset)
	}
	absent(t, "the blocked approval", blocked.Body, "0300 1234567", sentinelChassis, sentinelRegistrationStored, "IMG_SECRET_FILE")
	if got := seller.GET(t, d.Path); str(t, got.JSON, "status") != "submitted" {
		t.Fatalf("a blocked approval changes nothing: %s", got.Body)
	}
	if n := count(t, h, `SELECT count(*) FROM listing_reviews WHERE listing_id = $1`, d.ID); n != 0 {
		t.Fatalf("a blocked approval recorded %d reviews", n)
	}

	// With every blocker cleared, the approval goes through.
	exec(t, h, `UPDATE seller_profiles SET status = 'verified' WHERE user_id = $1`, user.ID)
	exec(t, h, `UPDATE media_assets SET status = 'removed' WHERE id = ANY($1)`, []uuid.UUID{processing, pending})
	exec(t, h, `UPDATE media_assets SET redaction_status = 'not_required' WHERE id = $1`, unreviewed)
	insertAsset(t, h, user.ID, d.ID, asset{Slot: "odometer", Category: "interior"})
	exec(t, h, `UPDATE listings SET viewing_notes = 'Weekday evenings, by appointment.' WHERE id = $1`, d.ID)
	exec(t, h, `UPDATE listings SET status = 'withdrawn' WHERE id = $1`, twin.ID)
	exec(t, h, `DELETE FROM listing_verifications WHERE listing_id = $1`, d.ID)

	approved := reviewer.POST(t, path+"/review", approve).RequireStatus(t, http.StatusOK)
	if str(t, approved.JSON, "status") != "approved" || str(t, approved.JSON, "approved_by", "id") != reviewerUser.ID.String() ||
		at(t, approved.JSON, "approved_at") == nil {
		t.Fatalf("the approved listing: %s", approved.Body)
	}
	reviews := list(t, approved.JSON, "reviews")
	if len(reviews) != 1 || str(t, reviews[0], "decision") != "approved" || num(t, reviews[0], "revision") != 1 ||
		str(t, reviews[0], "reviewer", "id") != reviewerUser.ID.String() {
		t.Errorf("reviews = %v", reviews)
	}
	// The review record, the audit entry, the notification and the publication
	// job were committed together.
	if n := count(t, h, `SELECT count(*) FROM listing_reviews WHERE listing_id = $1 AND decision = 'approved' AND reviewer_id = $2`, d.ID, reviewerUser.ID); n != 1 {
		t.Errorf("%d review records, want 1", n)
	}
	var reason string
	scan(t, h, `SELECT reason FROM audit_log WHERE action = 'listing.approved' AND target_id = $1 AND actor_user_id = $2 AND actor_kind = 'staff'`,
		[]any{d.ID.String(), reviewerUser.ID}, &reason)
	if reason != approve["reason"] {
		t.Errorf("the audit entry carries the reason given, got %q", reason)
	}
	if notices(t, h, user.ID, "listing_approved") != 1 {
		t.Error("the seller was not told about the approval")
	}
	if n := count(t, h, `SELECT count(*) FROM jobs WHERE kind = 'media.publish_listing' AND payload = jsonb_build_object('listing_id', $1::text)`, d.ID.String()); n != 1 {
		t.Errorf("%d media.publish_listing jobs for the listing, want 1", n)
	}

	// Decided once: the revision is no longer waiting.
	requireCode(t, reviewer.POST(t, path+"/review", approve), http.StatusConflict, "decision_not_applicable")
	// Review records are append-only, for every role.
	if _, err := h.Pool.Exec(ctxFor(t), `UPDATE listing_reviews SET reason = 'rewritten' WHERE listing_id = $1`, d.ID); err == nil {
		t.Error("a review record was rewritten in SQL")
	}
	if got := seller.GET(t, d.Path); str(t, got.JSON, "status") != "approved" || len(list(t, got.JSON, "reviews")) != 1 {
		t.Errorf("the seller sees the approval: %s", got.Body)
	}
}

func TestReviewAdminListing_ChangesRequestedAndRejected(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user, seller, d := submittedListing(t, h)
	reviewer := h.SignIn(t, h.Staff(t, "reviewer"))
	path := adminPath(d.ID) + "/review"

	for name, body := range map[string]map[string]any{
		"no reason":             {"decision": "rejected"},
		"short reason":          {"decision": "rejected", "reason": "no"},
		"blank reason":          {"decision": "rejected", "reason": "            "},
		"unknown decision":      {"decision": "maybe", "reason": "A reason that is long enough."},
		"changes without items": {"decision": "changes_requested", "reason": "A reason that is long enough."},
		"empty items":           {"decision": "changes_requested", "reason": "A reason that is long enough.", "items": []any{}},
		"items with approval":   {"decision": "approved", "reason": "A reason that is long enough.", "items": []any{map[string]any{"section": "photos", "message": "Retake it."}}},
		"unknown section":       {"decision": "changes_requested", "reason": "A reason that is long enough.", "items": []any{map[string]any{"section": "engine", "message": "Describe it."}}},
		"short message":         {"decision": "changes_requested", "reason": "A reason that is long enough.", "items": []any{map[string]any{"section": "photos", "message": "No"}}},
		"unknown property":      {"decision": "rejected", "reason": "A reason that is long enough.", "status": "approved"},
	} {
		if got := reviewer.POST(t, path, body); got.Status != http.StatusBadRequest || got.Code() != "validation_failed" {
			t.Errorf("%s: %d %q, want 400 validation_failed", name, got.Status, got.Code())
		}
	}

	returned := reviewer.POST(t, path, map[string]any{
		"decision": "changes_requested", "reason": "Two points need correcting before this can be approved.",
		"items": []any{
			map[string]any{"section": "photos", "message": "The odometer photograph is out of focus. Please retake it."},
			map[string]any{"section": "history", "message": "Please say whether the bumper repair involved structural work."},
		},
	}).RequireStatus(t, http.StatusOK)
	if str(t, returned.JSON, "status") != "changes_requested" || len(list(t, returned.JSON, "reviews", 0, "items")) != 2 {
		t.Fatalf("the listing went back to the seller with the requests: %s", returned.Body)
	}
	if got := auditActions(t, h, "listing", d.ID); !contains(got, "listing.changes_requested") {
		t.Errorf("audit log = %v", got)
	}
	if notices(t, h, user.ID, "listing_changes_requested") != 1 {
		t.Error("the seller was not told about the request for changes")
	}
	if n := count(t, h, `SELECT count(*) FROM jobs WHERE kind = 'media.publish_listing'`); n != 0 {
		t.Errorf("%d publication jobs without an approval", n)
	}
	requireCode(t, reviewer.POST(t, path, map[string]any{"decision": "rejected", "reason": "It is with the seller now."}),
		http.StatusConflict, "decision_not_applicable")

	// The seller acts on it and the next revision is rejected.
	current := seller.GET(t, d.Path)
	d.Version = num(t, current.JSON, "version")
	seller.POST(t, d.Path+"/resubmit", map[string]any{"version": d.Version, "accept_seller_terms_version": sellerTermsVersion(t, h)}).
		RequireStatus(t, http.StatusOK)
	rejected := reviewer.POST(t, path, map[string]any{"decision": "rejected", "reason": "The ownership document names another person."}).
		RequireStatus(t, http.StatusOK)
	if str(t, rejected.JSON, "status") != "rejected" || str(t, rejected.JSON, "closed_reason") != "The ownership document names another person." ||
		len(list(t, rejected.JSON, "reviews")) != 2 || num(t, rejected.JSON, "reviews", 0, "revision") != 2 {
		t.Errorf("the rejected listing: %s", rejected.Body)
	}
	final := seller.GET(t, d.Path).RequireStatus(t, http.StatusOK)
	if str(t, final.JSON, "closed_reason") != "The ownership document names another person." || at(t, final.JSON, "actions", "relist") != true {
		t.Errorf("the seller reads the reason and can relist: %s", final.Body)
	}
	if notices(t, h, user.ID, "listing_rejected") != 1 {
		t.Error("the seller was not told about the rejection")
	}
}

// Nobody reviews a listing they have a stake in: not its seller, not an account
// on its seller's team.
func TestReviewAdminListing_OwnListingRefused(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	reject := map[string]any{"decision": "rejected", "reason": "Deciding on a listing I have a stake in."}

	// A reviewer who is also a seller.
	ownerUser := h.Staff(t, "reviewer")
	exec(t, h, `INSERT INTO seller_profiles (user_id, status, submitted_at) VALUES ($1, 'verified', now())`, ownerUser.ID)
	own := h.Listing(t, ownerUser, testkit.ListingOptions{Status: testkit.ListingSubmitted})
	owner := h.SignIn(t, ownerUser)
	reason := "Recording something on my own listing."
	for name, response := range map[string]*testkit.Response{
		"review":        owner.POST(t, adminPath(own.ID)+"/review", reject),
		"verifications": owner.PUT(t, adminPath(own.ID)+"/verifications", map[string]any{"verifications": []any{}, "reason": reason}),
		"inspections":   owner.POST(t, adminPath(own.ID)+"/inspections", map[string]any{"source": "independent", "inspected_on": "2026-12-01", "reason": reason}),
		"findings":      owner.PUT(t, adminPath(own.ID)+"/findings", map[string]any{"findings": []any{}, "reason": reason}),
	} {
		if response.Status != http.StatusForbidden || response.Code() != "forbidden" {
			t.Errorf("%s on one's own listing: %d %q, want 403 forbidden", name, response.Status, response.Code())
		}
	}

	// A reviewer on the seller's team.
	sellerUser := h.VerifiedSeller(t)
	listing := h.Listing(t, sellerUser, testkit.ListingOptions{Status: testkit.ListingSubmitted})
	teammateUser := h.Staff(t, "reviewer")
	exec(t, h, `INSERT INTO seller_team_members (seller_user_id, member_user_id) VALUES ($1, $2)`, sellerUser.ID, teammateUser.ID)
	requireCode(t, h.SignIn(t, teammateUser).POST(t, adminPath(listing.ID)+"/review", reject), http.StatusForbidden, "forbidden")

	// Neither listing was decided; an unrelated reviewer can decide both.
	if n := count(t, h, `SELECT count(*) FROM listing_reviews WHERE listing_id = ANY($1)`, []uuid.UUID{own.ID, listing.ID}); n != 0 {
		t.Fatalf("%d reviews were recorded by people with a stake", n)
	}
	unrelated := h.SignIn(t, h.Staff(t, "reviewer"))
	unrelated.POST(t, adminPath(own.ID)+"/review", reject).RequireStatus(t, http.StatusOK)
	unrelated.POST(t, adminPath(listing.ID)+"/review", reject).RequireStatus(t, http.StatusOK)
}

func TestSetAdminListingVerifications(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user, seller, d := submittedListing(t, h)
	firstUser, secondUser := h.Staff(t, "reviewer"), h.Staff(t, "reviewer")
	first, second := h.SignIn(t, firstUser), h.SignIn(t, secondUser)
	path := adminPath(d.ID) + "/verifications"
	reason := "Recording the checks completed during review."

	// A label means what its definition says, so what it refers to must be on record.
	exec(t, h, `UPDATE seller_profiles SET status = 'pending' WHERE user_id = $1`, user.ID)
	missing := first.PUT(t, path, map[string]any{"reason": reason, "verifications": []any{
		map[string]any{"code": "seller_identity_checked"},
		map[string]any{"code": "chassis_number_matched"},
		map[string]any{"code": "independent_inspection"},
		map[string]any{"code": "registration_checked"},
	}})
	requireCode(t, missing, http.StatusUnprocessableEntity, "verification_evidence_missing")
	if got := fieldErrors(t, missing); len(got) != 4 || got["verifications.1.code"] != "evidence_missing" {
		t.Errorf("each label whose evidence is missing is named: %v", got)
	}
	if n := count(t, h, `SELECT count(*) FROM listing_verifications WHERE listing_id = $1`, d.ID); n != 0 {
		t.Fatalf("%d labels were recorded without evidence", n)
	}
	exec(t, h, `UPDATE seller_profiles SET status = 'verified' WHERE user_id = $1`, user.ID)

	for name, body := range map[string]map[string]any{
		"no reason":    {"verifications": []any{}},
		"unknown code": {"reason": reason, "verifications": []any{map[string]any{"code": "blessed"}}},
		"twice":        {"reason": reason, "verifications": []any{map[string]any{"code": "ownership_document_seen"}, map[string]any{"code": "ownership_document_seen"}}},
		"empty note":   {"reason": reason, "verifications": []any{map[string]any{"code": "ownership_document_seen", "note": ""}}},
	} {
		if got := first.PUT(t, path, body); got.Status != http.StatusBadRequest || got.Code() != "validation_failed" {
			t.Errorf("%s: %d %q, want 400 validation_failed", name, got.Status, got.Code())
		}
	}

	recorded := first.PUT(t, path, map[string]any{"reason": reason, "verifications": []any{
		map[string]any{"code": "seller_identity_checked", "note": "Identity card compared with the seller account."},
		map[string]any{"code": "ownership_document_seen"},
		map[string]any{"code": "chassis_number_matched", "note": "Matches the registration book."},
		map[string]any{"code": "registration_checked", "note": "Looked up on the Punjab excise site on 12 December."},
	}}).RequireStatus(t, http.StatusOK)
	labels := list(t, recorded.JSON, "verifications")
	if len(labels) != 4 {
		t.Fatalf("four labels were recorded: %s", recorded.Body)
	}
	firstAt := map[string]string{}
	for _, label := range labels {
		if str(t, label, "verified_by", "id") != firstUser.ID.String() {
			t.Errorf("the label %s names its verifier: %v", str(t, label, "code"), label)
		}
		firstAt[str(t, label, "code")] = str(t, label, "verified_at")
	}

	// Replacing the set: a label that stays keeps its verifier and time and only
	// its note changes, a new one is the caller's, one left out is removed.
	exec(t, h, `INSERT INTO inspections (listing_id, source, inspected_on) VALUES ($1, 'independent', current_date - 3)`, d.ID)
	replaced := second.PUT(t, path, map[string]any{"reason": reason, "verifications": []any{
		map[string]any{"code": "seller_identity_checked", "note": "Checked again against the renewed card."},
		map[string]any{"code": "independent_inspection", "note": "Report received directly from the inspector."},
	}}).RequireStatus(t, http.StatusOK)
	labels = list(t, replaced.JSON, "verifications")
	if len(labels) != 2 {
		t.Fatalf("the set was replaced: %s", replaced.Body)
	}
	for _, label := range labels {
		switch str(t, label, "code") {
		case "seller_identity_checked":
			if str(t, label, "verified_by", "id") != firstUser.ID.String() || str(t, label, "verified_at") != firstAt["seller_identity_checked"] ||
				str(t, label, "note") != "Checked again against the renewed card." {
				t.Errorf("a label that stays keeps its verifier and time: %v", label)
			}
		case "independent_inspection":
			if str(t, label, "verified_by", "id") != secondUser.ID.String() {
				t.Errorf("a new label is the caller's: %v", label)
			}
		default:
			t.Errorf("unexpected label %v", label)
		}
	}
	var metadata string
	scan(t, h, `SELECT metadata::text FROM audit_log WHERE action = 'listing.verification_recorded' AND target_id = $1 AND actor_user_id = $2`,
		[]any{d.ID.String(), secondUser.ID}, &metadata)
	if metadata == "" {
		t.Error("the change of labels was not audited")
	}

	// The staff notes are for staff: the seller's preview shows the label, not the note.
	preview := seller.GET(t, d.Path+"/preview").RequireStatus(t, http.StatusOK)
	if len(list(t, preview.JSON, "verification_labels")) != 2 {
		t.Errorf("the lot will carry the two labels: %v", at(t, preview.JSON, "verification_labels"))
	}
	absent(t, "the preview", preview.Body, "renewed card", "directly from the inspector")

	// An empty list removes them all. Before the first submission there is nothing to label.
	cleared := first.PUT(t, path, map[string]any{"reason": reason, "verifications": []any{}}).RequireStatus(t, http.StatusOK)
	if len(list(t, cleared.JSON, "verifications")) != 0 {
		t.Errorf("an empty list removes every label: %s", cleared.Body)
	}
	never := h.Listing(t, user, testkit.ListingOptions{Status: testkit.ListingDraft})
	requireCode(t, first.PUT(t, adminPath(never.ID)+"/verifications", map[string]any{"reason": reason, "verifications": []any{}}),
		http.StatusConflict, "listing_not_editable")
	requireCode(t, first.PUT(t, adminPath(uuid.New())+"/verifications", map[string]any{"reason": reason, "verifications": []any{}}),
		http.StatusNotFound, "not_found")
}

func TestAdminListingInspectionsAndFindings(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user, seller, d := submittedListing(t, h)
	reviewerUser := h.Staff(t, "reviewer")
	reviewer := h.SignIn(t, reviewerUser)
	path := adminPath(d.ID)
	reason := "Recording the independent inspection carried out this month."
	closeup := insertAsset(t, h, user.ID, d.ID, asset{Category: "faults"})
	report := insertAsset(t, h, user.ID, d.ID, asset{Purpose: "inspection_report"})
	otherListing := h.Listing(t, user, testkit.ListingOptions{Status: testkit.ListingSubmitted})
	elsewhere := insertAsset(t, h, user.ID, otherListing.ID, asset{Category: "faults"})
	exec(t, h, `INSERT INTO condition_findings (listing_id, seq, area, finding, severity, source) VALUES ($1, 1, 'Boot', 'Tool kit incomplete', 'info', 'seller_statement')`, d.ID)

	// Findings said to come from an independent inspection need one on record.
	finding := map[string]any{"area": "Left rear door", "finding": "Paint scratch", "severity": "minor",
		"description": "About 12 cm, through the clear coat.", "closeup_asset_id": closeup}
	requireCode(t, reviewer.PUT(t, path+"/findings", map[string]any{"reason": reason, "findings": []any{finding}}),
		http.StatusUnprocessableEntity, "inspection_required")

	for name, body := range map[string]map[string]any{
		"no reason":      {"source": "independent", "inspected_on": "2026-12-10"},
		"no date":        {"source": "independent", "reason": reason},
		"unknown source": {"source": "rumour", "inspected_on": "2026-12-10", "reason": reason},
		"in the future":  {"source": "independent", "inspected_on": "2099-01-01", "reason": reason},
		"bad checklist":  {"source": "independent", "inspected_on": "2026-12-10", "reason": reason, "checklist": []any{map[string]any{"section": "Body", "item": "Paint", "result": "splendid", "note": nil}}},
	} {
		if got := reviewer.POST(t, path+"/inspections", body); got.Status != http.StatusBadRequest || got.Code() != "validation_failed" {
			t.Errorf("%s: %d %q, want 400 validation_failed", name, got.Status, got.Code())
		}
	}
	// The report must be an inspection report of this listing that passed its scan.
	for name, id := range map[string]uuid.UUID{"a photograph": closeup, "another listing's file": elsewhere, "unknown": uuid.New()} {
		got := reviewer.POST(t, path+"/inspections", map[string]any{"source": "independent", "inspected_on": "2026-12-10", "reason": reason, "report_asset_id": id})
		if got.Status != http.StatusUnprocessableEntity || got.Code() != "asset_not_usable" {
			t.Errorf("report that is %s: %d %q, want 422 asset_not_usable", name, got.Status, got.Code())
		}
	}

	// A report the seller supplied is not an independent inspection.
	reviewer.POST(t, path+"/inspections", map[string]any{"source": "seller_provided", "inspected_on": "2026-11-20", "reason": reason,
		"summary": "Workshop check before sale."}).RequireStatus(t, http.StatusCreated)
	requireCode(t, reviewer.PUT(t, path+"/findings", map[string]any{"reason": reason, "findings": []any{finding}}),
		http.StatusUnprocessableEntity, "inspection_required")

	recorded := reviewer.POST(t, path+"/inspections", map[string]any{
		"source": "independent", "inspector_org": "Lahore Vehicle Inspection Services", "inspector_name": "Tariq Mahmood",
		"inspected_on": "2026-12-10", "summary": "Sound mechanically. Cosmetic marks consistent with the mileage.", "overall_grade": "8.4 / 10",
		"checklist": []any{
			map[string]any{"section": "Body", "item": "Paint depth, rear bumper", "result": "advisory", "note": "Reading consistent with a refinished panel."},
			map[string]any{"section": "Engine", "item": "Oil leaks", "result": "pass", "note": nil},
		},
		"report_asset_id": report, "reason": reason,
	}).RequireStatus(t, http.StatusCreated)
	if str(t, recorded.JSON, "source") != "independent" || str(t, recorded.JSON, "inspected_on") != "2026-12-10" ||
		len(list(t, recorded.JSON, "checklist")) != 2 || str(t, recorded.JSON, "report_asset_id") != report.String() {
		t.Fatalf("the inspection as recorded: %s", recorded.Body)
	}
	if got := auditActions(t, h, "listing", d.ID); !contains(got, "listing.inspection_recorded") {
		t.Errorf("audit log = %v", got)
	}

	// Wrong photographs are refused, naming the entry.
	unusable := reviewer.PUT(t, path+"/findings", map[string]any{"reason": reason, "findings": []any{
		map[string]any{"area": "Sill", "finding": "Corrosion", "severity": "moderate", "closeup_asset_id": elsewhere},
		map[string]any{"area": "Roof", "finding": "Dent", "severity": "minor", "context_asset_id": report},
	}})
	requireCode(t, unusable, http.StatusUnprocessableEntity, "asset_not_usable")
	if got := fieldErrors(t, unusable); got["findings.0.closeup_asset_id"] != "asset_not_usable" || got["findings.1.context_asset_id"] != "asset_not_usable" {
		t.Errorf("errors = %v", got)
	}
	requireCode(t, reviewer.PUT(t, path+"/findings", map[string]any{"reason": reason, "findings": []any{map[string]any{"area": "Sill"}}}),
		http.StatusBadRequest, "validation_failed")

	// The inspection's findings are numbered after the seller's and say where
	// they come from.
	set := reviewer.PUT(t, path+"/findings", map[string]any{"reason": reason, "findings": []any{
		finding,
		map[string]any{"area": "Front bumper", "finding": "Refinished panel", "severity": "info"},
	}}).RequireStatus(t, http.StatusOK)
	index := list(t, set.JSON, "findings")
	if len(index) != 3 || str(t, index[0], "source") != "seller_statement" || num(t, index[0], "seq") != 1 ||
		str(t, index[1], "source") != "independent_inspection" || num(t, index[1], "seq") != 2 || str(t, index[1], "finding") != "Paint scratch" ||
		num(t, index[2], "seq") != 3 {
		t.Fatalf("the Condition index: %s", set.Body)
	}
	if got := auditActions(t, h, "listing", d.ID); !contains(got, "listing.findings_recorded") {
		t.Errorf("audit log = %v", got)
	}

	// The staff view: the independent inspection comes first, with the
	// inspector's name, which is for staff only.
	detail := reviewer.GET(t, path).RequireStatus(t, http.StatusOK)
	inspections := list(t, detail.JSON, "inspections")
	if len(inspections) != 2 || str(t, inspections[0], "source") != "independent" || str(t, inspections[0], "inspector_name") != "Tariq Mahmood" {
		t.Errorf("inspections = %v", inspections)
	}
	// The seller sees the findings as not theirs to edit; the preview tells the
	// two sources apart and does not name the inspector.
	own := seller.GET(t, d.Path).RequireStatus(t, http.StatusOK)
	if findings := list(t, own.JSON, "findings"); len(findings) != 3 || at(t, findings[1], "editable") != false {
		t.Errorf("the seller's view of the index: %v", findings)
	}
	preview := seller.GET(t, d.Path+"/preview").RequireStatus(t, http.StatusOK)
	if str(t, preview.JSON, "condition", "inspection", "source") != "independent" ||
		str(t, preview.JSON, "condition", "findings", 0, "source") != "seller_statement" ||
		str(t, preview.JSON, "condition", "findings", 1, "source") != "independent_inspection" {
		t.Errorf("the preview distinguishes seller statements from the inspection: %v", at(t, preview.JSON, "condition"))
	}
	absent(t, "the preview", preview.Body, "Tariq Mahmood")

	// An empty list removes the inspection's findings and leaves the seller's.
	emptied := reviewer.PUT(t, path+"/findings", map[string]any{"reason": reason, "findings": []any{}}).RequireStatus(t, http.StatusOK)
	if index := list(t, emptied.JSON, "findings"); len(index) != 1 || str(t, index[0], "source") != "seller_statement" {
		t.Errorf("after removing the inspection's findings: %s", emptied.Body)
	}
}
