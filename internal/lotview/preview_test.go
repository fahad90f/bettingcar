package lotview_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/lotview/store"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// Before publication the preview is the lot page without what only an auction can
// supply, and it shows nothing the published page would not.
func TestPreviewBeforePublication(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seller := w.VerifiedSeller(t)

	for _, status := range []string{testkit.ListingDraft, testkit.ListingSubmitted, testkit.ListingChangesRequested, testkit.ListingApproved, testkit.ListingRejected} {
		t.Run(status, func(t *testing.T) {
			listing := w.Listing(t, seller, testkit.ListingOptions{Status: status, ReserveMinor: hiddenReserve})
			e := w.furnish(t, listing)

			preview, err := w.reader.PreviewByListing(w.ctx, w.Pool, listing.ID)
			if err != nil {
				t.Fatalf("PreviewByListing: %v", err)
			}
			encoded := conform(t, "SellerListingPreview", preview)

			if preview.ListingID != listing.ID || preview.Title != "2022 Honda Civic RS" || preview.IsDemo {
				t.Errorf("identity = %s %q demo=%v", preview.ListingID, preview.Title, preview.IsDemo)
			}
			// The five properties only an auction supplies are null together.
			if preview.AuctionID != nil || preview.LotNumber != nil || preview.Slug != nil || preview.State != nil || preview.CanonicalPath != nil {
				t.Errorf("auction_id %v, lot_number %v, slug %v, state %v, canonical_path %v; want all null before publication",
					preview.AuctionID, preview.LotNumber, preview.Slug, preview.State, preview.CanonicalPath)
			}
			if preview.Published() {
				t.Error("Published() is true before publication")
			}
			if _, ok := preview.Detail(); ok {
				t.Error("Detail() succeeded before publication")
			}
			var document map[string]any
			if err := json.Unmarshal(encoded, &document); err != nil {
				t.Fatal(err)
			}
			for _, property := range []string{"auction_id", "lot_number", "slug", "state", "canonical_path"} {
				if value, present := document[property]; !present || value != nil {
					t.Errorf("%s = %v (present: %v), want an explicit null", property, value, present)
				}
			}
			if preview.QuestionsCount != 0 {
				t.Errorf("questions_count = %d, want 0 before publication", preview.QuestionsCount)
			}

			// The vehicle is the listing's, through the same projection.
			if preview.Vehicle.Make != "Honda" || preview.Vehicle.PickupCity != "Lahore" || preview.Seller.SellerType != "individual" ||
				preview.Vehicle.ChassisNumberMasked == nil || *preview.Vehicle.ChassisNumberMasked != "******"+listing.VIN[len(listing.VIN)-6:] {
				t.Errorf("vehicle = %s, seller = %s", encode(t, preview.Vehicle), encode(t, preview.Seller))
			}

			// Published images only; what waits for review is counted, not shown.
			checkGallery(t, w, preview.Media, e)
			if preview.ImagesAwaitingReview != e.Awaiting {
				t.Errorf("images_awaiting_review = %d, want %d", preview.ImagesAwaitingReview, e.Awaiting)
			}
			var inspectedOn time.Time
			if err := w.Pool.QueryRow(w.ctx, `SELECT current_date - 9`).Scan(&inspectedOn); err != nil {
				t.Fatal(err)
			}
			checkCondition(t, preview.Condition, e, lotview.DateOf(inspectedOn))
			if len(preview.VerificationLabels) != 2 {
				t.Errorf("verification_labels = %s, want the two checks done so far", encode(t, preview.VerificationLabels))
			}

			// The terms in force now.
			if preview.Terms.FeeSchedule.Code != "PK-SAMPLE" || preview.Terms.FeeSchedule.Version != 1 ||
				preview.BuyerTerms != (lotview.TermsDocumentRef{Kind: "buyer_terms", Version: "0.1-draft", Title: "Buyer Terms", NeedsLegalReview: true}) {
				t.Errorf("terms = %s, buyer_terms = %+v", encode(t, preview.Terms), preview.BuyerTerms)
			}

			// Nothing the published page would not show, in a preview of all places:
			// the seller sees it, and so does whoever looks over their shoulder.
			for what, private := range map[string]string{
				"the reserve":                     hiddenReserveMajor,
				"the reserve in minor units":      hiddenReserveMinor,
				"the full chassis number":         listing.VIN,
				"the registration number":         listing.RegistrationNo,
				"the pickup address":              "7 Fixture Lane",
				"the inspector's name":            e.InspectorName,
				"a verification note":             e.VerificationNote,
				"the image awaiting review":       e.AwaitingReview.ID.String(),
				"the alt text of that image":      "AWAITINGREVIEW",
				"the image taken down":            e.TakenDown.ID.String(),
				"the private document":            e.Private.ID.String(),
				"an original's key":               "ORIGINALKEY",
				"an original's file name":         "FILENAME",
				"the seller's account":            seller.ID.String(),
				"the seller's name":               seller.DisplayName,
				"the seller's email address":      seller.Email,
				"the seller's phone number":       strings.TrimPrefix(seller.Phone, "+"),
				"a rendition waiting for review":  e.AwaitingReview.Keys[0],
				"a rendition that was taken down": e.TakenDown.Keys[0],
			} {
				if strings.Contains(withoutUUIDsUnless(encoded, private), private) {
					t.Errorf("the preview carries %s (%q)", what, private)
				}
			}
		})
	}
}

// Once the auction is published the preview is the public lot.
func TestPreviewOfAPublishedListingEqualsTheLot(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	all := w.scenes(t)

	for _, s := range publicScenes(all) {
		preview, err := w.reader.PreviewByListing(w.ctx, w.Pool, s.Listing.ID)
		if err != nil {
			t.Fatalf("%s: PreviewByListing: %v", s.Name, err)
		}
		conform(t, "SellerListingPreview", preview)
		if !preview.Published() || preview.ListingID != s.Listing.ID || preview.ImagesAwaitingReview != s.Evidence.Awaiting {
			t.Errorf("%s: published %v, listing %s, %d images awaiting review", s.Name, preview.Published(), preview.ListingID, preview.ImagesAwaitingReview)
		}
		fromPreview, ok := preview.Detail()
		if !ok {
			t.Fatalf("%s: Detail() failed for a published listing", s.Name)
		}
		conform(t, "LotDetail", fromPreview)
		detail, err := w.reader.DetailByLotNumber(w.ctx, w.Pool, s.Auction.LotNumber)
		if err != nil {
			t.Fatalf("%s: DetailByLotNumber: %v", s.Name, err)
		}
		// Two readings of the clock; everything else is the same lot.
		fromPreview.State.ServerTime, detail.State.ServerTime = time.Time{}, time.Time{}
		if !reflect.DeepEqual(fromPreview, detail) {
			t.Errorf("%s: the preview is not the public lot:\n%s\n%s", s.Name, encode(t, fromPreview), encode(t, detail))
		}

		// The encoded preview, without its two own properties, is a LotDetail.
		var document map[string]any
		if err := json.Unmarshal(encode(t, preview), &document); err != nil {
			t.Fatal(err)
		}
		delete(document, "listing_id")
		delete(document, "images_awaiting_review")
		if err := violations(t, "LotDetail", encode(t, document)); err != nil {
			t.Errorf("%s: the preview without listing_id and images_awaiting_review is not a LotDetail: %v", s.Name, err)
		}
	}

	// A draft auction publishes nothing: its listing previews as one without an auction.
	draft := all[sceneDraft]
	preview, err := w.reader.PreviewByListing(w.ctx, w.Pool, draft.Listing.ID)
	if err != nil {
		t.Fatalf("PreviewByListing of the draft's listing: %v", err)
	}
	conform(t, "SellerListingPreview", preview)
	if preview.Published() || preview.AuctionID != nil || preview.LotNumber != nil || preview.Slug != nil || preview.CanonicalPath != nil {
		t.Errorf("the listing of a draft auction previews with auction %v, lot %v, slug %v", preview.AuctionID, preview.LotNumber, preview.Slug)
	}
	if encoded := string(encode(t, preview)); strings.Contains(encoded, draft.Auction.ID.String()) || strings.Contains(encoded, draft.Auction.Slug) {
		t.Errorf("the preview names the draft auction: %s", encoded)
	}
}

func TestPreviewOfAnIncompleteOrUnknownListing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seller := w.VerifiedSeller(t)

	_, err := w.reader.PreviewByListing(w.ctx, w.Pool, uuid.New())
	if !errors.Is(err, lotview.ErrNotFound) {
		t.Errorf("PreviewByListing of an unknown listing: %v, want ErrNotFound", err)
	}

	// A draft the seller has barely started.
	draft := w.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingDraft})
	w.exec(t, `
		UPDATE listings
		SET make = NULL, model = ' ', model_year = NULL, body_type = NULL, fuel_type = NULL, transmission = NULL,
		    exterior_color = NULL, mileage_km = NULL, registration_status = NULL, pickup_city = NULL,
		    authority_to_sell = NULL, accident_history = NULL, lien_status = NULL
		WHERE id = $1`, draft.ID)
	_, err = w.reader.PreviewByListing(w.ctx, w.Pool, draft.ID)
	var incomplete *lotview.IncompleteError
	if !errors.As(err, &incomplete) || !errors.Is(err, lotview.ErrIncomplete) || errors.Is(err, lotview.ErrNotFound) {
		t.Fatalf("PreviewByListing of a sparse draft: %v, want an IncompleteError", err)
	}
	want := []string{"vehicle.make", "vehicle.model", "vehicle.year", "vehicle.body_type", "vehicle.fuel_type", "vehicle.transmission",
		"vehicle.exterior_color", "vehicle.mileage_km", "vehicle.registration_status", "vehicle.pickup_city",
		"history.authority_to_sell", "history.accident_history", "history.lien_status"}
	if incomplete.ListingID != draft.ID || !slices.Equal(incomplete.Missing, want) {
		t.Errorf("missing = %v\nwant    %v", incomplete.Missing, want)
	}
	// The error names fields, never values.
	if message := err.Error(); strings.Contains(message, draft.VIN) || strings.Contains(message, "Lahore") {
		t.Errorf("the error carries a value of the listing: %s", message)
	}

	// An account that lists without a seller profile: the kind of seller is
	// unknown, and "individual" is not assumed.
	stranger := w.VerifiedUser(t)
	orphan := w.Listing(t, stranger, testkit.ListingOptions{Status: testkit.ListingDraft})
	_, err = w.reader.PreviewByListing(w.ctx, w.Pool, orphan.ID)
	if !errors.As(err, &incomplete) || !slices.Equal(incomplete.Missing, []string{"seller.seller_type"}) {
		t.Errorf("PreviewByListing without a seller profile: %v, want seller.seller_type missing", err)
	}
}

// The preview reads the listings table, which holds the reserve, the pickup address
// and the encrypted identifiers. What it may select is fixed by the public view:
// the two generated row types have the same fields, and the code converts one into
// the other, so a column added to the preview alone does not compile. This test
// states that property where a reader will look for it.
func TestPreviewSelectsExactlyTheColumnsOfThePublicView(t *testing.T) {
	t.Parallel()
	public, preview := reflect.TypeFor[store.GetPublicListingRow](), reflect.TypeFor[store.GetListingForPreviewRow]()
	if !preview.ConvertibleTo(public) || public.NumField() != preview.NumField() {
		t.Fatalf("the preview row (%d fields) is not the public row (%d fields)", preview.NumField(), public.NumField())
	}
	confidential := []string{"reserve", "address", "encrypted", "hmac", "registrationno", "selleruserid", "proposed", "estimate"}
	for i := range public.NumField() {
		if public.Field(i).Name != preview.Field(i).Name || public.Field(i).Type != preview.Field(i).Type {
			t.Errorf("field %d: public %s %s, preview %s %s", i, public.Field(i).Name, public.Field(i).Type, preview.Field(i).Name, preview.Field(i).Type)
		}
		name := strings.ToLower(public.Field(i).Name)
		for _, word := range confidential {
			if strings.Contains(name, word) {
				t.Errorf("the public listing row has a field named %s", public.Field(i).Name)
			}
		}
	}

	w := newWorld(t)
	var columns []string
	rows, err := w.Pool.Query(w.ctx, `
		SELECT column_name::text FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'public_listings' ORDER BY ordinal_position`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var column string
		if err := rows.Scan(&column); err != nil {
			t.Fatal(err)
		}
		columns = append(columns, strings.ReplaceAll(column, "_", ""))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for i := range preview.NumField() {
		if name := strings.ToLower(preview.Field(i).Name); !slices.Contains(columns, name) {
			t.Errorf("the preview selects %s, which is not a column of public_listings (%v)", preview.Field(i).Name, columns)
		}
	}
}
