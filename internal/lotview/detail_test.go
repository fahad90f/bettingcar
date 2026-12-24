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
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

func strPtr(s string) *string { return &s }
func intPtr(n int) *int       { return &n }

func TestDetailOfEveryKindOfAuction(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	all := w.scenes(t)

	// Questions are public once staff publish them. The sold lot has two.
	sold := all[sceneSold]
	asker := w.VerifiedUser(t)
	w.exec(t, `
		INSERT INTO lot_questions (auction_id, asker_user_id, body, status)
		VALUES ($1, $2, 'Is the second key included?', 'published'),
		       ($1, $2, 'Any warning lights on the dashboard?', 'published'),
		       ($1, $2, 'PENDINGQUESTION not yet moderated', 'pending'),
		       ($1, $2, 'REJECTEDQUESTION call me on my number', 'rejected')`,
		sold.Auction.ID, asker.ID)

	var inspectedOn lotview.Date
	var day time.Time
	if err := w.Pool.QueryRow(w.ctx, `SELECT current_date - 9`).Scan(&day); err != nil {
		t.Fatal(err)
	}
	inspectedOn = lotview.DateOf(day)

	for _, s := range publicScenes(all) {
		t.Run(s.Name, func(t *testing.T) {
			detail, err := w.reader.DetailByLotNumber(w.ctx, w.Pool, s.Auction.LotNumber)
			if err != nil {
				t.Fatalf("DetailByLotNumber: %v", err)
			}
			encoded := conform(t, "LotDetail", detail)
			a, e := s.Auction, s.Evidence

			// Identity.
			if detail.AuctionID != a.ID || detail.LotNumber != a.LotNumber || detail.Slug != a.Slug ||
				detail.Title != "2022 Honda Civic RS" || detail.IsDemo || detail.CanonicalPath != "/lots/"+a.Slug {
				t.Errorf("identity = %s lot %d %q %q demo=%v path %q", detail.AuctionID, detail.LotNumber, detail.Slug,
					detail.Title, detail.IsDemo, detail.CanonicalPath)
			}

			// The vehicle, as the kit's listing describes it. The chassis number is
			// its last six characters behind a mask.
			wantVehicle := lotview.VehicleSpecs{
				Make: "Honda", Model: "Civic", Trim: strPtr("RS"), Year: 2022,
				BodyType: "sedan", FuelType: "petrol", Transmission: "cvt", Drivetrain: strPtr("fwd"), EngineCC: intPtr(1498),
				ExteriorColor: "Platinum White Pearl", InteriorColor: strPtr("Black"), Seats: intPtr(5), Assembly: strPtr("local"),
				MileageKM: 38400, RegistrationRegion: strPtr("Punjab"), RegistrationYear: intPtr(2022), RegistrationStatus: "registered",
				ChassisNumberMasked: strPtr("******" + s.Listing.VIN[len(s.Listing.VIN)-6:]), PickupCity: "Lahore",
			}
			if !reflect.DeepEqual(detail.Vehicle, wantVehicle) {
				t.Errorf("vehicle = %s\nwant %s", encode(t, detail.Vehicle), encode(t, wantVehicle))
			}
			wantHistory := lotview.VehicleHistory{
				AuthorityToSell: "registered_owner", OwnersCount: intPtr(1), OwnershipNotes: nil,
				AccidentHistory: "none_declared", LienStatus: "none_declared",
				ServiceHistorySummary: strPtr("Serviced at the authorised dealership every 5,000 km."),
			}
			if !reflect.DeepEqual(detail.History, wantHistory) {
				t.Errorf("history = %s\nwant %s", encode(t, detail.History), encode(t, wantHistory))
			}
			wantSeller := lotview.LotSeller{
				SellerType: "individual", Statement: strPtr("One owner from new. Fixture listing created by the test kit."),
				KnownFaultsSummary: strPtr("Light stone chips on the front bumper."),
			}
			if !reflect.DeepEqual(detail.Seller, wantSeller) {
				t.Errorf("seller = %s\nwant %s", encode(t, detail.Seller), encode(t, wantSeller))
			}
			if !detail.Viewing.Available || detail.Viewing.Notes == nil || *detail.Viewing.Notes != "Weekday afternoons by appointment." {
				t.Errorf("viewing = %s", encode(t, detail.Viewing))
			}

			checkGallery(t, w, detail.Media, e)
			checkCondition(t, detail.Condition, e, inspectedOn)

			// Verification labels: the checks done, defined by the market
			// configuration and in its order, whatever order they were made in.
			if len(detail.VerificationLabels) != 2 {
				t.Fatalf("verification_labels = %s, want two", encode(t, detail.VerificationLabels))
			}
			for i, code := range []string{"seller_identity_checked", "independent_inspection"} {
				label := detail.VerificationLabels[i]
				definition, _ := w.Market.VerificationLabel(code)
				if label.Code != code || label.Label != definition.Label || label.Covers != definition.Covers ||
					label.DoesNotCover != definition.DoesNotCover || label.Covers == "" || label.VerifiedAt.IsZero() ||
					label.VerifiedAt.Location() != time.UTC {
					t.Errorf("label %d = %+v, want %s as the market configuration defines it", i, label, code)
				}
			}

			// The state is the one State returns.
			state, err := w.reader.State(w.ctx, w.Pool, a.ID)
			if err != nil {
				t.Fatalf("State: %v", err)
			}
			state.ServerTime, detail.State.ServerTime = time.Time{}, time.Time{}
			if !reflect.DeepEqual(detail.State, state) {
				t.Errorf("state = %s\nwant %s", encode(t, detail.State), encode(t, state))
			}

			// The terms frozen at publication.
			fee := detail.Terms.FeeSchedule
			if fee.Code != "PK-SAMPLE" || fee.Version != 1 || !fee.IsSample || fee.Currency != "PKR" || fee.BuyerFeeRateBps != 100 ||
				fee.BuyerFeeDescription != "1% of the winning bid" || fee.PaymentWindowHours != 72 || len(fee.ExcludedCosts) != 4 ||
				fee.Rounding.Mode != "half_up" || fee.Rounding.Unit.Amount != "1.00" ||
				fee.Deposit.Enabled || fee.Deposit.Amount != nil || fee.Deposit.RulesMarkdown != nil || fee.Taxes == nil || len(fee.Taxes) != 0 {
				t.Errorf("terms.fee_schedule = %s", encode(t, fee))
			}
			if want := (lotview.TermsDocumentRef{Kind: "buyer_terms", Version: "0.1-draft", Title: "Buyer Terms", NeedsLegalReview: true}); detail.BuyerTerms != want {
				t.Errorf("buyer_terms = %+v, want %+v", detail.BuyerTerms, want)
			}

			wantQuestions := 0
			if s == sold {
				wantQuestions = 2
			}
			if detail.QuestionsCount != wantQuestions {
				t.Errorf("questions_count = %d, want %d: only published questions count", detail.QuestionsCount, wantQuestions)
			}

			// What is private does not travel, whatever shape it would have.
			for what, private := range map[string]string{
				"the inspector's name":             e.InspectorName,
				"a verification note":              e.VerificationNote,
				"a checklist key nobody published": "PRIVATECHECKLISTKEY",
				"a pending question":               "PENDINGQUESTION",
				"a rejected question":              "REJECTEDQUESTION",
				"the cancellation reason":          "CANCELREASON",
				"the image awaiting review":        e.AwaitingReview.ID.String(),
				"the image taken down":             e.TakenDown.ID.String(),
				"the private document":             e.Private.ID.String(),
				"an original's key":                "ORIGINALKEY",
				"an original's file name":          "FILENAME",
				"the seller's account":             s.Listing.SellerID.String(),
				"the reviewer's account":           e.Reviewer.ID.String(),
			} {
				if strings.Contains(string(encoded), private) {
					t.Errorf("the lot page carries %s (%q)", what, private)
				}
			}

			// Every part is a valid instance of its own schema.
			conform(t, "VehicleSpecs", detail.Vehicle)
			conform(t, "VehicleHistory", detail.History)
			conform(t, "LotSeller", detail.Seller)
			conform(t, "LotMedia", detail.Media)
			conform(t, "LotCondition", detail.Condition)
			conform(t, "LotViewing", detail.Viewing)
			conform(t, "LotTerms", detail.Terms)
			conform(t, "FeeScheduleSummary", detail.Terms.FeeSchedule)
			conform(t, "TermsDocumentRef", detail.BuyerTerms)
			conform(t, "Inspection", detail.Condition.Inspection)
			for _, group := range detail.Media.Groups {
				conform(t, "MediaGroup", group)
				for _, image := range group.Images {
					conform(t, "MediaImage", image)
					for _, source := range image.Sources {
						conform(t, "MediaSource", source)
					}
				}
			}
			conform(t, "MediaCredit", detail.Media.Cover.Credit)
			for _, finding := range detail.Condition.Findings {
				conform(t, "ConditionFinding", finding)
			}
			for _, disclosure := range detail.Condition.Disclosures {
				conform(t, "Disclosure", disclosure)
			}
			for _, record := range detail.Condition.ServiceRecords {
				conform(t, "ServiceRecord", record)
			}
			for _, label := range detail.VerificationLabels {
				conform(t, "VerificationLabel", label)
			}
		})
	}

	for name, number := range map[string]int{
		"the lot of a draft":    all[sceneDraft].Auction.LotNumber,
		"a number never issued": all[sceneDraft].Auction.LotNumber + 1000,
		"zero":                  0,
		"a negative number":     -24,
		"a number past int32":   1 << 40,
	} {
		if _, err := w.reader.DetailByLotNumber(w.ctx, w.Pool, number); !errors.Is(err, lotview.ErrNotFound) {
			t.Errorf("DetailByLotNumber of %s: %v, want ErrNotFound", name, err)
		}
	}
}

// checkGallery compares a gallery with the images furnish attached.
func checkGallery(t *testing.T, w *world, media lotview.LotMedia, e evidence) {
	t.Helper()
	want := []struct {
		category, label string
		images          []asset
	}{
		// Guided slots in the order of the market configuration, then the rest.
		{"exterior", "Exterior", []asset{e.Cover, e.LeftSide, e.Extra}},
		{"interior", "Interior", []asset{e.Dashboard}},
		{"mechanical", "Mechanical", []asset{e.Engine}},
		{"documents", "Documents", []asset{e.Document}},
		{"faults", "Faults", []asset{e.Fault}},
	}
	if media.Total != e.Published || len(media.Groups) != len(want) {
		t.Fatalf("media: %d images in %d groups, want %d in %d\n%s", media.Total, len(media.Groups), e.Published, len(want), encode(t, media))
	}
	for i, group := range media.Groups {
		if group.Category != want[i].category || group.Label != want[i].label || len(group.Images) != len(want[i].images) {
			t.Errorf("group %d = %s %q with %d images, want %s %q with %d", i, group.Category, group.Label, len(group.Images),
				want[i].category, want[i].label, len(want[i].images))
			continue
		}
		for j, image := range group.Images {
			source := want[i].images[j]
			if image.ID != source.ID || image.Category != group.Category {
				t.Errorf("group %s, image %d = %s in %s, want %s", group.Category, j, image.ID, image.Category, source.ID)
			}
			// Renditions ascending by width, each at the public address of its
			// key; the image's size is the largest rendition's.
			if len(image.Sources) != len(source.Keys) {
				t.Errorf("image %s has %d sources, want %d", image.ID, len(image.Sources), len(source.Keys))
				continue
			}
			for k, src := range image.Sources {
				key := source.Keys[len(source.Keys)-1-k]
				if src.URL != w.Deps.Blob.PublicURL(key) || src.URL == "" {
					t.Errorf("image %s, source %d = %q, want the public address of %s", image.ID, k, src.URL, key)
				}
				if k > 0 && src.Width <= image.Sources[k-1].Width {
					t.Errorf("image %s: sources are not ascending by width: %+v", image.ID, image.Sources)
				}
			}
			largest := image.Sources[len(image.Sources)-1]
			if image.Width != largest.Width || image.Height != largest.Height {
				t.Errorf("image %s is %dx%d, want the largest rendition's %dx%d", image.ID, image.Width, image.Height, largest.Width, largest.Height)
			}
			// Of the furnished images only the dashboard is a drawing.
			if image.Alt == "" || image.IsIllustrative != (image.ID == e.Dashboard.ID) || image.PlaceholderColor == nil || *image.PlaceholderColor != "#5B6064" {
				t.Errorf("image %s: alt %q, illustrative %v, placeholder %v", image.ID, image.Alt, image.IsIllustrative, image.PlaceholderColor)
			}
		}
	}

	cover := media.Cover
	if cover == nil || cover.ID != e.Cover.ID {
		t.Fatalf("cover = %+v, want the front three-quarter photograph", cover)
	}
	if cover.Slot == nil || *cover.Slot != "front_three_quarter" || cover.Alt != "Front three-quarter" {
		t.Errorf("cover: slot %v, alt %q; without alt text the slot's label describes the image", cover.Slot, cover.Alt)
	}
	wantCredit := lotview.MediaCredit{Author: "Fixture Photographer", License: "CC BY-SA 4.0", SourceURL: strPtr("https://commons.example.org/wiki/File:Fixture.jpg")}
	if cover.Credit == nil || !reflect.DeepEqual(*cover.Credit, wantCredit) {
		t.Errorf("cover credit = %s, want %s", encode(t, cover.Credit), encode(t, wantCredit))
	}
	exterior := media.Groups[0].Images
	if exterior[1].Credit != nil || exterior[1].Alt != "Left side of the car, full length" || exterior[2].Slot != nil {
		t.Errorf("the seller's own photographs: credit %v, alt %q, extra slot %v", exterior[1].Credit, exterior[1].Alt, exterior[2].Slot)
	}
	if fault := media.Groups[4].Images[0]; fault.Caption == nil || *fault.Caption != "About 12 cm, through the clear coat, not to metal." {
		t.Errorf("fault caption = %v", fault.Caption)
	}
	if document := media.Groups[3].Images[0]; document.Alt != "Document" || document.Width != 1200 {
		t.Errorf("document = alt %q, width %d; want the category's description and the one rendition", document.Alt, document.Width)
	}
}

// checkCondition compares the Condition index with what furnish recorded.
func checkCondition(t *testing.T, condition lotview.LotCondition, e evidence, inspectedOn lotview.Date) {
	t.Helper()
	if len(condition.Findings) != 5 {
		t.Fatalf("findings = %s, want five", encode(t, condition.Findings))
	}
	for i, finding := range condition.Findings {
		if finding.Seq != i+1 {
			t.Errorf("finding %d has seq %d: the index is ordered by seq", i, finding.Seq)
		}
		if (finding.Closeup == nil) != (finding.EvidenceStatus == lotview.EvidenceNotProvided) {
			t.Errorf("finding %d: evidence_status %q with close-up %v; null exactly when not provided", finding.Seq, finding.EvidenceStatus, finding.Closeup)
		}
		if finding.Marker != nil && finding.Context == nil {
			t.Errorf("finding %d has a marker without a context image to sit on", finding.Seq)
		}
	}

	// 1: an inspection finding with its close-up, the wider view and the marker.
	first := condition.Findings[0]
	if first.Source != "independent_inspection" || first.Area != "Left rear door" || first.Finding != "Paint scratch" ||
		first.Severity != "minor" || first.Description == nil || first.EvidenceStatus != lotview.EvidencePhotographed {
		t.Errorf("finding 1 = %s", encode(t, first))
	}
	if first.Closeup == nil || first.Closeup.ID != e.Fault.ID || first.Context == nil || first.Context.ID != e.LeftSide.ID ||
		first.Marker == nil || *first.Marker != (lotview.FindingMarker{X: 0.62, Y: 0.55}) {
		t.Errorf("finding 1: close-up %v, context %v, marker %v", first.Closeup, first.Context, first.Marker)
	}
	// 2: a seller's statement without a photograph.
	second := condition.Findings[1]
	if second.Source != "seller_statement" || second.EvidenceStatus != lotview.EvidenceNotProvided || second.Description != nil ||
		second.Closeup != nil || second.Context != nil || second.Marker != nil {
		t.Errorf("finding 2 = %s", encode(t, second))
	}
	// 3, 4 and 5 point at an image awaiting review, an image taken down and a
	// private document: none of them is shown, and the marker goes with the
	// context image it would have sat on.
	for _, finding := range condition.Findings[2:] {
		if finding.Closeup != nil || finding.Context != nil || finding.Marker != nil || finding.EvidenceStatus != lotview.EvidenceNotProvided {
			t.Errorf("finding %d shows an image that is not published: %s", finding.Seq, encode(t, finding))
		}
	}

	// The independent report, although the seller's own is more recent, and the
	// later of the two independent ones.
	inspection := condition.Inspection
	if inspection == nil {
		t.Fatal("inspection is null, want the independent report")
	}
	if inspection.Source != "independent" || inspection.InspectorOrg == nil || *inspection.InspectorOrg != "Lahore Vehicle Inspection Services (demo)" ||
		inspection.InspectedOn != inspectedOn || inspection.OverallGrade == nil || *inspection.OverallGrade != "8.4 / 10" || inspection.Summary == nil {
		t.Errorf("inspection = %s, want the independent report of %s", encode(t, inspection), inspectedOn)
	}
	wantChecklist := []lotview.ChecklistItem{
		{Section: "Body", Item: "Paint depth, rear bumper", Result: "advisory", Note: strPtr("Reading consistent with a refinished panel.")},
		{Section: "Engine", Item: "Oil leaks", Result: "pass"},
	}
	if !reflect.DeepEqual(inspection.Checklist, wantChecklist) {
		t.Errorf("checklist = %s\nwant %s: the line with a result the contract does not know is left out",
			encode(t, inspection.Checklist), encode(t, wantChecklist))
	}

	// Disclosures newest first, the undated one last.
	var kinds []string
	for _, disclosure := range condition.Disclosures {
		kinds = append(kinds, disclosure.Kind)
	}
	if !slices.Equal(kinds, []string{"accident", "modification", "repaint"}) {
		t.Errorf("disclosures in order %v, want accident (2024), modification (2023), repaint (undated)", kinds)
	}
	if d := condition.Disclosures[0]; d.OccurredOn == nil || d.OccurredOn.String() != "2024-03-18" || d.Source != "document_seen" {
		t.Errorf("disclosure = %s", encode(t, d))
	}
	if condition.Disclosures[2].OccurredOn != nil {
		t.Errorf("the undated disclosure has a date: %s", encode(t, condition.Disclosures[2]))
	}

	// Service records newest first, the undated one last.
	if len(condition.ServiceRecords) != 3 {
		t.Fatalf("service_records = %s, want three", encode(t, condition.ServiceRecords))
	}
	newest, undated := condition.ServiceRecords[0], condition.ServiceRecords[2]
	if newest.ServicedOn == nil || newest.ServicedOn.String() != "2026-09-14" || newest.OdometerKM == nil || *newest.OdometerKM != 36900 ||
		newest.Source != "document_seen" || newest.Provider == nil {
		t.Errorf("newest service record = %s", encode(t, newest))
	}
	if condition.ServiceRecords[1].ServicedOn == nil || condition.ServiceRecords[1].ServicedOn.String() != "2025-03-02" {
		t.Errorf("second service record = %s", encode(t, condition.ServiceRecords[1]))
	}
	if undated.ServicedOn != nil || undated.OdometerKM != nil || undated.Provider != nil || undated.Summary == "" {
		t.Errorf("undated service record = %s: what is unknown stays null", encode(t, undated))
	}
}

// What the seller could not establish is null on the page, never a default and
// never an empty string; the chassis number shows six characters at most.
func TestUnknownFactsStayNull(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seller := w.VerifiedSeller(t)
	listing := w.Listing(t, seller, testkit.ListingOptions{})
	w.exec(t, `
		UPDATE listings
		SET trim = '  ', drivetrain = NULL, engine_cc = NULL, interior_color = '', seats = NULL, assembly = NULL,
		    registration_region = NULL, registration_year = NULL, vin_last6 = NULL,
		    owners_count = NULL, ownership_notes = NULL, service_history_summary = ' ',
		    seller_description = NULL, known_faults_summary = NULL,
		    accident_history = 'unknown', lien_status = 'unknown',
		    viewing_available = false, viewing_notes = NULL
		WHERE id = $1`, listing.ID)
	auction := w.PublishedAuction(t, listing, testkit.AuctionOptions{})

	detail, err := w.reader.DetailByLotNumber(w.ctx, w.Pool, auction.LotNumber)
	if err != nil {
		t.Fatalf("DetailByLotNumber: %v", err)
	}
	encoded := conform(t, "LotDetail", detail)

	var document struct {
		Title     string         `json:"title"`
		Vehicle   map[string]any `json:"vehicle"`
		History   map[string]any `json:"history"`
		Seller    map[string]any `json:"seller"`
		Viewing   map[string]any `json:"viewing"`
		Condition map[string]any `json:"condition"`
	}
	if err := json.Unmarshal(encoded, &document); err != nil {
		t.Fatal(err)
	}
	for part, fields := range map[string][]string{
		"vehicle": {"trim", "drivetrain", "engine_cc", "interior_color", "seats", "assembly", "registration_region", "registration_year", "chassis_number_masked"},
		"history": {"owners_count", "ownership_notes", "service_history_summary"},
		"seller":  {"statement", "known_faults_summary"},
		"viewing": {"notes"},
	} {
		object := map[string]map[string]any{"vehicle": document.Vehicle, "history": document.History, "seller": document.Seller, "viewing": document.Viewing}[part]
		for _, field := range fields {
			value, present := object[field]
			if !present || value != nil {
				t.Errorf("%s.%s = %v (present: %v), want an explicit null", part, field, value, present)
			}
		}
	}
	if document.Title != "2022 Honda Civic" {
		t.Errorf("title = %q, want the name without the missing trim", document.Title)
	}
	// "unknown" is the seller's own declaration, and it is passed on as such.
	if document.History["accident_history"] != "unknown" || document.History["lien_status"] != "unknown" {
		t.Errorf("history = %v", document.History)
	}
	if document.Viewing["available"] != false || document.Condition["inspection"] != nil {
		t.Errorf("viewing %v, inspection %v", document.Viewing, document.Condition["inspection"])
	}
	if detail.Media.Cover != nil || detail.Media.Total != 0 || string(encode(t, detail.Media.Groups)) != "[]" ||
		string(encode(t, detail.Condition.Findings)) != "[]" || string(encode(t, detail.VerificationLabels)) != "[]" {
		t.Errorf("a lot without evidence: media %s, findings %s, labels %s", encode(t, detail.Media), encode(t, detail.Condition.Findings), encode(t, detail.VerificationLabels))
	}

	card, err := w.reader.Card(w.ctx, w.Pool, auction.ID, lotview.CardOptions{})
	if err != nil {
		t.Fatalf("Card: %v", err)
	}
	conform(t, "LotCard", card)
	if card.Trim != nil || card.Title != "2022 Honda Civic" || card.Cover != nil {
		t.Errorf("card: trim %v, title %q, cover %v", card.Trim, card.Title, card.Cover)
	}
}

func TestChassisNumberShowsSixCharactersAtMost(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seller := w.VerifiedSeller(t)
	lots := map[string]testkit.Auction{}
	for stored := range map[string]string{"204531": "", "zx-204531": "", "1HGCM82633A204531": "", "45": "", "é*#": ""} {
		listing := w.Listing(t, seller, testkit.ListingOptions{})
		w.exec(t, `UPDATE listings SET vin_last6 = $2 WHERE id = $1`, listing.ID, stored)
		lots[stored] = w.PublishedAuction(t, listing, testkit.AuctionOptions{})
	}
	for stored, want := range map[string]*string{
		"204531": strPtr("******204531"),
		// Lower case and punctuation are normalised away.
		"zx-204531": strPtr("******204531"),
		// A column that was filled with the whole number still shows six.
		"1HGCM82633A204531": strPtr("******204531"),
		"45":                strPtr("******45"),
		// Nothing printable is left: unknown, not a mask over nothing.
		"é*#": nil,
	} {
		detail, err := w.reader.DetailByLotNumber(w.ctx, w.Pool, lots[stored].LotNumber)
		if err != nil {
			t.Fatalf("DetailByLotNumber: %v", err)
		}
		conform(t, "LotDetail", detail)
		got := detail.Vehicle.ChassisNumberMasked
		if (got == nil) != (want == nil) || (got != nil && *got != *want) {
			t.Errorf("vin_last6 %q is published as %v, want %v", stored, deref(got), deref(want))
		}
	}
}

func deref(s *string) string {
	if s == nil {
		return "null"
	}
	return *s
}

// A finding can show the photographs of its own listing and no others, even when
// the other listing's photograph is itself published.
func TestFindingCannotShowAnotherListingsImage(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	owner, borrower := w.VerifiedSeller(t), w.VerifiedSeller(t)

	theirs := w.Listing(t, owner, testkit.ListingOptions{})
	foreign := w.addImage(t, theirs, image{Category: "faults", Alt: "FOREIGNIMAGE of another car"})
	w.PublishedAuction(t, theirs, testkit.AuctionOptions{})

	mine := w.Listing(t, borrower, testkit.ListingOptions{})
	own := w.addImage(t, mine, image{Category: "exterior", Slot: "left_side"})
	w.exec(t, `
		INSERT INTO condition_findings (listing_id, seq, area, finding, source, closeup_asset_id, context_asset_id, marker_x, marker_y)
		VALUES ($1, 1, 'Door', 'Dent', 'seller_statement', $2, $2, 0.5, 0.5),
		       ($1, 2, 'Wing', 'Scratch', 'seller_statement', $2, $3, 0.25, 0.75)`,
		mine.ID, foreign.ID, own.ID)
	auction := w.PublishedAuction(t, mine, testkit.AuctionOptions{})

	detail, err := w.reader.DetailByLotNumber(w.ctx, w.Pool, auction.LotNumber)
	if err != nil {
		t.Fatalf("DetailByLotNumber: %v", err)
	}
	encoded := conform(t, "LotDetail", detail)
	if strings.Contains(string(encoded), foreign.ID.String()) || strings.Contains(string(encoded), "FOREIGNIMAGE") {
		t.Errorf("the lot shows an image of another listing:\n%s", encoded)
	}
	first, second := detail.Condition.Findings[0], detail.Condition.Findings[1]
	if first.Closeup != nil || first.Context != nil || first.Marker != nil || first.EvidenceStatus != lotview.EvidenceNotProvided {
		t.Errorf("finding 1 = %s, want no photograph", encode(t, first))
	}
	// Its own context image is shown, with the marker; the foreign close-up is not.
	if second.Closeup != nil || second.EvidenceStatus != lotview.EvidenceNotProvided || second.Context == nil || second.Context.ID != own.ID ||
		second.Marker == nil || *second.Marker != (lotview.FindingMarker{X: 0.25, Y: 0.75}) {
		t.Errorf("finding 2 = %s, want its own context image alone", encode(t, second))
	}
}

// An auction that staff drafted and then abandoned was never published. Its status
// is "cancelled", as a public auction's can be, and it still is not public.
func TestCancelledDraftIsNotPublic(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seller := w.VerifiedSeller(t)
	listing := w.Listing(t, seller, testkit.ListingOptions{})
	draft := w.DraftAuction(t, listing, testkit.AuctionOptions{})
	w.exec(t, `UPDATE auctions SET status = 'cancelled', cancelled_at = clock_timestamp(), cancel_reason = 'Fixture: abandoned draft' WHERE id = $1`, draft.ID)

	if _, err := w.reader.State(w.ctx, w.Pool, draft.ID); !errors.Is(err, lotview.ErrNotFound) {
		t.Errorf("State: %v, want ErrNotFound", err)
	}
	if _, err := w.reader.DetailByLotNumber(w.ctx, w.Pool, draft.LotNumber); !errors.Is(err, lotview.ErrNotFound) {
		t.Errorf("DetailByLotNumber: %v, want ErrNotFound", err)
	}
	if _, _, err := w.reader.Bids(w.ctx, w.Pool, draft.ID, 10, 0); !errors.Is(err, lotview.ErrNotFound) {
		t.Errorf("Bids: %v, want ErrNotFound", err)
	}
	if cards := mustCards(t, w, []uuid.UUID{draft.ID}); len(cards) != 0 {
		t.Errorf("Cards returned %d cards for an abandoned draft", len(cards))
	}
	if refs := mustRefs(t, w, []uuid.UUID{draft.ID}); len(refs) != 0 {
		t.Errorf("Refs returned %d references for an abandoned draft", len(refs))
	}
	preview, err := w.reader.PreviewByListing(w.ctx, w.Pool, listing.ID)
	if err != nil {
		t.Fatalf("PreviewByListing: %v", err)
	}
	if preview.Published() || preview.LotNumber != nil {
		t.Errorf("the listing previews as published: lot %v", preview.LotNumber)
	}
}
