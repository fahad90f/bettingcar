package testkit

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Bid is a row of the bid ledger appended by PlaceBidSQL.
type Bid struct {
	ID          uuid.UUID
	AuctionID   uuid.UUID
	BidderID    uuid.UUID
	Seq         int
	AliasNo     int
	AmountMinor int64
	AcceptedAt  time.Time
	// EndsAt is the auction's deadline after this bid; Extended says whether the
	// bid moved it.
	EndsAt   time.Time
	Extended bool
}

// PlaceBidSQL appends a bid the way the bidding engine does, for tests that need
// bid history without going through the HTTP path: under the auction row lock it
// samples the database clock, registers the bidder's alias, inserts the bid and
// moves the auction's leader, price, deadline and version.
//
// It writes no quote, no bid command, no auction event and no notification job,
// and it bypasses nothing: the ledger's trigger still checks the bidder (an
// ApprovedBidder who has accepted the auction's terms, is not the seller and is
// not already leading) and the amount, and the fixture fails with the trigger's
// message when it objects.
func (db *DB) PlaceBidSQL(t testing.TB, auction Auction, bidder User, amountMinor int64) Bid {
	t.Helper()
	return db.placeBid(t, "PlaceBidSQL", auction, bidder, amountMinor, time.Time{})
}

// PlaceBidSQLAt is PlaceBidSQL for a bid accepted in the past, which is how a test
// builds the history of a lot whose deadline has already gone (see CloseAuctionSQL).
// acceptedAt must lie inside the bidding window. It uses the seed mode the schema
// reserves for replaying history; nothing but the bid's timestamp differs.
func (db *DB) PlaceBidSQLAt(t testing.TB, auction Auction, bidder User, amountMinor int64, acceptedAt time.Time) Bid {
	t.Helper()
	if acceptedAt.IsZero() {
		t.Fatal("testkit: PlaceBidSQLAt needs the time the bid was accepted")
	}
	return db.placeBid(t, "PlaceBidSQLAt", auction, bidder, amountMinor, acceptedAt)
}

func (db *DB) placeBid(t testing.TB, fixture string, auction Auction, bidder User, amountMinor int64, acceptedAt time.Time) Bid {
	t.Helper()
	bid := Bid{AuctionID: auction.ID, BidderID: bidder.ID, AmountMinor: amountMinor, AcceptedAt: acceptedAt}
	db.inTx(t, fixture, func(ctx context.Context, tx pgx.Tx) error {
		var (
			currency          string
			endsAt            time.Time
			window, extension int
			bidCount          int
			terms             *uuid.UUID
		)
		err := tx.QueryRow(ctx, `
			SELECT currency::text, ends_at, extension_window_seconds, extension_seconds, bid_count, terms_version_id
			FROM auctions WHERE id = $1 FOR UPDATE`, auction.ID).
			Scan(&currency, &endsAt, &window, &extension, &bidCount, &terms)
		if err != nil {
			return err
		}
		if bid.AcceptedAt.IsZero() {
			// The decision time is the database clock, sampled after the lock.
			if err := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&bid.AcceptedAt); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `SET LOCAL alder.seed_mode = 'on'`); err != nil {
			return err
		}

		err = tx.QueryRow(ctx, `
			WITH registered AS (
			  INSERT INTO auction_bidders (auction_id, user_id, alias_no)
			  SELECT $1, $2, coalesce(max(alias_no), 0) + 1 FROM auction_bidders WHERE auction_id = $1
			  ON CONFLICT (auction_id, user_id) DO NOTHING
			  RETURNING alias_no)
			SELECT alias_no FROM registered
			UNION ALL
			SELECT alias_no FROM auction_bidders WHERE auction_id = $1 AND user_id = $2
			LIMIT 1`, auction.ID, bidder.ID).Scan(&bid.AliasNo)
		if err != nil {
			return err
		}

		// A bid inside the extension window moves the deadline; it never moves
		// it earlier.
		bid.Seq, bid.EndsAt = bidCount+1, endsAt
		if endsAt.Sub(bid.AcceptedAt) <= time.Duration(window)*time.Second {
			if extended := bid.AcceptedAt.Add(time.Duration(extension) * time.Second); extended.After(endsAt) {
				bid.EndsAt = extended
			}
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO bids (auction_id, bidder_user_id, alias_no, seq, amount_minor, currency,
			                  accepted_at, ends_at_before, ends_at_after, terms_version_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
			RETURNING id, extended`,
			auction.ID, bidder.ID, bid.AliasNo, bid.Seq, amountMinor, currency,
			bid.AcceptedAt, endsAt, bid.EndsAt, terms).Scan(&bid.ID, &bid.Extended)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE auctions
			SET current_bid_minor = $2, current_bid_id = $3, leader_user_id = $4,
			    bid_count = bid_count + 1, version = version + 1, status = 'live',
			    ends_at = $5, extension_count = extension_count + CASE WHEN $6 THEN 1 ELSE 0 END
			WHERE id = $1`,
			auction.ID, amountMinor, bid.ID, bidder.ID, bid.EndsAt, bid.Extended)
		return err
	})
	return bid
}

// Outcome is the recorded result of a closed auction.
type Outcome struct {
	// Result is sold, unsold_no_bids or unsold_reserve_not_met.
	Result string
	// WinningBidID and WinnerID are set when the lot sold.
	WinningBidID *uuid.UUID
	WinnerID     *uuid.UUID
	// FinalAmountMinor is the highest accepted bid, if there was one.
	FinalAmountMinor *int64
	ClosedAt         time.Time
}

// CloseAuctionSQL closes an auction whose deadline has passed, the way the closing
// worker does: under the row lock it records the outcome that follows from the bid
// ledger and marks the auction closed at the next version.
//
// It stops short of what belongs to other domains: no settlement is opened for a
// sold lot (the settlement domain's OpenForSoldAuction does that inside the real
// closing transaction), and no auction event or notification is written. The
// schema refuses to close a lot before its deadline; create the lot with a
// negative EndsIn and give it history with PlaceBidSQLAt.
func (db *DB) CloseAuctionSQL(t testing.TB, auction Auction) Outcome {
	t.Helper()
	var outcome Outcome
	db.inTx(t, "CloseAuctionSQL", func(ctx context.Context, tx pgx.Tx) error {
		var (
			bidCount int
			reserve  *int64
		)
		err := tx.QueryRow(ctx, `
			SELECT bid_count, reserve_minor, current_bid_minor, current_bid_id, leader_user_id
			FROM auctions WHERE id = $1 FOR UPDATE`, auction.ID).
			Scan(&bidCount, &reserve, &outcome.FinalAmountMinor, &outcome.WinningBidID, &outcome.WinnerID)
		if err != nil {
			return err
		}
		switch {
		case bidCount == 0:
			outcome.Result = "unsold_no_bids"
		case reserve != nil && *outcome.FinalAmountMinor < *reserve:
			outcome.Result = "unsold_reserve_not_met"
		default:
			outcome.Result = "sold"
		}
		if outcome.Result != "sold" {
			// Only a sale names a winner.
			outcome.WinningBidID, outcome.WinnerID = nil, nil
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO auction_outcomes (auction_id, result, winning_bid_id, winner_user_id, final_amount_minor)
			VALUES ($1, $2, $3, $4, $5)`,
			auction.ID, outcome.Result, outcome.WinningBidID, outcome.WinnerID, outcome.FinalAmountMinor)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			UPDATE auctions SET status = 'closed', closed_at = clock_timestamp(), version = version + 1
			WHERE id = $1 RETURNING closed_at`, auction.ID).Scan(&outcome.ClosedAt)
	})
	return outcome
}
