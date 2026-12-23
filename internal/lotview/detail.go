package lotview

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/fees"
	"github.com/fahad90f/bettingcar/internal/lotview/store"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

const (
	// chassisMask stands in front of the published end of a chassis number.
	chassisMask = "******"
	// chassisSuffix is how much of a chassis number is ever published.
	chassisSuffix = 6
)

// chassisDisallowed is everything the published end of a chassis number may not
// contain.
var chassisDisallowed = regexp.MustCompile(`[^A-Z0-9-]`)

// lot is the fixed part of a published auction: what does not change with a bid.
type lot = store.GetPublicLotByNumberRow

// page is the part of a lot page that describes the vehicle. It is the same
// whether or not the listing has an auction.
type page struct {
	title     string
	vehicle   VehicleSpecs
	history   VehicleHistory
	seller    LotSeller
	media     LotMedia
	condition LotCondition
	labels    []VerificationLabel
	viewing   LotViewing
}

// DetailByLotNumber returns everything the page of a published lot shows. It
// returns ErrNotFound for a number no published lot has, which includes the lot of
// a draft auction. A cancelled lot stays readable.
func (r *Reader) DetailByLotNumber(ctx context.Context, q pg.DBTX, lotNumber int) (LotDetail, error) {
	if lotNumber < 1 || lotNumber > math.MaxInt32 {
		return LotDetail{}, notFound("lot")
	}
	head, err := store.New(q).GetPublicLotByNumber(ctx, int32(lotNumber))
	if errors.Is(err, pgx.ErrNoRows) {
		return LotDetail{}, notFound("lot")
	}
	if err != nil {
		return LotDetail{}, fmt.Errorf("lotview: reading lot %d: %w", lotNumber, err)
	}
	return r.detail(ctx, q, head)
}

// PreviewByListing returns the public projection of a listing for its seller: the
// lot page as buyers would see it, whether or not the listing has an auction yet.
//
// It performs no authorisation. The caller has already established, in its own
// query, that the listing belongs to the session; this method would build the
// preview of anyone's listing.
//
// Before the listing's auction is published the five properties only an auction
// supplies are null, the questions count is zero, and the terms are the fee
// schedule and buyer terms in force now. Once it is published the result is the
// public lot, read the same way DetailByLotNumber reads it.
//
// Either way the preview shows nothing the published page would not: the listing
// is read through the column list of public_listings, and only published images
// appear. ImagesAwaitingReview counts the processed images that are not published
// yet; they are not in Media.
//
// It returns ErrNotFound for an unknown listing and an *IncompleteError for a
// draft that lacks a fact the page requires.
func (r *Reader) PreviewByListing(ctx context.Context, q pg.DBTX, listingID uuid.UUID) (SellerListingPreview, error) {
	queries := store.New(q)
	row, err := queries.GetListingForPreview(ctx, listingID)
	if errors.Is(err, pgx.ErrNoRows) {
		return SellerListingPreview{}, notFound("listing")
	}
	if err != nil {
		return SellerListingPreview{}, fmt.Errorf("lotview: reading listing %s: %w", listingID, err)
	}
	awaiting, err := queries.CountAssetsAwaitingReview(ctx, listingID)
	if err != nil {
		return SellerListingPreview{}, fmt.Errorf("lotview: counting images awaiting review: %w", err)
	}

	head, err := queries.GetPublicLotByListing(ctx, listingID)
	switch {
	case err == nil:
		detail, err := r.detail(ctx, q, lot(head))
		if err != nil {
			return SellerListingPreview{}, err
		}
		return SellerListingPreview{
			ListingID:            listingID,
			AuctionID:            &detail.AuctionID,
			LotNumber:            &detail.LotNumber,
			Slug:                 &detail.Slug,
			Title:                detail.Title,
			IsDemo:               detail.IsDemo,
			Vehicle:              detail.Vehicle,
			History:              detail.History,
			Seller:               detail.Seller,
			Media:                detail.Media,
			Condition:            detail.Condition,
			VerificationLabels:   detail.VerificationLabels,
			Viewing:              detail.Viewing,
			State:                &detail.State,
			Terms:                detail.Terms,
			BuyerTerms:           detail.BuyerTerms,
			QuestionsCount:       detail.QuestionsCount,
			CanonicalPath:        &detail.CanonicalPath,
			ImagesAwaitingReview: int(awaiting),
		}, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return SellerListingPreview{}, fmt.Errorf("lotview: reading the auction of listing %s: %w", listingID, err)
	}

	// No published auction. The conversion is the guard described in
	// queries/listings.sql: it compiles only while the preview selects exactly
	// the columns of the public view.
	listing := store.GetPublicListingRow(row)
	p, err := r.page(ctx, q, listing)
	if err != nil {
		return SellerListingPreview{}, err
	}
	schedule, err := market.CurrentFeeSchedule(ctx, q, r.market.Market.Currency)
	if err != nil {
		return SellerListingPreview{}, fmt.Errorf("lotview: reading the fee schedule in force: %w", err)
	}
	terms, err := lotTerms(schedule)
	if err != nil {
		return SellerListingPreview{}, err
	}
	buyerTerms, err := market.CurrentTerms(ctx, q, market.KindBuyerTerms)
	if err != nil {
		return SellerListingPreview{}, fmt.Errorf("lotview: reading the buyer terms in force: %w", err)
	}
	return SellerListingPreview{
		ListingID:            listingID,
		Title:                p.title,
		IsDemo:               listing.IsDemo,
		Vehicle:              p.vehicle,
		History:              p.history,
		Seller:               p.seller,
		Media:                p.media,
		Condition:            p.condition,
		VerificationLabels:   p.labels,
		Viewing:              p.viewing,
		Terms:                terms,
		BuyerTerms:           TermsRef(buyerTerms),
		ImagesAwaitingReview: int(awaiting),
	}, nil
}

// detail builds the page of a published lot from the public views.
func (r *Reader) detail(ctx context.Context, q pg.DBTX, head lot) (LotDetail, error) {
	queries := store.New(q)
	listing, err := queries.GetPublicListing(ctx, head.ListingID)
	if err != nil {
		// Publication freezes the listing first, so a published auction without
		// a row in public_listings is a fault in the data, not a missing lot.
		return LotDetail{}, fmt.Errorf("lotview: reading the listing of lot %d: %w", head.LotNumber, err)
	}
	p, err := r.page(ctx, q, listing)
	if err != nil {
		return LotDetail{}, err
	}
	state, err := r.State(ctx, q, head.AuctionID)
	if err != nil {
		return LotDetail{}, err
	}
	if head.FeeScheduleID == nil || head.TermsVersionID == nil {
		return LotDetail{}, fmt.Errorf("lotview: lot %d was published without a fee schedule or buyer terms", head.LotNumber)
	}
	schedule, err := market.FeeScheduleByID(ctx, q, *head.FeeScheduleID)
	if err != nil {
		return LotDetail{}, fmt.Errorf("lotview: reading the fee schedule of lot %d: %w", head.LotNumber, err)
	}
	terms, err := lotTerms(schedule)
	if err != nil {
		return LotDetail{}, err
	}
	buyerTerms, err := market.TermsByID(ctx, q, *head.TermsVersionID)
	if err != nil {
		return LotDetail{}, fmt.Errorf("lotview: reading the buyer terms of lot %d: %w", head.LotNumber, err)
	}
	questions, err := queries.CountPublishedQuestions(ctx, head.AuctionID)
	if err != nil {
		return LotDetail{}, fmt.Errorf("lotview: counting the questions of lot %d: %w", head.LotNumber, err)
	}
	slug := publicSlug(int(head.LotNumber), head.Slug)
	return LotDetail{
		AuctionID:          head.AuctionID,
		LotNumber:          int(head.LotNumber),
		Slug:               slug,
		Title:              p.title,
		IsDemo:             head.IsDemo,
		Vehicle:            p.vehicle,
		History:            p.history,
		Seller:             p.seller,
		Media:              p.media,
		Condition:          p.condition,
		VerificationLabels: p.labels,
		Viewing:            p.viewing,
		State:              state,
		Terms:              terms,
		BuyerTerms:         TermsRef(buyerTerms),
		QuestionsCount:     int(questions),
		CanonicalPath:      CanonicalPath(int(head.LotNumber), slug),
	}, nil
}

// page builds the vehicle's part of a lot page from the public columns of a
// listing and the evidence attached to it.
func (r *Reader) page(ctx context.Context, q pg.DBTX, l store.GetPublicListingRow) (page, error) {
	p, missing := facts(l)
	if len(missing) > 0 {
		return page{}, &IncompleteError{ListingID: l.ListingID, Missing: missing}
	}
	images, err := r.publishedImages(ctx, q, l.ListingID)
	if err != nil {
		return page{}, err
	}
	p.media = GroupMedia(images)
	if p.condition, err = r.condition(ctx, q, l.ListingID, images); err != nil {
		return page{}, err
	}
	if p.labels, err = r.verificationLabels(ctx, q, l.ListingID); err != nil {
		return page{}, err
	}
	return p, nil
}

// facts copies the public columns of a listing into the contract's shapes. missing
// names every required fact the listing does not have. An optional fact that is
// absent stays null: the page says "Unknown", and nothing here fills a gap with a
// default, least of all the declarations about accidents and liens.
func facts(l store.GetPublicListingRow) (p page, missing []string) {
	required := func(name string, value *string) string {
		v := text(value)
		if v == nil {
			missing = append(missing, name)
			return ""
		}
		return *v
	}
	requiredNumber := func(name string, value *int32) int {
		if value == nil {
			missing = append(missing, name)
			return 0
		}
		return int(*value)
	}

	p.vehicle = VehicleSpecs{
		Make:                required("vehicle.make", l.Make),
		Model:               required("vehicle.model", l.Model),
		Trim:                text(l.Trim),
		Year:                requiredNumber("vehicle.year", l.ModelYear),
		BodyType:            required("vehicle.body_type", l.BodyType),
		FuelType:            required("vehicle.fuel_type", l.FuelType),
		Transmission:        required("vehicle.transmission", l.Transmission),
		Drivetrain:          text(l.Drivetrain),
		EngineCC:            number(l.EngineCc),
		ExteriorColor:       required("vehicle.exterior_color", l.ExteriorColor),
		InteriorColor:       text(l.InteriorColor),
		Seats:               number(l.Seats),
		Assembly:            text(l.Assembly),
		MileageKM:           requiredNumber("vehicle.mileage_km", l.MileageKm),
		RegistrationRegion:  text(l.RegistrationRegion),
		RegistrationYear:    number(l.RegistrationYear),
		RegistrationStatus:  required("vehicle.registration_status", l.RegistrationStatus),
		ChassisNumberMasked: maskedChassis(l.VINLast6),
		PickupCity:          required("vehicle.pickup_city", l.PickupCity),
	}
	p.history = VehicleHistory{
		AuthorityToSell:       required("history.authority_to_sell", l.AuthorityToSell),
		OwnersCount:           number(l.OwnersCount),
		OwnershipNotes:        text(l.OwnershipNotes),
		AccidentHistory:       required("history.accident_history", l.AccidentHistory),
		LienStatus:            required("history.lien_status", l.LienStatus),
		ServiceHistorySummary: text(l.ServiceHistorySummary),
	}
	p.seller = LotSeller{
		SellerType:         required("seller.seller_type", l.SellerType),
		Statement:          text(l.SellerDescription),
		KnownFaultsSummary: text(l.KnownFaultsSummary),
	}
	p.viewing = LotViewing{Available: l.ViewingAvailable, Notes: text(l.ViewingNotes)}
	p.title = titleOf(l.ModelYear, l.Make, l.Model, l.Trim)
	return p, missing
}

// maskedChassis is the published form of a chassis number: a fixed mask and the
// stored display suffix. The suffix is cut to six characters here as well, so that
// a row holding more than its column is meant to hold still publishes no more.
func maskedChassis(last6 *string) *string {
	suffix := text(last6)
	if suffix == nil {
		return nil
	}
	clean := chassisDisallowed.ReplaceAllString(strings.ToUpper(*suffix), "")
	if len(clean) > chassisSuffix {
		clean = clean[len(clean)-chassisSuffix:]
	}
	if clean == "" {
		return nil
	}
	masked := chassisMask + clean
	return &masked
}

// lotTerms wraps the fee schedule an auction is bound to.
func lotTerms(schedule fees.Schedule) (LotTerms, error) {
	summary, err := FeeSummary(schedule)
	if err != nil {
		return LotTerms{}, fmt.Errorf("lotview: describing the fee schedule: %w", err)
	}
	return LotTerms{FeeSchedule: summary}, nil
}
