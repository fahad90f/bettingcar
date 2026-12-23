package auctions_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
)

// A response that carries a price, a deadline or an auction's state must never
// be served from a cache: a stale price on a page is how a buyer ends up
// confirming an amount that is no longer the next bid. Four reads carry no price
// and are marked cacheable; nothing else is.
func TestCacheControl(t *testing.T) {
	t.Parallel()
	s := newStock(t)
	member := s.SignIn(t, s.VerifiedUser(t))
	seller := s.SignIn(t, s.seller)
	staff := s.SignIn(t, s.Staff(t, authz.RoleSupport))
	lotPath := func(l lot) string { return fmt.Sprintf("/v1/lots/%d", l.Auction.LotNumber) }
	member.PUT(t, watchPath(s.civic), nil).RequireStatus(t, http.StatusOK)

	// Priced, live or private: no-store, for a visitor and for a session alike.
	for _, client := range []struct {
		name string
		get  func(path string) (int, http.Header)
	}{
		{"a visitor", func(path string) (int, http.Header) { r := s.GET(t, path); return r.Status, r.Header }},
		{"a member", func(path string) (int, http.Header) { r := member.GET(t, path); return r.Status, r.Header }},
	} {
		for _, path := range []string{
			"/v1/home",
			"/v1/auctions", "/v1/auctions" + query("view", "upcoming"), "/v1/auctions" + query("view", "results"),
			"/v1/auctions" + query("make", "Honda", "sort", "price_asc", "page_size", "1"),
			"/v1/auctions/facets", "/v1/auctions/facets" + query("view", "results"),
			lotPath(s.civic), lotPath(s.oriel), lotPath(s.sold), lotPath(s.reserveNotMet), lotPath(s.cancelled), lotPath(s.confirming),
			"/v1/fees/schedule",
			questionsPath(s.civic),
			// Refusals of priced routes are not cacheable either.
			lotPath(s.draft), "/v1/lots/0", "/v1/auctions" + query("view", "everything"), "/v1/auctions/facets" + query("view", "x"),
		} {
			status, header := client.get(path)
			if got := header.Get("Cache-Control"); got != "no-store" {
				t.Errorf("%s: GET %s (%d): Cache-Control = %q, want no-store", client.name, path, status, got)
			}
		}
	}
	for what, response := range map[string]interface{ Get(string) string }{
		"the buyer estimate":            s.POST(t, "/v1/fees/buyer-estimate", map[string]any{"amount": "8475000"}).RequireStatus(t, http.StatusOK).Header,
		"the buyer estimate of a lot":   s.POST(t, "/v1/fees/buyer-estimate", map[string]any{"amount": "8475000", "auction_id": s.civic.Auction.ID}).RequireStatus(t, http.StatusOK).Header,
		"a refused buyer estimate":      s.POST(t, "/v1/fees/buyer-estimate", map[string]any{"amount": "0.5"}).Header,
		"the seller estimate":           s.POST(t, "/v1/fees/seller-estimate", map[string]any{"sale_price": "8475000"}).RequireStatus(t, http.StatusOK).Header,
		"the watchlist":                 member.GET(t, "/v1/me/watchlist").RequireStatus(t, http.StatusOK).Header,
		"the saved searches":            member.GET(t, "/v1/me/saved-searches").RequireStatus(t, http.StatusOK).Header,
		"my viewing requests":           member.GET(t, "/v1/me/viewing-requests").RequireStatus(t, http.StatusOK).Header,
		"the seller's questions":        seller.GET(t, sellerQuestionsPath(s.civic)).RequireStatus(t, http.StatusOK).Header,
		"the seller's viewing requests": seller.GET(t, sellerViewingsPath(s.civic)).RequireStatus(t, http.StatusOK).Header,
		"the moderation queue":          staff.GET(t, "/v1/admin/questions").RequireStatus(t, http.StatusOK).Header,
		"a watchlist without a session": s.GET(t, "/v1/me/watchlist").Header,
		"a queue without permission":    member.GET(t, "/v1/admin/questions").Header,
	} {
		if got := response.Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control = %q, want no-store", what, got)
		}
	}

	// Without prices, and the same for everyone: cacheable for five minutes, with
	// or without a session.
	for _, path := range []string{
		"/v1/meta", "/v1/terms", "/v1/terms/buyer_terms", "/v1/terms/privacy_notice", "/v1/terms/seller_terms/versions",
		"/v1/terms/auction_rules/versions/0.1-draft", "/v1/sitemap/lots", "/v1/photo-credits",
	} {
		anonymous, signedIn := s.GET(t, path).RequireStatus(t, http.StatusOK), member.GET(t, path).RequireStatus(t, http.StatusOK)
		for who, response := range map[string]http.Header{"a visitor": anonymous.Header, "a member": signedIn.Header} {
			if got := response.Get("Cache-Control"); got != cachePublic {
				t.Errorf("%s: GET %s: Cache-Control = %q, want %q", who, path, got, cachePublic)
			}
		}
		// A shared cache may keep them because they do not depend on the caller,
		// and because they carry no amount of money at all.
		if string(anonymous.Body) != string(signedIn.Body) {
			t.Errorf("GET %s differs between a visitor and a member", path)
		}
		if path != "/v1/meta" && (strings.Contains(string(anonymous.Body), `"amount"`) || strings.Contains(string(anonymous.Body), `"currency"`)) {
			t.Errorf("GET %s is cacheable and carries money: %.300s", path, anonymous.Body)
		}
	}
	// The one cacheable response with amounts carries the market's bidding rules,
	// which change with a deployment, and no price of any lot.
	meta := string(s.GET(t, "/v1/meta").Body)
	for _, price := range []string{"8000000.00", "13000000.00", "9200000.00"} {
		if strings.Contains(meta, price) {
			t.Errorf("GET /v1/meta carries the price %s", price)
		}
	}
	// Their refusals are not cacheable.
	for _, path := range []string{
		"/v1/terms/nonsense", "/v1/terms/buyer_terms/versions/9.9.9", "/v1/sitemap/lots" + query("page_size", "0"),
		"/v1/photo-credits" + query("page", "0"), "/v1/terms" + query("page_size", "1000"),
	} {
		if got := s.GET(t, path).Header.Get("Cache-Control"); strings.Contains(got, "public") || strings.Contains(got, "max-age") {
			t.Errorf("GET %s is refused and still marked %q", path, got)
		}
	}
	// State-changing answers are never cacheable.
	for what, header := range map[string]http.Header{
		"watching a lot":     member.PUT(t, watchPath(s.alto), nil).RequireStatus(t, http.StatusOK).Header,
		"unwatching a lot":   member.DELETE(t, watchPath(s.alto)).RequireStatus(t, http.StatusOK).Header,
		"asking a question":  member.POST(t, questionsPath(s.civic), map[string]any{"body": "Is the second key with the car?"}).RequireStatus(t, http.StatusCreated).Header,
		"reporting a lot":    s.POST(t, reportPath(s.civic), map[string]any{"reason_code": "other", "details": reportDetails, "reporter_email": "v@example.com"}).RequireStatus(t, http.StatusCreated).Header,
		"saving a search":    member.POST(t, savedSearches, civicSearch()).RequireStatus(t, http.StatusCreated).Header,
		"an unknown auction": member.PUT(t, "/v1/me/watchlist/"+uuid.NewString(), nil).Header,
	} {
		if got := header.Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control = %q, want no-store", what, got)
		}
	}
}
