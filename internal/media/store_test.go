package media_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/media/store"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// The starting point for this domain's tests: the application on a database of
// the test's own, fixtures, and a generated query.
func TestGetMediaAsset(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	ctx := context.Background()
	seller := h.VerifiedSeller(t)
	listing := h.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingDraft})

	var id uuid.UUID
	err := h.Pool.QueryRow(ctx, `
		INSERT INTO media_assets (owner_user_id, listing_id, purpose, visibility, category, slot)
		VALUES ($1, $2, 'listing_photo', 'public_after_review', 'exterior', 'front_three_quarter')
		RETURNING id`, seller.ID, listing.ID).Scan(&id)
	if err != nil {
		t.Fatalf("reserving an asset: %v", err)
	}

	asset, err := store.New(h.Pool).GetMediaAsset(ctx, id)
	if err != nil {
		t.Fatalf("GetMediaAsset: %v", err)
	}
	if asset.OwnerUserID != seller.ID || asset.ListingID == nil || *asset.ListingID != listing.ID || asset.SettlementID != nil {
		t.Errorf("asset = %+v, want the seller's, attached to the listing", asset)
	}
	if asset.Status != "pending_upload" || asset.ScanStatus != "pending" || asset.RedactionStatus != "not_reviewed" {
		t.Errorf("a reserved asset starts as %s / %s / %s", asset.Status, asset.ScanStatus, asset.RedactionStatus)
	}
}
