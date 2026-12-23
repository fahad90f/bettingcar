package vehicles

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/fees"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/vehicles/store"
)

// previewFields maps the public facts lotview requires to where the seller
// enters them in the listing form.
var previewFields = map[string]string{
	"vehicle.make":                "specification.make",
	"vehicle.model":               "specification.model",
	"vehicle.year":                "specification.year",
	"vehicle.body_type":           "specification.body_type",
	"vehicle.fuel_type":           "specification.fuel_type",
	"vehicle.transmission":        "specification.transmission",
	"vehicle.exterior_color":      "specification.exterior_color",
	"vehicle.mileage_km":          "specification.mileage_km",
	"vehicle.registration_status": "identification.registration_status",
	"vehicle.pickup_city":         "collection.pickup_city",
	"history.authority_to_sell":   "authority.authority_to_sell",
	"history.accident_history":    "history.accident_history",
	"history.lien_status":         "history.lien_status",
	"seller.seller_type":          "authority.seller_profile",
}

// previewListing answers with the lot page as buyers would see it. The page is
// built by lotview from the public columns alone; this handler adds nothing to
// it. It only establishes that the listing is the caller's.
func (m *Module) previewListing(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	listing, err := ownListing(r, m.deps.Pool, who)
	if err != nil {
		return err
	}
	ctx := r.Context()
	preview, err := m.lots.PreviewByListing(ctx, m.deps.Pool, listing.ID)
	if incompleteErr, isIncomplete := errors.AsType[*lotview.IncompleteError](err); isIncomplete {
		if listing.FrozenAt != nil {
			// A published lot that cannot be shown is a fault in the data, not
			// something the seller can correct.
			return fmt.Errorf("vehicles: previewing published listing %s: %w", listing.ID, err)
		}
		all, err := m.loadRelated(ctx, m.deps.Pool, []uuid.UUID{listing.ID})
		if err != nil {
			return err
		}
		result := m.assess(listing, all[listing.ID])
		known := map[string]apperr.FieldError{}
		for _, fieldError := range result.errors {
			known[fieldError.Field] = fieldError
		}
		// Only what the public page itself lacks is reported: a preview needs far
		// less than a submission does.
		var lacking []apperr.FieldError
		for _, fact := range incompleteErr.Missing {
			field, mapped := previewFields[fact]
			switch {
			case !mapped:
				lacking = append(lacking, apperr.Field(sectionSpecification+"."+fact, "required", "Is needed before the page can be shown."))
			case field == "authority.seller_profile":
				lacking = append(lacking, apperr.Field(field, "required", "Save your seller profile first: the page says whether an individual or a dealer is selling."))
			default:
				if fieldError, found := known[field]; found {
					lacking = append(lacking, fieldError)
				} else {
					lacking = append(lacking, apperr.Field(field, "required", "Is needed before the page can be shown."))
				}
			}
		}
		result.errors = lacking
		return incomplete(http.StatusConflict, result)
	}
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, preview)
}

type estimateInput struct {
	SalePrice opt[string] `json:"sale_price"`
}

// costLine is the contract's CostLine.
type costLine struct {
	Code      string       `json:"code"`
	Label     string       `json:"label"`
	Direction string       `json:"direction"`
	Amount    money.Amount `json:"amount"`
	Detail    *string      `json:"detail"`
}

type feeScheduleRef struct {
	Code     string `json:"code"`
	Version  int    `json:"version"`
	Label    string `json:"label"`
	IsSample bool   `json:"is_sample"`
}

// proceedsBreakdown is the contract's SellerProceedsBreakdown.
type proceedsBreakdown struct {
	SalePrice     money.Amount   `json:"sale_price"`
	Commission    money.Amount   `json:"commission"`
	FixedFees     money.Amount   `json:"fixed_fees"`
	Taxes         money.Amount   `json:"taxes"`
	NetProceeds   money.Amount   `json:"net_proceeds"`
	Lines         []costLine     `json:"lines"`
	ExcludedCosts []string       `json:"excluded_costs"`
	FeeSchedule   feeScheduleRef `json:"fee_schedule"`
}

// estimateListingProceeds runs the one fee calculator, the code that will issue
// the seller statement, with the schedule that applies to the listing: the one its
// auction was published with, or the current one until then. Nothing is stored.
func (m *Module) estimateListingProceeds(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	listing, err := ownListing(r, m.deps.Pool, who)
	if err != nil {
		return err
	}
	var in estimateInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	var p problems
	required(&p, "sale_price", in.SalePrice)
	var price *int64
	if usable(&p, "sale_price", in.SalePrice, false) {
		price = p.amount("sale_price", in.SalePrice, m.currency())
	}
	if err := p.err(); err != nil {
		return err
	}

	ctx := r.Context()
	schedule, err := m.scheduleFor(ctx, m.deps.Pool, listing.ID)
	if err != nil {
		return err
	}
	breakdown, err := fees.Seller(schedule, *price)
	if err != nil {
		return fmt.Errorf("vehicles: estimating proceeds: %w", err)
	}
	currency := schedule.Currency
	out := proceedsBreakdown{
		SalePrice:     money.FromMinor(breakdown.HammerMinor, currency),
		Commission:    money.FromMinor(breakdown.CommissionMinor, currency),
		FixedFees:     money.FromMinor(breakdown.FixedFeesMinor, currency),
		Taxes:         money.FromMinor(breakdown.TaxMinor, currency),
		NetProceeds:   money.FromMinor(breakdown.NetMinor, currency),
		Lines:         make([]costLine, 0, len(breakdown.Lines)),
		ExcludedCosts: append([]string{}, schedule.ExcludedCosts...),
		FeeSchedule:   feeScheduleRef{Code: schedule.Code, Version: schedule.Version, Label: schedule.Label, IsSample: schedule.IsSample},
	}
	for _, line := range breakdown.Lines {
		out.Lines = append(out.Lines, costLine{
			Code: line.Code, Label: line.Label, Direction: line.Direction,
			Amount: money.FromMinor(line.AmountMinor, currency), Detail: trimmed(&line.Detail),
		})
	}
	return httpx.JSON(w, http.StatusOK, out)
}

// scheduleFor returns the fee schedule that applies to a listing: the one frozen
// on its published auction, or the one new auctions are published under.
func (m *Module) scheduleFor(ctx context.Context, q pg.DBTX, listingID uuid.UUID) (fees.Schedule, error) {
	auctions, err := store.New(q).ListAuctionsOfListings(ctx, []uuid.UUID{listingID})
	if err != nil {
		return fees.Schedule{}, fmt.Errorf("vehicles: reading the auction of listing %s: %w", listingID, err)
	}
	for _, auction := range auctions {
		if auction.Published && auction.FeeScheduleID != nil {
			schedule, err := market.FeeScheduleByID(ctx, q, *auction.FeeScheduleID)
			if err != nil {
				return fees.Schedule{}, fmt.Errorf("vehicles: reading the auction's fee schedule: %w", err)
			}
			return schedule, nil
		}
	}
	schedule, err := market.CurrentFeeSchedule(ctx, q, m.currency())
	if err != nil {
		return fees.Schedule{}, fmt.Errorf("vehicles: reading the fee schedule in force: %w", err)
	}
	return schedule, nil
}

// submitInput is the contract's SubmitListingInput.
type submitInput struct {
	Version                  opt[int64]  `json:"version"`
	AcceptSellerTermsVersion opt[string] `json:"accept_seller_terms_version"`
}

func (m *Module) submitListing(w http.ResponseWriter, r *http.Request) error {
	return m.submit(w, r, statusDraft, audit.ActionListingSubmitted)
}

func (m *Module) resubmitListing(w http.ResponseWriter, r *http.Request) error {
	return m.submit(w, r, statusChangesRequested, actionListingResubmitted)
}

// submit hands a listing to staff: for the first time from a draft, or again
// after the changes a reviewer asked for. Everything that makes a submission
// acceptable is checked here, under the listing's lock, and the transition, the
// terms acceptance, the audit entry and the notification commit together.
func (m *Module) submit(w http.ResponseWriter, r *http.Request, from, action string) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in submitInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	var p problems
	version := p.versionOf(in.Version)
	accepted := ""
	if in.AcceptSellerTermsVersion.set && !in.AcceptSellerTermsVersion.null {
		if in.AcceptSellerTermsVersion.err != nil {
			p.invalid("accept_seller_terms_version", in.AcceptSellerTermsVersion.err)
		}
		accepted = in.AcceptSellerTermsVersion.value
	}
	if err := p.err(); err != nil {
		return err
	}

	var doc sellerListing
	err = m.inTx(r.Context(), func(tx pgx.Tx) error {
		ctx, queries := r.Context(), store.New(tx)
		listing, err := m.lockForEdit(ctx, tx, who, id, version, from)
		if err != nil {
			return err
		}
		if err := requireSubmittedProfile(ctx, tx, who.UserID); err != nil {
			return err
		}
		terms, err := market.CurrentTerms(ctx, tx, market.KindSellerTerms)
		if err != nil {
			return fmt.Errorf("vehicles: reading the seller terms in force: %w", err)
		}
		switch {
		case accepted == "":
			return errTermsAcceptanceRequired
		case accepted != terms.Version:
			return errTermsVersionMismatch
		}

		all, err := m.loadRelated(ctx, tx, []uuid.UUID{id})
		if err != nil {
			return err
		}
		if result := m.assess(listing, all[id]); !result.completeness.Complete {
			return incomplete(http.StatusUnprocessableEntity, result)
		}

		// A vehicle is listed once at a time, under any account. The lookup
		// answers the common case; the unique index answers the race.
		_, err = queries.FindActiveListingOfVehicle(ctx, store.FindActiveListingOfVehicleParams{VINHmac: listing.VINHmac, ListingID: id})
		switch {
		case err == nil:
			return errDuplicateVehicle
		case !errors.Is(err, errNoRows):
			return fmt.Errorf("vehicles: looking for another listing of the vehicle: %w", err)
		}
		submitted, err := queries.MarkListingSubmitted(ctx, store.MarkListingSubmittedParams{ID: id, SellerTermsVersionID: &terms.ID})
		if pg.IsUniqueViolation(err, uniqueActiveVehicle) {
			return errDuplicateVehicle
		}
		if err != nil {
			return fmt.Errorf("vehicles: submitting listing %s: %w", id, err)
		}

		err = queries.RecordTermsAcceptance(ctx, store.RecordTermsAcceptanceParams{
			UserID: who.UserID, TermsVersionID: terms.ID, IP: addrOrNil(who.ip), UserAgent: clip(who.userAgent, 400),
		})
		if err != nil {
			return fmt.Errorf("vehicles: recording the acceptance of the seller terms: %w", err)
		}
		err = who.audited(ctx, tx, action, audit.TargetListing, id.String(), map[string]any{
			"revision":             submitted.Revision,
			"seller_terms_version": terms.Version,
		})
		if err != nil {
			return err
		}
		err = notify.Enqueue(ctx, tx, notify.Notice{
			UserID:    who.UserID,
			Type:      notify.ListingSubmitted,
			DedupeKey: fmt.Sprintf("%s:%d", id, submitted.Revision),
			Link:      listingLink(id),
			Data:      map[string]any{"listing_id": id.String(), "vehicle_title": partialTitle(submitted)},
		})
		if err != nil {
			return err
		}
		doc, err = m.sellerListingOf(ctx, tx, submitted)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, doc)
}

// listingLink is where a notification about a listing takes its seller.
func listingLink(id uuid.UUID) string { return "/selling/listings/" + id.String() }

func addrOrNil(addr netip.Addr) *netip.Addr {
	if !addr.IsValid() {
		return nil
	}
	plain := addr.Unmap().WithZone("")
	return &plain
}

// clip shortens s to at most n bytes without cutting a character in half, and
// returns nil for nothing.
func clip(s string, n int) *string {
	if s == "" {
		return nil
	}
	for len(s) > n {
		s = s[:len(s)-1]
		for len(s) > 0 && s[len(s)-1]&0xC0 == 0x80 {
			s = s[:len(s)-1]
		}
	}
	return &s
}

func (m *Module) withdrawListing(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var doc sellerListing
	err = m.inTx(r.Context(), func(tx pgx.Tx) error {
		ctx := r.Context()
		listing, err := lockOwn(ctx, tx, who, id)
		if err != nil {
			return err
		}
		// Once the auction is published bidders may be relying on the lot: from
		// then on only staff can end it, with a cancellation of its own.
		if !withdrawable(listing.Status) || listing.FrozenAt != nil {
			return errListingNotWithdrawable
		}
		withdrawn, err := store.New(tx).MarkListingWithdrawn(ctx, store.MarkListingWithdrawnParams{
			ID: id, ClosedReason: ptr("Withdrawn by the seller."),
		})
		if err != nil {
			return fmt.Errorf("vehicles: withdrawing listing %s: %w", id, err)
		}
		err = who.audited(ctx, tx, actionListingWithdrawn, audit.TargetListing, id.String(),
			map[string]any{"from_status": listing.Status, "revision": listing.Revision})
		if err != nil {
			return err
		}
		doc, err = m.sellerListingOf(ctx, tx, withdrawn)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, doc)
}

// relistListing starts a new draft for the vehicle of a listing that has ended.
// The old listing is a record and is not changed; the new one carries what
// describes the vehicle and nothing that belonged to the old submission.
func (m *Module) relistListing(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var doc sellerListing
	err = m.inTx(r.Context(), func(tx pgx.Tx) error {
		ctx, queries := r.Context(), store.New(tx)
		ended, err := lockOwn(ctx, tx, who, id)
		if err != nil {
			return err
		}
		all, err := m.loadRelated(ctx, tx, []uuid.UUID{id})
		if err != nil {
			return err
		}
		if !relistable(ended.Status, all[id]) {
			return errListingNotRelistable
		}
		draft, err := m.insertDraft(ctx, tx, who, func() (store.Listing, error) {
			return queries.InsertRelistedDraft(ctx, id)
		})
		if err != nil {
			return err
		}
		// The numbers are bound to the row they were encrypted for, so they are
		// opened for the old listing and sealed again for the new one.
		identifiers := store.SetListingIdentifiersParams{ID: draft.ID}
		if ended.VINEncrypted != nil {
			chassis, err := m.open(ended.VINEncrypted, "listings", columnVIN, ended.ID)
			if err != nil {
				return err
			}
			identifiers.VINEncrypted = m.seal(chassis, "listings", columnVIN, draft.ID)
		}
		if ended.RegistrationNoEncrypted != nil {
			registration, err := m.open(ended.RegistrationNoEncrypted, "listings", columnRegistrationNo, ended.ID)
			if err != nil {
				return err
			}
			identifiers.RegistrationNoEncrypted = m.seal(registration, "listings", columnRegistrationNo, draft.ID)
		}
		if err := queries.SetListingIdentifiers(ctx, identifiers); err != nil {
			return fmt.Errorf("vehicles: storing the identifiers of draft %s: %w", draft.ID, err)
		}
		draft.VINEncrypted, draft.RegistrationNoEncrypted = identifiers.VINEncrypted, identifiers.RegistrationNoEncrypted

		copies, err := m.media.CopyForRelisting(ctx, tx, id, draft.ID)
		if err != nil {
			return err
		}
		if err := copyEvidence(ctx, queries, id, draft.ID, copies); err != nil {
			return err
		}
		err = who.audited(ctx, tx, actionListingRelisted, audit.TargetListing, id.String(),
			map[string]any{"new_listing_id": draft.ID.String(), "from_status": ended.Status})
		if err != nil {
			return err
		}
		err = who.audited(ctx, tx, actionListingCreated, audit.TargetListing, draft.ID.String(),
			map[string]any{"relisted_from_listing_id": id.String(), "uploads_copied": len(copies)})
		if err != nil {
			return err
		}
		doc, err = m.sellerListingOf(ctx, tx, draft)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, doc)
}

// copyEvidence carries the seller's own statements over to a relisted draft and
// points them at the copies of their photographs and documents.
func copyEvidence(ctx context.Context, queries *store.Queries, from, to uuid.UUID, copies map[uuid.UUID]uuid.UUID) error {
	if err := queries.CopySellerFindings(ctx, store.CopySellerFindingsParams{ToListingID: to, FromListingID: from}); err != nil {
		return fmt.Errorf("vehicles: copying findings: %w", err)
	}
	if err := queries.CopySellerServiceRecords(ctx, store.CopySellerServiceRecordsParams{ToListingID: to, FromListingID: from}); err != nil {
		return fmt.Errorf("vehicles: copying service records: %w", err)
	}
	if err := queries.CopySellerDisclosures(ctx, store.CopySellerDisclosuresParams{ToListingID: to, FromListingID: from}); err != nil {
		return fmt.Errorf("vehicles: copying disclosures: %w", err)
	}
	oldIDs, newIDs := make([]uuid.UUID, 0, len(copies)), make([]uuid.UUID, 0, len(copies))
	for oldID, newID := range copies {
		oldIDs, newIDs = append(oldIDs, oldID), append(newIDs, newID)
	}
	if err := queries.RemapFindingAssets(ctx, store.RemapFindingAssetsParams{NewIds: newIDs, OldIds: oldIDs, ListingID: to}); err != nil {
		return fmt.Errorf("vehicles: pointing findings at the copied photographs: %w", err)
	}
	if err := queries.ClearOrphanMarkers(ctx, to); err != nil {
		return fmt.Errorf("vehicles: clearing markers without a photograph: %w", err)
	}
	if err := queries.RemapServiceEvidence(ctx, store.RemapServiceEvidenceParams{NewIds: newIDs, OldIds: oldIDs, ListingID: to}); err != nil {
		return fmt.Errorf("vehicles: pointing service records at the copied evidence: %w", err)
	}
	return nil
}
