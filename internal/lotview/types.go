package lotview

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/money"
)

// The types in this file are the public schemas of the API contract, one Go type
// per schema of the same name in api/src (catalogue.yaml, meta.yaml, seller.yaml).
// The contract closes every one of them (additionalProperties: false) and has no
// optional property, so: every field is always encoded, what may be absent is a
// pointer that encodes as null, and a list is never nil. A field added here without
// the contract fails the conformance tests; do not add one for a caller's
// convenience.

// PublicAuctionStatus is the stored status of a published auction. A draft is not
// public, so it has no value here.
type PublicAuctionStatus string

const (
	StatusScheduled PublicAuctionStatus = "scheduled"
	StatusLive      PublicAuctionStatus = "live"
	StatusClosed    PublicAuctionStatus = "closed"
	StatusCancelled PublicAuctionStatus = "cancelled"
)

// AuctionPhase is what the public sees of an auction's progress.
type AuctionPhase string

const (
	PhaseUpcoming   AuctionPhase = "upcoming"
	PhaseLive       AuctionPhase = "live"
	PhaseConfirming AuctionPhase = "confirming"
	PhaseClosed     AuctionPhase = "closed"
	PhaseCancelled  AuctionPhase = "cancelled"
)

// ReserveStatus says whether the confidential reserve has been reached. It is the
// only thing about a reserve that is ever published.
type ReserveStatus string

const (
	ReserveNone   ReserveStatus = "no_reserve"
	ReserveNotMet ReserveStatus = "reserve_not_met"
	ReserveMet    ReserveStatus = "reserve_met"
)

// AuctionResult is the recorded outcome of an auction.
type AuctionResult string

const (
	ResultSold                AuctionResult = "sold"
	ResultUnsoldNoBids        AuctionResult = "unsold_no_bids"
	ResultUnsoldReserveNotMet AuctionResult = "unsold_reserve_not_met"
	ResultCancelled           AuctionResult = "cancelled"
)

// PublicBid is an accepted bid as the public sees it: the bidder is an alias.
type PublicBid struct {
	Seq        int          `json:"seq"`
	Alias      string       `json:"alias"`
	Amount     money.Amount `json:"amount"`
	AcceptedAt time.Time    `json:"accepted_at"`
	Extended   bool         `json:"extended"`
}

// AuctionState is the public state of an auction at one version.
type AuctionState struct {
	AuctionID              uuid.UUID           `json:"auction_id"`
	LotNumber              int                 `json:"lot_number"`
	Version                int64               `json:"version"`
	Status                 PublicAuctionStatus `json:"status"`
	Phase                  AuctionPhase        `json:"phase"`
	Currency               string              `json:"currency"`
	OpeningBid             money.Amount        `json:"opening_bid"`
	CurrentBid             *money.Amount       `json:"current_bid"`
	BidCount               int                 `json:"bid_count"`
	MinNextBid             money.Amount        `json:"min_next_bid"`
	Increment              money.Amount        `json:"increment"`
	BidUnit                money.Amount        `json:"bid_unit"`
	ReserveStatus          ReserveStatus       `json:"reserve_status"`
	StartsAt               time.Time           `json:"starts_at"`
	EndsAt                 time.Time           `json:"ends_at"`
	ScheduledEndsAt        time.Time           `json:"scheduled_ends_at"`
	Extended               bool                `json:"extended"`
	ExtensionCount         int                 `json:"extension_count"`
	ExtensionWindowSeconds int                 `json:"extension_window_seconds"`
	ExtensionSeconds       int                 `json:"extension_seconds"`
	LeaderAlias            *string             `json:"leader_alias"`
	LastBid                *PublicBid          `json:"last_bid"`
	Result                 *AuctionResult      `json:"result"`
	FinalAmount            *money.Amount       `json:"final_amount"`
	ClosedAt               *time.Time          `json:"closed_at"`
	ServerTime             time.Time           `json:"server_time"`
}

// DisplayPriceKind says what the one price on a card is.
type DisplayPriceKind string

const (
	// PriceCurrentBid is the highest bid of an auction that has no result yet.
	PriceCurrentBid DisplayPriceKind = "current_bid"
	// PriceOpeningBid is the opening bid of an auction without bids or result.
	PriceOpeningBid DisplayPriceKind = "opening_bid"
	// PriceSoldFor is the sale price of a sold lot.
	PriceSoldFor DisplayPriceKind = "sold_for"
	// PriceFinalOffer is the highest bid of a lot that did not sell. It is not a
	// sale price and must not be presented as one.
	PriceFinalOffer DisplayPriceKind = "final_offer"
	// PriceNoBids goes with a null amount: the lot ended without a bid.
	PriceNoBids DisplayPriceKind = "no_bids"
)

// DisplayPrice is the one price a card shows, and what it is.
type DisplayPrice struct {
	Kind   DisplayPriceKind `json:"kind"`
	Amount *money.Amount    `json:"amount"`
}

// LotRef is the minimum needed to name a lot and link to its page.
type LotRef struct {
	AuctionID uuid.UUID `json:"auction_id"`
	LotNumber int       `json:"lot_number"`
	Slug      string    `json:"slug"`
	Title     string    `json:"title"`
}

// LotCard is a lot as it appears in the catalogue, on the home page and in lists.
type LotCard struct {
	AuctionID     uuid.UUID      `json:"auction_id"`
	LotNumber     int            `json:"lot_number"`
	Slug          string         `json:"slug"`
	Title         string         `json:"title"`
	Year          int            `json:"year"`
	Make          string         `json:"make"`
	Model         string         `json:"model"`
	Trim          *string        `json:"trim"`
	City          string         `json:"city"`
	MileageKM     int            `json:"mileage_km"`
	Transmission  string         `json:"transmission"`
	FuelType      string         `json:"fuel_type"`
	BodyType      string         `json:"body_type"`
	Cover         *MediaImage    `json:"cover"`
	Phase         AuctionPhase   `json:"phase"`
	DisplayPrice  DisplayPrice   `json:"display_price"`
	BidCount      int            `json:"bid_count"`
	ReserveStatus ReserveStatus  `json:"reserve_status"`
	StartsAt      time.Time      `json:"starts_at"`
	EndsAt        time.Time      `json:"ends_at"`
	Extended      bool           `json:"extended"`
	Result        *AuctionResult `json:"result"`
	ClosedAt      *time.Time     `json:"closed_at"`
	// Watching is null for a visitor, and says whether the signed-in caller
	// watches the lot otherwise.
	Watching *bool `json:"watching"`
	IsDemo   bool  `json:"is_demo"`
}

// VehicleSpecs is the published specification. A fact nobody established is null.
type VehicleSpecs struct {
	Make               string  `json:"make"`
	Model              string  `json:"model"`
	Trim               *string `json:"trim"`
	Year               int     `json:"year"`
	BodyType           string  `json:"body_type"`
	FuelType           string  `json:"fuel_type"`
	Transmission       string  `json:"transmission"`
	Drivetrain         *string `json:"drivetrain"`
	EngineCC           *int    `json:"engine_cc"`
	ExteriorColor      string  `json:"exterior_color"`
	InteriorColor      *string `json:"interior_color"`
	Seats              *int    `json:"seats"`
	Assembly           *string `json:"assembly"`
	MileageKM          int     `json:"mileage_km"`
	RegistrationRegion *string `json:"registration_region"`
	RegistrationYear   *int    `json:"registration_year"`
	RegistrationStatus string  `json:"registration_status"`
	// ChassisNumberMasked is a fixed mask and at most the last six characters.
	ChassisNumberMasked *string `json:"chassis_number_masked"`
	PickupCity          string  `json:"pickup_city"`
}

// VehicleHistory is ownership and history as the seller stated them.
type VehicleHistory struct {
	AuthorityToSell       string  `json:"authority_to_sell"`
	OwnersCount           *int    `json:"owners_count"`
	OwnershipNotes        *string `json:"ownership_notes"`
	AccidentHistory       string  `json:"accident_history"`
	LienStatus            string  `json:"lien_status"`
	ServiceHistorySummary *string `json:"service_history_summary"`
}

// LotSeller is what the seller says about the vehicle. Who the seller is, is never
// published.
type LotSeller struct {
	SellerType         string  `json:"seller_type"`
	Statement          *string `json:"statement"`
	KnownFaultsSummary *string `json:"known_faults_summary"`
}

// MediaCredit is the attribution an image's licence requires.
type MediaCredit struct {
	Author    string  `json:"author"`
	License   string  `json:"license"`
	SourceURL *string `json:"source_url"`
}

// MediaSource is one rendition of an image.
type MediaSource struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// MediaImage is a published image: reviewed renditions only.
type MediaImage struct {
	ID               uuid.UUID    `json:"id"`
	Alt              string       `json:"alt"`
	Caption          *string      `json:"caption"`
	Category         string       `json:"category"`
	Slot             *string      `json:"slot"`
	Width            int          `json:"width"`
	Height           int          `json:"height"`
	PlaceholderColor *string      `json:"placeholder_color"`
	IsIllustrative   bool         `json:"is_illustrative"`
	Credit           *MediaCredit `json:"credit"`
	// Sources are renditions in one format, ascending by width; never empty.
	Sources []MediaSource `json:"sources"`
}

// MediaGroup is the images of one category of the gallery.
type MediaGroup struct {
	Category string       `json:"category"`
	Label    string       `json:"label"`
	Images   []MediaImage `json:"images"`
}

// LotMedia is the gallery of a lot.
type LotMedia struct {
	Cover  *MediaImage  `json:"cover"`
	Groups []MediaGroup `json:"groups"`
	Total  int          `json:"total"`
}

// EvidenceStatus says whether a finding comes with a published photograph.
type EvidenceStatus string

const (
	EvidencePhotographed EvidenceStatus = "photographed"
	// EvidenceNotProvided is shown as "No photograph provided".
	EvidenceNotProvided EvidenceStatus = "not_provided"
)

// FindingMarker is a point on the context image, as fractions of its width and
// height from the top left corner.
type FindingMarker struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// ConditionFinding is one numbered entry of the Condition index.
type ConditionFinding struct {
	Seq            int            `json:"seq"`
	Area           string         `json:"area"`
	Finding        string         `json:"finding"`
	Severity       string         `json:"severity"`
	Description    *string        `json:"description"`
	Source         string         `json:"source"`
	EvidenceStatus EvidenceStatus `json:"evidence_status"`
	Closeup        *MediaImage    `json:"closeup"`
	Context        *MediaImage    `json:"context"`
	Marker         *FindingMarker `json:"marker"`
}

// ChecklistItem is one line of an inspection checklist.
type ChecklistItem struct {
	Section string  `json:"section"`
	Item    string  `json:"item"`
	Result  string  `json:"result"`
	Note    *string `json:"note"`
}

// Inspection is an inspection report as published. It names the organisation, never
// the person.
type Inspection struct {
	Source       string          `json:"source"`
	InspectorOrg *string         `json:"inspector_org"`
	InspectedOn  Date            `json:"inspected_on"`
	Summary      *string         `json:"summary"`
	OverallGrade *string         `json:"overall_grade"`
	Checklist    []ChecklistItem `json:"checklist"`
}

// Disclosure is something in the vehicle's past that a buyer should know about.
type Disclosure struct {
	Kind        string `json:"kind"`
	OccurredOn  *Date  `json:"occurred_on"`
	Description string `json:"description"`
	Source      string `json:"source"`
}

// ServiceRecord is one entry of the service history.
type ServiceRecord struct {
	ServicedOn *Date   `json:"serviced_on"`
	OdometerKM *int    `json:"odometer_km"`
	Provider   *string `json:"provider"`
	Summary    string  `json:"summary"`
	Source     string  `json:"source"`
}

// LotCondition is the Condition index and the records around it.
type LotCondition struct {
	Findings       []ConditionFinding `json:"findings"`
	Inspection     *Inspection        `json:"inspection"`
	Disclosures    []Disclosure       `json:"disclosures"`
	ServiceRecords []ServiceRecord    `json:"service_records"`
}

// VerificationLabel is a check staff completed for a lot, with its published
// definition. A label means only what Covers says.
type VerificationLabel struct {
	Code         string    `json:"code"`
	Label        string    `json:"label"`
	Covers       string    `json:"covers"`
	DoesNotCover string    `json:"does_not_cover"`
	VerifiedAt   time.Time `json:"verified_at"`
}

// LotViewing says whether the seller offers viewings. It never carries an address.
type LotViewing struct {
	Available bool    `json:"available"`
	Notes     *string `json:"notes"`
}

// FeeTaxRule is one tax of a fee schedule, in numbers and in words.
type FeeTaxRule struct {
	Code        string `json:"code"`
	Label       string `json:"label"`
	Base        string `json:"base"`
	RateBps     int    `json:"rate_bps"`
	Description string `json:"description"`
}

// FeeRounding says how a fee schedule rounds every computed charge.
type FeeRounding struct {
	Mode string       `json:"mode"`
	Unit money.Amount `json:"unit"`
}

// FeeDeposit is the refundable deposit of a fee schedule. Amount and RulesMarkdown
// are null when deposits are disabled.
type FeeDeposit struct {
	Enabled       bool          `json:"enabled"`
	Amount        *money.Amount `json:"amount"`
	RulesMarkdown *string       `json:"rules_markdown"`
}

// FeeScheduleSummary is the buyer-facing terms of a fee schedule.
type FeeScheduleSummary struct {
	Code                string       `json:"code"`
	Version             int          `json:"version"`
	Label               string       `json:"label"`
	IsSample            bool         `json:"is_sample"`
	Currency            string       `json:"currency"`
	BuyerFeeRateBps     int          `json:"buyer_fee_rate_bps"`
	BuyerFeeDescription string       `json:"buyer_fee_description"`
	Taxes               []FeeTaxRule `json:"taxes"`
	Rounding            FeeRounding  `json:"rounding"`
	PaymentWindowHours  int          `json:"payment_window_hours"`
	ExcludedCosts       []string     `json:"excluded_costs"`
	Deposit             FeeDeposit   `json:"deposit"`
}

// LotTerms is the commercial terms frozen when the auction was published.
type LotTerms struct {
	FeeSchedule FeeScheduleSummary `json:"fee_schedule"`
}

// TermsDocumentRef identifies one version of a legal document.
type TermsDocumentRef struct {
	Kind             string `json:"kind"`
	Version          string `json:"version"`
	Title            string `json:"title"`
	NeedsLegalReview bool   `json:"needs_legal_review"`
}

// LotDetail is everything the vehicle page shows.
type LotDetail struct {
	AuctionID          uuid.UUID           `json:"auction_id"`
	LotNumber          int                 `json:"lot_number"`
	Slug               string              `json:"slug"`
	Title              string              `json:"title"`
	IsDemo             bool                `json:"is_demo"`
	Vehicle            VehicleSpecs        `json:"vehicle"`
	History            VehicleHistory      `json:"history"`
	Seller             LotSeller           `json:"seller"`
	Media              LotMedia            `json:"media"`
	Condition          LotCondition        `json:"condition"`
	VerificationLabels []VerificationLabel `json:"verification_labels"`
	Viewing            LotViewing          `json:"viewing"`
	State              AuctionState        `json:"state"`
	Terms              LotTerms            `json:"terms"`
	BuyerTerms         TermsDocumentRef    `json:"buyer_terms"`
	QuestionsCount     int                 `json:"questions_count"`
	CanonicalPath      string              `json:"canonical_path"`
}

// SellerListingPreview is LotDetail for the seller of a listing, before or after
// publication. The five properties only a published auction can supply (AuctionID,
// LotNumber, Slug, State and CanonicalPath) are null together until then.
type SellerListingPreview struct {
	ListingID          uuid.UUID           `json:"listing_id"`
	AuctionID          *uuid.UUID          `json:"auction_id"`
	LotNumber          *int                `json:"lot_number"`
	Slug               *string             `json:"slug"`
	Title              string              `json:"title"`
	IsDemo             bool                `json:"is_demo"`
	Vehicle            VehicleSpecs        `json:"vehicle"`
	History            VehicleHistory      `json:"history"`
	Seller             LotSeller           `json:"seller"`
	Media              LotMedia            `json:"media"`
	Condition          LotCondition        `json:"condition"`
	VerificationLabels []VerificationLabel `json:"verification_labels"`
	Viewing            LotViewing          `json:"viewing"`
	State              *AuctionState       `json:"state"`
	Terms              LotTerms            `json:"terms"`
	BuyerTerms         TermsDocumentRef    `json:"buyer_terms"`
	QuestionsCount     int                 `json:"questions_count"`
	CanonicalPath      *string             `json:"canonical_path"`
	// ImagesAwaitingReview counts the listing's processed images that staff have
	// not published. They are not in Media: nothing unpublished ever is.
	ImagesAwaitingReview int `json:"images_awaiting_review"`
}

// Published reports whether the listing's auction is published, which is when the
// preview carries a lot number, a slug and a state.
func (p SellerListingPreview) Published() bool { return p.State != nil }

// Detail returns the preview as the public lot it equals once the auction is
// published. ok is false before that.
func (p SellerListingPreview) Detail() (detail LotDetail, ok bool) {
	if p.AuctionID == nil || p.LotNumber == nil || p.Slug == nil || p.State == nil || p.CanonicalPath == nil {
		return LotDetail{}, false
	}
	return LotDetail{
		AuctionID:          *p.AuctionID,
		LotNumber:          *p.LotNumber,
		Slug:               *p.Slug,
		Title:              p.Title,
		IsDemo:             p.IsDemo,
		Vehicle:            p.Vehicle,
		History:            p.History,
		Seller:             p.Seller,
		Media:              p.Media,
		Condition:          p.Condition,
		VerificationLabels: p.VerificationLabels,
		Viewing:            p.Viewing,
		State:              *p.State,
		Terms:              p.Terms,
		BuyerTerms:         p.BuyerTerms,
		QuestionsCount:     p.QuestionsCount,
		CanonicalPath:      *p.CanonicalPath,
	}, true
}

// Date is a calendar day without a time or a zone: the contract's `format: date`.
// It encodes as "2006-01-02".
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// DateOf returns the calendar day of t in t's own location.
func DateOf(t time.Time) Date {
	year, month, day := t.Date()
	return Date{Year: year, Month: month, Day: day}
}

// String returns the date as "2006-01-02".
func (d Date) String() string {
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, int(d.Month), d.Day)
}

// MarshalJSON encodes the date as a JSON string.
func (d Date) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.String())
}

// UnmarshalJSON decodes what MarshalJSON produced.
func (d *Date) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return fmt.Errorf("lotview: a date is a string: %w", err)
	}
	t, err := time.Parse(time.DateOnly, text)
	if err != nil {
		return fmt.Errorf("lotview: %q is not a date (YYYY-MM-DD)", text)
	}
	*d = DateOf(t)
	return nil
}
