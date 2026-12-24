package vehicles

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/vehicles/store"
)

// Listing statuses, as stored in listings.status.
const (
	statusDraft            = "draft"
	statusSubmitted        = "submitted"
	statusChangesRequested = "changes_requested"
	statusApproved         = "approved"
	statusInAuction        = "in_auction"
	statusCompleted        = "completed"
	statusWithdrawn        = "withdrawn"
	statusRejected         = "rejected"
	statusCancelled        = "cancelled"
)

var listingStatuses = []string{
	statusDraft, statusSubmitted, statusChangesRequested, statusApproved, statusInAuction,
	statusCompleted, statusWithdrawn, statusRejected, statusCancelled,
}

// Sources of evidence: who made the statement.
const (
	sourceSellerStatement       = "seller_statement"
	sourceIndependentInspection = "independent_inspection"
	sourceDocumentSeen          = "document_seen"
	inspectionIndependent       = "independent"
)

// editable reports whether the seller may change the listing's details.
func editable(status string) bool {
	return status == statusDraft || status == statusChangesRequested
}

// related is what hangs off one listing: its uploads, its evidence, its review
// history, and the auction and settlement it led to.
type related struct {
	// assets holds every upload, removed ones included, in gallery order.
	assets      []store.ListListingAssetsRow
	findings    []store.ConditionFinding
	records     []store.ServiceRecord
	disclosures []store.Disclosure
	reviews     []store.ListReviewsRow
	auction     *store.ListAuctionsOfListingsRow
	settlement  *store.ListSettlementsOfListingsRow
}

func (r *related) hasDisclosure(kind string) bool {
	return slices.ContainsFunc(r.disclosures, func(d store.Disclosure) bool { return d.Kind == kind })
}

// fromSeller is the part of the evidence the seller wrote and can correct. What an
// inspection found is not theirs to change.
func (r *related) fromSeller() *related {
	own := *r
	own.findings = slices.DeleteFunc(slices.Clone(r.findings), func(f store.ConditionFinding) bool { return f.Source != sourceSellerStatement })
	own.records = slices.DeleteFunc(slices.Clone(r.records), func(s store.ServiceRecord) bool { return s.Source != sourceSellerStatement })
	own.disclosures = slices.DeleteFunc(slices.Clone(r.disclosures), func(d store.Disclosure) bool { return d.Source != sourceSellerStatement })
	return &own
}

func (r *related) assetsByID() map[uuid.UUID]store.MediaAsset {
	byID := make(map[uuid.UUID]store.MediaAsset, len(r.assets))
	for _, row := range r.assets {
		byID[row.MediaAsset.ID] = row.MediaAsset
	}
	return byID
}

// publishedAuction returns the listing's auction once it is public.
func (r *related) publishedAuction() *store.ListAuctionsOfListingsRow {
	if r.auction != nil && r.auction.Published {
		return r.auction
	}
	return nil
}

// saleStands reports whether the listing's lot sold and the sale was neither
// cancelled nor refunded. Such a vehicle has a new owner and cannot be relisted by
// the old one.
func (r *related) saleStands() bool {
	if r.auction == nil || r.auction.Result == nil || *r.auction.Result != "sold" {
		return false
	}
	return r.settlement == nil || (r.settlement.Status != "cancelled" && r.settlement.Status != "refunded")
}

// relistable reports whether a new draft may be started from the listing.
func relistable(status string, rel *related) bool {
	switch status {
	case statusWithdrawn, statusRejected, statusCancelled:
		return true
	case statusCompleted:
		return !rel.saleStands()
	}
	return false
}

// loadRelated reads what hangs off the given listings in a fixed number of
// queries, whatever the number of listings.
func (m *Module) loadRelated(ctx context.Context, q pg.DBTX, ids []uuid.UUID) (map[uuid.UUID]*related, error) {
	all := make(map[uuid.UUID]*related, len(ids))
	for _, id := range ids {
		all[id] = &related{}
	}
	if len(ids) == 0 {
		return all, nil
	}
	queries := store.New(q)

	assets, err := queries.ListListingAssets(ctx, store.ListListingAssetsParams{ListingIds: ids, SlotOrder: m.slotOrder})
	if err != nil {
		return nil, fmt.Errorf("vehicles: reading listing media: %w", err)
	}
	for _, row := range assets {
		if row.MediaAsset.ListingID != nil {
			if rel := all[*row.MediaAsset.ListingID]; rel != nil {
				rel.assets = append(rel.assets, row)
			}
		}
	}
	findings, err := queries.ListFindings(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("vehicles: reading findings: %w", err)
	}
	for _, row := range findings {
		all[row.ListingID].findings = append(all[row.ListingID].findings, row)
	}
	records, err := queries.ListServiceRecords(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("vehicles: reading service records: %w", err)
	}
	for _, row := range records {
		all[row.ListingID].records = append(all[row.ListingID].records, row)
	}
	disclosures, err := queries.ListDisclosures(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("vehicles: reading disclosures: %w", err)
	}
	for _, row := range disclosures {
		all[row.ListingID].disclosures = append(all[row.ListingID].disclosures, row)
	}
	reviews, err := queries.ListReviews(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("vehicles: reading reviews: %w", err)
	}
	for _, row := range reviews {
		all[row.ListingID].reviews = append(all[row.ListingID].reviews, row)
	}
	auctions, err := queries.ListAuctionsOfListings(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("vehicles: reading auctions: %w", err)
	}
	for _, row := range auctions {
		all[row.ListingID].auction = &row
	}
	settlements, err := queries.ListSettlementsOfListings(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("vehicles: reading settlements: %w", err)
	}
	for _, row := range settlements {
		all[row.ListingID].settlement = &row
	}
	return all, nil
}

// The sections of a listing, as returned. The seller's view and the staff view
// share them.

type listingAuthority struct {
	AuthorityToSell *string `json:"authority_to_sell"`
	OwnersCount     *int32  `json:"owners_count"`
	OwnershipNotes  *string `json:"ownership_notes"`
}

type listingIdentification struct {
	ChassisNumberMasked      *string `json:"chassis_number_masked"`
	RegistrationNumberMasked *string `json:"registration_number_masked"`
	RegistrationRegion       *string `json:"registration_region"`
	RegistrationYear         *int32  `json:"registration_year"`
	RegistrationStatus       *string `json:"registration_status"`
}

type listingSpecification struct {
	Make          *string `json:"make"`
	Model         *string `json:"model"`
	Trim          *string `json:"trim"`
	Year          *int32  `json:"year"`
	BodyType      *string `json:"body_type"`
	FuelType      *string `json:"fuel_type"`
	Transmission  *string `json:"transmission"`
	Drivetrain    *string `json:"drivetrain"`
	EngineCC      *int32  `json:"engine_cc"`
	ExteriorColor *string `json:"exterior_color"`
	InteriorColor *string `json:"interior_color"`
	Seats         *int32  `json:"seats"`
	Assembly      *string `json:"assembly"`
	MileageKM     *int32  `json:"mileage_km"`
}

type listingHistory struct {
	AccidentHistory       *string `json:"accident_history"`
	LienStatus            *string `json:"lien_status"`
	ServiceHistorySummary *string `json:"service_history_summary"`
	SellerDescription     *string `json:"seller_description"`
	KnownFaultsSummary    *string `json:"known_faults_summary"`
}

type listingCollection struct {
	PickupCity *string `json:"pickup_city"`
	// PickupAddress is private: the seller, and staff who review listings.
	PickupAddress    *string `json:"pickup_address"`
	ViewingAvailable bool    `json:"viewing_available"`
	ViewingNotes     *string `json:"viewing_notes"`
}

type listingReserve struct {
	ReserveChoice *string `json:"reserve_choice"`
	// Reserve is confidential: the seller, and staff who manage auctions.
	Reserve              *money.Amount `json:"reserve"`
	ProposedOpeningBid   *money.Amount `json:"proposed_opening_bid"`
	ProposedStartAt      *time.Time    `json:"proposed_start_at"`
	ProposedDurationDays *int32        `json:"proposed_duration_days"`
	EstimateSalePrice    *money.Amount `json:"estimate_sale_price"`
}

type listingTerms struct {
	Current         lotview.TermsDocumentRef `json:"current"`
	AcceptedVersion *string                  `json:"accepted_version"`
	AcceptedAt      *time.Time               `json:"accepted_at"`
}

type findingMarker struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type sellerFinding struct {
	ID             uuid.UUID      `json:"id"`
	Seq            int32          `json:"seq"`
	Area           string         `json:"area"`
	Finding        string         `json:"finding"`
	Severity       string         `json:"severity"`
	Description    *string        `json:"description"`
	Source         string         `json:"source"`
	CloseupAssetID *uuid.UUID     `json:"closeup_asset_id"`
	ContextAssetID *uuid.UUID     `json:"context_asset_id"`
	Marker         *findingMarker `json:"marker"`
	Editable       bool           `json:"editable"`
}

type sellerServiceRecord struct {
	ID              uuid.UUID     `json:"id"`
	ServicedOn      *lotview.Date `json:"serviced_on"`
	OdometerKM      *int32        `json:"odometer_km"`
	Provider        *string       `json:"provider"`
	Summary         string        `json:"summary"`
	Source          string        `json:"source"`
	EvidenceAssetID *uuid.UUID    `json:"evidence_asset_id"`
	Editable        bool          `json:"editable"`
}

type sellerDisclosure struct {
	ID          uuid.UUID     `json:"id"`
	Kind        string        `json:"kind"`
	OccurredOn  *lotview.Date `json:"occurred_on"`
	Description string        `json:"description"`
	Source      string        `json:"source"`
	Editable    bool          `json:"editable"`
}

type reviewItem struct {
	Section string `json:"section"`
	Message string `json:"message"`
}

// listingReview is one review round as the seller sees it: the reviewer is not
// named.
type listingReview struct {
	Revision  int32        `json:"revision"`
	Decision  string       `json:"decision"`
	Reason    string       `json:"reason"`
	Items     []reviewItem `json:"items"`
	DecidedAt time.Time    `json:"decided_at"`
}

type sellerAuctionSummary struct {
	Lot                 lotview.LotCard `json:"lot"`
	PendingQuestions    int64           `json:"pending_questions"`
	OpenViewingRequests int64           `json:"open_viewing_requests"`
}

type listingActions struct {
	Edit     bool `json:"edit"`
	Delete   bool `json:"delete"`
	Submit   bool `json:"submit"`
	Resubmit bool `json:"resubmit"`
	Withdraw bool `json:"withdraw"`
	Relist   bool `json:"relist"`
}

// sellerListing is the contract's SellerListing.
type sellerListing struct {
	ID                    uuid.UUID             `json:"id"`
	Status                string                `json:"status"`
	Revision              int32                 `json:"revision"`
	Version               int32                 `json:"version"`
	DraftStep             *string               `json:"draft_step"`
	Title                 *string               `json:"title"`
	IsDemo                bool                  `json:"is_demo"`
	Authority             listingAuthority      `json:"authority"`
	Identification        listingIdentification `json:"identification"`
	Specification         listingSpecification  `json:"specification"`
	History               listingHistory        `json:"history"`
	Collection            listingCollection     `json:"collection"`
	Reserve               listingReserve        `json:"reserve"`
	Terms                 listingTerms          `json:"terms"`
	Findings              []sellerFinding       `json:"findings"`
	ServiceRecords        []sellerServiceRecord `json:"service_records"`
	Disclosures           []sellerDisclosure    `json:"disclosures"`
	Completeness          completeness          `json:"completeness"`
	Reviews               []listingReview       `json:"reviews"`
	Auction               *sellerAuctionSummary `json:"auction"`
	SettlementID          *uuid.UUID            `json:"settlement_id"`
	RelistedFromListingID *uuid.UUID            `json:"relisted_from_listing_id"`
	Actions               listingActions        `json:"actions"`
	ClosedReason          *string               `json:"closed_reason"`
	CreatedAt             time.Time             `json:"created_at"`
	UpdatedAt             time.Time             `json:"updated_at"`
	SubmittedAt           *time.Time            `json:"submitted_at"`
	ApprovedAt            *time.Time            `json:"approved_at"`
	FrozenAt              *time.Time            `json:"frozen_at"`
}

// sellerListingSummary is the contract's SellerListingSummary.
type sellerListingSummary struct {
	ID                 uuid.UUID             `json:"id"`
	Status             string                `json:"status"`
	Revision           int32                 `json:"revision"`
	Title              *string               `json:"title"`
	Cover              *lotview.MediaImage   `json:"cover"`
	Complete           bool                  `json:"complete"`
	OpenChangeRequests int                   `json:"open_change_requests"`
	Auction            *sellerAuctionSummary `json:"auction"`
	SettlementID       *uuid.UUID            `json:"settlement_id"`
	CreatedAt          time.Time             `json:"created_at"`
	UpdatedAt          time.Time             `json:"updated_at"`
}

func (m *Module) currency() string { return m.deps.Market.Market.Currency }

func authorityOf(l store.Listing) listingAuthority {
	return listingAuthority{AuthorityToSell: l.AuthorityToSell, OwnersCount: l.OwnersCount, OwnershipNotes: l.OwnershipNotes}
}

func specificationOf(l store.Listing) listingSpecification {
	return listingSpecification{
		Make: l.Make, Model: l.Model, Trim: l.Trim, Year: l.ModelYear,
		BodyType: l.BodyType, FuelType: l.FuelType, Transmission: l.Transmission, Drivetrain: l.Drivetrain,
		EngineCC: l.EngineCc, ExteriorColor: l.ExteriorColor, InteriorColor: l.InteriorColor,
		Seats: l.Seats, Assembly: l.Assembly, MileageKM: l.MileageKm,
	}
}

func historyOf(l store.Listing) listingHistory {
	return listingHistory{
		AccidentHistory: l.AccidentHistory, LienStatus: l.LienStatus,
		ServiceHistorySummary: l.ServiceHistorySummary, SellerDescription: l.SellerDescription,
		KnownFaultsSummary: l.KnownFaultsSummary,
	}
}

// collectionOf returns the collection section. withAddress says whether the reader
// is entitled to the private pickup address.
func collectionOf(l store.Listing, withAddress bool) listingCollection {
	c := listingCollection{PickupCity: l.PickupCity, ViewingAvailable: l.ViewingAvailable, ViewingNotes: l.ViewingNotes}
	if withAddress {
		c.PickupAddress = l.PickupAddressPrivate
	}
	return c
}

// reserveOf returns the reserve section. withReserve says whether the reader is
// entitled to the confidential reserve.
func (m *Module) reserveOf(l store.Listing, withReserve bool) listingReserve {
	currency := m.currency()
	r := listingReserve{
		ReserveChoice:        l.ReserveChoice,
		ProposedOpeningBid:   money.FromMinorPtr(l.ProposedOpeningMinor, currency),
		ProposedStartAt:      l.ProposedStartAt,
		ProposedDurationDays: l.ProposedDurationDays,
		EstimateSalePrice:    money.FromMinorPtr(l.EstimateSaleMinor, currency),
	}
	if withReserve {
		r.Reserve = money.FromMinorPtr(l.ReserveMinor, currency)
	}
	return r
}

// maskedIdentification returns the identification section with both numbers
// masked, which is how every reader but a listing reviewer sees them.
func (m *Module) maskedIdentification(l store.Listing) (listingIdentification, error) {
	id := listingIdentification{
		ChassisNumberMasked: maskedChassis(l.VINLast6),
		RegistrationRegion:  l.RegistrationRegion,
		RegistrationYear:    l.RegistrationYear,
		RegistrationStatus:  l.RegistrationStatus,
	}
	if l.RegistrationNoEncrypted != nil {
		// The registration number has no stored suffix, so its mask is made from
		// the number itself, which never leaves this function.
		number, err := m.open(l.RegistrationNoEncrypted, "listings", columnRegistrationNo, l.ID)
		if err != nil {
			return listingIdentification{}, err
		}
		masked := maskedRegistration(number)
		id.RegistrationNumberMasked = &masked
	}
	return id, nil
}

// titleOf is the vehicle name once year, make and model are known, else nil.
func titleOf(l store.Listing) *string {
	if l.ModelYear == nil || l.Make == nil || l.Model == nil {
		return nil
	}
	title := partialTitle(l)
	return &title
}

// partialTitle is the vehicle name as far as it has been entered.
func partialTitle(l store.Listing) string {
	year := 0
	if l.ModelYear != nil {
		year = int(*l.ModelYear)
	}
	return lotview.Title(year, deref(l.Make), deref(l.Model), deref(l.Trim))
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func dateOf(t *time.Time) *lotview.Date {
	if t == nil {
		return nil
	}
	d := lotview.DateOf(*t)
	return &d
}

func markerOf(f store.ConditionFinding) *findingMarker {
	if f.MarkerX == nil || f.MarkerY == nil || f.ContextAssetID == nil {
		return nil
	}
	return &findingMarker{X: clampUnit(*f.MarkerX), Y: clampUnit(*f.MarkerY)}
}

func clampUnit(v float64) float64 {
	return min(max(v, 0), 1)
}

func sellerFindings(rows []store.ConditionFinding, canEdit bool) []sellerFinding {
	findings := make([]sellerFinding, 0, len(rows))
	for _, f := range rows {
		findings = append(findings, sellerFinding{
			ID: f.ID, Seq: f.Seq, Area: f.Area, Finding: f.Finding, Severity: f.Severity,
			Description: f.Description, Source: f.Source,
			CloseupAssetID: f.CloseupAssetID, ContextAssetID: f.ContextAssetID, Marker: markerOf(f),
			Editable: canEdit && f.Source == sourceSellerStatement,
		})
	}
	return findings
}

func sellerServiceRecords(rows []store.ServiceRecord, canEdit bool) []sellerServiceRecord {
	records := make([]sellerServiceRecord, 0, len(rows))
	for _, s := range rows {
		records = append(records, sellerServiceRecord{
			ID: s.ID, ServicedOn: dateOf(s.ServicedOn), OdometerKM: s.OdometerKm, Provider: s.Provider,
			Summary: s.Summary, Source: s.Source, EvidenceAssetID: s.EvidenceAssetID,
			Editable: canEdit && s.Source == sourceSellerStatement,
		})
	}
	return records
}

func sellerDisclosures(rows []store.Disclosure, canEdit bool) []sellerDisclosure {
	disclosures := make([]sellerDisclosure, 0, len(rows))
	for _, d := range rows {
		disclosures = append(disclosures, sellerDisclosure{
			ID: d.ID, Kind: d.Kind, OccurredOn: dateOf(d.OccurredOn), Description: d.Description, Source: d.Source,
			Editable: canEdit && d.Source == sourceSellerStatement,
		})
	}
	return disclosures
}

// reviewItems decodes the itemised requests of a review, keeping only what the
// contract can express.
func reviewItems(raw []byte) []reviewItem {
	items := []reviewItem{}
	var stored []reviewItem
	if err := json.Unmarshal(raw, &stored); err != nil {
		return items
	}
	for _, item := range stored {
		if slices.Contains(listingSections, item.Section) && item.Message != "" {
			items = append(items, item)
		}
	}
	return items
}

func sellerReviews(rows []store.ListReviewsRow) []listingReview {
	reviews := make([]listingReview, 0, len(rows))
	for _, r := range rows {
		reviews = append(reviews, listingReview{
			Revision: r.Revision, Decision: r.Decision, Reason: r.Reason,
			Items: reviewItems(r.Items), DecidedAt: r.CreatedAt,
		})
	}
	return reviews
}

func actionsOf(status string, frozen bool, rel *related) listingActions {
	return listingActions{
		Edit:     editable(status),
		Delete:   status == statusDraft,
		Submit:   status == statusDraft,
		Resubmit: status == statusChangesRequested,
		Withdraw: withdrawable(status) && !frozen,
		Relist:   relistable(status, rel),
	}
}

func withdrawable(status string) bool {
	return status == statusSubmitted || status == statusChangesRequested || status == statusApproved
}

// sellerTerms returns the seller terms in force and the version the listing
// accepted when it was last submitted.
func (m *Module) sellerTerms(ctx context.Context, q pg.DBTX, l store.Listing) (listingTerms, error) {
	current, err := market.CurrentTerms(ctx, q, market.KindSellerTerms)
	if err != nil {
		return listingTerms{}, fmt.Errorf("vehicles: reading the seller terms in force: %w", err)
	}
	terms := listingTerms{Current: lotview.TermsRef(current)}
	if l.SellerTermsVersionID != nil {
		version, err := store.New(q).GetTermsVersionLabel(ctx, *l.SellerTermsVersionID)
		if err != nil {
			return listingTerms{}, fmt.Errorf("vehicles: reading the accepted seller terms: %w", err)
		}
		terms.AcceptedVersion, terms.AcceptedAt = &version, l.SellerTermsAcceptedAt
	}
	return terms, nil
}

// auctionSummaries builds the seller's view of each published lot among the given
// listings: the public card, and what is waiting for the seller on it.
func (m *Module) auctionSummaries(ctx context.Context, q pg.DBTX, all map[uuid.UUID]*related) (map[uuid.UUID]*sellerAuctionSummary, error) {
	var auctionIDs []uuid.UUID
	listingOf := map[uuid.UUID]uuid.UUID{}
	for listingID, rel := range all {
		if auction := rel.publishedAuction(); auction != nil {
			auctionIDs = append(auctionIDs, auction.AuctionID)
			listingOf[auction.AuctionID] = listingID
		}
	}
	summaries := map[uuid.UUID]*sellerAuctionSummary{}
	if len(auctionIDs) == 0 {
		return summaries, nil
	}
	cards, err := m.lots.Cards(ctx, q, auctionIDs, lotview.CardOptions{})
	if err != nil {
		return nil, err
	}
	activity, err := store.New(q).CountSellerLotActivity(ctx, auctionIDs)
	if err != nil {
		return nil, fmt.Errorf("vehicles: counting questions and viewing requests: %w", err)
	}
	for _, card := range cards {
		summaries[listingOf[card.AuctionID]] = &sellerAuctionSummary{Lot: card}
	}
	for _, row := range activity {
		if summary := summaries[listingOf[row.AuctionID]]; summary != nil {
			summary.PendingQuestions, summary.OpenViewingRequests = row.PendingQuestions, row.OpenViewingRequests
		}
	}
	return summaries, nil
}

// sellerListingOf builds the full document of one listing for its seller. q may
// be the transaction that has just changed it.
func (m *Module) sellerListingOf(ctx context.Context, q pg.DBTX, l store.Listing) (sellerListing, error) {
	all, err := m.loadRelated(ctx, q, []uuid.UUID{l.ID})
	if err != nil {
		return sellerListing{}, err
	}
	rel := all[l.ID]
	identification, err := m.maskedIdentification(l)
	if err != nil {
		return sellerListing{}, err
	}
	terms, err := m.sellerTerms(ctx, q, l)
	if err != nil {
		return sellerListing{}, err
	}
	summaries, err := m.auctionSummaries(ctx, q, all)
	if err != nil {
		return sellerListing{}, err
	}
	canEdit := editable(l.Status)
	doc := sellerListing{
		ID: l.ID, Status: l.Status, Revision: l.Revision, Version: l.Version, DraftStep: l.DraftStep,
		Title: titleOf(l), IsDemo: l.IsDemo,
		Authority:             authorityOf(l),
		Identification:        identification,
		Specification:         specificationOf(l),
		History:               historyOf(l),
		Collection:            collectionOf(l, true),
		Reserve:               m.reserveOf(l, true),
		Terms:                 terms,
		Findings:              sellerFindings(rel.findings, canEdit),
		ServiceRecords:        sellerServiceRecords(rel.records, canEdit),
		Disclosures:           sellerDisclosures(rel.disclosures, canEdit),
		Completeness:          m.assess(l, rel).completeness,
		Reviews:               sellerReviews(rel.reviews),
		Auction:               summaries[l.ID],
		RelistedFromListingID: l.RelistedFromListingID,
		Actions:               actionsOf(l.Status, l.FrozenAt != nil, rel),
		ClosedReason:          l.ClosedReason,
		CreatedAt:             l.CreatedAt, UpdatedAt: l.UpdatedAt,
		SubmittedAt: l.SubmittedAt, ApprovedAt: l.ApprovedAt, FrozenAt: l.FrozenAt,
	}
	if rel.settlement != nil {
		doc.SettlementID = &rel.settlement.SettlementID
	}
	return doc, nil
}

// coverOf is the lead photograph of a listing in the seller's own list, by the rule
// of the public pages (lotview.GroupMedia): the front three-quarter photograph, the
// side view of a vehicle shown in drawings, otherwise the first that can be shown.
func (m *Module) coverOf(ctx context.Context, rel *related) *lotview.MediaImage {
	rank := func(a store.MediaAsset) int {
		switch {
		case a.Slot == nil:
			return 2
		case *a.Slot == lotview.CoverSlot && !a.IsIllustrative:
			return 0
		case *a.Slot == lotview.DrawingCoverSlot && a.IsIllustrative:
			return 1
		}
		return 2
	}
	for wanted := range 3 {
		for _, row := range rel.assets {
			asset := row.MediaAsset
			if asset.Purpose != purposeListingPhoto || !assetUsable(asset) || rank(asset) != wanted {
				continue
			}
			if image := m.previewOf(ctx, asset); image != nil {
				return image
			}
		}
	}
	return nil
}

// openChangeRequests counts the itemised requests of the latest review while the
// listing waits for the seller to act on them.
func openChangeRequests(status string, rel *related) int {
	if status != statusChangesRequested || len(rel.reviews) == 0 {
		return 0
	}
	latest := rel.reviews[0]
	if latest.Decision != statusChangesRequested {
		return 0
	}
	return len(reviewItems(latest.Items))
}
