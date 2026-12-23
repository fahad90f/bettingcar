package lotview_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// The conformance checks in this package are only worth something if the validator
// refuses what the contract forbids. These tests break a valid document in the
// ways a leak or a careless change would, and expect each to be caught.
func TestTheContractRefusesWhatItDoesNotDescribe(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seller := w.VerifiedSeller(t)
	listing := w.Listing(t, seller, testkit.ListingOptions{})
	w.furnish(t, listing)
	auction := w.PublishedAuction(t, listing, testkit.AuctionOptions{})
	bidder := w.ApprovedBidder(t)
	w.AcceptTerms(t, bidder, auction)
	w.PlaceBidSQL(t, auction, bidder, auction.OpeningMinor)

	detail, err := w.reader.DetailByLotNumber(w.ctx, w.Pool, auction.LotNumber)
	if err != nil {
		t.Fatalf("DetailByLotNumber: %v", err)
	}
	card, err := w.reader.Card(w.ctx, w.Pool, auction.ID, lotview.CardOptions{})
	if err != nil {
		t.Fatalf("Card: %v", err)
	}
	valid := map[string][]byte{
		"LotDetail":    conform(t, "LotDetail", detail),
		"LotCard":      conform(t, "LotCard", card),
		"AuctionState": conform(t, "AuctionState", detail.State),
		"PublicBid":    conform(t, "PublicBid", detail.State.LastBid),
		"LotRef":       conform(t, "LotRef", lotview.LotRef{AuctionID: auction.ID, LotNumber: auction.LotNumber, Slug: auction.Slug, Title: detail.Title}),
	}

	// at walks a decoded document along a path of keys and indexes.
	at := func(document any, path ...any) map[string]any {
		t.Helper()
		for _, step := range path {
			switch key := step.(type) {
			case string:
				document = document.(map[string]any)[key]
			case int:
				document = document.([]any)[key]
			}
		}
		object, ok := document.(map[string]any)
		if !ok {
			t.Fatalf("nothing to change at %v", path)
		}
		return object
	}
	tests := []struct {
		name, schema string
		change       func(document any)
	}{
		{"a reserve value on the state", "AuctionState", func(d any) { at(d)["reserve_minor"] = 913377700 }},
		{"a reserve value inside the lot's state", "LotDetail", func(d any) { at(d, "state")["reserve"] = map[string]any{"amount": "9133777.00", "currency": "PKR"} }},
		{"the bidder's account on a bid", "PublicBid", func(d any) { at(d)["bidder_user_id"] = bidder.ID.String() }},
		{"the leader's account on the state", "AuctionState", func(d any) { at(d)["leader_user_id"] = bidder.ID.String() }},
		{"a bidder's name in place of the alias", "PublicBid", func(d any) { at(d)["alias"] = bidder.DisplayName }},
		{"the full chassis number", "LotDetail", func(d any) { at(d, "vehicle")["chassis_number_masked"] = listing.VIN }},
		{"a registration number", "LotDetail", func(d any) { at(d, "vehicle")["registration_number"] = listing.RegistrationNo }},
		{"a pickup address", "LotDetail", func(d any) { at(d, "vehicle")["pickup_address"] = "7 Fixture Lane, Block C" }},
		{"the seller's name", "LotDetail", func(d any) { at(d, "seller")["name"] = seller.DisplayName }},
		{"the listing id on the lot", "LotDetail", func(d any) { at(d)["listing_id"] = listing.ID.String() }},
		{"the inspector's name", "LotDetail", func(d any) { at(d, "condition", "inspection")["inspector_name"] = "A. Person" }},
		{"a storage key on an image", "LotDetail", func(d any) { at(d, "media", "cover")["original_key"] = "originals/x.jpg" }},
		{"a storage key on a rendition", "LotDetail", func(d any) { at(d, "media", "cover", "sources", 0)["key"] = "listings/x/640.jpg" }},
		{"who verified a label", "LotDetail", func(d any) { at(d, "verification_labels", 0)["verified_by"] = "staff" }},
		{"a missing required property", "LotCard", func(d any) { delete(at(d), "watching") }},
		{"a required property that is null", "LotCard", func(d any) { at(d)["city"] = nil }},
		{"money as a number", "AuctionState", func(d any) { at(d, "opening_bid")["amount"] = 8000000 }},
		{"money without its minor digits", "AuctionState", func(d any) { at(d, "min_next_bid")["amount"] = "8025000" }},
		{"a status the public never sees", "AuctionState", func(d any) { at(d)["status"] = "draft" }},
		{"a slug without a number in front", "LotRef", func(d any) { at(d)["slug"] = "honda-civic-rs" }},
		{"a price of an unknown kind", "LotCard", func(d any) { at(d, "display_price")["kind"] = "reserve" }},
		{"an image without renditions", "LotCard", func(d any) { at(d, "cover")["sources"] = []any{} }},
		{"an image without a text alternative", "LotCard", func(d any) { at(d, "cover")["alt"] = "" }},
		{"a timestamp that is not one", "AuctionState", func(d any) { at(d)["server_time"] = "23 December 2026" }},
		{"an id that is not one", "LotRef", func(d any) { at(d)["auction_id"] = "24" }},
	}
	for _, tt := range tests {
		var document any
		if err := json.Unmarshal(valid[tt.schema], &document); err != nil {
			t.Fatal(err)
		}
		tt.change(document)
		if err := violations(t, tt.schema, encode(t, document)); err == nil {
			t.Errorf("%s: the contract's %s accepted it", tt.name, tt.schema)
		}
	}
}

// Every Go type encodes exactly the properties its schema lists: none missing, none
// extra, whatever the values. The scene tests check real values; this checks the
// shape of the zero value, where a forgotten field or an `omitempty` would hide.
func TestEveryTypeEncodesExactlyThePropertiesOfItsSchema(t *testing.T) {
	t.Parallel()
	types := map[string]any{
		"AuctionState":         lotview.AuctionState{},
		"PublicBid":            lotview.PublicBid{},
		"LotRef":               lotview.LotRef{},
		"LotCard":              lotview.LotCard{},
		"DisplayPrice":         lotview.DisplayPrice{},
		"LotDetail":            lotview.LotDetail{},
		"LotSeller":            lotview.LotSeller{},
		"LotMedia":             lotview.LotMedia{},
		"MediaGroup":           lotview.MediaGroup{},
		"MediaImage":           lotview.MediaImage{},
		"MediaSource":          lotview.MediaSource{},
		"MediaCredit":          lotview.MediaCredit{},
		"LotCondition":         lotview.LotCondition{},
		"ConditionFinding":     lotview.ConditionFinding{},
		"FindingMarker":        lotview.FindingMarker{},
		"Inspection":           lotview.Inspection{},
		"ChecklistItem":        lotview.ChecklistItem{},
		"Disclosure":           lotview.Disclosure{},
		"ServiceRecord":        lotview.ServiceRecord{},
		"VerificationLabel":    lotview.VerificationLabel{},
		"VehicleSpecs":         lotview.VehicleSpecs{},
		"VehicleHistory":       lotview.VehicleHistory{},
		"LotViewing":           lotview.LotViewing{},
		"LotTerms":             lotview.LotTerms{},
		"FeeScheduleSummary":   lotview.FeeScheduleSummary{},
		"FeeTaxRule":           lotview.FeeTaxRule{},
		"TermsDocumentRef":     lotview.TermsDocumentRef{},
		"SellerListingPreview": lotview.SellerListingPreview{},
	}
	for name, zero := range types {
		schema := contractSchema(t, name)
		var encoded map[string]any
		if err := json.Unmarshal(encode(t, zero), &encoded); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var got, want []string
		for property := range encoded {
			got = append(got, property)
		}
		for property := range schema.Properties {
			want = append(want, property)
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s encodes %v\n   the contract lists %v", name, got, want)
		}
		// The contract has no optional property: all of them are required.
		required := slices.Clone(schema.Required)
		slices.Sort(required)
		if !slices.Equal(required, want) {
			t.Errorf("%s: the contract requires %v of %v; this test assumes every property is required", name, required, want)
		}
		if allowed := schema.AdditionalProperties.Has; allowed == nil || *allowed {
			t.Errorf("%s is not closed in the contract (additionalProperties: false)", name)
		}
		// No tag asks for a property to be left out when it is empty.
		typ := reflect.TypeOf(zero)
		for i := range typ.NumField() {
			if tag := typ.Field(i).Tag.Get("json"); tag == "" || tag == "-" || strings.Contains(tag, ",") {
				t.Errorf("%s.%s has the JSON tag %q: every field is always encoded under its own name", name, typ.Field(i).Name, tag)
			}
		}
	}

	// The enumerations the package names are the contract's, value for value.
	enums := map[string][]string{
		"PublicAuctionStatus": {string(lotview.StatusScheduled), string(lotview.StatusLive), string(lotview.StatusClosed), string(lotview.StatusCancelled)},
		"AuctionPhase": {string(lotview.PhaseUpcoming), string(lotview.PhaseLive), string(lotview.PhaseConfirming),
			string(lotview.PhaseClosed), string(lotview.PhaseCancelled)},
		"ReserveStatus": {string(lotview.ReserveNone), string(lotview.ReserveNotMet), string(lotview.ReserveMet)},
		"AuctionResult": {string(lotview.ResultSold), string(lotview.ResultUnsoldNoBids), string(lotview.ResultUnsoldReserveNotMet),
			string(lotview.ResultCancelled)},
		"EvidenceStatus": {string(lotview.EvidencePhotographed), string(lotview.EvidenceNotProvided)},
	}
	for name, values := range enums {
		var contractValues []string
		for _, value := range contractSchema(t, name).Enum {
			contractValues = append(contractValues, value.(string))
		}
		if !slices.Equal(values, contractValues) {
			t.Errorf("%s = %v, the contract has %v", name, values, contractValues)
		}
	}
	var kinds []string
	for _, value := range contractSchema(t, "DisplayPrice").Properties["kind"].Value.Enum {
		kinds = append(kinds, value.(string))
	}
	if want := []string{string(lotview.PriceCurrentBid), string(lotview.PriceOpeningBid), string(lotview.PriceSoldFor),
		string(lotview.PriceFinalOffer), string(lotview.PriceNoBids)}; !slices.Equal(kinds, want) {
		t.Errorf("DisplayPrice.kind = %v, the contract has %v", want, kinds)
	}
}
