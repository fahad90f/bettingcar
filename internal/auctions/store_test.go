package auctions_test

import (
	"context"
	"testing"

	"github.com/fahad90f/bettingcar/internal/auctions/store"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// The starting point for this domain's tests: the application on a database of
// the test's own, fixtures, and a generated query on a public view.
func TestGetPublicAuctionByLotNumber(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	ctx := context.Background()
	seller := h.VerifiedSeller(t)
	auction := h.PublishedAuction(t, h.Listing(t, seller, testkit.ListingOptions{}), testkit.AuctionOptions{})
	bidder := h.ApprovedBidder(t)
	h.AcceptTerms(t, bidder, auction)
	bid := h.PlaceBidSQL(t, auction, bidder, auction.OpeningMinor)

	lot, err := store.New(h.Pool).GetPublicAuctionByLotNumber(ctx, int32(auction.LotNumber))
	if err != nil {
		t.Fatalf("GetPublicAuctionByLotNumber: %v", err)
	}
	if lot.AuctionID != auction.ID || lot.Slug != auction.Slug || lot.Phase != "live" || lot.ReserveStatus != "no_reserve" {
		t.Errorf("public auction = %+v, want the live lot without reserve", lot)
	}
	if lot.BidCount != 1 || lot.CurrentBidMinor == nil || *lot.CurrentBidMinor != bid.AmountMinor ||
		lot.MinNextBidMinor != bid.AmountMinor+auction.IncrementMinor {
		t.Errorf("price = %v after %d bids, next minimum %d", lot.CurrentBidMinor, lot.BidCount, lot.MinNextBidMinor)
	}
	// The view names the leader by alias only.
	if lot.LeaderAliasNo == nil || *lot.LeaderAliasNo != int32(bid.AliasNo) {
		t.Errorf("leader alias = %v, want %d", lot.LeaderAliasNo, bid.AliasNo)
	}
}
