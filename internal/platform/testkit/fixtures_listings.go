package testkit

import (
	"context"
	"crypto/rand"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/secrets"
)

// Listing statuses a fixture can create directly. The later ones (in_auction,
// completed, cancelled) come about through an auction.
const (
	ListingDraft            = "draft"
	ListingSubmitted        = "submitted"
	ListingChangesRequested = "changes_requested"
	ListingApproved         = "approved"
	ListingRejected         = "rejected"
)

// ListingOptions describes the listing to insert. The zero value is an approved
// listing of a 2022 Honda Civic RS in Lahore with 38,400 km and no reserve: the
// vehicle of the demo's acceptance lot.
type ListingOptions struct {
	// Status is one of the Listing constants; ListingApproved when empty.
	Status string

	Make      string
	Model     string
	Trim      string
	ModelYear int
	MileageKM int
	// PickupCity is the public collection city.
	PickupCity string

	// ReserveMinor is the seller's confidential reserve in minor units. Zero means
	// the listing is declared "no reserve".
	ReserveMinor int64
}

// Listing is a seller's submission made by a fixture.
type Listing struct {
	ID        uuid.UUID
	SellerID  uuid.UUID
	Status    string
	Make      string
	Model     string
	Trim      string
	ModelYear int
	// VIN and RegistrationNo are the confidential values the fixture stored
	// encrypted (see FieldAAD), with their blind indexes and display suffixes.
	VIN            string
	RegistrationNo string
}

func (o ListingOptions) withDefaults() ListingOptions {
	if o.Status == "" {
		o.Status = ListingApproved
	}
	if o.Make == "" {
		o.Make, o.Model, o.Trim = "Honda", "Civic", "RS"
	}
	if o.ModelYear == 0 {
		o.ModelYear = 2022
	}
	if o.MileageKM == 0 {
		o.MileageKM = 38400
	}
	if o.PickupCity == "" {
		o.PickupCity = "Lahore"
	}
	return o
}

// Listing inserts a listing for the seller with a complete specification and its
// own vehicle: every call uses a new chassis number, so the one-active-listing-
// per-vehicle index never stands in the way.
//
// A listing that has been reviewed (approved, changes requested or rejected) also
// gets its listing_reviews row, written by a supporting reviewer.
func (db *DB) Listing(t testing.TB, seller User, opts ListingOptions) Listing {
	t.Helper()
	opts = opts.withDefaults()
	submitted, decision := true, ""
	switch opts.Status {
	case ListingDraft:
		submitted = false
	case ListingSubmitted:
	case ListingApproved, ListingChangesRequested, ListingRejected:
		decision = opts.Status
	default:
		t.Fatalf("testkit: Listing: status %q cannot be created directly; use a Listing constant, or an auction fixture for the later statuses", opts.Status)
	}

	listing := Listing{
		ID: uuid.New(), SellerID: seller.ID, Status: opts.Status,
		Make: opts.Make, Model: opts.Model, Trim: opts.Trim, ModelYear: opts.ModelYear,
		VIN:            randomFrom("ABCDEFGHJKLMNPRSTUVWXYZ0123456789", 17),
		RegistrationNo: "LE" + randomFrom("ABCDEFGHJKLMNPRSTUVWXYZ", 1) + "-" + uniqueDigits(4),
	}
	var reviewer User
	if decision != "" {
		reviewer = db.supportingStaff(t, authz.RoleReviewer)
	}

	db.inTx(t, "Listing", func(ctx context.Context, tx pgx.Tx) error {
		sellerTerms, err := market.CurrentTerms(ctx, tx, market.KindSellerTerms)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, insertListingSQL, pgx.NamedArgs{
			"id":            listing.ID,
			"seller":        seller.ID,
			"status":        opts.Status,
			"submitted":     submitted,
			"approved":      opts.Status == ListingApproved,
			"reviewer":      nullableID(reviewer.ID),
			"vin_encrypted": db.seal(listing.VIN, "listings", "vin", listing.ID),
			"vin_hmac":      db.Keyring.BlindIndex(secrets.PurposeVIN, listing.VIN),
			"vin_last6":     secrets.Last6(listing.VIN),
			"reg_encrypted": db.seal(listing.RegistrationNo, "listings", "registration_no", listing.ID),
			"reg_hmac":      db.Keyring.BlindIndex(secrets.PurposeRegistrationNo, listing.RegistrationNo),
			"make":          opts.Make,
			"model":         opts.Model,
			"trim":          opts.Trim,
			"model_year":    opts.ModelYear,
			"mileage_km":    opts.MileageKM,
			"pickup_city":   opts.PickupCity,
			"reserve_minor": nullableAmount(opts.ReserveMinor),
			"seller_terms":  sellerTerms.ID,
		})
		if err != nil || decision == "" {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO listing_reviews (listing_id, revision, reviewer_id, decision, reason, items)
			VALUES ($1, 1, $2, $3, 'Fixture: review recorded by the test kit.',
			        CASE WHEN $3 = 'changes_requested'
			             THEN '[{"section": "photos", "message": "Add a sharper odometer photograph."}]'::jsonb
			             ELSE '[]'::jsonb END)`,
			listing.ID, reviewer.ID, decision)
		return err
	})
	return listing
}

// Every column a complete submission has is filled in. A draft has not been
// submitted, so it carries no revision, submission time or terms acceptance.
const insertListingSQL = `
INSERT INTO listings (
  id, seller_user_id, status, revision, draft_step,
  vin_encrypted, vin_hmac, vin_last6, registration_no_encrypted, registration_no_hmac,
  registration_region, registration_year, registration_status,
  make, model, trim, model_year, body_type, fuel_type, transmission, drivetrain, engine_cc,
  exterior_color, interior_color, seats, assembly, mileage_km,
  authority_to_sell, owners_count, accident_history, lien_status,
  service_history_summary, seller_description, known_faults_summary,
  pickup_city, pickup_address_private, viewing_available, viewing_notes,
  reserve_choice, reserve_minor, proposed_opening_minor, proposed_duration_days, estimate_sale_minor,
  seller_terms_version_id, seller_terms_accepted_at,
  submitted_at, approved_at, approved_by)
VALUES (
  @id, @seller, @status, CASE WHEN @submitted THEN 1 ELSE 0 END, 'review',
  @vin_encrypted, @vin_hmac, @vin_last6, @reg_encrypted, @reg_hmac,
  'Punjab', @model_year, 'registered',
  @make, @model, @trim, @model_year, 'sedan', 'petrol', 'cvt', 'fwd', 1498,
  'Platinum White Pearl', 'Black', 5, 'local', @mileage_km,
  'registered_owner', 1, 'none_declared', 'none_declared',
  'Serviced at the authorised dealership every 5,000 km.',
  'One owner from new. Fixture listing created by the test kit.',
  'Light stone chips on the front bumper.',
  @pickup_city, '7 Fixture Lane, Block C', true, 'Weekday afternoons by appointment.',
  CASE WHEN @reserve_minor::bigint IS NULL THEN 'no_reserve' ELSE 'reserve' END, @reserve_minor,
  800000000, 7, 850000000,
  CASE WHEN @submitted THEN @seller_terms::uuid END, CASE WHEN @submitted THEN now() END,
  CASE WHEN @submitted THEN now() END,
  CASE WHEN @approved THEN now() END, CASE WHEN @approved THEN @reviewer::uuid END)`

// nullableID maps the zero id to NULL.
func nullableID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// nullableAmount maps zero to NULL.
func nullableAmount(minor int64) *int64 {
	if minor == 0 {
		return nil
	}
	return &minor
}

// randomFrom returns n characters drawn from alphabet.
func randomFrom(alphabet string, n int) string {
	raw := make([]byte, n)
	rand.Read(raw) // never fails; see crypto/rand
	out := make([]byte, n)
	for i, b := range raw {
		out[i] = alphabet[int(b)%len(alphabet)]
	}
	return string(out)
}
