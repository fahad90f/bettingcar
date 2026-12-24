package testkit

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

const (
	// defaultOpeningMinor is PKR 8,000,000, in the range of the demo's acceptance
	// lot; the market's increment ladder gives PKR 25,000 steps there.
	defaultOpeningMinor  = 800_000_000
	defaultAuctionLength = 24 * time.Hour
)

// AuctionOptions describes the auction to insert. The zero value is a lot that
// opens now at PKR 8,000,000 and runs for a day under the market's default rules.
type AuctionOptions struct {
	// Opening is the opening price in minor units.
	Opening int64
	// Increment is the minimum step between bids in minor units. Zero takes the
	// market's default increment for the opening price.
	Increment int64
	// Reserve is the confidential reserve in minor units. Zero keeps the
	// listing's reserve (none, unless the listing was created with one); another
	// value is also recorded on the listing, so the two agree.
	Reserve int64
	// StartsIn is when bidding opens, relative to now; zero or negative means it
	// is already open.
	StartsIn time.Duration
	// EndsIn is the deadline, relative to now. Zero means in 24 hours. A negative
	// value, later than StartsIn, makes a lot whose deadline has passed and which
	// is waiting to be closed.
	EndsIn time.Duration
	// ExtensionWindowSeconds and ExtensionSeconds override the market's
	// anti-sniping rule when positive.
	ExtensionWindowSeconds int
	ExtensionSeconds       int
}

// Auction is the state of an auction as a fixture left it. Reload it with
// LoadAuction after anything that changes it.
type Auction struct {
	ID        uuid.UUID
	LotNumber int
	Slug      string
	ListingID uuid.UUID
	SellerID  uuid.UUID
	// Status is draft, scheduled, live, closed or cancelled.
	Status   string
	Currency string

	OpeningMinor   int64
	IncrementMinor int64
	BidUnitMinor   int64
	// ReserveMinor is nil for a lot without reserve.
	ReserveMinor *int64

	StartsAt time.Time
	EndsAt   time.Time

	CurrentBidMinor *int64
	BidCount        int
	Version         int64

	// FeeScheduleID and TermsVersionID are the versions frozen at publication;
	// both are nil for a draft.
	FeeScheduleID  *uuid.UUID
	TermsVersionID *uuid.UUID
}

func (o AuctionOptions) withDefaults(db *DB) (AuctionOptions, error) {
	if o.Opening == 0 {
		o.Opening = defaultOpeningMinor
	}
	if o.Increment == 0 {
		o.Increment = db.Market.DefaultIncrement(o.Opening)
	}
	if o.EndsIn == 0 {
		o.EndsIn = defaultAuctionLength
	}
	if o.ExtensionWindowSeconds <= 0 {
		o.ExtensionWindowSeconds = db.Market.Bidding.ExtensionWindowSeconds
	}
	if o.ExtensionSeconds <= 0 {
		o.ExtensionSeconds = db.Market.Bidding.ExtensionSeconds
	}
	if o.EndsIn <= o.StartsIn {
		return o, fmt.Errorf("EndsIn (%s) must be later than StartsIn (%s)", o.EndsIn, o.StartsIn)
	}
	return o, nil
}

// DraftAuction inserts a draft auction for an approved listing, created by a
// supporting auction manager. Nothing is frozen and nothing is public yet.
func (db *DB) DraftAuction(t testing.TB, listing Listing, opts AuctionOptions) Auction {
	t.Helper()
	manager := db.supportingStaff(t, authz.RoleAuctionManager)
	var auction Auction
	db.inTx(t, "DraftAuction", func(ctx context.Context, tx pgx.Tx) (err error) {
		auction, err = db.insertDraft(ctx, tx, listing, opts, manager)
		return err
	})
	return auction
}

// PublishedAuction inserts an auction and publishes it the way the product does:
// the draft is created, the listing is frozen and marked as in auction, and the
// auction is scheduled under the current fee schedule and buyer terms. A lot whose
// start time has come is then started (status live, the next version), as the
// start worker would within a moment.
//
// The fixture writes no auction_events rows: their payload belongs to the bidding
// domain.
func (db *DB) PublishedAuction(t testing.TB, listing Listing, opts AuctionOptions) Auction {
	t.Helper()
	manager := db.supportingStaff(t, authz.RoleAuctionManager)
	var auction Auction
	db.inTx(t, "PublishedAuction", func(ctx context.Context, tx pgx.Tx) error {
		draft, err := db.insertDraft(ctx, tx, listing, opts, manager)
		if err != nil {
			return err
		}
		schedule, err := market.CurrentFeeSchedule(ctx, tx, draft.Currency)
		if err != nil {
			return err
		}
		terms, err := market.CurrentTerms(ctx, tx, market.KindBuyerTerms)
		if err != nil {
			return err
		}
		for _, statement := range []struct {
			sql  string
			args []any
		}{
			{`UPDATE listings SET status = 'in_auction', frozen_at = now() WHERE id = $1`, []any{draft.ListingID}},
			{`UPDATE auctions SET status = 'scheduled', published_at = now(), published_by = $2,
			                      fee_schedule_id = $3, terms_version_id = $4
			  WHERE id = $1`, []any{draft.ID, manager.ID, schedule.ID, terms.ID}},
			{`UPDATE auctions SET status = 'live', version = version + 1
			  WHERE id = $1 AND starts_at <= now()`, []any{draft.ID}},
		} {
			if _, err := tx.Exec(ctx, statement.sql, statement.args...); err != nil {
				return err
			}
		}
		auction, err = loadAuction(ctx, tx, draft.ID)
		return err
	})
	return auction
}

func (db *DB) insertDraft(ctx context.Context, tx pgx.Tx, listing Listing, opts AuctionOptions, manager User) (Auction, error) {
	if listing.Status != ListingApproved {
		return Auction{}, fmt.Errorf("the listing is %s; an auction is drafted for an approved listing", listing.Status)
	}
	opts, err := opts.withDefaults(db)
	if err != nil {
		return Auction{}, err
	}
	if opts.Reserve > 0 {
		if _, err := tx.Exec(ctx, `UPDATE listings SET reserve_choice = 'reserve', reserve_minor = $2 WHERE id = $1`,
			listing.ID, opts.Reserve); err != nil {
			return Auction{}, err
		}
	}
	var id uuid.UUID
	err = tx.QueryRow(ctx, `
		WITH lot AS (SELECT nextval('lot_number_seq')::integer AS number)
		INSERT INTO auctions (lot_number, slug, listing_id, seller_user_id, currency,
		                      opening_minor, increment_minor, bid_unit_minor, reserve_minor,
		                      starts_at, scheduled_ends_at, ends_at,
		                      extension_window_seconds, extension_seconds, created_by)
		SELECT lot.number, lpad(lot.number::text, 3, '0') || '-' || @slug, l.id, l.seller_user_id, @currency,
		       @opening, @increment, @bid_unit, l.reserve_minor,
		       now() + make_interval(secs => @starts_in), now() + make_interval(secs => @ends_in),
		       now() + make_interval(secs => @ends_in),
		       @extension_window, @extension, @manager
		FROM lot, listings l
		WHERE l.id = @listing
		RETURNING id`,
		pgx.NamedArgs{
			"slug":             slugOf(listing),
			"listing":          listing.ID,
			"currency":         db.Market.Market.Currency,
			"opening":          opts.Opening,
			"increment":        opts.Increment,
			"bid_unit":         db.Market.Bidding.BidUnitMinor,
			"starts_in":        opts.StartsIn.Seconds(),
			"ends_in":          opts.EndsIn.Seconds(),
			"extension_window": opts.ExtensionWindowSeconds,
			"extension":        opts.ExtensionSeconds,
			"manager":          manager.ID,
		}).Scan(&id)
	if err != nil {
		return Auction{}, err
	}
	return loadAuction(ctx, tx, id)
}

// slugOf is the part of a lot's slug after its number: "2022-honda-civic-rs".
func slugOf(l Listing) string {
	words := strings.Fields(strings.ToLower(fmt.Sprintf("%d %s %s %s", l.ModelYear, l.Make, l.Model, l.Trim)))
	return strings.Join(words, "-")
}

// LoadAuction reads the auction's current state.
func (db *DB) LoadAuction(t testing.TB, id uuid.UUID) Auction {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), fixtureTimeout)
	defer cancel()
	auction, err := loadAuction(ctx, db.Pool, id)
	if err != nil {
		t.Fatalf("testkit: LoadAuction: %v", err)
	}
	return auction
}

func loadAuction(ctx context.Context, q pg.DBTX, id uuid.UUID) (Auction, error) {
	var a Auction
	err := q.QueryRow(ctx, `
		SELECT id, lot_number, slug, listing_id, seller_user_id, status, currency::text,
		       opening_minor, increment_minor, bid_unit_minor, reserve_minor,
		       starts_at, ends_at, current_bid_minor, bid_count, version,
		       fee_schedule_id, terms_version_id
		FROM auctions WHERE id = $1`, id).Scan(
		&a.ID, &a.LotNumber, &a.Slug, &a.ListingID, &a.SellerID, &a.Status, &a.Currency,
		&a.OpeningMinor, &a.IncrementMinor, &a.BidUnitMinor, &a.ReserveMinor,
		&a.StartsAt, &a.EndsAt, &a.CurrentBidMinor, &a.BidCount, &a.Version,
		&a.FeeScheduleID, &a.TermsVersionID)
	if err != nil {
		return Auction{}, fmt.Errorf("reading auction %s: %w", id, err)
	}
	return a, nil
}

// AcceptTerms records that the user accepted the buyer terms the auction was
// published under, which the bid ledger requires of every bidder.
func (db *DB) AcceptTerms(t testing.TB, user User, auction Auction) {
	t.Helper()
	db.inTx(t, "AcceptTerms", func(ctx context.Context, tx pgx.Tx) error {
		var terms *uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT terms_version_id FROM auctions WHERE id = $1`, auction.ID).Scan(&terms); err != nil {
			return err
		}
		if terms == nil {
			return errors.New("the auction has no terms yet: it is still a draft")
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO terms_acceptances (user_id, terms_version_id, ip, user_agent)
			VALUES ($1, $2, '203.0.113.10', 'testkit')
			ON CONFLICT (user_id, terms_version_id) DO NOTHING`, user.ID, terms)
		return err
	})
}
