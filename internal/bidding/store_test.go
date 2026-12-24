package bidding_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/bidding/store"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// The starting point for this domain's tests: the application on a database of
// the test's own, fixtures, and a generated query inside a transaction.
func TestLockAuction(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	ctx := context.Background()
	seller := h.VerifiedSeller(t)
	auction := h.PublishedAuction(t, h.Listing(t, seller, testkit.ListingOptions{}), testkit.AuctionOptions{})

	err := pg.InTx(ctx, h.Pool, func(tx pgx.Tx) error {
		locked, err := store.New(tx).LockAuction(ctx, auction.ID)
		if err != nil {
			return err
		}
		if locked.Status != "live" || locked.SellerUserID != seller.ID || locked.BidCount != 0 || locked.CurrentBidMinor != nil {
			t.Errorf("locked auction = %+v, want the live lot before its first bid", locked)
		}
		if locked.OpeningMinor != auction.OpeningMinor || !locked.EndsAt.Equal(auction.EndsAt) || locked.Version != auction.Version {
			t.Errorf("locked terms = %+v, want the fixture's", locked)
		}
		// The time every decision uses is the database's, read under the lock.
		now, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}
		if now.Before(locked.StartsAt) || !now.Before(locked.EndsAt) {
			t.Errorf("database time %s is outside the bidding window %s to %s", now, locked.StartsAt, locked.EndsAt)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("LockAuction: %v", err)
	}
}
