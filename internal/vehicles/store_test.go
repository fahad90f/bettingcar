package vehicles_test

import (
	"context"
	"testing"

	"github.com/fahad90f/bettingcar/internal/platform/testkit"
	"github.com/fahad90f/bettingcar/internal/vehicles/store"
)

// The starting point for this domain's tests: the application on a database of
// the test's own, fixtures, and a generated query.
func TestGetListing(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	seller := h.VerifiedSeller(t)
	listing := h.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingSubmitted, Make: "Suzuki", Model: "Swift", Trim: "GLX"})

	got, err := store.New(h.Pool).GetListing(context.Background(), listing.ID)
	if err != nil {
		t.Fatalf("GetListing: %v", err)
	}
	if got.SellerUserID != seller.ID || got.Status != "submitted" || got.Revision != 1 {
		t.Errorf("GetListing = %+v, want the seller's first submission", got)
	}
	if got.Make == nil || *got.Make != "Suzuki" || got.SubmittedAt == nil || got.FrozenAt != nil {
		t.Errorf("GetListing = %+v, want a submitted, unfrozen Suzuki", got)
	}
}
