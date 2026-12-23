package settlement_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
	"github.com/fahad90f/bettingcar/internal/settlement"
	"github.com/fahad90f/bettingcar/internal/settlement/store"
)

// The starting point for this domain's tests: a lot that has sold, made with the
// fixtures, is where a settlement begins.
func TestASoldLotHasNoSettlementYet(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	ctx := context.Background()
	seller := h.VerifiedSeller(t, testkit.WithPayoutDestination())
	auction := h.PublishedAuction(t, h.Listing(t, seller, testkit.ListingOptions{}),
		testkit.AuctionOptions{StartsIn: -2 * time.Hour, EndsIn: -time.Minute})
	buyer := h.ApprovedBidder(t)
	h.AcceptTerms(t, buyer, auction)
	h.PlaceBidSQLAt(t, auction, buyer, auction.OpeningMinor, auction.StartsAt.Add(time.Hour))
	outcome := h.CloseAuctionSQL(t, auction)
	if outcome.Result != "sold" {
		t.Fatalf("outcome = %+v, want a sale", outcome)
	}

	// Opening the settlement is this domain's first piece of work. Until it is
	// built the seam says so, and the closing transaction would be rolled back.
	err := pg.InTx(ctx, h.Pool, func(tx pgx.Tx) error {
		return settlement.New(h.Deps).OpenForSoldAuction(ctx, tx, auction.ID, outcome.ClosedAt)
	})
	if !errors.Is(err, settlement.ErrNotImplemented) {
		t.Errorf("OpenForSoldAuction = %v, want ErrNotImplemented until the domain is built", err)
	}
	if _, err := store.New(h.Pool).GetSettlement(ctx, uuid.New()); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("GetSettlement for an unknown id = %v, want pgx.ErrNoRows", err)
	}
}
