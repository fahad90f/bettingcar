package vehicles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/vehicles/store"
)

// Review decisions, as stored in listing_reviews.decision.
const (
	decisionApproved         = "approved"
	decisionChangesRequested = "changes_requested"
	decisionRejected         = "rejected"
)

// Verification labels. Each means exactly what config/market.json says it covers.
const (
	labelSellerIdentity        = "seller_identity_checked"
	labelOwnershipDocument     = "ownership_document_seen"
	labelChassisMatched        = "chassis_number_matched"
	labelRegistrationChecked   = "registration_checked"
	labelIndependentInspection = "independent_inspection"
)

var verificationLabels = []string{
	labelSellerIdentity, labelOwnershipDocument, labelChassisMatched, labelRegistrationChecked, labelIndependentInspection,
}

// Blocker codes of the contract's AdminBlockerCode that an approval can meet.
const (
	blockerSellerNotVerified   = "seller_not_verified"
	blockerMediaNotReady       = "media_not_ready"
	blockerRedactionUnreviewed = "media_redaction_unreviewed"
	blockerRedactionPending    = "media_redaction_pending"
	blockerRequiredPhoto       = "required_photo_missing"
	blockerContactDetails      = "contact_details"
	blockerDuplicateVehicle    = "duplicate_vehicle"
	blockerVerificationMissing = "verification_evidence_missing"
)

// The fields of a listing that go only to the roles that need them. A staff view
// that leaves one out names it, so that "hidden from you" can be told apart from
// "there is none".
const (
	withheldChassis       = "chassis_number"
	withheldRegistration  = "registration_number"
	withheldPickupAddress = "pickup_address"
	withheldReserve       = "reserve"
)

// adminListingSummary is the contract's AdminListingSummary.
type adminListingSummary struct {
	ID                           uuid.UUID    `json:"id"`
	Status                       string       `json:"status"`
	Revision                     int32        `json:"revision"`
	Title                        string       `json:"title"`
	Year                         *int32       `json:"year"`
	Make                         *string      `json:"make"`
	Model                        *string      `json:"model"`
	Trim                         *string      `json:"trim"`
	MileageKM                    *int32       `json:"mileage_km"`
	PickupCity                   *string      `json:"pickup_city"`
	Seller                       adminUserRef `json:"seller"`
	SellerType                   string       `json:"seller_type"`
	LotNumber                    *int32       `json:"lot_number"`
	MediaAwaitingRedactionReview int64        `json:"media_awaiting_redaction_review"`
	DuplicateVehicle             bool         `json:"duplicate_vehicle"`
	IsDemo                       bool         `json:"is_demo"`
	SubmittedAt                  *time.Time   `json:"submitted_at"`
	UpdatedAt                    time.Time    `json:"updated_at"`
}

func (m *Module) listAdminListings(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r, defaultPageSize, maxPageSize)
	if err != nil {
		return err
	}
	var p problems
	var status *string
	if raw := httpx.QueryString(r, "status"); raw != "" {
		if !slices.Contains(listingStatuses, raw) {
			p.add("status", "invalid_value", "Is not a listing status.")
		}
		status = &raw
	}
	q := httpx.QueryString(r, "q")
	if len(q) > 80 {
		p.add("q", "too_long", "Must be at most 80 characters.")
	}
	if err := p.err(); err != nil {
		return err
	}
	ctx, queries := r.Context(), store.New(m.deps.Pool)
	pattern := likePattern(q)
	total, err := queries.CountAdminListings(ctx, store.CountAdminListingsParams{Status: status, Pattern: pattern})
	if err != nil {
		return fmt.Errorf("vehicles: counting listings: %w", err)
	}
	rows, err := queries.ListAdminListings(ctx, store.ListAdminListingsParams{
		Status: status, Pattern: pattern, PageLimit: page.Limit(), PageOffset: page.Offset(),
	})
	if err != nil {
		return fmt.Errorf("vehicles: listing listings: %w", err)
	}
	summaries := make([]adminListingSummary, 0, len(rows))
	for _, row := range rows {
		year := 0
		if row.ModelYear != nil {
			year = int(*row.ModelYear)
		}
		summaries = append(summaries, adminListingSummary{
			ID: row.ID, Status: row.Status, Revision: row.Revision,
			Title: lotview.Title(year, deref(row.Make), deref(row.Model), deref(row.Trim)),
			Year:  row.ModelYear, Make: row.Make, Model: row.Model, Trim: row.Trim,
			MileageKM: row.MileageKm, PickupCity: row.PickupCity,
			Seller:                       adminUserRef{ID: row.SellerID, DisplayName: row.SellerDisplayName, Email: row.SellerEmail},
			SellerType:                   row.SellerType,
			LotNumber:                    row.LotNumber,
			MediaAwaitingRedactionReview: row.MediaAwaitingRedactionReview,
			DuplicateVehicle:             row.DuplicateVehicle,
			IsDemo:                       row.IsDemo,
			SubmittedAt:                  row.SubmittedAt, UpdatedAt: row.UpdatedAt,
		})
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(summaries, page.Info(total)))
}

type adminListingSeller struct {
	User         adminUserRef `json:"user"`
	SellerType   string       `json:"seller_type"`
	SellerStatus string       `json:"seller_status"`
	LegalName    *string      `json:"legal_name"`
	BusinessName *string      `json:"business_name"`
	City         *string      `json:"city"`
}

// adminIdentification is the contract's AdminListingIdentification, the one place
// a full chassis or registration number can appear.
type adminIdentification struct {
	ChassisNumber            *string `json:"chassis_number"`
	ChassisNumberMasked      *string `json:"chassis_number_masked"`
	RegistrationNumber       *string `json:"registration_number"`
	RegistrationNumberMasked *string `json:"registration_number_masked"`
	RegistrationRegion       *string `json:"registration_region"`
	RegistrationYear         *int32  `json:"registration_year"`
	RegistrationStatus       *string `json:"registration_status"`
}

type adminListingTerms struct {
	AcceptedVersion *string    `json:"accepted_version"`
	AcceptedAt      *time.Time `json:"accepted_at"`
}

type adminFinding struct {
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
	CreatedAt      time.Time      `json:"created_at"`
}

type adminServiceRecord struct {
	ID              uuid.UUID     `json:"id"`
	ServicedOn      *lotview.Date `json:"serviced_on"`
	OdometerKM      *int32        `json:"odometer_km"`
	Provider        *string       `json:"provider"`
	Summary         string        `json:"summary"`
	Source          string        `json:"source"`
	EvidenceAssetID *uuid.UUID    `json:"evidence_asset_id"`
	CreatedAt       time.Time     `json:"created_at"`
}

type adminDisclosure struct {
	ID          uuid.UUID     `json:"id"`
	Kind        string        `json:"kind"`
	OccurredOn  *lotview.Date `json:"occurred_on"`
	Description string        `json:"description"`
	Source      string        `json:"source"`
	CreatedAt   time.Time     `json:"created_at"`
}

// checklistItem is the contract's ChecklistItem.
type checklistItem struct {
	Section string  `json:"section"`
	Item    string  `json:"item"`
	Result  string  `json:"result"`
	Note    *string `json:"note"`
}

// adminInspection is the contract's AdminInspection. The inspector's own name is
// kept for staff and never published.
type adminInspection struct {
	ID            uuid.UUID       `json:"id"`
	Source        string          `json:"source"`
	InspectorOrg  *string         `json:"inspector_org"`
	InspectorName *string         `json:"inspector_name"`
	InspectedOn   lotview.Date    `json:"inspected_on"`
	Summary       *string         `json:"summary"`
	OverallGrade  *string         `json:"overall_grade"`
	Checklist     []checklistItem `json:"checklist"`
	ReportAssetID *uuid.UUID      `json:"report_asset_id"`
	CreatedAt     time.Time       `json:"created_at"`
}

type adminReview struct {
	ID        uuid.UUID     `json:"id"`
	Revision  int32         `json:"revision"`
	Decision  string        `json:"decision"`
	Reason    string        `json:"reason"`
	Items     []reviewItem  `json:"items"`
	Reviewer  adminStaffRef `json:"reviewer"`
	DecidedAt time.Time     `json:"decided_at"`
}

type adminVerification struct {
	Code       string        `json:"code"`
	Note       *string       `json:"note"`
	VerifiedBy adminStaffRef `json:"verified_by"`
	VerifiedAt time.Time     `json:"verified_at"`
}

type adminDuplicate struct {
	ListingID   uuid.UUID    `json:"listing_id"`
	Status      string       `json:"status"`
	MatchedOn   []string     `json:"matched_on"`
	SameSeller  bool         `json:"same_seller"`
	Seller      adminUserRef `json:"seller"`
	LotNumber   *int32       `json:"lot_number"`
	SubmittedAt *time.Time   `json:"submitted_at"`
}

// adminAuctionRef is the contract's AdminAuctionRef. Unlike a public lot
// reference it can name a draft.
type adminAuctionRef struct {
	AuctionID uuid.UUID `json:"auction_id"`
	LotNumber int32     `json:"lot_number"`
	Slug      string    `json:"slug"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
}

// adminListing is the contract's AdminListing: the full private view.
type adminListing struct {
	ID                    uuid.UUID            `json:"id"`
	Status                string               `json:"status"`
	Revision              int32                `json:"revision"`
	Version               int32                `json:"version"`
	IsDemo                bool                 `json:"is_demo"`
	Title                 string               `json:"title"`
	Seller                adminListingSeller   `json:"seller"`
	Authority             listingAuthority     `json:"authority"`
	Identification        adminIdentification  `json:"identification"`
	Specification         listingSpecification `json:"specification"`
	History               listingHistory       `json:"history"`
	Collection            listingCollection    `json:"collection"`
	Reserve               listingReserve       `json:"reserve"`
	Terms                 adminListingTerms    `json:"terms"`
	Findings              []adminFinding       `json:"findings"`
	ServiceRecords        []adminServiceRecord `json:"service_records"`
	Disclosures           []adminDisclosure    `json:"disclosures"`
	Inspections           []adminInspection    `json:"inspections"`
	Media                 []adminAsset         `json:"media"`
	Reviews               []adminReview        `json:"reviews"`
	Verifications         []adminVerification  `json:"verifications"`
	DuplicateVehicles     []adminDuplicate     `json:"duplicate_vehicles"`
	Auction               *adminAuctionRef     `json:"auction"`
	RelistedFromListingID *uuid.UUID           `json:"relisted_from_listing_id"`
	ClosedReason          *string              `json:"closed_reason"`
	Withheld              []string             `json:"withheld"`
	SubmittedAt           *time.Time           `json:"submitted_at"`
	ApprovedAt            *time.Time           `json:"approved_at"`
	ApprovedBy            *adminStaffRef       `json:"approved_by"`
	FrozenAt              *time.Time           `json:"frozen_at"`
	CreatedAt             time.Time            `json:"created_at"`
	UpdatedAt             time.Time            `json:"updated_at"`
}

func adminFindings(rows []store.ConditionFinding) []adminFinding {
	findings := make([]adminFinding, 0, len(rows))
	for _, f := range rows {
		findings = append(findings, adminFinding{
			ID: f.ID, Seq: f.Seq, Area: f.Area, Finding: f.Finding, Severity: f.Severity,
			Description: f.Description, Source: f.Source,
			CloseupAssetID: f.CloseupAssetID, ContextAssetID: f.ContextAssetID, Marker: markerOf(f),
			CreatedAt: f.CreatedAt,
		})
	}
	return findings
}

var checklistResults = []string{"pass", "advisory", "fail", "not_inspected"}

func checklistOf(raw []byte) []checklistItem {
	items := []checklistItem{}
	var stored []checklistItem
	if err := json.Unmarshal(raw, &stored); err != nil {
		return items
	}
	for _, item := range stored {
		if item.Section == "" || item.Item == "" || !slices.Contains(checklistResults, item.Result) {
			continue
		}
		items = append(items, item)
	}
	return items
}

func adminInspectionOf(i store.Inspection) adminInspection {
	return adminInspection{
		ID: i.ID, Source: i.Source, InspectorOrg: i.InspectorOrg, InspectorName: i.InspectorName,
		InspectedOn: lotview.DateOf(i.InspectedOn), Summary: i.Summary, OverallGrade: i.OverallGrade,
		Checklist: checklistOf(i.Checklist), ReportAssetID: i.ReportAssetID, CreatedAt: i.CreatedAt,
	}
}

func adminVerifications(rows []store.ListVerificationsRow) []adminVerification {
	verifications := make([]adminVerification, 0, len(rows))
	for _, v := range rows {
		verifications = append(verifications, adminVerification{
			Code: v.Code, Note: v.Note,
			VerifiedBy: adminStaffRef{ID: v.VerifiedBy, DisplayName: v.VerifiedByDisplayName},
			VerifiedAt: v.VerifiedAt,
		})
	}
	return verifications
}

// adminListingOf builds the staff view of a listing for the given session. What
// the session's roles are not entitled to is left null and named in withheld:
// the full chassis and registration numbers and the pickup address go to staff
// who review listings, the reserve to staff who manage auctions.
func (m *Module) adminListingOf(ctx context.Context, q pg.DBTX, l store.Listing, who caller) (adminListing, error) {
	queries := store.New(q)
	all, err := m.loadRelated(ctx, q, []uuid.UUID{l.ID})
	if err != nil {
		return adminListing{}, err
	}
	rel := all[l.ID]
	canReview, canManage := who.Can(authz.ReviewListings), who.Can(authz.ManageAuctions)

	doc := adminListing{
		ID: l.ID, Status: l.Status, Revision: l.Revision, Version: l.Version, IsDemo: l.IsDemo,
		Title:                 partialTitle(l),
		Authority:             authorityOf(l),
		Specification:         specificationOf(l),
		History:               historyOf(l),
		Collection:            collectionOf(l, canReview),
		Reserve:               m.reserveOf(l, canManage),
		Findings:              adminFindings(rel.findings),
		ServiceRecords:        make([]adminServiceRecord, 0, len(rel.records)),
		Disclosures:           make([]adminDisclosure, 0, len(rel.disclosures)),
		Inspections:           []adminInspection{},
		Media:                 make([]adminAsset, 0, len(rel.assets)),
		Reviews:               make([]adminReview, 0, len(rel.reviews)),
		DuplicateVehicles:     []adminDuplicate{},
		RelistedFromListingID: l.RelistedFromListingID,
		ClosedReason:          l.ClosedReason,
		Withheld:              []string{},
		SubmittedAt:           l.SubmittedAt, ApprovedAt: l.ApprovedAt, FrozenAt: l.FrozenAt,
		CreatedAt: l.CreatedAt, UpdatedAt: l.UpdatedAt,
	}
	if !canReview {
		doc.Withheld = append(doc.Withheld, withheldChassis, withheldRegistration, withheldPickupAddress)
	}
	if !canManage {
		doc.Withheld = append(doc.Withheld, withheldReserve)
	}

	// Identification: masked for everyone, in full for a reviewer only.
	masked, err := m.maskedIdentification(l)
	if err != nil {
		return adminListing{}, err
	}
	doc.Identification = adminIdentification{
		ChassisNumberMasked: masked.ChassisNumberMasked, RegistrationNumberMasked: masked.RegistrationNumberMasked,
		RegistrationRegion: l.RegistrationRegion, RegistrationYear: l.RegistrationYear, RegistrationStatus: l.RegistrationStatus,
	}
	if canReview {
		if l.VINEncrypted != nil {
			chassis, err := m.open(l.VINEncrypted, "listings", columnVIN, l.ID)
			if err != nil {
				return adminListing{}, err
			}
			doc.Identification.ChassisNumber = &chassis
		}
		if l.RegistrationNoEncrypted != nil {
			registration, err := m.open(l.RegistrationNoEncrypted, "listings", columnRegistrationNo, l.ID)
			if err != nil {
				return adminListing{}, err
			}
			doc.Identification.RegistrationNumber = &registration
		}
	}

	// The seller behind the listing.
	seller, err := queries.GetUserRef(ctx, l.SellerUserID)
	if err != nil {
		return adminListing{}, fmt.Errorf("vehicles: reading the seller of listing %s: %w", l.ID, err)
	}
	doc.Seller = adminListingSeller{
		User:       adminUserRef{ID: seller.ID, DisplayName: seller.DisplayName, Email: seller.Email},
		SellerType: sellerIndividual, SellerStatus: sellerDraft,
	}
	profile, err := queries.GetSellerProfile(ctx, l.SellerUserID)
	switch {
	case err == nil:
		doc.Seller.SellerType, doc.Seller.SellerStatus = profile.SellerType, profile.Status
		doc.Seller.LegalName, doc.Seller.BusinessName, doc.Seller.City = profile.LegalName, profile.BusinessName, profile.City
	case !errors.Is(err, errNoRows):
		return adminListing{}, fmt.Errorf("vehicles: reading the seller profile: %w", err)
	}

	if l.SellerTermsVersionID != nil {
		version, err := queries.GetTermsVersionLabel(ctx, *l.SellerTermsVersionID)
		if err != nil {
			return adminListing{}, fmt.Errorf("vehicles: reading the accepted seller terms: %w", err)
		}
		doc.Terms = adminListingTerms{AcceptedVersion: &version, AcceptedAt: l.SellerTermsAcceptedAt}
	}

	for _, s := range rel.records {
		doc.ServiceRecords = append(doc.ServiceRecords, adminServiceRecord{
			ID: s.ID, ServicedOn: dateOf(s.ServicedOn), OdometerKM: s.OdometerKm, Provider: s.Provider,
			Summary: s.Summary, Source: s.Source, EvidenceAssetID: s.EvidenceAssetID, CreatedAt: s.CreatedAt,
		})
	}
	for _, d := range rel.disclosures {
		doc.Disclosures = append(doc.Disclosures, adminDisclosure{
			ID: d.ID, Kind: d.Kind, OccurredOn: dateOf(d.OccurredOn), Description: d.Description,
			Source: d.Source, CreatedAt: d.CreatedAt,
		})
	}
	inspections, err := queries.ListInspections(ctx, l.ID)
	if err != nil {
		return adminListing{}, fmt.Errorf("vehicles: reading inspections: %w", err)
	}
	for _, inspection := range inspections {
		doc.Inspections = append(doc.Inspections, adminInspectionOf(inspection))
	}
	for _, row := range rel.assets {
		doc.Media = append(doc.Media, m.adminAssetOf(ctx, row))
	}
	for _, review := range rel.reviews {
		doc.Reviews = append(doc.Reviews, adminReview{
			ID: review.ID, Revision: review.Revision, Decision: review.Decision, Reason: review.Reason,
			Items:     reviewItems(review.Items),
			Reviewer:  adminStaffRef{ID: review.ReviewerID, DisplayName: review.ReviewerDisplayName},
			DecidedAt: review.CreatedAt,
		})
	}
	verifications, err := queries.ListVerifications(ctx, l.ID)
	if err != nil {
		return adminListing{}, fmt.Errorf("vehicles: reading verification labels: %w", err)
	}
	doc.Verifications = adminVerifications(verifications)

	duplicates, err := queries.ListDuplicateVehicles(ctx, l.ID)
	if err != nil {
		return adminListing{}, fmt.Errorf("vehicles: looking for other listings of the vehicle: %w", err)
	}
	for _, other := range duplicates {
		duplicate := adminDuplicate{
			ListingID: other.ListingID, Status: other.Status, MatchedOn: []string{},
			SameSeller:  other.SellerUserID == l.SellerUserID,
			Seller:      adminUserRef{ID: other.SellerUserID, DisplayName: other.SellerDisplayName, Email: other.SellerEmail},
			LotNumber:   other.LotNumber,
			SubmittedAt: other.SubmittedAt,
		}
		if other.SameChassis {
			duplicate.MatchedOn = append(duplicate.MatchedOn, withheldChassis)
		}
		if other.SameRegistration {
			duplicate.MatchedOn = append(duplicate.MatchedOn, withheldRegistration)
		}
		doc.DuplicateVehicles = append(doc.DuplicateVehicles, duplicate)
	}

	if rel.auction != nil {
		doc.Auction = &adminAuctionRef{
			AuctionID: rel.auction.AuctionID, LotNumber: rel.auction.LotNumber, Slug: rel.auction.Slug,
			Title: doc.Title, Status: rel.auction.Status,
		}
	}
	if l.ApprovedBy != nil {
		approver, err := queries.GetUserRef(ctx, *l.ApprovedBy)
		if err != nil {
			return adminListing{}, fmt.Errorf("vehicles: reading who approved listing %s: %w", l.ID, err)
		}
		doc.ApprovedBy = &adminStaffRef{ID: approver.ID, DisplayName: approver.DisplayName}
	}
	return doc, nil
}

func (m *Module) getAdminListing(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	listing, err := store.New(m.deps.Pool).GetListingForStaff(ctx, id)
	if errors.Is(err, errNoRows) {
		return notFound("listing")
	}
	if err != nil {
		return fmt.Errorf("vehicles: reading listing %s: %w", id, err)
	}
	doc, err := m.adminListingOf(ctx, m.deps.Pool, listing, who)
	if err != nil {
		return err
	}
	// The view holds private data, so who looked is recorded before it is sent.
	// The entry says which confidential fields this session was given, never
	// their values.
	err = who.auditedStaff(ctx, m.deps.Pool, audit.ActionRecordViewed, audit.TargetListing, id.String(), "",
		map[string]any{"withheld": doc.Withheld})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, doc)
}

// lockForStaff locks a listing for a staff change and refuses a member of staff
// who has a stake in it: its seller, or an account on its seller's team.
func lockForStaff(ctx context.Context, tx pgx.Tx, who caller, id uuid.UUID) (store.Listing, error) {
	queries := store.New(tx)
	listing, err := queries.LockListingForStaff(ctx, id)
	if errors.Is(err, errNoRows) {
		return store.Listing{}, notFound("listing")
	}
	if err != nil {
		return store.Listing{}, fmt.Errorf("vehicles: locking listing %s: %w", id, err)
	}
	if listing.SellerUserID == who.UserID {
		return store.Listing{}, errOwnRecord
	}
	onTeam, err := queries.IsTeamMember(ctx, store.IsTeamMemberParams{SellerUserID: listing.SellerUserID, MemberUserID: who.UserID})
	if err != nil {
		return store.Listing{}, fmt.Errorf("vehicles: reading the seller's team: %w", err)
	}
	if onTeam {
		return store.Listing{}, errOwnRecord
	}
	return listing, nil
}

// underReview reports whether staff may still add to the listing's record: from
// its first submission until its auction is published and everything freezes.
func underReview(l store.Listing) bool {
	return l.FrozenAt == nil &&
		(l.Status == statusSubmitted || l.Status == statusChangesRequested || l.Status == statusApproved)
}

// blocker is the contract's AdminBlocker.
type blocker struct {
	Code    string     `json:"code"`
	Message string     `json:"message"`
	AssetID *uuid.UUID `json:"asset_id"`
}

// activeStatuses are the statuses in which a listing holds its vehicle.
var activeStatuses = []string{statusSubmitted, statusChangesRequested, statusApproved, statusInAuction}

// approvalBlockers lists everything that stands in the way of approving a
// listing. Approval is what lets the listing's photographs be published, so every
// one of them must be processed and reviewed for redaction first.
func (m *Module) approvalBlockers(ctx context.Context, q pg.DBTX, l store.Listing, rel *related) ([]blocker, error) {
	queries := store.New(q)
	var blockers []blocker
	block := func(code, message string, assetID *uuid.UUID) {
		blockers = append(blockers, blocker{Code: code, Message: message, AssetID: assetID})
	}

	sellerStatus, err := sellerStanding(ctx, q, l.SellerUserID)
	if err != nil {
		return nil, err
	}
	if sellerStatus != sellerVerified {
		block(blockerSellerNotVerified, "The seller profile is not verified.", nil)
	}

	for _, row := range rel.assets {
		asset := row.MediaAsset
		name := describeAsset(m, asset)
		switch {
		case assetGone(asset) || asset.Status == assetPendingUpload:
		case assetInFlight(asset):
			block(blockerMediaNotReady, name+" has not finished processing.", &asset.ID)
		case asset.Visibility != visibilityPublic || asset.Status != assetReady:
		case asset.RedactionStatus == redactionNotReviewed:
			block(blockerRedactionUnreviewed, name+" has not been reviewed for redaction.", &asset.ID)
		case asset.RedactionStatus == redactionRequired:
			block(blockerRedactionPending, name+" is marked as needing redaction and has not been redacted.", &asset.ID)
		}
	}
	for _, slot := range m.deps.Market.RequiredPhotoSlots() {
		usable := slices.ContainsFunc(rel.assets, func(row store.ListListingAssetsRow) bool {
			asset := row.MediaAsset
			return asset.Purpose == purposeListingPhoto && asset.Slot != nil && *asset.Slot == slot.Code && assetUsable(asset)
		})
		if !usable {
			block(blockerRequiredPhoto, "The required photograph \""+slot.Label+"\" has no usable image.", nil)
		}
	}

	// The check a submission passes, applied again: text can reach a listing by
	// other roads than the listing form.
	for _, finding := range findContactDetails(append(publicTextsOf(l), evidenceTextsOf(rel)...)) {
		block(blockerContactDetails, finding.label+" ("+finding.section+"."+finding.field+") contains "+finding.kind+
			". Ask the seller to remove it: contact details are not published.", nil)
	}

	duplicates, err := queries.ListDuplicateVehicles(ctx, l.ID)
	if err != nil {
		return nil, fmt.Errorf("vehicles: looking for other listings of the vehicle: %w", err)
	}
	for _, other := range duplicates {
		if !slices.Contains(activeStatuses, other.Status) {
			continue
		}
		what := "registration number"
		if other.SameChassis {
			what = "chassis number"
		}
		block(blockerDuplicateVehicle, "Another active listing has the same "+what+". A vehicle is listed once at a time.", nil)
	}

	verifications, err := queries.ListVerifications(ctx, l.ID)
	if err != nil {
		return nil, fmt.Errorf("vehicles: reading verification labels: %w", err)
	}
	if len(verifications) > 0 {
		independent, err := queries.HasIndependentInspection(ctx, l.ID)
		if err != nil {
			return nil, fmt.Errorf("vehicles: reading inspections: %w", err)
		}
		evidence := labelEvidence{sellerStatus: sellerStatus, rel: rel, independentInspection: independent, labels: map[string]*string{}}
		for _, v := range verifications {
			evidence.labels[v.Code] = v.Note
		}
		for _, v := range verifications {
			if missing := evidence.missingFor(v.Code); missing != "" {
				block(blockerVerificationMissing, "The label \""+m.labelName(v.Code)+"\" no longer has its evidence: "+missing, nil)
			}
		}
	}
	return blockers, nil
}

// describeAsset names an upload for a reviewer without its file name.
func describeAsset(m *Module, asset store.MediaAsset) string {
	if slot := knownSlotCode(asset.Slot); slot != nil {
		if definition, ok := m.deps.Market.PhotoSlot(*slot); ok {
			return "The photograph \"" + definition.Label + "\""
		}
	}
	if asset.Visibility == visibilityPublic {
		return "A photograph"
	}
	return "A document"
}

func (m *Module) labelName(code string) string {
	if definition, ok := m.deps.Market.VerificationLabel(code); ok && definition.Label != "" {
		return definition.Label
	}
	return code
}

// labelEvidence is what the verification labels of one listing rest on. A label
// means exactly what its published definition says, so what it refers to has to
// be on record.
type labelEvidence struct {
	sellerStatus          string
	rel                   *related
	independentInspection bool
	// labels is the set of labels the listing carries, or is about to, with the
	// note of each.
	labels map[string]*string
}

// missingFor says what a label lacks, or "" when its evidence is on record.
func (e labelEvidence) missingFor(code string) string {
	switch code {
	case labelSellerIdentity:
		if e.sellerStatus != sellerVerified {
			return "the seller profile is not verified."
		}
	case labelOwnershipDocument:
		seen := slices.ContainsFunc(e.rel.assets, func(row store.ListListingAssetsRow) bool {
			return row.MediaAsset.Purpose == purposeOwnershipDocument && assetUsable(row.MediaAsset)
		})
		if !seen {
			return "the listing has no ownership document that passed the malware scan."
		}
	case labelChassisMatched:
		if _, carried := e.labels[labelOwnershipDocument]; !carried {
			return "it needs the label for the ownership document it was matched against."
		}
	case labelIndependentInspection:
		if !e.independentInspection {
			return "no independent inspection is recorded for the listing."
		}
	case labelRegistrationChecked:
		// The look-up was made outside the platform: the note is its only record.
		if note := e.labels[code]; note == nil || *note == "" {
			return "say in the note what was looked up, and where."
		}
	}
	return ""
}

type reviewItemInput struct {
	Section opt[string] `json:"section"`
	Message opt[string] `json:"message"`
}

// reviewInput is the contract's AdminListingReviewInput.
type reviewInput struct {
	Decision opt[string]            `json:"decision"`
	Reason   opt[string]            `json:"reason"`
	Items    opt[[]reviewItemInput] `json:"items"`
}

// reviewAdminListing records one review round for the revision that is submitted.
// The decision, the review record, the audit entry, the seller's notification
// and, for an approval, the job that publishes the photographs commit together.
func (m *Module) reviewAdminListing(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in reviewInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	var p problems
	required(&p, "decision", in.Decision)
	decision := ""
	if usable(&p, "decision", in.Decision, false) {
		decision = deref(p.choice("decision", in.Decision, decisionApproved, decisionChangesRequested, decisionRejected))
	}
	reason := p.reason(in.Reason)
	items := []reviewItem{}
	if usable(&p, "items", in.Items, false) {
		if len(in.Items.value) > 30 {
			p.add("items", "too_many", "At most 30 requests.")
		}
		for i, item := range in.Items.value {
			field := index("items", i)
			required(&p, field+".section", item.Section)
			required(&p, field+".message", item.Message)
			var parsed reviewItem
			if usable(&p, field+".section", item.Section, false) {
				parsed.Section = deref(p.choice(field+".section", item.Section, listingSections...))
			}
			if usable(&p, field+".message", item.Message, false) {
				parsed.Message = deref(p.text(field+".message", item.Message, 5, 500, true))
			}
			items = append(items, parsed)
		}
	}
	switch {
	case decision == decisionChangesRequested && len(items) == 0 && p.ok():
		p.add("items", "required", "Say what the seller must change: at least one request.")
	case decision != "" && decision != decisionChangesRequested && len(items) > 0:
		p.add("items", "not_allowed", "Itemised requests go with a request for changes only.")
	}
	if err := p.err(); err != nil {
		return err
	}

	var doc adminListing
	err = m.inTx(r.Context(), func(tx pgx.Tx) error {
		ctx, queries := r.Context(), store.New(tx)
		listing, err := lockForStaff(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if listing.Status != statusSubmitted {
			return errDecisionNotApplicable
		}
		title := partialTitle(listing)
		notice := notify.Notice{
			UserID:    listing.SellerUserID,
			DedupeKey: fmt.Sprintf("%s:%d", id, listing.Revision),
			Link:      listingLink(id),
			Data:      map[string]any{"listing_id": id.String(), "vehicle_title": title},
		}
		action := ""
		switch decision {
		case decisionApproved:
			all, err := m.loadRelated(ctx, tx, []uuid.UUID{id})
			if err != nil {
				return err
			}
			blockers, err := m.approvalBlockers(ctx, tx, listing, all[id])
			if err != nil {
				return err
			}
			if len(blockers) > 0 {
				return errListingNotApprovable.WithExtra("blockers", blockers)
			}
			if err := queries.MarkListingApproved(ctx, store.MarkListingApprovedParams{ID: id, ApprovedBy: &who.UserID}); err != nil {
				return fmt.Errorf("vehicles: approving listing %s: %w", id, err)
			}
			action, notice.Type = audit.ActionListingApproved, notify.ListingApproved
			// What was reviewed is what gets published: the media domain makes
			// the public renditions once this transaction has committed.
			_, err = jobs.Enqueue(ctx, tx, JobPublishListingMedia, map[string]string{"listing_id": id.String()},
				jobs.DedupeKey(fmt.Sprintf("%s:%s:%d", JobPublishListingMedia, id, listing.Revision)))
			if err != nil {
				return fmt.Errorf("vehicles: enqueueing the publication of media: %w", err)
			}
		case decisionChangesRequested:
			if err := queries.MarkListingChangesRequested(ctx, id); err != nil {
				return fmt.Errorf("vehicles: returning listing %s to its seller: %w", id, err)
			}
			action, notice.Type = audit.ActionListingChangesRequested, notify.ListingChangesRequested
			notice.Data["reason"], notice.Data["items_count"] = reason, len(items)
		case decisionRejected:
			if err := queries.MarkListingRejected(ctx, store.MarkListingRejectedParams{ID: id, ClosedReason: &reason}); err != nil {
				return fmt.Errorf("vehicles: rejecting listing %s: %w", id, err)
			}
			action, notice.Type = audit.ActionListingRejected, notify.ListingRejected
			notice.Data["reason"] = reason
		}
		encoded, err := json.Marshal(items)
		if err != nil {
			return fmt.Errorf("vehicles: encoding the review items: %w", err)
		}
		err = queries.InsertReview(ctx, store.InsertReviewParams{
			ListingID: id, Revision: listing.Revision, ReviewerID: who.UserID,
			Decision: decision, Reason: reason, Items: encoded,
		})
		if err != nil {
			return fmt.Errorf("vehicles: recording the review of listing %s: %w", id, err)
		}
		err = who.auditedStaff(ctx, tx, action, audit.TargetListing, id.String(), reason,
			map[string]any{"revision": listing.Revision, "items_count": len(items)})
		if err != nil {
			return err
		}
		if err := notify.Enqueue(ctx, tx, notice); err != nil {
			return err
		}
		reviewed, err := queries.GetListingForStaff(ctx, id)
		if err != nil {
			return fmt.Errorf("vehicles: reading listing %s after its review: %w", id, err)
		}
		doc, err = m.adminListingOf(ctx, tx, reviewed, who)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, doc)
}

type verificationInput struct {
	Code opt[string] `json:"code"`
	Note opt[string] `json:"note"`
}

type verificationsInput struct {
	Verifications opt[[]verificationInput] `json:"verifications"`
	Reason        opt[string]              `json:"reason"`
}

// setAdminListingVerifications replaces the set of labels the lot will carry.
func (m *Module) setAdminListingVerifications(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in verificationsInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	var p problems
	reason := p.reason(in.Reason)
	required(&p, "verifications", in.Verifications)
	type label struct {
		code string
		note *string
	}
	var labels []label
	if usable(&p, "verifications", in.Verifications, false) {
		if len(in.Verifications.value) > len(verificationLabels) {
			p.add("verifications", "too_many", "Each label at most once.")
		}
		seen := map[string]bool{}
		for i, v := range in.Verifications.value {
			field := index("verifications", i)
			required(&p, field+".code", v.Code)
			var parsed label
			if usable(&p, field+".code", v.Code, false) {
				parsed.code = deref(p.choice(field+".code", v.Code, verificationLabels...))
				if parsed.code != "" && seen[parsed.code] {
					p.add(field+".code", "duplicate", "Each label at most once.")
				}
				seen[parsed.code] = true
			}
			if usable(&p, field+".note", v.Note, false) {
				parsed.note = p.text(field+".note", v.Note, 1, 500, true)
			}
			labels = append(labels, parsed)
		}
	}
	if err := p.err(); err != nil {
		return err
	}

	out := struct {
		Verifications []adminVerification `json:"verifications"`
	}{}
	err = m.inTx(r.Context(), func(tx pgx.Tx) error {
		ctx, queries := r.Context(), store.New(tx)
		listing, err := lockForStaff(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if !underReview(listing) {
			return errListingNotEditable
		}
		all, err := m.loadRelated(ctx, tx, []uuid.UUID{id})
		if err != nil {
			return err
		}
		sellerStatus, err := sellerStanding(ctx, tx, listing.SellerUserID)
		if err != nil {
			return err
		}
		independent, err := queries.HasIndependentInspection(ctx, id)
		if err != nil {
			return fmt.Errorf("vehicles: reading inspections: %w", err)
		}
		evidence := labelEvidence{sellerStatus: sellerStatus, rel: all[id], independentInspection: independent, labels: map[string]*string{}}
		for _, l := range labels {
			evidence.labels[l.code] = l.note
		}
		var missing []apperr.FieldError
		for i, l := range labels {
			if lacking := evidence.missingFor(l.code); lacking != "" {
				missing = append(missing, apperr.Field(index("verifications", i)+".code", "evidence_missing",
					"\""+m.labelName(l.code)+"\" cannot be recorded: "+lacking))
			}
		}
		if len(missing) > 0 {
			return withFields(errVerificationEvidenceMissing, missing)
		}

		keep := make([]string, 0, len(labels))
		for _, l := range labels {
			keep = append(keep, l.code)
			err := queries.UpsertVerification(ctx, store.UpsertVerificationParams{ListingID: id, Code: l.code, VerifiedBy: who.UserID, Note: l.note})
			if err != nil {
				return fmt.Errorf("vehicles: recording the label %s: %w", l.code, err)
			}
		}
		removed, err := queries.DeleteVerificationsExcept(ctx, store.DeleteVerificationsExceptParams{ListingID: id, Keep: keep})
		if err != nil {
			return fmt.Errorf("vehicles: removing labels: %w", err)
		}
		err = who.auditedStaff(ctx, tx, audit.ActionListingVerified, audit.TargetListing, id.String(), reason,
			map[string]any{"labels": keep, "removed": removed})
		if err != nil {
			return err
		}
		rows, err := queries.ListVerifications(ctx, id)
		if err != nil {
			return fmt.Errorf("vehicles: reading verification labels: %w", err)
		}
		out.Verifications = adminVerifications(rows)
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, out)
}

type checklistItemInput struct {
	Section opt[string] `json:"section"`
	Item    opt[string] `json:"item"`
	Result  opt[string] `json:"result"`
	Note    opt[string] `json:"note"`
}

// inspectionInput is the contract's AdminInspectionInput.
type inspectionInput struct {
	Source        opt[string]               `json:"source"`
	InspectorOrg  opt[string]               `json:"inspector_org"`
	InspectorName opt[string]               `json:"inspector_name"`
	InspectedOn   opt[string]               `json:"inspected_on"`
	Summary       opt[string]               `json:"summary"`
	OverallGrade  opt[string]               `json:"overall_grade"`
	Checklist     opt[[]checklistItemInput] `json:"checklist"`
	ReportAssetID opt[string]               `json:"report_asset_id"`
	Reason        opt[string]               `json:"reason"`
}

// createAdminListingInspection records an inspection of the vehicle: who
// inspected it, on what day, and whether an independent third party did or the
// seller supplied the report. The lot page says which.
func (m *Module) createAdminListingInspection(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in inspectionInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	var p problems
	reason := p.reason(in.Reason)
	required(&p, "source", in.Source)
	required(&p, "inspected_on", in.InspectedOn)
	params := store.InsertInspectionParams{ListingID: id}
	if usable(&p, "source", in.Source, false) {
		params.Source = deref(p.choice("source", in.Source, inspectionIndependent, "seller_provided"))
	}
	var inspectedOn *time.Time
	if usable(&p, "inspected_on", in.InspectedOn, false) {
		inspectedOn = p.date("inspected_on", in.InspectedOn)
	}
	if usable(&p, "inspector_org", in.InspectorOrg, false) {
		params.InspectorOrg = p.text("inspector_org", in.InspectorOrg, 1, 160, false)
	}
	if usable(&p, "inspector_name", in.InspectorName, false) {
		params.InspectorName = p.text("inspector_name", in.InspectorName, 1, 120, false)
	}
	if usable(&p, "summary", in.Summary, false) {
		params.Summary = p.text("summary", in.Summary, 1, 2000, true)
	}
	if usable(&p, "overall_grade", in.OverallGrade, false) {
		params.OverallGrade = p.text("overall_grade", in.OverallGrade, 1, 40, false)
	}
	if usable(&p, "report_asset_id", in.ReportAssetID, false) {
		params.ReportAssetID = p.id("report_asset_id", in.ReportAssetID)
	}
	checklist := []checklistItem{}
	if usable(&p, "checklist", in.Checklist, false) {
		if len(in.Checklist.value) > 200 {
			p.add("checklist", "too_many", "At most 200 lines.")
		}
		for i, line := range in.Checklist.value {
			field := index("checklist", i)
			required(&p, field+".section", line.Section)
			required(&p, field+".item", line.Item)
			required(&p, field+".result", line.Result)
			required(&p, field+".note", line.Note)
			var item checklistItem
			if usable(&p, field+".section", line.Section, false) {
				item.Section = deref(p.text(field+".section", line.Section, 1, 80, false))
			}
			if usable(&p, field+".item", line.Item, false) {
				item.Item = deref(p.text(field+".item", line.Item, 1, 160, false))
			}
			if usable(&p, field+".result", line.Result, false) {
				item.Result = deref(p.choice(field+".result", line.Result, checklistResults...))
			}
			if line.Note.has() || line.Note.err != nil {
				item.Note = p.text(field+".note", line.Note, 0, 500, true)
			}
			checklist = append(checklist, item)
		}
	}
	if err := p.err(); err != nil {
		return err
	}
	params.InspectedOn = *inspectedOn
	if params.Checklist, err = json.Marshal(checklist); err != nil {
		return fmt.Errorf("vehicles: encoding the checklist: %w", err)
	}

	var out adminInspection
	err = m.inTx(r.Context(), func(tx pgx.Tx) error {
		ctx, queries := r.Context(), store.New(tx)
		listing, err := lockForStaff(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if !underReview(listing) {
			return errListingNotEditable
		}
		today, err := m.today(ctx, tx)
		if err != nil {
			return err
		}
		if params.InspectedOn.After(today) {
			return apperr.Validation(apperr.Field("inspected_on", "in_future", "The day of the inspection cannot be in the future."))
		}
		if params.ReportAssetID != nil {
			report, err := queries.GetAssetRef(ctx, *params.ReportAssetID)
			switch {
			case errors.Is(err, errNoRows):
				return errAssetNotUsable
			case err != nil:
				return fmt.Errorf("vehicles: reading the inspection report: %w", err)
			case report.ListingID == nil || *report.ListingID != id || report.Purpose != purposeInspectionReport ||
				report.Status != assetReady || !scanPassed(report.ScanStatus):
				return errAssetNotUsable
			}
		}
		inspection, err := queries.InsertInspection(ctx, params)
		if err != nil {
			return fmt.Errorf("vehicles: recording the inspection of listing %s: %w", id, err)
		}
		out = adminInspectionOf(inspection)
		return who.auditedStaff(ctx, tx, actionListingInspectionAdded, audit.TargetListing, id.String(), reason,
			map[string]any{
				"inspection_id": inspection.ID.String(),
				"source":        inspection.Source,
				"inspected_on":  lotview.DateOf(inspection.InspectedOn).String(),
			})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, out)
}

type adminFindingsInput struct {
	Findings opt[[]findingInput] `json:"findings"`
	Reason   opt[string]         `json:"reason"`
}

// setAdminListingFindings replaces the findings of the independent inspection.
// The lot page tells buyers these come from an independent inspection, so the
// server holds them to that: there has to be one on record.
func (m *Module) setAdminListingFindings(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in adminFindingsInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	var p problems
	reason := p.reason(in.Reason)
	required(&p, "findings", in.Findings)
	var findings []finding
	if usable(&p, "findings", in.Findings, false) {
		if len(in.Findings.value) > 100 {
			p.add("findings", "too_many", "At most 100 findings.")
		} else {
			findings = p.parseFindings(in.Findings.value, false)
		}
	}
	if err := p.err(); err != nil {
		return err
	}

	out := struct {
		Findings []adminFinding `json:"findings"`
	}{}
	err = m.inTx(r.Context(), func(tx pgx.Tx) error {
		ctx, queries := r.Context(), store.New(tx)
		listing, err := lockForStaff(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if !underReview(listing) {
			return errListingNotEditable
		}
		if len(findings) > 0 {
			independent, err := queries.HasIndependentInspection(ctx, id)
			if err != nil {
				return fmt.Errorf("vehicles: reading inspections: %w", err)
			}
			if !independent {
				return errInspectionRequired
			}
		}
		all, err := m.loadRelated(ctx, tx, []uuid.UUID{id})
		if err != nil {
			return err
		}
		photos := listingPhotos(all[id])
		var unusable []apperr.FieldError
		for i, f := range findings {
			if f.closeup != nil && !photos[*f.closeup] {
				unusable = append(unusable, apperr.Field(index("findings", i)+".closeup_asset_id", "asset_not_usable", "Is not a photograph of this listing."))
			}
			if f.context != nil && !photos[*f.context] {
				unusable = append(unusable, apperr.Field(index("findings", i)+".context_asset_id", "asset_not_usable", "Is not a photograph of this listing."))
			}
		}
		if len(unusable) > 0 {
			return withFields(errAssetNotUsable, unusable)
		}
		if err := writeFindings(ctx, tx, id, sourceIndependentInspection, findings); err != nil {
			return err
		}
		err = who.auditedStaff(ctx, tx, actionListingFindingsRecorded, audit.TargetListing, id.String(), reason,
			map[string]any{"findings_count": len(findings), "source": sourceIndependentInspection})
		if err != nil {
			return err
		}
		rows, err := queries.ListFindings(ctx, []uuid.UUID{id})
		if err != nil {
			return fmt.Errorf("vehicles: reading findings: %w", err)
		}
		out.Findings = adminFindings(rows)
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, out)
}
