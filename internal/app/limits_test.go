package app_test

import (
	"net/http"
	"testing"

	"github.com/fahad90f/bettingcar/internal/platform"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// The cap on open event streams is one count per client, whichever domain serves
// the stream; a count per domain would allow twice as many.
func TestOpenStreamsAreCountedOncePerClient(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction := h.PublishedAuction(t, h.Listing(t, h.VerifiedSeller(t), testkit.ListingOptions{}), testkit.AuctionOptions{})
	client := h.SignIn(t, h.VerifiedUser(t))

	lot := "/v1/auctions/" + auction.ID.String() + "/events"
	for range platform.MaxStreamsPerClient {
		client.Stream(t, lot)
	}
	for _, path := range []string{lot, "/v1/me/events"} {
		if refused := client.GET(t, path); refused.Status != http.StatusTooManyRequests {
			t.Errorf("%s with %d streams open: %d, want 429", path, platform.MaxStreamsPerClient, refused.Status)
		}
	}
}
