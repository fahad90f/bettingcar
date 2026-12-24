package vehicles

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/secrets"
	"github.com/fahad90f/bettingcar/internal/vehicles/store"
)

// uniqueActiveVehicle is the index that allows one active listing per vehicle. It
// is what refuses the second listing when two sellers submit the same chassis
// number at the same moment.
const uniqueActiveVehicle = "listings_active_vehicle_key"

var draftStepPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

// The longest lists the contract accepts.
const (
	maxFindings       = 60
	maxServiceRecords = 60
	maxDisclosures    = 40
)

// Enumerations of the listing form, value for value as the columns' CHECK
// constraints have them.
var (
	authoritiesToSell    = []string{"registered_owner", "authorised_agent", "dealer_stock"}
	registrationStatuses = []string{"registered", "unregistered", "applied_for"}
	bodyTypes            = []string{"sedan", "hatchback", "suv", "crossover", "pickup", "coupe", "convertible", "wagon", "van", "other"}
	fuelTypes            = []string{"petrol", "diesel", "hybrid", "plug_in_hybrid", "electric", "cng", "lpg", "other"}
	transmissions        = []string{"manual", "automatic", "cvt", "automated_manual", "dual_clutch"}
	drivetrains          = []string{"fwd", "rwd", "awd", "4wd"}
	assemblies           = []string{"local", "imported"}
	declarations         = []string{"none_declared", "declared", "unknown"}
	reserveChoices       = []string{"no_reserve", "reserve"}
	severities           = []string{"info", "minor", "moderate", "major"}
	disclosureKinds      = []string{"accident", "repair", "repaint", "flood", "modification", "lien", "import_history", "other"}
)

func (m *Module) createSellerListing(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	var doc sellerListing
	err = m.inTx(r.Context(), func(tx pgx.Tx) error {
		ctx, queries := r.Context(), store.New(tx)
		listing, err := m.insertDraft(ctx, tx, who, func() (store.Listing, error) {
			return queries.InsertDraftListing(ctx, who.UserID)
		})
		if err != nil {
			return err
		}
		if err := who.audited(ctx, tx, actionListingCreated, audit.TargetListing, listing.ID.String(), nil); err != nil {
			return err
		}
		doc, err = m.sellerListingOf(ctx, tx, listing)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, doc)
}

// insertDraft applies what every new draft is subject to (a suspended seller
// starts none, and an account holds a limited number) and then runs insert. The
// count and the insert are made under the account's own lock, so two requests
// cannot both take the last place.
func (m *Module) insertDraft(ctx context.Context, tx pgx.Tx, who caller, insert func() (store.Listing, error)) (store.Listing, error) {
	queries := store.New(tx)
	if err := queries.LockSellerScope(ctx, "drafts:"+who.UserID.String()); err != nil {
		return store.Listing{}, fmt.Errorf("vehicles: locking the account's drafts: %w", err)
	}
	status, err := sellerStanding(ctx, tx, who.UserID)
	if err != nil {
		return store.Listing{}, err
	}
	if status == sellerSuspended {
		return store.Listing{}, errSellerSuspended
	}
	drafts, err := queries.CountDraftListings(ctx, who.UserID)
	if err != nil {
		return store.Listing{}, fmt.Errorf("vehicles: counting drafts: %w", err)
	}
	if drafts >= maxDrafts {
		return store.Listing{}, errDraftLimitReached
	}
	listing, err := insert()
	if err != nil {
		return store.Listing{}, fmt.Errorf("vehicles: creating the draft: %w", err)
	}
	return listing, nil
}

// lockOwn returns the caller's listing, locked for the transaction, or 404.
func lockOwn(ctx context.Context, tx pgx.Tx, who caller, id uuid.UUID) (store.Listing, error) {
	listing, err := store.New(tx).LockSellerListing(ctx, store.LockSellerListingParams{ID: id, SellerUserID: who.UserID})
	if errors.Is(err, errNoRows) {
		return store.Listing{}, notFound("listing")
	}
	if err != nil {
		return store.Listing{}, fmt.Errorf("vehicles: locking listing %s: %w", id, err)
	}
	return listing, nil
}

// lockForEdit is lockOwn for a change to the listing's details or evidence: the
// listing must still be the seller's to edit, and the client must hold its
// current version. On a version conflict nothing is saved and the answer carries
// the listing as it now stands, so the client can merge.
func (m *Module) lockForEdit(ctx context.Context, tx pgx.Tx, who caller, id uuid.UUID, version int32, statuses ...string) (store.Listing, error) {
	listing, err := lockOwn(ctx, tx, who, id)
	if err != nil {
		return store.Listing{}, err
	}
	allowed := false
	for _, status := range statuses {
		allowed = allowed || listing.Status == status
	}
	if !allowed || listing.FrozenAt != nil {
		return store.Listing{}, errListingNotEditable
	}
	if listing.Version != version {
		current, err := m.sellerListingOf(ctx, tx, listing)
		if err != nil {
			return store.Listing{}, err
		}
		return store.Listing{}, errVersionConflict.WithExtra("current", current)
	}
	return listing, nil
}

// versionOf validates the optimistic lock every change carries.
func (p *problems) versionOf(o opt[int64]) int32 {
	required(p, "version", o)
	if !usable(p, "version", o, false) {
		return 0
	}
	if o.value < 1 || o.value > 1<<31-1 {
		p.add("version", "out_of_range", "Must be the version of the listing you hold.")
		return 0
	}
	return int32(o.value)
}

// The sections of the listing form, as sent. Every property is optional: an
// autosave sends what changed.

type authorityInput struct {
	AuthorityToSell opt[string] `json:"authority_to_sell"`
	OwnersCount     opt[int64]  `json:"owners_count"`
	OwnershipNotes  opt[string] `json:"ownership_notes"`
}

type identificationInput struct {
	ChassisNumber      opt[string] `json:"chassis_number"`
	RegistrationNumber opt[string] `json:"registration_number"`
	RegistrationRegion opt[string] `json:"registration_region"`
	RegistrationYear   opt[int64]  `json:"registration_year"`
	RegistrationStatus opt[string] `json:"registration_status"`
}

type specificationInput struct {
	Make          opt[string] `json:"make"`
	Model         opt[string] `json:"model"`
	Trim          opt[string] `json:"trim"`
	Year          opt[int64]  `json:"year"`
	BodyType      opt[string] `json:"body_type"`
	FuelType      opt[string] `json:"fuel_type"`
	Transmission  opt[string] `json:"transmission"`
	Drivetrain    opt[string] `json:"drivetrain"`
	EngineCC      opt[int64]  `json:"engine_cc"`
	ExteriorColor opt[string] `json:"exterior_color"`
	InteriorColor opt[string] `json:"interior_color"`
	Seats         opt[int64]  `json:"seats"`
	Assembly      opt[string] `json:"assembly"`
	MileageKM     opt[int64]  `json:"mileage_km"`
}

type historyInput struct {
	AccidentHistory       opt[string] `json:"accident_history"`
	LienStatus            opt[string] `json:"lien_status"`
	ServiceHistorySummary opt[string] `json:"service_history_summary"`
	SellerDescription     opt[string] `json:"seller_description"`
	KnownFaultsSummary    opt[string] `json:"known_faults_summary"`
}

type collectionInput struct {
	PickupCity       opt[string] `json:"pickup_city"`
	PickupAddress    opt[string] `json:"pickup_address"`
	ViewingAvailable opt[bool]   `json:"viewing_available"`
	ViewingNotes     opt[string] `json:"viewing_notes"`
}

type reserveInput struct {
	ReserveChoice        opt[string] `json:"reserve_choice"`
	Reserve              opt[string] `json:"reserve"`
	ProposedOpeningBid   opt[string] `json:"proposed_opening_bid"`
	ProposedStartAt      opt[string] `json:"proposed_start_at"`
	ProposedDurationDays opt[int64]  `json:"proposed_duration_days"`
	EstimateSalePrice    opt[string] `json:"estimate_sale_price"`
}

// listingPatch is the contract's SellerListingPatch.
type listingPatch struct {
	Version        opt[int64]               `json:"version"`
	DraftStep      opt[string]              `json:"draft_step"`
	Authority      opt[authorityInput]      `json:"authority"`
	Identification opt[identificationInput] `json:"identification"`
	Specification  opt[specificationInput]  `json:"specification"`
	History        opt[historyInput]        `json:"history"`
	Collection     opt[collectionInput]     `json:"collection"`
	Reserve        opt[reserveInput]        `json:"reserve"`
}

// apply merges the patch into the listing. Only what was sent changes, and null
// clears. A draft may be incomplete and even inconsistent; a value is refused
// only when it could never be valid.
func (m *Module) apply(p *problems, l *store.Listing, in listingPatch) {
	if in.DraftStep.set {
		step := p.text("draft_step", in.DraftStep, 1, 40, false)
		if step != nil && !draftStepPattern.MatchString(*step) {
			p.add("draft_step", "invalid_format", "Must be lower-case letters, digits, dashes and underscores, starting with a letter.")
		}
		l.DraftStep = step
	}
	if usable(p, sectionAuthority, in.Authority, false) {
		a := in.Authority.value
		if a.AuthorityToSell.set {
			l.AuthorityToSell = p.choice("authority.authority_to_sell", a.AuthorityToSell, authoritiesToSell...)
		}
		if a.OwnersCount.set {
			l.OwnersCount = p.integer("authority.owners_count", a.OwnersCount, 1, 50)
		}
		if a.OwnershipNotes.set {
			l.OwnershipNotes = p.text("authority.ownership_notes", a.OwnershipNotes, 1, 1000, true)
		}
	}
	if usable(p, sectionIdentification, in.Identification, false) {
		i := in.Identification.value
		m.applyChassis(p, l, i.ChassisNumber)
		m.applyRegistration(p, l, i.RegistrationNumber)
		if i.RegistrationRegion.set {
			l.RegistrationRegion = p.text("identification.registration_region", i.RegistrationRegion, 1, 80, false)
		}
		if i.RegistrationYear.set {
			l.RegistrationYear = p.integer("identification.registration_year", i.RegistrationYear, 1900, 2100)
		}
		if i.RegistrationStatus.set {
			l.RegistrationStatus = p.choice("identification.registration_status", i.RegistrationStatus, registrationStatuses...)
		}
	}
	if usable(p, sectionSpecification, in.Specification, false) {
		s := in.Specification.value
		if s.Make.set {
			l.Make = p.text("specification.make", s.Make, 1, 40, false)
		}
		if s.Model.set {
			l.Model = p.text("specification.model", s.Model, 1, 60, false)
		}
		if s.Trim.set {
			l.Trim = p.text("specification.trim", s.Trim, 1, 80, false)
		}
		if s.Year.set {
			l.ModelYear = p.integer("specification.year", s.Year, 1900, 2100)
		}
		if s.BodyType.set {
			l.BodyType = p.choice("specification.body_type", s.BodyType, bodyTypes...)
		}
		if s.FuelType.set {
			l.FuelType = p.choice("specification.fuel_type", s.FuelType, fuelTypes...)
		}
		if s.Transmission.set {
			l.Transmission = p.choice("specification.transmission", s.Transmission, transmissions...)
		}
		if s.Drivetrain.set {
			l.Drivetrain = p.choice("specification.drivetrain", s.Drivetrain, drivetrains...)
		}
		if s.EngineCC.set {
			l.EngineCc = p.integer("specification.engine_cc", s.EngineCC, 0, 20000)
		}
		if s.ExteriorColor.set {
			l.ExteriorColor = p.text("specification.exterior_color", s.ExteriorColor, 1, 60, false)
		}
		if s.InteriorColor.set {
			l.InteriorColor = p.text("specification.interior_color", s.InteriorColor, 1, 60, false)
		}
		if s.Seats.set {
			l.Seats = p.integer("specification.seats", s.Seats, 1, 20)
		}
		if s.Assembly.set {
			l.Assembly = p.choice("specification.assembly", s.Assembly, assemblies...)
		}
		if s.MileageKM.set {
			l.MileageKm = p.integer("specification.mileage_km", s.MileageKM, 0, 2_000_000)
		}
	}
	if usable(p, sectionHistory, in.History, false) {
		h := in.History.value
		if h.AccidentHistory.set {
			l.AccidentHistory = p.choice("history.accident_history", h.AccidentHistory, declarations...)
		}
		if h.LienStatus.set {
			l.LienStatus = p.choice("history.lien_status", h.LienStatus, declarations...)
		}
		if h.ServiceHistorySummary.set {
			l.ServiceHistorySummary = p.text("history.service_history_summary", h.ServiceHistorySummary, 1, 2000, true)
		}
		if h.SellerDescription.set {
			l.SellerDescription = p.text("history.seller_description", h.SellerDescription, 1, 4000, true)
		}
		if h.KnownFaultsSummary.set {
			l.KnownFaultsSummary = p.text("history.known_faults_summary", h.KnownFaultsSummary, 1, 2000, true)
		}
	}
	if usable(p, sectionCollection, in.Collection, false) {
		c := in.Collection.value
		if c.PickupCity.set {
			l.PickupCity = p.text("collection.pickup_city", c.PickupCity, 1, 80, false)
		}
		if c.PickupAddress.set {
			l.PickupAddressPrivate = p.text("collection.pickup_address", c.PickupAddress, 5, 300, true)
		}
		if usable(p, "collection.viewing_available", c.ViewingAvailable, false) {
			l.ViewingAvailable = c.ViewingAvailable.value
		}
		if c.ViewingNotes.set {
			l.ViewingNotes = p.text("collection.viewing_notes", c.ViewingNotes, 1, 500, true)
		}
	}
	reserveSent := false
	if usable(p, sectionReserve, in.Reserve, false) {
		v := in.Reserve.value
		currency := m.currency()
		if v.ReserveChoice.set {
			l.ReserveChoice = p.choice("reserve.reserve_choice", v.ReserveChoice, reserveChoices...)
		}
		if v.Reserve.set {
			l.ReserveMinor = p.amount("reserve.reserve", v.Reserve, currency)
			reserveSent = v.Reserve.has()
		}
		if v.ProposedOpeningBid.set {
			l.ProposedOpeningMinor = p.amount("reserve.proposed_opening_bid", v.ProposedOpeningBid, currency)
		}
		if v.ProposedStartAt.set {
			l.ProposedStartAt = p.timestamp("reserve.proposed_start_at", v.ProposedStartAt)
		}
		if v.ProposedDurationDays.set {
			l.ProposedDurationDays = p.integer("reserve.proposed_duration_days", v.ProposedDurationDays, 1, 30)
		}
		if v.EstimateSalePrice.set {
			l.EstimateSaleMinor = p.amount("reserve.estimate_sale_price", v.EstimateSalePrice, currency)
		}
	}
	// A listing without reserve holds no reserve: choosing "no reserve" clears a
	// stored one, and sending one together with that choice contradicts itself.
	if l.ReserveChoice != nil && *l.ReserveChoice == "no_reserve" {
		if reserveSent {
			p.add("reserve.reserve", "not_allowed", "A listing without reserve cannot carry a reserve. Choose \"reserve\", or leave the amount out.")
		}
		l.ReserveMinor = nil
	}
}

// applyChassis stores, clears or keeps the chassis number. The number is
// normalised, encrypted for this row and indexed blind; only its last six
// characters are kept readable.
func (m *Module) applyChassis(p *problems, l *store.Listing, o opt[string]) {
	const field = "identification.chassis_number"
	switch {
	case !o.set:
	case o.err != nil:
		p.invalid(field, o.err)
	case o.null:
		l.VINEncrypted, l.VINHmac, l.VINLast6 = nil, nil, nil
	default:
		normalised, ok := normaliseIdentifier(o.value, 7, 32)
		if !ok || len(o.value) > 32 {
			p.add(field, "invalid_format", "Must be 7 to 32 letters and digits. Spaces and dashes are ignored.")
			return
		}
		l.VINEncrypted = m.seal(normalised, "listings", columnVIN, l.ID)
		l.VINHmac = m.deps.Keyring.BlindIndex(secrets.PurposeVIN, normalised)
		l.VINLast6 = ptr(secrets.Last6(normalised))
	}
}

// applyRegistration stores, clears or keeps the registration number.
func (m *Module) applyRegistration(p *problems, l *store.Listing, o opt[string]) {
	const field = "identification.registration_number"
	switch {
	case !o.set:
	case o.err != nil:
		p.invalid(field, o.err)
	case o.null:
		l.RegistrationNoEncrypted, l.RegistrationNoHmac = nil, nil
	default:
		normalised, ok := normaliseIdentifier(o.value, 2, 20)
		if !ok || len(o.value) > 20 {
			p.add(field, "invalid_format", "Must be 2 to 20 letters and digits. Spaces and dashes are ignored.")
			return
		}
		l.RegistrationNoEncrypted = m.seal(normalised, "listings", columnRegistrationNo, l.ID)
		l.RegistrationNoHmac = m.deps.Keyring.BlindIndex(secrets.PurposeRegistrationNo, normalised)
	}
}

func detailsParams(l store.Listing) store.UpdateListingDetailsParams {
	return store.UpdateListingDetailsParams{
		ID: l.ID, DraftStep: l.DraftStep,
		VINEncrypted: l.VINEncrypted, VINHmac: l.VINHmac, VINLast6: l.VINLast6,
		RegistrationNoEncrypted: l.RegistrationNoEncrypted, RegistrationNoHmac: l.RegistrationNoHmac,
		RegistrationRegion: l.RegistrationRegion, RegistrationYear: l.RegistrationYear, RegistrationStatus: l.RegistrationStatus,
		Make: l.Make, Model: l.Model, Trim: l.Trim, ModelYear: l.ModelYear,
		BodyType: l.BodyType, FuelType: l.FuelType, Transmission: l.Transmission, Drivetrain: l.Drivetrain,
		EngineCc: l.EngineCc, ExteriorColor: l.ExteriorColor, InteriorColor: l.InteriorColor,
		Seats: l.Seats, Assembly: l.Assembly, MileageKm: l.MileageKm,
		AuthorityToSell: l.AuthorityToSell, OwnersCount: l.OwnersCount, OwnershipNotes: l.OwnershipNotes,
		AccidentHistory: l.AccidentHistory, LienStatus: l.LienStatus,
		ServiceHistorySummary: l.ServiceHistorySummary, SellerDescription: l.SellerDescription,
		KnownFaultsSummary: l.KnownFaultsSummary,
		PickupCity:         l.PickupCity, PickupAddressPrivate: l.PickupAddressPrivate,
		ViewingAvailable: l.ViewingAvailable, ViewingNotes: l.ViewingNotes,
		ReserveChoice: l.ReserveChoice, ReserveMinor: l.ReserveMinor,
		ProposedOpeningMinor: l.ProposedOpeningMinor, ProposedStartAt: l.ProposedStartAt,
		ProposedDurationDays: l.ProposedDurationDays, EstimateSaleMinor: l.EstimateSaleMinor,
	}
}

// listingSaved is the contract's SellerListingSaved: the answer to an autosave,
// small on purpose.
type listingSaved struct {
	ID           uuid.UUID    `json:"id"`
	Version      int32        `json:"version"`
	SavedAt      time.Time    `json:"saved_at"`
	Completeness completeness `json:"completeness"`
}

func (m *Module) updateSellerListing(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in listingPatch
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	var p problems
	version := p.versionOf(in.Version)
	if err := p.err(); err != nil {
		return err
	}

	var saved listingSaved
	err = m.inTx(r.Context(), func(tx pgx.Tx) error {
		ctx := r.Context()
		listing, err := m.lockForEdit(ctx, tx, who, id, version, statusDraft, statusChangesRequested)
		if err != nil {
			return err
		}
		m.apply(&p, &listing, in)
		if err := p.err(); err != nil {
			return err
		}
		updated, err := store.New(tx).UpdateListingDetails(ctx, detailsParams(listing))
		if pg.IsUniqueViolation(err, uniqueActiveVehicle) {
			// A listing that is back with the seller for changes still holds its
			// vehicle; it cannot take the chassis number of another active one.
			return errDuplicateVehicle
		}
		if err != nil {
			return fmt.Errorf("vehicles: saving listing %s: %w", id, err)
		}
		all, err := m.loadRelated(ctx, tx, []uuid.UUID{id})
		if err != nil {
			return err
		}
		saved = listingSaved{
			ID: updated.ID, Version: updated.Version, SavedAt: updated.UpdatedAt,
			Completeness: m.assess(updated, all[id]).completeness,
		}
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, saved)
}

func (m *Module) deleteSellerListing(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	err = m.inTx(r.Context(), func(tx pgx.Tx) error {
		ctx := r.Context()
		listing, err := lockOwn(ctx, tx, who, id)
		if err != nil {
			return err
		}
		// A listing that was ever submitted is a record: it is ended, not erased.
		if listing.Status != statusDraft {
			return errListingNotDeletable
		}
		if err := m.media.WithdrawForDeletedDraft(ctx, tx, id, "The draft listing was deleted by its seller."); err != nil {
			return err
		}
		deleted, err := store.New(tx).DeleteDraftListing(ctx, id)
		if err != nil {
			return fmt.Errorf("vehicles: deleting draft %s: %w", id, err)
		}
		if deleted != 1 {
			return errListingNotDeletable
		}
		return who.audited(ctx, tx, actionListingDeleted, audit.TargetListing, id.String(), nil)
	})
	if err != nil {
		return err
	}
	return httpx.OK(w)
}

// The evidence replacements. Each stores the list sent as the seller's own
// statements, in place of the ones stored before, and leaves alone what staff
// recorded: that is not the seller's to change.

type markerInput struct {
	X opt[float64] `json:"x"`
	Y opt[float64] `json:"y"`
}

type findingInput struct {
	Area           opt[string]      `json:"area"`
	Finding        opt[string]      `json:"finding"`
	Severity       opt[string]      `json:"severity"`
	Description    opt[string]      `json:"description"`
	CloseupAssetID opt[string]      `json:"closeup_asset_id"`
	ContextAssetID opt[string]      `json:"context_asset_id"`
	Marker         opt[markerInput] `json:"marker"`
}

type findingsInput struct {
	Version  opt[int64]          `json:"version"`
	Findings opt[[]findingInput] `json:"findings"`
}

// finding is a validated entry of the Condition index, from the seller or from
// staff.
type finding struct {
	area, text, severity string
	description          *string
	closeup, context     *uuid.UUID
	markerX, markerY     *float64
}

// parseFindings validates the entries of a findings request. nullable says
// whether the optional properties may be sent as null, which the seller's form
// allows and the staff form does not.
func (p *problems) parseFindings(inputs []findingInput, nullable bool) []finding {
	findings := make([]finding, 0, len(inputs))
	for i, in := range inputs {
		field := index("findings", i)
		var f finding
		required(p, field+".area", in.Area)
		required(p, field+".finding", in.Finding)
		required(p, field+".severity", in.Severity)
		if usable(p, field+".area", in.Area, false) {
			f.area = deref(p.text(field+".area", in.Area, 1, 120, false))
		}
		if usable(p, field+".finding", in.Finding, false) {
			f.text = deref(p.text(field+".finding", in.Finding, 1, 120, false))
		}
		if usable(p, field+".severity", in.Severity, false) {
			f.severity = deref(p.choice(field+".severity", in.Severity, severities...))
		}
		if usable(p, field+".description", in.Description, nullable) {
			f.description = p.text(field+".description", in.Description, 1, 1000, true)
		}
		if usable(p, field+".closeup_asset_id", in.CloseupAssetID, nullable) {
			f.closeup = p.id(field+".closeup_asset_id", in.CloseupAssetID)
		}
		if usable(p, field+".context_asset_id", in.ContextAssetID, nullable) {
			f.context = p.id(field+".context_asset_id", in.ContextAssetID)
		}
		if usable(p, field+".marker", in.Marker, nullable) {
			marker := in.Marker.value
			required(p, field+".marker.x", marker.X)
			required(p, field+".marker.y", marker.Y)
			xOK := usable(p, field+".marker.x", marker.X, false)
			yOK := usable(p, field+".marker.y", marker.Y, false)
			switch {
			case !xOK || !yOK:
			case marker.X.value < 0 || marker.X.value > 1 || marker.Y.value < 0 || marker.Y.value > 1:
				p.add(field+".marker", "out_of_range", "Is a point on the picture: x and y are between 0 and 1.")
			case f.context == nil:
				p.add(field+".marker", "requires_context", "A marker sits on the context photograph. Send context_asset_id with it.")
			default:
				f.markerX, f.markerY = &marker.X.value, &marker.Y.value
			}
		}
		findings = append(findings, f)
	}
	return findings
}

// listingPhotos returns the photographs of a listing that a finding may point at.
func listingPhotos(rel *related) map[uuid.UUID]bool {
	photos := map[uuid.UUID]bool{}
	for _, row := range rel.assets {
		if asset := row.MediaAsset; asset.Purpose == purposeListingPhoto && !assetGone(asset) {
			photos[asset.ID] = true
		}
	}
	return photos
}

// writeFindings replaces the findings of one source and renumbers the whole index
// so that the seller's statements come first and the inspection's findings after
// them, each in the order they were sent.
func writeFindings(ctx context.Context, tx pgx.Tx, listingID uuid.UUID, source string, findings []finding) error {
	queries := store.New(tx)
	if err := queries.DeleteFindingsBySource(ctx, store.DeleteFindingsBySourceParams{ListingID: listingID, Source: source}); err != nil {
		return fmt.Errorf("vehicles: replacing findings: %w", err)
	}
	// What stays steps aside while positions are reassigned.
	other := sourceIndependentInspection
	if source == sourceIndependentInspection {
		other = sourceSellerStatement
	}
	if err := queries.ParkFindingsBySource(ctx, store.ParkFindingsBySourceParams{ListingID: listingID, Source: other}); err != nil {
		return fmt.Errorf("vehicles: renumbering findings: %w", err)
	}
	kept, err := queries.CountFindingsBySource(ctx, store.CountFindingsBySourceParams{ListingID: listingID, Source: other})
	if err != nil {
		return fmt.Errorf("vehicles: counting findings: %w", err)
	}
	// The seller's block starts at 1; the inspection's follows it.
	first, keptAfter := int32(1), int32(len(findings))
	if source == sourceIndependentInspection {
		first, keptAfter = int32(kept)+1, 0
	}
	for i, f := range findings {
		err := queries.InsertFinding(ctx, store.InsertFindingParams{
			ListingID: listingID, Seq: first + int32(i), Area: f.area, Finding: f.text, Severity: f.severity,
			Description: f.description, Source: source,
			CloseupAssetID: f.closeup, ContextAssetID: f.context, MarkerX: f.markerX, MarkerY: f.markerY,
		})
		if err != nil {
			return fmt.Errorf("vehicles: storing finding %d: %w", i+1, err)
		}
	}
	err = queries.NumberFindingsBySource(ctx, store.NumberFindingsBySourceParams{After: keptAfter, ListingID: listingID, Source: other})
	if err != nil {
		return fmt.Errorf("vehicles: renumbering findings: %w", err)
	}
	return nil
}

type findingsSaved struct {
	Version      int32           `json:"version"`
	SavedAt      time.Time       `json:"saved_at"`
	Completeness completeness    `json:"completeness"`
	Findings     []sellerFinding `json:"findings"`
}

func (m *Module) replaceListingFindings(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in findingsInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	var p problems
	version := p.versionOf(in.Version)
	required(&p, "findings", in.Findings)
	var findings []finding
	if usable(&p, "findings", in.Findings, false) {
		if len(in.Findings.value) > maxFindings {
			p.add("findings", "too_many", fmt.Sprintf("At most %d findings.", maxFindings))
		} else {
			findings = p.parseFindings(in.Findings.value, true)
		}
	}
	if err := p.err(); err != nil {
		return err
	}

	var saved findingsSaved
	err = m.inTx(r.Context(), func(tx pgx.Tx) error {
		ctx := r.Context()
		listing, err := m.lockForEdit(ctx, tx, who, id, version, statusDraft, statusChangesRequested)
		if err != nil {
			return err
		}
		all, err := m.loadRelated(ctx, tx, []uuid.UUID{id})
		if err != nil {
			return err
		}
		photos := listingPhotos(all[id])
		for i, f := range findings {
			if f.closeup != nil && !photos[*f.closeup] {
				p.add(index("findings", i)+".closeup_asset_id", "invalid_asset", "Must be a photograph uploaded to this listing.")
			}
			if f.context != nil && !photos[*f.context] {
				p.add(index("findings", i)+".context_asset_id", "invalid_asset", "Must be a photograph uploaded to this listing.")
			}
		}
		if err := p.err(); err != nil {
			return err
		}
		if err := writeFindings(ctx, tx, id, sourceSellerStatement, findings); err != nil {
			return err
		}
		updated, rel, err := m.afterEvidenceChange(ctx, tx, listing)
		if err != nil {
			return err
		}
		saved = findingsSaved{
			Version: updated.Version, SavedAt: updated.UpdatedAt,
			Completeness: m.assess(updated, rel).completeness,
			Findings:     sellerFindings(rel.findings, true),
		}
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, saved)
}

// afterEvidenceChange moves the listing's version on, because the one optimistic
// lock covers the evidence too, and reads back what the listing now holds.
func (m *Module) afterEvidenceChange(ctx context.Context, tx pgx.Tx, listing store.Listing) (store.Listing, *related, error) {
	updated, err := store.New(tx).BumpListingVersion(ctx, listing.ID)
	if err != nil {
		return store.Listing{}, nil, fmt.Errorf("vehicles: updating the version of listing %s: %w", listing.ID, err)
	}
	all, err := m.loadRelated(ctx, tx, []uuid.UUID{listing.ID})
	if err != nil {
		return store.Listing{}, nil, err
	}
	return updated, all[listing.ID], nil
}

// today is the current calendar day in the market's time zone, by the database
// clock, as the UTC midnight a date column holds.
func (m *Module) today(ctx context.Context, q pg.DBTX) (time.Time, error) {
	now, err := pg.ClockNow(ctx, q)
	if err != nil {
		return time.Time{}, fmt.Errorf("vehicles: reading the database clock: %w", err)
	}
	if location := m.deps.Market.Location(); location != nil {
		now = now.In(location)
	}
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC), nil
}

type serviceRecordInput struct {
	ServicedOn      opt[string] `json:"serviced_on"`
	OdometerKM      opt[int64]  `json:"odometer_km"`
	Provider        opt[string] `json:"provider"`
	Summary         opt[string] `json:"summary"`
	EvidenceAssetID opt[string] `json:"evidence_asset_id"`
}

type serviceRecordsInput struct {
	Version        opt[int64]                `json:"version"`
	ServiceRecords opt[[]serviceRecordInput] `json:"service_records"`
}

type serviceRecordsSaved struct {
	Version        int32                 `json:"version"`
	SavedAt        time.Time             `json:"saved_at"`
	Completeness   completeness          `json:"completeness"`
	ServiceRecords []sellerServiceRecord `json:"service_records"`
}

func (m *Module) replaceListingServiceRecords(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in serviceRecordsInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	var p problems
	version := p.versionOf(in.Version)
	required(&p, "service_records", in.ServiceRecords)
	var records []store.InsertServiceRecordParams
	if usable(&p, "service_records", in.ServiceRecords, false) {
		if len(in.ServiceRecords.value) > maxServiceRecords {
			p.add("service_records", "too_many", fmt.Sprintf("At most %d service records.", maxServiceRecords))
		}
		for i, record := range in.ServiceRecords.value {
			field := index("service_records", i)
			required(&p, field+".summary", record.Summary)
			params := store.InsertServiceRecordParams{ListingID: id, Source: sourceSellerStatement}
			if usable(&p, field+".summary", record.Summary, false) {
				params.Summary = deref(p.text(field+".summary", record.Summary, 1, 500, true))
			}
			if record.ServicedOn.set {
				params.ServicedOn = p.date(field+".serviced_on", record.ServicedOn)
			}
			if record.OdometerKM.set {
				params.OdometerKm = p.integer(field+".odometer_km", record.OdometerKM, 0, 2_000_000)
			}
			if record.Provider.set {
				params.Provider = p.text(field+".provider", record.Provider, 1, 120, false)
			}
			if record.EvidenceAssetID.set {
				params.EvidenceAssetID = p.id(field+".evidence_asset_id", record.EvidenceAssetID)
			}
			records = append(records, params)
		}
	}
	if err := p.err(); err != nil {
		return err
	}

	var saved serviceRecordsSaved
	err = m.inTx(r.Context(), func(tx pgx.Tx) error {
		ctx, queries := r.Context(), store.New(tx)
		listing, err := m.lockForEdit(ctx, tx, who, id, version, statusDraft, statusChangesRequested)
		if err != nil {
			return err
		}
		all, err := m.loadRelated(ctx, tx, []uuid.UUID{id})
		if err != nil {
			return err
		}
		today, err := m.today(ctx, tx)
		if err != nil {
			return err
		}
		assets := all[id].assetsByID()
		for i, record := range records {
			field := index("service_records", i)
			if record.ServicedOn != nil && record.ServicedOn.After(today) {
				p.add(field+".serviced_on", "in_future", "Cannot be in the future.")
			}
			if record.EvidenceAssetID != nil {
				asset, found := assets[*record.EvidenceAssetID]
				if !found || asset.Purpose != purposeServiceEvidence || assetGone(asset) {
					p.add(field+".evidence_asset_id", "invalid_asset", "Must be service evidence uploaded to this listing.")
				}
			}
		}
		if err := p.err(); err != nil {
			return err
		}
		if err := queries.DeleteSellerServiceRecords(ctx, id); err != nil {
			return fmt.Errorf("vehicles: replacing service records: %w", err)
		}
		for i, record := range records {
			if err := queries.InsertServiceRecord(ctx, record); err != nil {
				return fmt.Errorf("vehicles: storing service record %d: %w", i+1, err)
			}
		}
		updated, rel, err := m.afterEvidenceChange(ctx, tx, listing)
		if err != nil {
			return err
		}
		saved = serviceRecordsSaved{
			Version: updated.Version, SavedAt: updated.UpdatedAt,
			Completeness:   m.assess(updated, rel).completeness,
			ServiceRecords: sellerServiceRecords(rel.records, true),
		}
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, saved)
}

type disclosureInput struct {
	Kind        opt[string] `json:"kind"`
	OccurredOn  opt[string] `json:"occurred_on"`
	Description opt[string] `json:"description"`
}

type disclosuresInput struct {
	Version     opt[int64]             `json:"version"`
	Disclosures opt[[]disclosureInput] `json:"disclosures"`
}

type disclosuresSaved struct {
	Version      int32              `json:"version"`
	SavedAt      time.Time          `json:"saved_at"`
	Completeness completeness       `json:"completeness"`
	Disclosures  []sellerDisclosure `json:"disclosures"`
}

func (m *Module) replaceListingDisclosures(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in disclosuresInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	var p problems
	version := p.versionOf(in.Version)
	required(&p, "disclosures", in.Disclosures)
	var disclosures []store.InsertDisclosureParams
	if usable(&p, "disclosures", in.Disclosures, false) {
		if len(in.Disclosures.value) > maxDisclosures {
			p.add("disclosures", "too_many", fmt.Sprintf("At most %d disclosures.", maxDisclosures))
		}
		for i, disclosure := range in.Disclosures.value {
			field := index("disclosures", i)
			required(&p, field+".kind", disclosure.Kind)
			required(&p, field+".description", disclosure.Description)
			params := store.InsertDisclosureParams{ListingID: id, Source: sourceSellerStatement}
			if usable(&p, field+".kind", disclosure.Kind, false) {
				params.Kind = deref(p.choice(field+".kind", disclosure.Kind, disclosureKinds...))
			}
			if usable(&p, field+".description", disclosure.Description, false) {
				params.Description = deref(p.text(field+".description", disclosure.Description, 1, 1000, true))
			}
			if disclosure.OccurredOn.set {
				params.OccurredOn = p.date(field+".occurred_on", disclosure.OccurredOn)
			}
			disclosures = append(disclosures, params)
		}
	}
	if err := p.err(); err != nil {
		return err
	}

	var saved disclosuresSaved
	err = m.inTx(r.Context(), func(tx pgx.Tx) error {
		ctx, queries := r.Context(), store.New(tx)
		listing, err := m.lockForEdit(ctx, tx, who, id, version, statusDraft, statusChangesRequested)
		if err != nil {
			return err
		}
		today, err := m.today(ctx, tx)
		if err != nil {
			return err
		}
		for i, disclosure := range disclosures {
			if disclosure.OccurredOn != nil && disclosure.OccurredOn.After(today) {
				p.add(index("disclosures", i)+".occurred_on", "in_future", "Cannot be in the future.")
			}
		}
		if err := p.err(); err != nil {
			return err
		}
		if err := queries.DeleteSellerDisclosures(ctx, id); err != nil {
			return fmt.Errorf("vehicles: replacing disclosures: %w", err)
		}
		for i, disclosure := range disclosures {
			if err := queries.InsertDisclosure(ctx, disclosure); err != nil {
				return fmt.Errorf("vehicles: storing disclosure %d: %w", i+1, err)
			}
		}
		updated, rel, err := m.afterEvidenceChange(ctx, tx, listing)
		if err != nil {
			return err
		}
		saved = disclosuresSaved{
			Version: updated.Version, SavedAt: updated.UpdatedAt,
			Completeness: m.assess(updated, rel).completeness,
			Disclosures:  sellerDisclosures(rel.disclosures, true),
		}
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, saved)
}
