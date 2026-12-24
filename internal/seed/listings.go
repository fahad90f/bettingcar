package seed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/media"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/secrets"
)

// Listing statuses the seed writes directly. The later ones come about through the
// auction.
const (
	listingDraft            = "draft"
	listingSubmitted        = "submitted"
	listingChangesRequested = "changes_requested"
	listingApproved         = "approved"
)

// listing is one submission of a vehicle while the seed runs.
type listing struct {
	id      uuid.UUID
	key     string // "lot-024" or the submission's key
	number  int    // makes its identifiers unique
	seller  *account
	vehicle vehicleSpec
	text    vehicleText
	media   mediaEntry
	finding []findingSpec
	// spec is the submission it comes from, nil for the listing behind a lot.
	spec *submissionSpec

	status string
	// openingMinor and reserveMinor are what the seller proposed and asked for.
	openingMinor int64
	reserveMinor int64

	createdAt   time.Time
	submittedAt time.Time // zero for a draft
	decidedAt   time.Time // approval or request for changes; zero when undecided

	// assets are the imported images by their file in the manifest; documents are
	// the private files.
	assets    map[string]uuid.UUID
	ownership uuid.UUID
	report    uuid.UUID
}

func (l *listing) title() string {
	return lotview.Title(l.vehicle.Year, l.vehicle.Make, l.vehicle.Model, l.vehicle.Trim)
}

func (l *listing) sellerPath() string { return "/selling/listings/" + l.id.String() }

// vin and registration make identifiers with the form of real ones that belong to
// no vehicle: a chassis number of seventeen characters whose maker code does not
// exist, and a registration number in a series nobody issues.
func (l *listing) vin() string          { return fmt.Sprintf("DEMXALDRA%08d", 100_000+l.number*1_009) }
func (l *listing) registration() string { return fmt.Sprintf("DEM-%04d", 1_000+l.number) }

func lotKey(lot int) string { return fmt.Sprintf("lot-%03d", lot) }

const (
	approvalReason = "The photographs, the documents and the description are consistent, and every fault the seller names is shown."
	changesReason  = "Two points have to be cleared up before buyers can rely on this listing."
	labelReason    = "Each label was checked against the evidence on file."
)

// seedListings creates every listing with its images and evidence. The images are
// taken through the media pipeline before anything is frozen; this is nearly all of
// the time the seed takes.
func (s *seeder) seedListings(ctx context.Context) error {
	all, err := s.collectListings()
	if err != nil {
		return err
	}
	err = pg.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		for _, l := range all {
			if err := s.insertListing(ctx, tx, l); err != nil {
				return fmt.Errorf("listing %s: %w", l.key, err)
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	if err := s.importFiles(ctx, all); err != nil {
		return err
	}
	// The images took a while. From here on the times are those the demo is about.
	if err := s.setClock(ctx); err != nil {
		return err
	}
	for _, l := range all {
		s.dateListing(l)
	}
	err = pg.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		for _, l := range all {
			if err := s.completeListing(ctx, tx, l); err != nil {
				return fmt.Errorf("listing %s: %w", l.key, err)
			}
		}
		return s.acceptSellerTerms(ctx, tx, all)
	})
	if err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	return nil
}

// collectListings turns the inventory's lots and submissions into listings.
func (s *seeder) collectListings() ([]*listing, error) {
	var all []*listing
	add := func(l *listing, sellerKey string) error {
		seller, ok := s.accounts[sellerKey]
		if !ok || seller.seller == "" {
			return fmt.Errorf("seed: %s names the seller %q, who is not one", l.key, sellerKey)
		}
		l.id, l.seller, l.assets = uuid.New(), seller, map[string]uuid.UUID{}
		s.listings[l.key] = l
		all = append(all, l)
		return nil
	}
	for _, lot := range s.inventory.Lots {
		text, ok := lotTexts[lot.Lot]
		if !ok {
			return nil, fmt.Errorf("seed: nothing is written about lot %d (content.go)", lot.Lot)
		}
		l := &listing{
			key: lotKey(lot.Lot), number: lot.Lot, vehicle: lot.Vehicle, text: text, finding: lot.Findings,
			media: s.manifest.Lots[strconv.Itoa(lot.Lot)], status: listingApproved, openingMinor: s.minor(lot.Terms.Opening),
		}
		if lot.Terms.Reserve != nil {
			l.reserveMinor = s.minor(*lot.Terms.Reserve)
		}
		if err := add(l, lot.Seller); err != nil {
			return nil, err
		}
	}
	for i, submission := range s.inventory.Submissions {
		text, ok := submissionTexts[submission.Key]
		if !ok {
			return nil, fmt.Errorf("seed: nothing is written about the submission %s (content.go)", submission.Key)
		}
		prices := submissionPrices[submission.Key]
		l := &listing{
			key: submission.Key, number: 101 + i, vehicle: submission.Vehicle, text: text, spec: &s.inventory.Submissions[i],
			media: s.manifest.Submissions[submission.Key], status: submission.Status,
			openingMinor: s.minor(prices.opening), reserveMinor: s.minor(prices.reserve),
		}
		if err := add(l, submission.Seller); err != nil {
			return nil, err
		}
	}
	return all, nil
}

// submissionPrices are the opening bid and the reserve the sellers of the
// submissions propose, in whole currency units. The draft has not got that far.
var submissionPrices = map[string]struct{ opening, reserve int64 }{
	"submitted_picanto": {2_300_000, 2_500_000},
	"changes_brv":       {3_100_000, 0},
	"approved_mghs":     {6_600_000, 7_200_000},
}

// dateListing sets when a listing was started, submitted and decided. A lot was
// approved a day before its auction was published; the submissions are as old as
// their place in the queue suggests.
func (s *seeder) dateListing(l *listing) {
	if l.spec == nil {
		published := s.publishedAt(s.lotOf(l))
		l.decidedAt = published.Add(-22 * time.Hour)
		l.submittedAt = l.decidedAt.Add(-26 * time.Hour)
		l.createdAt = l.submittedAt.Add(-31 * time.Hour)
		return
	}
	switch l.status {
	case listingDraft:
		l.createdAt = s.ago(20 * time.Hour)
	case listingSubmitted:
		l.createdAt, l.submittedAt = s.ago(30*time.Hour), s.ago(6*time.Hour+40*time.Minute)
	case listingChangesRequested:
		l.createdAt, l.submittedAt, l.decidedAt = s.ago(4*day), s.ago(3*day), s.ago(26*time.Hour)
	case listingApproved:
		l.createdAt, l.submittedAt, l.decidedAt = s.ago(5*day), s.ago(3*day+4*time.Hour), s.ago(19*time.Hour)
	}
}

func (s *seeder) lotOf(l *listing) lotSpec {
	for _, lot := range s.inventory.Lots {
		if lotKey(lot.Lot) == l.key {
			return lot
		}
	}
	return lotSpec{}
}

// insertListing writes the listing's row as the seller filled it in. Its times come
// later, with completeListing, when they are known.
func (s *seeder) insertListing(ctx context.Context, tx pgx.Tx, l *listing) error {
	v, text := l.vehicle, l.text
	draft := l.status == listingDraft
	vin, registration := secrets.Normalize(l.vin()), secrets.Normalize(l.registration())

	args := pgx.NamedArgs{
		"id": l.id, "seller": l.seller.id, "status": listingDraft, "draft_step": "review",
		"region": orNil(v.RegistrationRegion), "registration_year": orNil(v.RegistrationYear),
		"make": v.Make, "model": v.Model, "trim": orNil(v.Trim), "year": v.Year,
		"body_type": v.BodyType, "fuel_type": v.FuelType, "transmission": v.Transmission, "drivetrain": orNil(v.Drivetrain),
		"engine_cc": orNil(v.EngineCC), "exterior": v.ExteriorColor, "interior": orNil(v.InteriorColor), "seats": orNil(v.Seats),
		"assembly": orNil(v.Assembly), "mileage": v.MileageKM, "owners": v.OwnersCount,
		"authority": "registered_owner", "accident": text.accident, "lien": text.lien,
		"ownership": orNil(text.ownership), "service": orNil(text.service), "statement": orNil(text.statement), "faults": orNil(text.faults),
		"city": v.City, "address": fmt.Sprintf("Plot %d, Demo Industrial Road, %s", l.number, v.City),
		"viewing": text.viewing != "", "viewing_notes": orNil(text.viewing),
		"vin_encrypted": s.seal(vin, "listings", "vin", l.id), "vin_hmac": s.index(secrets.PurposeVIN, vin), "vin_last6": secrets.Last6(vin),
		"reg_encrypted": s.seal(registration, "listings", "registration_no", l.id),
		"reg_hmac":      s.index(secrets.PurposeRegistrationNo, registration),
		"reserve_choice": func() string {
			if l.reserveMinor > 0 {
				return "reserve"
			}
			return "no_reserve"
		}(),
		"reserve": orNil(l.reserveMinor), "opening": orNil(l.openingMinor),
		"duration": ptr(7), "estimate": orNil(max(l.reserveMinor, l.openingMinor)),
	}
	if l.seller.sellerType == "dealer" {
		args["authority"] = "dealer_stock"
	}
	if draft {
		// A seller who stopped at the photographs has not reached the collection,
		// the price or the reserve.
		args["draft_step"] = l.spec.DraftStep
		for _, later := range []string{"address", "viewing_notes", "reserve_choice", "reserve", "opening", "duration", "estimate"} {
			args[later] = nil
		}
	}
	if v.RegistrationRegion == "" {
		// The inventory of a submission does not say; the city does.
		args["region"] = regionOf(v.City)
		args["registration_year"] = v.Year
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO listings (
		  id, seller_user_id, status, draft_step, vin_encrypted, vin_hmac, vin_last6,
		  registration_no_encrypted, registration_no_hmac, registration_region, registration_year, registration_status,
		  make, model, trim, model_year, body_type, fuel_type, transmission, drivetrain, engine_cc,
		  exterior_color, interior_color, seats, assembly, mileage_km,
		  authority_to_sell, owners_count, ownership_notes, accident_history, lien_status,
		  service_history_summary, seller_description, known_faults_summary,
		  pickup_city, pickup_address_private, viewing_available, viewing_notes,
		  reserve_choice, reserve_minor, proposed_opening_minor, proposed_duration_days, estimate_sale_minor, is_demo)
		VALUES (
		  @id, @seller, @status, @draft_step, @vin_encrypted, @vin_hmac, @vin_last6,
		  @reg_encrypted, @reg_hmac, @region, @registration_year, 'registered',
		  @make, @model, @trim, @year, @body_type, @fuel_type, @transmission, @drivetrain, @engine_cc,
		  @exterior, @interior, @seats, @assembly, @mileage,
		  @authority, @owners, @ownership, @accident, @lien,
		  @service, @statement, @faults,
		  @city, @address, @viewing, @viewing_notes,
		  @reserve_choice, @reserve, @opening, @duration, @estimate, true)`, args)
	return err
}

// regionOf is the registration region of a city of the submissions.
func regionOf(city string) string {
	if city == "Islamabad" {
		return "Islamabad Capital Territory"
	}
	return "Punjab"
}

// importFiles takes every image of the manifest, the ownership document of every
// listing and the inspection reports through the media pipeline, on as many workers
// as inParallel has.
func (s *seeder) importFiles(ctx context.Context, all []*listing) error {
	var (
		mu    sync.Mutex
		tasks []func(context.Context, *media.Module) error
	)
	for _, l := range all {
		for _, image := range l.media.Images {
			s.images++
			tasks = append(tasks, func(ctx context.Context, m *media.Module) error {
				id, err := s.importImage(ctx, m, l, image)
				if err != nil {
					return fmt.Errorf("seed: %s: %w", image.File, err)
				}
				mu.Lock()
				defer mu.Unlock()
				l.assets[image.File] = id
				return nil
			})
		}
		if l.status != listingDraft {
			tasks = append(tasks, func(ctx context.Context, m *media.Module) (err error) {
				page := demoPDF("DEMO DOCUMENT - not a real registration book",
					"Stands in for the ownership document of a demo vehicle.",
					"Vehicle: "+l.title(),
					"Registered owner: "+l.seller.name,
					"Chassis number: "+l.vin()+" (fictitious)",
					"Registration number: "+l.registration()+" (fictitious)")
				l.ownership, err = m.ImportTrustedDocument(ctx, bytes.NewReader(page), media.TrustedDocument{
					Purpose: media.PurposeOwnershipDocument, OwnerID: l.seller.id, ListingID: &l.id,
					Filename: "demo-registration-book.pdf",
				})
				return err
			})
		}
		if inspection := l.text.inspection; inspection != nil {
			tasks = append(tasks, func(ctx context.Context, m *media.Module) (err error) {
				lines := []string{
					"Stands in for the report of an inspection that never took place.",
					"Organisation: " + inspectionOrg + " (invented)", "Vehicle: " + l.title(),
					"Overall: " + inspection.grade, "",
				}
				for _, line := range inspection.checklist() {
					entry := line.Section + " - " + line.Item + ": " + line.Result
					if line.Note != nil {
						entry += ". " + *line.Note
					}
					lines = append(lines, entry)
				}
				page := demoPDF("DEMO DOCUMENT - not a real inspection report", lines...)
				l.report, err = m.ImportTrustedDocument(ctx, bytes.NewReader(page), media.TrustedDocument{
					Purpose: media.PurposeInspectionReport, OwnerID: s.accounts["reviewer"].id, ListingID: &l.id,
					Filename: "demo-inspection-report.pdf",
				})
				return err
			})
		}
	}
	return s.inParallel(ctx, tasks)
}

func (s *seeder) importImage(ctx context.Context, m *media.Module, l *listing, image imageSpec) (uuid.UUID, error) {
	file, err := os.Open(filepath.Join(s.dir, "media", filepath.FromSlash(image.File)))
	if err != nil {
		return uuid.Nil, err
	}
	defer func() { _ = file.Close() }()
	meta := media.TrustedImage{
		ListingID: l.id, Category: image.Category, Slot: image.Slot, AltText: image.Alt, Caption: image.Caption,
		SortOrder: image.SortOrder, CreditAuthor: image.Credit.Author, CreditLicense: image.Credit.License,
		IsIllustrative: image.IsIllustrative, Filename: filepath.Base(image.File),
		// Photographs are published when their listing is approved, not before.
		AwaitReview: l.status != listingApproved,
	}
	if image.Credit.SourceURL != nil {
		meta.CreditSourceURL = *image.Credit.SourceURL
	}
	return m.ImportTrusted(ctx, file, meta)
}

// completeListing writes what belongs to a listing besides its row: the evidence,
// the review, and the times all of it happened.
func (s *seeder) completeListing(ctx context.Context, tx pgx.Tx, l *listing) error {
	reviewer := s.accounts["reviewer"]
	submitted, approved := !l.submittedAt.IsZero(), l.status == listingApproved

	images := make([]uuid.UUID, 0, len(l.assets)+1)
	for _, id := range l.assets {
		images = append(images, id)
	}
	if l.ownership != uuid.Nil {
		images = append(images, l.ownership)
	}
	var publishedAt *time.Time
	if approved {
		publishedAt = ptr(l.decidedAt.Add(time.Minute))
	}
	if err := dateAssets(ctx, tx, images, l.createdAt.Add(50*time.Minute), publishedAt); err != nil {
		return err
	}

	if err := s.insertEvidence(ctx, tx, l); err != nil {
		return err
	}
	if l.text.inspection != nil {
		if err := s.insertInspection(ctx, tx, l, reviewer); err != nil {
			return err
		}
	}
	if approved {
		if err := s.insertLabels(ctx, tx, l, reviewer); err != nil {
			return err
		}
	}

	revision := 0
	if submitted {
		revision = 1
	}
	_, err := tx.Exec(ctx, `
		UPDATE listings
		SET status = $2, revision = $3, created_at = $4, submitted_at = $5,
		    seller_terms_version_id = CASE WHEN $5::timestamptz IS NOT NULL THEN $6::uuid END, seller_terms_accepted_at = $5,
		    approved_at = CASE WHEN $2 = 'approved' THEN $7::timestamptz END,
		    approved_by = CASE WHEN $2 = 'approved' THEN $8::uuid END
		WHERE id = $1`,
		l.id, l.status, revision, l.createdAt, orNil(l.submittedAt), s.sellerTerms.ID, orNil(l.decidedAt), reviewer.id)
	if err != nil {
		return err
	}

	id := l.id.String()
	s.audit(l.createdAt, byUser(l.seller, "listing.created", audit.TargetListing, id, nil))
	if !submitted {
		return nil
	}
	s.audit(l.submittedAt, byUser(l.seller, audit.ActionListingSubmitted, audit.TargetListing, id,
		map[string]any{"revision": revision, "seller_terms_version": s.sellerTerms.Version}))
	notice := func(at time.Time, kind notify.Type, more map[string]any) {
		data := map[string]any{"listing_id": id, "vehicle_title": l.title()}
		for key, value := range more {
			data[key] = value
		}
		s.notice(at, notify.Notice{UserID: l.seller.id, Type: kind, DedupeKey: id + ":1", Link: l.sellerPath(), Data: data})
	}
	notice(l.submittedAt, notify.ListingSubmitted, nil)
	if l.decidedAt.IsZero() {
		return nil
	}

	decision, reason, action := listingApproved, approvalReason, audit.ActionListingApproved
	type reviewItem struct {
		Section string `json:"section"`
		Message string `json:"message"`
	}
	items := []reviewItem{}
	if !approved {
		decision, reason, action = listingChangesRequested, changesReason, audit.ActionListingChangesRequested
		for _, item := range l.spec.ReviewItems {
			items = append(items, reviewItem(item))
		}
	}
	encoded, err := json.Marshal(items)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO listing_reviews (listing_id, revision, reviewer_id, decision, reason, items, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, l.id, revision, reviewer.id, decision, reason, encoded, l.decidedAt)
	if err != nil {
		return err
	}
	s.audit(l.decidedAt, byStaff(reviewer, action, audit.TargetListing, id, reason,
		map[string]any{"revision": revision, "items_count": len(items)}))
	if approved {
		notice(l.decidedAt, notify.ListingApproved, nil)
	} else {
		notice(l.decidedAt, notify.ListingChangesRequested, map[string]any{"reason": reason, "items_count": len(items)})
	}
	return nil
}

// insertEvidence writes the findings, the disclosures and the service records.
func (s *seeder) insertEvidence(ctx context.Context, tx pgx.Tx, l *listing) error {
	at := l.createdAt.Add(90 * time.Minute)
	for i, finding := range l.finding {
		located := l.media.Findings[i]
		if located.Seq != i+1 {
			return fmt.Errorf("finding %d is located out of order", i+1)
		}
		contextID, ok := l.assets[located.ContextFile]
		if !ok {
			return fmt.Errorf("finding %d refers to the image %s, which was not imported", i+1, located.ContextFile)
		}
		var closeup *uuid.UUID
		if located.CloseupFile != nil {
			id, ok := l.assets[*located.CloseupFile]
			if !ok {
				return fmt.Errorf("finding %d refers to the image %s, which was not imported", i+1, *located.CloseupFile)
			}
			closeup = &id
		}
		if (closeup == nil) != (finding.Evidence == "none") {
			return fmt.Errorf("finding %d: the inventory and the media manifest disagree about its close-up", i+1)
		}
		foundAt := at
		if finding.Source == byInspection {
			if l.text.inspection == nil {
				return fmt.Errorf("finding %d comes from an inspection, and none is written about (content.go)", i+1)
			}
			foundAt = l.inspectedAt()
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO condition_findings (listing_id, seq, area, finding, severity, description, source,
			                                closeup_asset_id, context_asset_id, marker_x, marker_y, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::float8, $11::float8, $12)`,
			l.id, i+1, finding.Area, finding.Finding, finding.Severity, orNil(finding.Detail), finding.Source,
			closeup, contextID, located.MarkerX, located.MarkerY, foundAt)
		if err != nil {
			return err
		}
	}
	for _, disclosure := range l.text.disclosures {
		var on *time.Time
		if disclosure.on != "" {
			parsed, err := time.Parse(time.DateOnly, disclosure.on)
			if err != nil {
				return fmt.Errorf("a disclosure: %w", err)
			}
			on = &parsed
		}
		statedAt := at
		if disclosure.source == byInspection {
			statedAt = l.inspectedAt()
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO disclosures (listing_id, kind, occurred_on, description, source, created_at)
			VALUES ($1, $2, $3, $4, $5, $6)`, l.id, disclosure.kind, on, disclosure.text, disclosure.source, statedAt)
		if err != nil {
			return err
		}
	}
	for _, record := range l.text.services {
		_, err := tx.Exec(ctx, `
			INSERT INTO service_records (listing_id, serviced_on, odometer_km, provider, summary, source, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			l.id, s.calendarDay(l.createdAt.AddDate(0, 0, -record.daysAgo)), record.km, orNil(record.provider), record.summary,
			record.source, at)
		if err != nil {
			return err
		}
	}
	return nil
}

// inspectedAt is when the inspection was recorded: during the review, before the
// decision.
func (l *listing) inspectedAt() time.Time { return l.decidedAt.Add(-3 * time.Hour) }

// calendarDay is the day of t in the market's time zone, as a date column holds it.
func (s *seeder) calendarDay(t time.Time) time.Time {
	t = t.In(s.location())
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func (s *seeder) location() *time.Location {
	if location := s.deps.Market.Location(); location != nil {
		return location
	}
	return time.UTC
}

func (s *seeder) insertInspection(ctx context.Context, tx pgx.Tx, l *listing, reviewer *account) error {
	inspection, at := l.text.inspection, l.inspectedAt()
	checklist, err := json.Marshal(inspection.checklist())
	if err != nil {
		return err
	}
	if err := dateAssets(ctx, tx, []uuid.UUID{l.report}, at.Add(-10*time.Minute), nil); err != nil {
		return err
	}
	inspectedOn := s.calendarDay(l.submittedAt.Add(8 * time.Hour))
	inspectionID := uuid.New()
	_, err = tx.Exec(ctx, `
		INSERT INTO inspections (id, listing_id, source, inspector_org, inspector_name, inspected_on, summary, overall_grade,
		                         checklist, report_asset_id, created_at)
		VALUES ($1, $2, 'independent', $3, $4, $5, $6, $7, $8, $9, $10)`,
		inspectionID, l.id, inspectionOrg, inspectorName, inspectedOn, inspection.summary, inspection.grade, checklist, l.report, at)
	if err != nil {
		return err
	}
	const reason = "Recorded from the inspector's report, which is on file."
	s.audit(at, byStaff(reviewer, "listing.inspection_recorded", audit.TargetListing, l.id.String(), reason, map[string]any{
		"inspection_id": inspectionID.String(), "source": "independent", "inspected_on": inspectedOn.Format(time.DateOnly),
	}))
	found := 0
	for _, finding := range l.finding {
		if finding.Source == byInspection {
			found++
		}
	}
	if found > 0 {
		s.audit(at, byStaff(reviewer, "listing.findings_recorded", audit.TargetListing, l.id.String(), reason,
			map[string]any{"findings_count": found, "source": byInspection}))
	}
	return nil
}

// insertLabels records the verification labels whose evidence is on file, under the
// rules the listing review applies to them.
func (s *seeder) insertLabels(ctx context.Context, tx pgx.Tx, l *listing, reviewer *account) error {
	at := l.decidedAt.Add(-20 * time.Minute)
	labels := []struct {
		code, note string
		carried    bool
	}{
		{"seller_identity_checked", "", l.seller.seller == "verified"},
		{"ownership_document_seen", "", l.ownership != uuid.Nil},
		{"chassis_number_matched", "", l.text.chassisMatched},
		{"registration_checked", l.text.registrationNote, l.text.registrationNote != ""},
		{"independent_inspection", "", l.text.inspection != nil},
	}
	var codes []string
	for _, label := range labels {
		if !label.carried {
			continue
		}
		codes = append(codes, label.code)
		_, err := tx.Exec(ctx, `
			INSERT INTO listing_verifications (listing_id, code, verified_by, verified_at, note) VALUES ($1, $2, $3, $4, $5)`,
			l.id, label.code, reviewer.id, at, orNil(label.note))
		if err != nil {
			return err
		}
	}
	s.audit(at, byStaff(reviewer, audit.ActionListingVerified, audit.TargetListing, l.id.String(), labelReason,
		map[string]any{"labels": codes, "removed": 0}))
	return nil
}

// acceptSellerTerms records each seller's acceptance of the seller terms, given with
// their first submission.
func (s *seeder) acceptSellerTerms(ctx context.Context, tx pgx.Tx, all []*listing) error {
	first := map[uuid.UUID]time.Time{}
	for _, l := range all {
		if at, seen := first[l.seller.id]; !l.submittedAt.IsZero() && (!seen || l.submittedAt.Before(at)) {
			first[l.seller.id] = l.submittedAt
		}
	}
	for seller, at := range first {
		_, err := tx.Exec(ctx, `
			INSERT INTO terms_acceptances (user_id, terms_version_id, accepted_at) VALUES ($1, $2, $3)`,
			seller, s.sellerTerms.ID, at)
		if err != nil {
			return fmt.Errorf("recording the acceptance of the seller terms: %w", err)
		}
	}
	return nil
}
