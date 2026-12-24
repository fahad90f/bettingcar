package bidding_test

import (
	"bytes"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// errorFields returns the code given for each field of a validation problem.
func errorFields(t testing.TB, r *testkit.Response) map[string]string {
	t.Helper()
	fields := map[string]string{}
	if r.Status != http.StatusBadRequest || r.Code() != "validation_failed" {
		t.Errorf("answer = %d %q, want 400 validation_failed", r.Status, r.Code())
		return fields
	}
	for _, problem := range field[[]any](t, r, "errors") {
		fields[as[string](t, at(t, problem, "field"), "field")] = as[string](t, at(t, problem, "code"), "code")
	}
	return fields
}

// From an approved listing to a public lot: the draft is private, can be changed
// and is checked; publication freezes the listing and the terms, records what the
// lot is bound to, writes the first event and announces the lot, once.
func TestDraftPatchAndPublish(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	manager, managerUser := staffClient(t, h, authz.RoleAuctionManager)
	const reserve = openingMinor + 40*incrementMinor
	listing, seller := publishableListing(t, h, testkit.ListingOptions{ReserveMinor: reserve})
	body := with(draftBody(listing.ID, 48*time.Hour, 7*24*time.Hour), "reserve", amount(reserve))

	created := manager.POST(t, adminAuctionsPath, body).RequireStatus(t, http.StatusCreated)
	id := uuid.MustParse(field[string](t, created, "auction_id"))
	lot := field[int64](t, created, "lot_number")
	document := object(t, created)
	if document["status"] != "draft" || document["phase"] != nil || document["state"] != nil || document["published_at"] != nil ||
		field[string](t, created, "slug") != fmt.Sprintf("%03d-2022-honda-civic-rs", lot) {
		t.Errorf("draft = %s", created.Body)
	}
	if got := field[string](t, created, "terms", "reserve", "amount"); got != amount(reserve) {
		t.Errorf("reserve = %s, want the listing's %s", got, amount(reserve))
	}
	if len(field[[]any](t, created, "publish_blockers")) != 0 {
		t.Errorf("a complete listing is blocked: %s", created.Body)
	}
	if field[string](t, created, "created_by", "id") != managerUser.ID.String() {
		t.Errorf("created_by = %v", document["created_by"])
	}

	// Nobody outside the console can see a draft.
	for _, suffix := range []string{"/state", "/bids", "/events"} {
		requireCode(t, h.GET(t, auctionPath(id, suffix)), http.StatusNotFound, "not_found")
	}
	requireCode(t, manager.POST(t, adminAuctionsPath, body), http.StatusConflict, "auction_exists")

	// The draft can change; what is not sent stays.
	starts := time.Now().Add(72 * time.Hour).UTC().Truncate(time.Second)
	patched := manager.PATCH(t, adminPath(id, ""), map[string]any{
		"starts_at": starts.Format(time.RFC3339), "ends_at": starts.Add(24 * time.Hour).Format(time.RFC3339),
		"reason": "The seller asked for a later, shorter auction.",
	}).RequireStatus(t, http.StatusOK)
	if !timeField(t, patched, "terms", "starts_at").Equal(starts) || !timeField(t, patched, "terms", "scheduled_ends_at").Equal(starts.Add(24*time.Hour)) ||
		field[string](t, patched, "terms", "reserve", "amount") != amount(reserve) || field[string](t, patched, "terms", "opening_bid", "amount") != amount(openingMinor) {
		t.Errorf("after the patch: %s", patched.Body)
	}

	before := time.Now().Add(-time.Second)
	published := manager.POST(t, adminPath(id, "/publish"), because("The listing is approved and the seller confirmed.")).
		RequireStatus(t, http.StatusOK)
	if field[string](t, published, "status") != "scheduled" || field[string](t, published, "phase") != "upcoming" ||
		field[string](t, published, "published_by", "id") != managerUser.ID.String() {
		t.Errorf("published = %s", published.Body)
	}

	// The lot is bound to the schedule and the terms that were current.
	var (
		frozenAt, publishedAt       time.Time
		listingStatus               string
		schedule, terms             uuid.UUID
		currentSchedule, currentDoc uuid.UUID
		version                     int64
	)
	err := h.Pool.QueryRow(testCtx, `
		SELECT l.frozen_at, l.status, a.published_at, a.fee_schedule_id, a.terms_version_id, a.version,
		       (SELECT id FROM fee_schedules WHERE status = 'published' AND currency = 'PKR'),
		       (SELECT id FROM terms_versions WHERE status = 'published' AND kind = 'buyer_terms')
		FROM auctions a JOIN listings l ON l.id = a.listing_id WHERE a.id = $1`, id).
		Scan(&frozenAt, &listingStatus, &publishedAt, &schedule, &terms, &version, &currentSchedule, &currentDoc)
	if err != nil {
		t.Fatal(err)
	}
	if listingStatus != "in_auction" || !frozenAt.Equal(publishedAt) || publishedAt.Before(before) {
		t.Errorf("listing is %s, frozen at %s, published at %s", listingStatus, frozenAt, publishedAt)
	}
	if schedule != currentSchedule || terms != currentDoc {
		t.Errorf("bound to schedule %s and terms %s, want the current %s and %s", schedule, terms, currentSchedule, currentDoc)
	}
	if got := field[string](t, published, "terms", "buyer_terms", "version"); got != termsVersion {
		t.Errorf("buyer terms = %q", got)
	}

	// The first event carries the public state of the new version.
	var kind, payload string
	if err := h.Pool.QueryRow(testCtx, `SELECT type, payload::text FROM auction_events WHERE auction_id = $1 AND version = $2`, id, version).
		Scan(&kind, &payload); err != nil || kind != "published" {
		t.Fatalf("the first event is %q (err=%v)", kind, err)
	}
	if strings.Contains(payload, fmt.Sprint(reserve)) || strings.Contains(payload, amount(reserve)) {
		t.Errorf("the published event carries the reserve: %s", payload)
	}
	state := h.GET(t, auctionPath(id, "/state")).RequireStatus(t, http.StatusOK)
	if field[string](t, state, "phase") != "upcoming" || field[int64](t, state, "version") != version || field[string](t, state, "reserve_status") != "reserve_not_met" {
		t.Errorf("public state = %s", state.Body)
	}
	if jobs := jobsOf(t, h, "auction.published"); len(jobs) != 1 || jobs[0]["auction_id"] != id.String() || len(jobs[0]) != 1 {
		t.Errorf("auction.published jobs = %v", jobs)
	}
	if n := len(notices(t, h, seller.ID, "listing_scheduled")); n != 1 {
		t.Errorf("the seller has %d scheduling notices, want 1", n)
	}
	for _, action := range []string{"auction.created", "auction.updated", "auction.published"} {
		if n := auditEntries(t, h, action, id.String()); n != 1 {
			t.Errorf("%d %s audit entries, want 1", n, action)
		}
	}
	var leaked int64
	if leaked = count(t, h, `SELECT count(*) FROM audit_log WHERE metadata::text LIKE '%' || $1 || '%'`, fmt.Sprint(reserve)); leaked != 0 {
		t.Errorf("%d audit entries carry the reserve value", leaked)
	}

	// Everything is frozen now: the terms through the API, the listing in the database.
	requireCode(t, manager.PATCH(t, adminPath(id, ""), with(because("A late change of mind."), "opening_bid", amount(openingMinor-incrementMinor))),
		http.StatusConflict, "auction_not_draft")
	requireCode(t, manager.POST(t, adminPath(id, "/publish"), because("Once more, for good measure.")), http.StatusConflict, "auction_not_draft")
	if _, err := h.Pool.Exec(testCtx, `UPDATE listings SET mileage_km = 1000 WHERE id = $1`, listing.ID); sqlState(err) != sqlRestrictViolation {
		t.Errorf("a published listing's mileage could be changed: %v", err)
	}

	// A new fee schedule and new terms published afterwards concern later lots only.
	if _, err := h.Pool.Exec(testCtx, `
		INSERT INTO fee_schedules (code, version, label, currency, buyer_fee_bps, seller_commission_bps, payment_window_hours, status, published_at)
		VALUES ('PK-LATER', 1, 'A later schedule', 'PKR', 900, 900, 24, 'published', clock_timestamp())`); err != nil {
		t.Fatal(err)
	}
	again := manager.GET(t, adminPath(id, "")).RequireStatus(t, http.StatusOK)
	if got := field[string](t, again, "terms", "fee_schedule", "code"); got != "PK-SAMPLE" {
		t.Errorf("the published lot moved to fee schedule %q", got)
	}
}

// What a draft request can get wrong, and what the answer names.
func TestDraftsAreValidated(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	manager, _ := staffClient(t, h, authz.RoleAuctionManager)
	seller := h.VerifiedSeller(t)
	listing := h.Listing(t, seller, testkit.ListingOptions{})
	body := draftBody(listing.ID, time.Hour, 24*time.Hour)

	for name, tt := range map[string]struct {
		body  map[string]any
		field string
		code  string
	}{
		"no listing":              {without(body, "listing_id"), "listing_id", "required"},
		"a listing that is no id": {with(body, "listing_id", "lot 24"), "listing_id", "invalid_uuid"},
		"no opening bid":          {without(body, "opening_bid"), "opening_bid", "required"},
		"an opening bid of zero":  {with(body, "opening_bid", "0"), "opening_bid", "invalid_amount"},
		"half a rupee":            {with(body, "opening_bid", "8000000.50"), "opening_bid", "not_multiple_of_bid_unit"},
		// The contract requires the increment, as it requires the reserve: the
		// manager confirms the figures the lot is scheduled under.
		"no increment":             {without(body, "increment"), "increment", "required"},
		"an increment off unit":    {with(body, "increment", "25000.01"), "increment", "not_multiple_of_bid_unit"},
		"a reserve left out":       {without(body, "reserve"), "reserve", "required"},
		"a reserve below opening":  {with(body, "reserve", amount(openingMinor-incrementMinor)), "reserve", "below_opening_bid"},
		"an end before the start":  {with(body, "ends_at", body["starts_at"]), "ends_at", "not_after_start"},
		"a start that is no time":  {with(body, "starts_at", "tomorrow"), "starts_at", "invalid_datetime"},
		"a reason that says less":  {with(body, "reason", "ok"), "reason", "too_short"},
		"a reason of spaces":       {with(body, "reason", "                 "), "reason", "required"},
		"a reason of 1001 letters": {with(body, "reason", strings.Repeat("a", 1001)), "reason", "too_long"},
		// A character the database cannot store is a fault of the request.
		"a reason with a NUL": {with(body, "reason", "Scheduling it \x00 for this week."), "reason", "invalid_characters"},
	} {
		if got := errorFields(t, manager.POST(t, adminAuctionsPath, tt.body)); got[tt.field] != tt.code {
			t.Errorf("%s: errors = %v, want %s: %s", name, got, tt.field, tt.code)
		}
	}
	// Times closer together than the database can tell apart are the same time.
	starts := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	hair := with(with(body, "starts_at", starts.Add(100*time.Nanosecond).Format(time.RFC3339Nano)),
		"ends_at", starts.Add(200*time.Nanosecond).Format(time.RFC3339Nano))
	if got := errorFields(t, manager.POST(t, adminAuctionsPath, hair)); got["ends_at"] != "not_after_start" {
		t.Errorf("an auction of 100 nanoseconds: errors = %v", got)
	}

	requireCode(t, manager.POST(t, adminAuctionsPath, with(body, "listing_id", uuid.NewString())), http.StatusUnprocessableEntity, "listing_not_approved")
	for _, status := range []string{testkit.ListingDraft, testkit.ListingSubmitted, testkit.ListingRejected} {
		other := h.Listing(t, seller, testkit.ListingOptions{Status: status})
		requireCode(t, manager.POST(t, adminAuctionsPath, with(body, "listing_id", other.ID.String())), http.StatusUnprocessableEntity, "listing_not_approved")
	}
	// The reserve is the seller's: a figure the listing does not carry is refused,
	// and the refusal does not say what the right one is.
	reserved := h.Listing(t, seller, testkit.ListingOptions{ReserveMinor: openingMinor + 7*incrementMinor})
	for _, sent := range []any{nil, amount(openingMinor + 6*incrementMinor)} {
		refused := requireCode(t, manager.POST(t, adminAuctionsPath, with(with(body, "listing_id", reserved.ID.String()), "reserve", sent)),
			http.StatusUnprocessableEntity, "reserve_mismatch")
		if bytes.Contains(refused.Body, []byte("8175000")) {
			t.Errorf("the refusal gives the reserve away: %s", refused.Body)
		}
	}
	requireCode(t, manager.POST(t, adminAuctionsPath, with(body, "reserve", amount(openingMinor+incrementMinor))), http.StatusUnprocessableEntity, "reserve_mismatch")
	if n := count(t, h, `SELECT count(*) FROM auctions`); n != 0 {
		t.Fatalf("%d drafts were created by refused requests", n)
	}

	id := draftThroughAPI(t, manager, body)
	reason := because("Correcting the draft before publication.")
	for name, tt := range map[string]struct {
		body  map[string]any
		field string
		code  string
	}{
		"nothing to change":              {reason, "", "nothing_to_change"},
		"an end before the draft starts": {with(reason, "ends_at", time.Now().UTC().Format(time.RFC3339)), "ends_at", "not_after_start"},
		"a start after the draft ends":   {with(reason, "starts_at", time.Now().Add(1000*time.Hour).UTC().Format(time.RFC3339)), "ends_at", "not_after_start"},
		"an opening bid off unit":        {with(reason, "opening_bid", "8000000.01"), "opening_bid", "not_multiple_of_bid_unit"},
		"no reason":                      {map[string]any{"increment": amount(incrementMinor)}, "reason", "required"},
		// Null means "no reserve" for the reserve and nothing at all for the
		// rest, which the contract does not allow.
		"an opening bid of null": {with(with(reason, "opening_bid", nil), "increment", amount(2*incrementMinor)), "opening_bid", "required"},
		"a start of null":        {with(with(reason, "starts_at", nil), "increment", amount(2*incrementMinor)), "starts_at", "required"},
	} {
		if got := errorFields(t, manager.PATCH(t, adminPath(id, ""), tt.body)); got[tt.field] != tt.code {
			t.Errorf("patching with %s: errors = %v, want %s: %s", name, got, tt.field, tt.code)
		}
	}
	requireCode(t, manager.PATCH(t, adminPath(id, ""), with(reason, "reserve", amount(openingMinor+incrementMinor))), http.StatusUnprocessableEntity, "reserve_mismatch")
	requireCode(t, manager.PATCH(t, adminPath(uuid.New(), ""), with(reason, "reserve", nil)), http.StatusNotFound, "not_found")
	if n := auditEntries(t, h, "auction.updated", id.String()); n != 0 {
		t.Errorf("%d changes were recorded for refused patches", n)
	}
	// The search box of the console may hold anything a browser can send.
	if answer := manager.GET(t, adminAuctionsPath+"?q=civic%00"); answer.Status != http.StatusBadRequest {
		t.Errorf("a search with a NUL answered %d %s, want 400", answer.Status, answer.Code())
	}
}

// Each thing that stands in the way of publication, alone, blocks it with its
// own code, on the draft as well as on the attempt; nothing is half done.
func TestPublicationBlockers(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	manager, _ := staffClient(t, h, authz.RoleAuctionManager)

	photo := func(sql string) func(t *testing.T, listing testkit.Listing, photos map[string]uuid.UUID) string {
		return func(t *testing.T, listing testkit.Listing, photos map[string]uuid.UUID) string {
			id := photos["odometer"]
			if _, err := h.Pool.Exec(testCtx, sql, id); err != nil {
				t.Fatal(err)
			}
			return id.String()
		}
	}
	record := func(sql string, arg func(testkit.Listing) uuid.UUID) func(*testing.T, testkit.Listing, map[string]uuid.UUID) string {
		return func(t *testing.T, listing testkit.Listing, _ map[string]uuid.UUID) string {
			if _, err := h.Pool.Exec(testCtx, sql, arg(listing)); err != nil {
				t.Fatal(err)
			}
			return ""
		}
	}
	ofListing := func(l testkit.Listing) uuid.UUID { return l.ID }
	ofSeller := func(l testkit.Listing) uuid.UUID { return l.SellerID }

	for _, tt := range []struct {
		code string
		name string
		// block puts the obstacle in the way and returns the photograph it
		// concerns, if it concerns one.
		block func(t *testing.T, listing testkit.Listing, photos map[string]uuid.UUID) string
	}{
		{"listing_not_approved", "the seller withdrew the listing", record(`UPDATE listings SET status = 'withdrawn' WHERE id = $1`, ofListing)},
		{"seller_not_verified", "the seller's profile was suspended", record(`UPDATE seller_profiles SET status = 'suspended' WHERE user_id = $1`, ofSeller)},
		{"reserve_mismatch", "the listing's reserve changed", record(`UPDATE listings SET reserve_choice = 'reserve', reserve_minor = 900000000 WHERE id = $1`, ofListing)},
		{"media_not_ready", "a photograph is still processing", photo(`UPDATE media_assets SET status = 'processing' WHERE id = $1`)},
		{"media_not_ready", "a reviewed photograph is not published yet", photo(`UPDATE media_assets SET status = 'ready' WHERE id = $1`)},
		{"media_redaction_unreviewed", "nobody looked for number plates", photo(`UPDATE media_assets SET status = 'ready', redaction_status = 'not_reviewed' WHERE id = $1`)},
		{"media_redaction_pending", "a plate is still legible", photo(`UPDATE media_assets SET status = 'ready', redaction_status = 'required' WHERE id = $1`)},
		{"required_photo_missing", "a required photograph was removed", func(t *testing.T, listing testkit.Listing, photos map[string]uuid.UUID) string {
			photo(`UPDATE media_assets SET status = 'removed', removed_reason = 'Taken down.' WHERE id = $1`)(t, listing, photos)
			return ""
		}},
		{"start_time_passed", "the draft waited too long", record(`UPDATE auctions SET starts_at = now() - interval '1 second' WHERE listing_id = $1`, ofListing)},
	} {
		t.Run(tt.code+": "+tt.name, func(t *testing.T) {
			listing := h.Listing(t, h.VerifiedSeller(t), testkit.ListingOptions{})
			photos := publishedPhotos(t, h, listing)
			id := draftThroughAPI(t, manager, draftBody(listing.ID, time.Hour, 24*time.Hour))
			asset := tt.block(t, listing, photos)
			var before string
			if err := h.Pool.QueryRow(testCtx, `SELECT status FROM listings WHERE id = $1`, listing.ID).Scan(&before); err != nil {
				t.Fatal(err)
			}

			shown := manager.GET(t, adminPath(id, "")).RequireStatus(t, http.StatusOK)
			if got := blockerCodes(t, shown, "publish_blockers"); !slices.Equal(got, []string{tt.code}) {
				t.Fatalf("the draft shows blockers %v, want only %s", got, tt.code)
			}
			refused := requireCode(t, manager.POST(t, adminPath(id, "/publish"), because("Trying to publish it anyway.")),
				http.StatusUnprocessableEntity, "publication_blocked")
			if got := blockerCodes(t, refused, "blockers"); !slices.Equal(got, []string{tt.code}) {
				t.Fatalf("publication was refused for %v, want only %s", got, tt.code)
			}
			var wantAsset any
			if asset != "" {
				wantAsset = asset
			}
			if got := at(t, field[[]any](t, refused, "blockers")[0], "asset_id"); got != wantAsset {
				t.Errorf("asset_id = %v, want %v", got, wantAsset)
			}
			l := readLedger(t, h, id)
			if l.Status != "draft" || l.Events != 0 || l.Version != 1 || listingStatus(t, h, listing.ID) != before ||
				count(t, h, `SELECT count(*) FROM listings WHERE id = $1 AND frozen_at IS NOT NULL`, listing.ID) != 0 {
				t.Errorf("a refused publication left something behind: %+v, listing %s", l, listingStatus(t, h, listing.ID))
			}
		})
	}
	if jobs := jobsOf(t, h, "auction.published"); len(jobs) != 0 {
		t.Errorf("%d lots were announced", len(jobs))
	}

	t.Run("everything at once", func(t *testing.T) {
		listing := h.Listing(t, h.VerifiedSeller(t), testkit.ListingOptions{})
		id := draftThroughAPI(t, manager, draftBody(listing.ID, time.Hour, 24*time.Hour))
		if _, err := h.Pool.Exec(testCtx, `UPDATE fee_schedules SET status = 'retired'`); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Pool.Exec(testCtx, `UPDATE terms_versions SET status = 'superseded' WHERE kind = 'buyer_terms'`); err != nil {
			t.Fatal(err)
		}
		refused := requireCode(t, manager.POST(t, adminPath(id, "/publish"), because("Trying to publish it anyway.")),
			http.StatusUnprocessableEntity, "publication_blocked")
		codes := map[string]int{}
		for _, code := range blockerCodes(t, refused, "blockers") {
			codes[code]++
		}
		if codes["fee_schedule_unavailable"] != 1 || codes["buyer_terms_unavailable"] != 1 ||
			codes["required_photo_missing"] != len(h.Market.RequiredPhotoSlots()) || len(codes) != 3 {
			t.Errorf("blockers = %v", codes)
		}
	})
}

// Several managers press "publish" at the same moment: the lot is published once.
func TestPublishingOnce(t *testing.T) {
	t.Parallel()
	const managers = 8
	h := testkit.NewApp(t)
	listing, _ := publishableListing(t, h, testkit.ListingOptions{})
	clients := make([]*testkit.Client, managers)
	for i := range clients {
		clients[i], _ = staffClient(t, h, authz.RoleAuctionManager)
	}
	id := draftThroughAPI(t, clients[0], draftBody(listing.ID, time.Hour, 24*time.Hour))

	var wg sync.WaitGroup
	answers := make([]*testkit.Response, managers)
	for i, client := range clients {
		wg.Go(func() { answers[i] = client.POST(t, adminPath(id, "/publish"), because("The schedule is confirmed.")) })
	}
	wg.Wait()
	published := 0
	for _, answer := range answers {
		if answer.Status == http.StatusOK {
			published++
			continue
		}
		requireCode(t, answer, http.StatusConflict, "auction_not_draft")
	}
	l := readLedger(t, h, id)
	if published != 1 || l.Status != "scheduled" || l.Version != 2 || l.Events != 1 || len(jobsOf(t, h, "auction.published")) != 1 {
		t.Fatalf("%d publications succeeded: %+v", published, l)
	}
}

// The featured rank is presentation: it can be set at any time and moves nothing.
func TestFeaturedRank(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	manager, _ := staffClient(t, h, authz.RoleAuctionManager)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	path := adminPath(auction.ID, "/featured")

	set := manager.PUT(t, path, with(because("Lead lot of the week."), "rank", 3)).RequireStatus(t, http.StatusOK)
	if field[int64](t, set, "featured_rank") != 3 {
		t.Errorf("after setting the rank: %s", set.Body)
	}
	cleared := manager.PUT(t, path, with(because("The week is over now."), "rank", nil)).RequireStatus(t, http.StatusOK)
	if object(t, cleared)["featured_rank"] != nil {
		t.Errorf("after clearing the rank: %s", cleared.Body)
	}
	if l := readLedger(t, h, auction.ID); l.Version != auction.Version || l.Events != 0 {
		t.Errorf("a rank is no public change of the auction: %+v", l)
	}
	if n := auditEntries(t, h, "auction.featured_changed", auction.ID.String()); n != 2 {
		t.Errorf("%d audit entries, want 2", n)
	}
	for _, bad := range []any{0, 1000, -1} {
		if got := errorFields(t, manager.PUT(t, path, with(because("Lead lot of the week."), "rank", bad))); got["rank"] != "out_of_range" {
			t.Errorf("rank %v: errors = %v", bad, got)
		}
	}
	if got := errorFields(t, manager.PUT(t, path, because("Lead lot of the week."))); got["rank"] != "required" {
		t.Errorf("no rank: errors = %v", got)
	}
	requireCode(t, manager.PUT(t, adminPath(uuid.New(), "/featured"), with(because("Lead lot of the week."), "rank", 1)), http.StatusNotFound, "not_found")
}

// Before bidding opens one member of staff may cancel, a draft or a scheduled
// lot. The seller is told; the watchers of a public lot are too.
func TestCancellingBeforeBiddingOpens(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	manager, _ := staffClient(t, h, authz.RoleAuctionManager)
	const reason = "The seller sold the car to a relative."

	t.Run("a draft", func(t *testing.T) {
		listing, seller := publishableListing(t, h, testkit.ListingOptions{})
		id := draftThroughAPI(t, manager, draftBody(listing.ID, time.Hour, 24*time.Hour))
		answer := manager.POST(t, adminPath(id, "/cancel"), because(reason)).RequireStatus(t, http.StatusOK)
		if field[string](t, answer, "status") != "cancelled" || object(t, answer)["phase"] != nil || object(t, answer)["outcome"] != nil ||
			field[string](t, answer, "cancellation", "reason") != reason {
			t.Errorf("cancelled draft = %s", answer.Body)
		}
		l := readLedger(t, h, id)
		if l.Events != 0 || l.Outcomes != 0 || l.Version != 1 || listingStatus(t, h, listing.ID) != "cancelled" {
			t.Errorf("a draft was never public, yet %+v, listing %s", l, listingStatus(t, h, listing.ID))
		}
		// It stays unknown to the public.
		requireCode(t, h.GET(t, auctionPath(id, "/state")), http.StatusNotFound, "not_found")
		told := notices(t, h, seller.ID, "auction_cancelled")
		if len(told) != 1 || told[0]["link"] != nil {
			t.Errorf("the seller's notices = %v, want one without a link to a page that never existed", told)
		}
		requireCode(t, manager.POST(t, adminPath(id, "/cancel"), because(reason)), http.StatusConflict, "auction_not_cancellable")
		requireCode(t, manager.POST(t, adminPath(id, "/publish"), because(reason)), http.StatusConflict, "auction_not_draft")
	})

	t.Run("a scheduled lot", func(t *testing.T) {
		listing, seller := publishableListing(t, h, testkit.ListingOptions{})
		id := draftThroughAPI(t, manager, draftBody(listing.ID, time.Hour, 24*time.Hour))
		manager.POST(t, adminPath(id, "/publish"), because("The schedule is confirmed.")).RequireStatus(t, http.StatusOK)
		watcher := h.VerifiedUser(t)
		if _, err := h.Pool.Exec(testCtx, `INSERT INTO watchlist (user_id, auction_id) VALUES ($1, $2)`, watcher.ID, id); err != nil {
			t.Fatal(err)
		}
		stream := h.NewClient().Stream(t, auctionPath(id, "/events"))
		stateVersion(t, stream.Next(t, eventWait), "snapshot")

		answer := manager.POST(t, adminPath(id, "/cancel"), because(reason)).RequireStatus(t, http.StatusOK)
		if field[string](t, answer, "status") != "cancelled" || field[string](t, answer, "outcome", "result") != "cancelled" ||
			object(t, answer)["settlement_id"] != nil || at(t, object(t, answer), "cancellation", "approval_id") != nil {
			t.Errorf("cancelled lot = %s", answer.Body)
		}
		l := readLedger(t, h, id)
		if l.Status != "cancelled" || l.Outcomes != 1 || l.Version != 3 || l.Events != 2 || listingStatus(t, h, listing.ID) != "cancelled" {
			t.Errorf("after the cancellation: %+v", l)
		}
		last := nextState(t, stream)
		if stateVersion(t, last, "update") != 3 || at(t, decoded(t, last), "type") != "cancelled" {
			t.Errorf("the stream ended with %s", last.Data)
		}
		h.GET(t, auctionPath(id, "/events")).RequireStatus(t, http.StatusNoContent)
		for _, user := range []testkit.User{seller, watcher} {
			if n := len(notices(t, h, user.ID, "auction_cancelled")); n != 1 {
				t.Errorf("%s has %d cancellation notices, want 1", user.DisplayName, n)
			}
		}
		if n := auditEntries(t, h, "auction.cancelled", id.String()); n != 1 {
			t.Errorf("%d audit entries, want 1", n)
		}
		state := h.GET(t, auctionPath(id, "/state")).RequireStatus(t, http.StatusOK)
		if field[string](t, state, "phase") != "cancelled" || object(t, state)["closed_at"] == nil {
			t.Errorf("public state = %s", state.Body)
		}
		// A quote or a bid now says so.
		late := h.ApprovedBidder(t)
		requireCode(t, h.SignIn(t, late).POST(t, auctionPath(id, "/bid-quotes"), map[string]any{"amount": amount(openingMinor)}),
			http.StatusConflict, "auction_cancelled")
	})

	requireCode(t, manager.POST(t, adminPath(uuid.New(), "/cancel"), because(reason)), http.StatusNotFound, "not_found")
}

// Once bidding has opened a cancellation takes two different people, the second
// with a recent verification. Until then the auction runs on; afterwards nobody
// has won, nothing is settled and everyone concerned is told.
func TestCancellingALiveAuctionTakesTwoPeople(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	const reason = "The car was damaged in a collision this morning."
	auction, seller := liveLot(t, h, testkit.AuctionOptions{Reserve: openingMinor})
	alice, bilal := newBuyer(t, h, auction), newBuyer(t, h, auction)
	alice.mustBid(t, auction.ID, openingMinor)
	bilal.mustBid(t, auction.ID, openingMinor+incrementMinor)
	aliceEvents := listenTo(t, h, "user_events")
	stream := h.NewClient().Stream(t, auctionPath(auction.ID, "/events"))
	stateVersion(t, stream.Next(t, eventWait), "snapshot")

	manager, _ := staffClient(t, h, authz.RoleAuctionManager)
	// An administrator holds every permission, and still cannot take both seats.
	admin, _ := staffClient(t, h, authz.RoleAdmin)
	complianceClient, complianceUser := staffClient(t, h, authz.RoleCompliance)

	// Asking cancels nothing.
	request := admin.POST(t, adminPath(auction.ID, "/cancel"), because(reason)).RequireStatus(t, http.StatusAccepted)
	approval := field[string](t, request, "id")
	if field[string](t, request, "status") != "pending" || field[bool](t, request, "can_decide") || field[string](t, request, "auction", "auction_id") != auction.ID.String() {
		t.Errorf("request = %s", request.Body)
	}
	running := readLedger(t, h, auction.ID)
	if running.Status != "live" || running.Outcomes != 0 || running.Events != 2 {
		t.Fatalf("a request alone changed the auction: %+v", running)
	}
	requireCode(t, manager.POST(t, adminPath(auction.ID, "/cancel"), because(reason)), http.StatusConflict, "approval_already_pending")

	// The second seat: not the same person, not somebody without the permission,
	// not a session that proved itself hours ago, not one without a second factor.
	requireCode(t, approveRequest(t, admin, approval), http.StatusConflict, "same_person_approval")
	requireCode(t, approveRequest(t, manager, approval), http.StatusForbidden, "forbidden")
	requireCode(t, approveRequest(t, alice.client, approval), http.StatusForbidden, "forbidden")
	requireCode(t, approveRequest(t, staffWithoutSecondFactor(t, h, authz.RoleCompliance), approval), http.StatusForbidden, "mfa_required")
	makeStale(t, h, complianceUser)
	requireCode(t, approveRequest(t, complianceClient, approval), http.StatusForbidden, "reauth_required")
	if l := readLedger(t, h, auction.ID); l.Status != "live" || l.Outcomes != 0 {
		t.Fatalf("a refused approval changed the auction: %+v", l)
	}
	// Bidding goes on while the request waits.
	alice.mustBid(t, auction.ID, openingMinor+2*incrementMinor)

	approveRequest(t, h.SignIn(t, complianceUser), approval).RequireStatus(t, http.StatusOK)

	l := readLedger(t, h, auction.ID)
	if l.Status != "cancelled" || l.Outcomes != 1 || l.Bids != 3 || l.BidCount != 3 || l.Version != running.Version+2 {
		t.Fatalf("after the approval: %+v", l)
	}
	outcome := readOutcome(t, h, auction.ID)
	if outcome.Result != "cancelled" || outcome.Winner != nil || outcome.WinningBid != nil || outcome.DecidedBy != "two_person_approval" {
		t.Errorf("outcome = %+v", outcome)
	}
	// The reserve was met and there is a highest bidder: still no sale.
	if n := count(t, h, `SELECT count(*) FROM settlements`); n != 0 {
		t.Errorf("%d settlements were opened by a cancellation", n)
	}
	if got := listingStatus(t, h, auction.ListingID); got != "cancelled" {
		t.Errorf("the listing is %s", got)
	}
	shown := manager.GET(t, adminPath(auction.ID, "")).RequireStatus(t, http.StatusOK)
	if field[string](t, shown, "cancellation", "approval_id") != approval || object(t, shown)["settlement_id"] != nil {
		t.Errorf("the console shows %s", shown.Body)
	}

	// Everyone concerned is told once, on their own terms.
	for _, user := range []testkit.User{alice.User, bilal.User, seller} {
		if n := len(notices(t, h, user.ID, "auction_cancelled")); n != 1 {
			t.Errorf("%s has %d cancellation notices, want 1", user.DisplayName, n)
		}
	}
	deadline := time.Now().Add(eventWait)
	standing := func(user testkit.User) bool {
		return slices.ContainsFunc(aliceEvents(), func(payload string) bool {
			return strings.Contains(payload, user.ID.String()) && strings.Contains(payload, `"standing":"cancelled"`)
		})
	}
	for (!standing(alice.User) || !standing(bilal.User)) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !standing(alice.User) || !standing(bilal.User) || standing(seller) {
		t.Errorf("standing changes announced: %v", aliceEvents())
	}

	// The stream: the bid, then the cancellation, then nothing.
	if got := at(t, decoded(t, nextState(t, stream)), "type"); got != "bid_accepted" {
		t.Errorf("first came %v", got)
	}
	last := decoded(t, nextState(t, stream))
	if at(t, last, "type") != "cancelled" || at(t, last, "state", "result") != "cancelled" {
		t.Errorf("last came %v", last)
	}
	waitForNoSubscribers(t, h, auction.ID)

	// It is over: no second approval, no second cancellation, no bid.
	requireCode(t, approveRequest(t, h.SignIn(t, complianceUser), approval), http.StatusConflict, "approval_not_pending")
	requireCode(t, manager.POST(t, adminPath(auction.ID, "/cancel"), because(reason)), http.StatusConflict, "auction_not_cancellable")
	requireCode(t, bilal.client.POST(t, auctionPath(auction.ID, "/bid-quotes"), map[string]any{"amount": amount(openingMinor + 5*incrementMinor)}),
		http.StatusConflict, "auction_cancelled")
	if n := auditEntries(t, h, "auction.cancelled", auction.ID.String()); n != 1 {
		t.Errorf("%d audit entries for the cancellation, want 1", n)
	}
}

// A lot that has a deadline behind it has a result, whether or not a worker has
// written it down: it can no longer be cancelled, with or without an approval
// that was already on its way.
func TestNoCancellationAfterTheDeadline(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	engine, settlements := newEngine(h)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{EndsIn: 3 * time.Second, ExtensionWindowSeconds: 1, ExtensionSeconds: 1})
	alice := newBuyer(t, h, auction)
	alice.mustBid(t, auction.ID, openingMinor)
	manager, _ := staffClient(t, h, authz.RoleAuctionManager)
	compliance, _ := staffClient(t, h, authz.RoleCompliance)
	const reason = "Second thoughts about the whole sale."
	approval := field[string](t, manager.POST(t, adminPath(auction.ID, "/cancel"), because(reason)).RequireStatus(t, http.StatusAccepted), "id")

	waitUntil(t, h, readLedger(t, h, auction.ID).EndsAt)
	requireCode(t, approveRequest(t, compliance, approval), http.StatusConflict, "approval_not_executable")
	other, _ := overdueLot(t, h, 0)
	requireCode(t, manager.POST(t, adminPath(other.ID, "/cancel"), because(reason)), http.StatusConflict, "auction_not_cancellable")

	// The closer finds the lot untouched and the sale goes to the highest bid.
	if closed, err := engine.CloseAuction(testCtx, auction.ID); err != nil || !closed {
		t.Fatalf("closing: closed=%t err=%v", closed, err)
	}
	if got := readOutcome(t, h, auction.ID); got.Result != "sold" || got.Winner == nil || *got.Winner != alice.ID || settlements.callsFor(auction.ID) != 1 {
		t.Errorf("outcome = %+v", got)
	}
	requireCode(t, approveRequest(t, compliance, approval), http.StatusConflict, "approval_not_executable")
	requireCode(t, manager.POST(t, adminPath(auction.ID, "/cancel"), because(reason)), http.StatusConflict, "auction_not_cancellable")
}

// A cancellation is decided by the clock read after the row lock, like a bid. One
// person's cancellation that had to wait until bidding opened becomes a request
// for a second person; an approved one that had to wait past the deadline is
// refused, and the lot closes by its ledger.
func TestCancellationOvertakenByTheClock(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	engine, _ := newEngine(h)
	manager, _ := staffClient(t, h, authz.RoleAuctionManager)
	compliance, _ := staffClient(t, h, authz.RoleCompliance)
	const reason = "Something came up at the last moment."

	// overtaken sends a request while the test holds the lot's row, and lets the
	// row go once the given time has passed.
	overtaken := func(auction uuid.UUID, until time.Time, send func() *testkit.Response) *testkit.Response {
		t.Helper()
		holder, err := h.Pool.Begin(testCtx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = holder.Rollback(testCtx) }()
		if _, err := holder.Exec(testCtx, `SELECT 1 FROM auctions WHERE id = $1 FOR UPDATE`, auction); err != nil {
			t.Fatal(err)
		}
		answer := make(chan *testkit.Response, 1)
		go func() { answer <- send() }()
		for lockWaiters(h) == 0 && len(answer) == 0 {
			time.Sleep(2 * time.Millisecond)
		}
		var now time.Time
		if err := h.Pool.QueryRow(testCtx, `SELECT clock_timestamp()`).Scan(&now); err != nil || !now.Before(until) {
			t.Fatalf("the request reached the lock at %s, not before %s: the test proves nothing (err=%v)", now, until, err)
		}
		waitUntil(t, h, until.Add(20*time.Millisecond))
		if err := holder.Rollback(testCtx); err != nil {
			t.Fatal(err)
		}
		return <-answer
	}

	opening := h.PublishedAuction(t, h.Listing(t, h.VerifiedSeller(t), testkit.ListingOptions{}), testkit.AuctionOptions{StartsIn: 2 * time.Second})
	asked := overtaken(opening.ID, opening.StartsAt, func() *testkit.Response { return manager.POST(t, adminPath(opening.ID, "/cancel"), because(reason)) }).
		RequireStatus(t, http.StatusAccepted)
	if field[string](t, asked, "status") != "pending" {
		t.Errorf("answer = %s", asked.Body)
	}
	if l := readLedger(t, h, opening.ID); l.Status == "cancelled" || l.Outcomes != 0 {
		t.Errorf("one person cancelled a lot that had opened: %+v", l)
	}

	ending, _ := liveLot(t, h, testkit.AuctionOptions{EndsIn: 4 * time.Second, ExtensionWindowSeconds: 1, ExtensionSeconds: 1})
	alice := newBuyer(t, h, ending)
	alice.mustBid(t, ending.ID, openingMinor)
	approval := field[string](t, manager.POST(t, adminPath(ending.ID, "/cancel"), because(reason)).RequireStatus(t, http.StatusAccepted), "id")
	deadline := readLedger(t, h, ending.ID).EndsAt
	requireCode(t, overtaken(ending.ID, deadline, func() *testkit.Response { return approveRequest(t, compliance, approval) }),
		http.StatusConflict, "approval_not_executable")
	if closed, err := engine.CloseAuction(testCtx, ending.ID); err != nil || !closed {
		t.Fatalf("closing: closed=%t err=%v", closed, err)
	}
	if got := readOutcome(t, h, ending.ID); got.Result != "sold" || *got.Winner != alice.ID {
		t.Errorf("outcome = %+v", got)
	}
}

// Accepted bids race the second approval, many times. Whichever comes first, the
// ledger is consistent: every accepted bid precedes the cancellation, no bid
// follows it, and versions and events run without a gap.
func TestCancellationRacingBids(t *testing.T) {
	t.Parallel()
	const rounds, bidders = 12, 6
	h := testkit.NewApp(t, withPool(60))
	manager, _ := staffClient(t, h, authz.RoleAuctionManager)
	compliance, _ := staffClient(t, h, authz.RoleCompliance)
	buyers := make([]buyer, bidders)
	for i := range buyers {
		user := h.ApprovedBidder(t)
		buyers[i] = buyer{User: user, client: h.SignIn(t, user)}
	}

	bidFirst, cancelFirst := 0, 0
	for round := range rounds {
		auction, _ := liveLot(t, h, testkit.AuctionOptions{EndsIn: time.Minute})
		quotes := make([]string, bidders)
		for i, b := range buyers {
			h.AcceptTerms(t, b.User, auction)
			quotes[i] = b.quote(t, auction.ID, openingMinor)
		}
		approval := field[string](t, manager.POST(t, adminPath(auction.ID, "/cancel"), because("Withdrawn at the last moment.")).
			RequireStatus(t, http.StatusAccepted), "id")

		var wg sync.WaitGroup
		answers := make([]*testkit.Response, bidders)
		var decision *testkit.Response
		for i, b := range buyers {
			wg.Go(func() {
				time.Sleep(time.Duration(round%4) * time.Millisecond)
				answers[i] = b.confirm(t, auction.ID, quotes[i], openingMinor, newKey())
			})
		}
		wg.Go(func() { decision = approveRequest(t, compliance, approval) })
		wg.Wait()
		decision.RequireStatus(t, http.StatusOK)

		accepted := 0
		for i, answer := range answers {
			switch {
			case answer.Status == http.StatusCreated:
				accepted++
			case answer.Status == http.StatusConflict && (answer.Code() == "auction_cancelled" || answer.Code() == "quote_stale"):
			default:
				t.Fatalf("round %d, bidder %d: %d %s\nbody: %s", round, i, answer.Status, answer.Code(), answer.Body)
			}
		}
		l := readLedger(t, h, auction.ID)
		if l.Status != "cancelled" || l.Outcomes != 1 || accepted > 1 || l.Bids != int64(accepted) || l.BidCount != accepted ||
			l.Accepted != int64(accepted) || l.Rejected != int64(bidders-accepted) ||
			l.Version != auction.Version+int64(accepted)+1 || l.Events != int64(accepted)+1 {
			t.Fatalf("round %d: %d accepted answers, ledger %+v", round, accepted, l)
		}
		if n := count(t, h, `
			SELECT count(*) FROM bids b JOIN auctions a ON a.id = b.auction_id JOIN auction_outcomes o ON o.auction_id = a.id
			WHERE a.id = $1 AND (b.accepted_at > a.cancelled_at OR b.accepted_at > o.decided_at)`, auction.ID); n != 0 {
			t.Fatalf("round %d: %d bids were accepted after the cancellation", round, n)
		}
		if n := count(t, h, `SELECT count(*) FROM settlements WHERE auction_id = $1`, auction.ID); n != 0 {
			t.Fatalf("round %d: a cancelled lot has a settlement", round)
		}
		if accepted == 1 {
			bidFirst++
		} else {
			cancelFirst++
		}
	}
	t.Logf("a bid came first %d times, the cancellation %d times", bidFirst, cancelFirst)
}

// staffOperation is one operation of the console with a request that would
// succeed for somebody allowed to make it.
type staffOperation struct {
	name, method, path string
	body               map[string]any
	// allowed lists the roles that may do it; everyone else is refused.
	allowed []string
}

// Every staff operation is refused to a visitor, a member, staff whose role does
// not cover it and staff who have not verified a second factor, and what was
// refused has not happened.
func TestStaffOperationsAreGuarded(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	listing, _ := publishableListing(t, h, testkit.ListingOptions{})
	second, _ := publishableListing(t, h, testkit.ListingOptions{})
	manager, _ := staffClient(t, h, authz.RoleAuctionManager)
	draft := draftThroughAPI(t, manager, draftBody(listing.ID, time.Hour, 24*time.Hour))
	live, _ := liveLot(t, h, testkit.AuctionOptions{})
	flag := raiseSharedAddressFlag(t, h)

	readers := []string{authz.RoleAuctionManager, authz.RoleCompliance, authz.RoleSupport, authz.RoleAdmin}
	managers := []string{authz.RoleAuctionManager, authz.RoleAdmin}
	reviewers := []string{authz.RoleCompliance, authz.RoleAdmin}
	operations := []staffOperation{
		{"list", http.MethodGet, adminAuctionsPath, nil, readers},
		{"read", http.MethodGet, adminPath(draft, ""), nil, readers},
		{"draft", http.MethodPost, adminAuctionsPath, draftBody(second.ID, time.Hour, 24*time.Hour), managers},
		{"change", http.MethodPatch, adminPath(draft, ""), with(because("Correcting the draft."), "increment", amount(2*incrementMinor)), managers},
		{"publish", http.MethodPost, adminPath(draft, "/publish"), because("The schedule is confirmed."), managers},
		{"cancel a draft", http.MethodPost, adminPath(draft, "/cancel"), because("The seller changed his mind."), managers},
		{"cancel a live lot", http.MethodPost, adminPath(live.ID, "/cancel"), because("The seller changed his mind."), managers},
		{"feature", http.MethodPut, adminPath(live.ID, "/featured"), with(because("Lead lot of the week."), "rank", 1), managers},
		{"list flags", http.MethodGet, "/v1/admin/bidding-flags", nil, reviewers},
		{"read a flag", http.MethodGet, "/v1/admin/bidding-flags/" + flag, nil, reviewers},
	}

	visitor, member := h.NewClient(), h.SignIn(t, h.ApprovedBidder(t))
	byRole := map[string]*testkit.Client{}
	for _, role := range authz.Roles() {
		byRole[role], _ = staffClient(t, h, role)
	}
	halfway := staffWithoutSecondFactor(t, h, authz.RoleAdmin)
	send := func(client *testkit.Client, op staffOperation, opts ...testkit.RequestOption) *testkit.Response {
		t.Helper()
		if op.body == nil {
			return client.Do(t, op.method, op.path, nil, opts...)
		}
		return client.Do(t, op.method, op.path, op.body, opts...)
	}
	before := readLedger(t, h, live.ID)
	audited := count(t, h, `SELECT count(*) FROM audit_log`)
	for _, op := range operations {
		requireCode(t, send(visitor, op), http.StatusUnauthorized, "unauthenticated")
		requireCode(t, send(member, op), http.StatusForbidden, "forbidden")
		requireCode(t, send(halfway, op), http.StatusForbidden, "mfa_required")
		for role, client := range byRole {
			if !slices.Contains(op.allowed, role) {
				if answer := send(client, op); answer.Status != http.StatusForbidden || answer.Code() != "forbidden" {
					t.Errorf("%s: %s was answered %d %s, want 403 forbidden", op.name, role, answer.Status, answer.Code())
				}
			}
		}
		if op.method != http.MethodGet {
			requireCode(t, send(manager, op, testkit.WithoutCSRF()), http.StatusForbidden, "csrf_invalid")
		}
	}
	if l := readLedger(t, h, draft); l.Status != "draft" || l.Version != 1 {
		t.Errorf("a refused operation changed the draft: %+v", l)
	}
	if l := readLedger(t, h, live.ID); l != before && l.Status != before.Status {
		t.Errorf("a refused operation changed the live lot: %+v", l)
	}
	if n := count(t, h, `SELECT count(*) FROM auctions WHERE listing_id = $1`, second.ID); n != 0 {
		t.Errorf("a refused draft was created")
	}
	if n := count(t, h, `SELECT count(*) FROM dual_approvals`); n != 0 {
		t.Errorf("%d approval requests were filed by refused requests", n)
	}
	if n := count(t, h, `SELECT count(*) FROM audit_log`); n != audited {
		t.Errorf("refused operations wrote %d audit entries", n-audited)
	}
	// And each of them works for the role it is meant for.
	for _, i := range []int{0, 1, 3, 4, 6, 7} {
		if answer := send(byRole[operations[i].allowed[0]], operations[i]); answer.Status >= 300 {
			t.Errorf("%s: %s was answered %d %s", operations[i].name, operations[i].allowed[0], answer.Status, answer.Body)
		}
	}
	for _, i := range []int{8, 9} {
		send(byRole[authz.RoleCompliance], operations[i]).RequireStatus(t, http.StatusOK)
	}
}

// The confidential parts of an auction go to the roles that need them: the
// reserve to auctions.manage, the accounts behind the aliases and the flags to
// bidding.review_suspicious. Everyone else is told that something is withheld,
// and a read that includes them is recorded.
func TestConfidentialPartsAreWithheld(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	const reserve = int64(912_345_600)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{Reserve: reserve})
	bidder := newBuyer(t, h, auction)
	bidder.mustBid(t, auction.ID, openingMinor)
	reserveMarks := []string{"9123456.00", "912345600", "9,123,456"}

	for _, tt := range []struct {
		role             string
		reserve, bidders bool
	}{
		{authz.RoleAuctionManager, true, false},
		{authz.RoleCompliance, false, true},
		{authz.RoleSupport, false, false},
		{authz.RoleAdmin, true, true},
	} {
		t.Run(tt.role, func(t *testing.T) {
			client, _ := staffClient(t, h, tt.role)
			views := auditEntries(t, h, "record.viewed", auction.ID.String())
			single := client.GET(t, adminPath(auction.ID, "")).RequireStatus(t, http.StatusOK)
			list := client.GET(t, adminAuctionsPath+"?q=civic&status=live").RequireStatus(t, http.StatusOK)
			var withheld []string
			for _, name := range field[[]any](t, single, "withheld") {
				withheld = append(withheld, name.(string))
			}
			for _, body := range [][]byte{single.Body, list.Body} {
				for _, mark := range reserveMarks[:2] {
					if !tt.reserve && bytes.Contains(body, []byte(mark)) {
						t.Errorf("%s is shown the reserve: %s", tt.role, body)
					}
				}
				if !tt.reserve && !bytes.Contains(body, []byte(`"reserve_status":"reserve_not_met"`)) {
					t.Errorf("%s is not told that there is a reserve", tt.role)
				}
			}
			if tt.reserve == slices.Contains(withheld, "reserve") {
				t.Errorf("%s: withheld = %v", tt.role, withheld)
			}
			item := field[[]any](t, list, "items")[0]
			if (at(t, item, "reserve") != nil) != tt.reserve || (at(t, object(t, single), "terms", "reserve") != nil) != tt.reserve {
				t.Errorf("%s: the reserve is shown=%t in the list and %v in the record", tt.role, at(t, item, "reserve") != nil, at(t, object(t, single), "terms", "reserve"))
			}
			account := at(t, field[[]any](t, single, "bidders")[0], "user")
			if (account != nil) != tt.bidders || tt.bidders == slices.Contains(withheld, "bidder_accounts") || tt.bidders == slices.Contains(withheld, "flags") {
				t.Errorf("%s: bidder account = %v, withheld = %v", tt.role, account, withheld)
			}
			if !tt.bidders && (bytes.Contains(single.Body, []byte(bidder.ID.String())) || bytes.Contains(single.Body, []byte(bidder.Email))) {
				t.Errorf("%s is shown who the bidder is", tt.role)
			}
			recorded := auditEntries(t, h, "record.viewed", auction.ID.String()) - views
			if want := tt.reserve || tt.bidders; (recorded == 1) != want {
				t.Errorf("%s: %d views were recorded, confidential parts included: %t", tt.role, recorded, want)
			}
		})
	}
}

// The staff list finds lots by number, name and status.
func TestStaffAuctionList(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	manager, _ := staffClient(t, h, authz.RoleAuctionManager)
	civic, _ := liveLot(t, h, testkit.AuctionOptions{})
	named, _ := publishableListing(t, h, testkit.ListingOptions{Make: "Toyota", Model: "Corolla", Trim: "100% Altis_X"})
	corolla := h.LoadAuction(t, draftThroughAPI(t, manager, draftBody(named.ID, time.Hour, 24*time.Hour)))
	manager.POST(t, adminPath(corolla.ID, "/publish"), because("The schedule is confirmed.")).RequireStatus(t, http.StatusOK)
	draft := h.DraftAuction(t, h.Listing(t, h.VerifiedSeller(t), testkit.ListingOptions{Make: "Suzuki", Model: "Alto", Trim: "VXL"}), testkit.AuctionOptions{})

	for query, want := range map[string][]testkit.Auction{
		"":                   {draft, corolla, civic},
		"?status=draft":      {draft},
		"?status=scheduled":  {corolla},
		"?status=closed":     nil,
		"?q=COROLLA":         {corolla},
		"?q=toyota+corolla":  {corolla},
		"?q=100%25":          {corolla},
		"?q=altis_x":         {corolla},
		"?q=altisyx":         nil,
		"?q=%25":             {corolla}, // a percent sign is a percent sign
		"?q=+++":             {draft, corolla, civic},
		"?q=civic&page=2":    nil,
		"?page_size=2":       {draft, corolla},
		"?q=nothing+of+this": nil,
		fmt.Sprintf("?q=Lot+%03d", civic.LotNumber): {civic},
		fmt.Sprintf("?q=%d", draft.LotNumber):       {draft},
	} {
		answer := manager.GET(t, adminAuctionsPath+query).RequireStatus(t, http.StatusOK)
		items := field[[]any](t, answer, "items")
		var got, expected []string
		for _, item := range items {
			got = append(got, as[string](t, at(t, item, "auction_id"), "auction_id"))
		}
		for _, auction := range want {
			expected = append(expected, auction.ID.String())
		}
		if !slices.Equal(got, expected) {
			t.Errorf("%q finds %d lots %v, want %v", query, len(got), got, expected)
		}
	}
	for _, bad := range []string{"?status=open", "?page=0", "?q=" + strings.Repeat("x", 81)} {
		requireCode(t, manager.GET(t, adminAuctionsPath+bad), http.StatusBadRequest, "validation_failed")
	}
}

// raiseSharedAddressFlag puts one flag into the database through the analysis
// itself, and returns its id.
func raiseSharedAddressFlag(t testing.TB, h *testkit.Harness) string {
	t.Helper()
	engine, _ := newEngine(h)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	first, second := newBuyer(t, h, auction), newBuyer(t, h, auction)
	first.bidFrom(t, h, auction.ID, openingMinor, "10.0.0.1", "browser one")
	analyse(t, h, engine, second.bidFrom(t, h, auction.ID, openingMinor+incrementMinor, "10.0.0.1", "browser two"))
	var id string
	if err := h.Pool.QueryRow(testCtx, `SELECT id FROM bidding_flags WHERE auction_id = $1`, auction.ID).Scan(&id); err != nil {
		t.Fatalf("no flag was raised: %v", err)
	}
	return id
}
