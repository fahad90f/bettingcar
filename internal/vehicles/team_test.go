package vehicles_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

func TestSellerTeam(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)
	agent, colleague := h.VerifiedUser(t), h.VerifiedUser(t)

	h.GET(t, "/v1/seller/team").RequireStatus(t, http.StatusUnauthorized)
	if empty := seller.GET(t, "/v1/seller/team").RequireStatus(t, http.StatusOK); len(list(t, empty.JSON, "items")) != 0 {
		t.Errorf("a new seller has no team: %s", empty.Body)
	}

	added := seller.POST(t, "/v1/seller/team", map[string]any{"email": strings.ToUpper(agent.Email), "role": "agent"}).
		RequireStatus(t, http.StatusCreated)
	// Nothing but the address is returned about the account.
	absent(t, "the new team member", added.Body, agent.DisplayName, agent.ID.String(), agent.Phone)
	seller.POST(t, "/v1/seller/team", map[string]any{"email": colleague.Email, "role": "staff"}).RequireStatus(t, http.StatusCreated)

	requireCode(t, seller.POST(t, "/v1/seller/team", map[string]any{"email": agent.Email, "role": "staff"}), http.StatusConflict, "team_member_exists")
	requireCode(t, seller.POST(t, "/v1/seller/team", map[string]any{"email": "nobody@test.alder.example", "role": "agent"}),
		http.StatusUnprocessableEntity, "team_member_not_found")
	requireCode(t, seller.POST(t, "/v1/seller/team", map[string]any{"email": user.Email, "role": "agent"}),
		http.StatusUnprocessableEntity, "cannot_add_self")
	requireCode(t, seller.POST(t, "/v1/seller/team", map[string]any{"email": "not an address", "role": "agent"}), http.StatusBadRequest, "validation_failed")
	requireCode(t, seller.POST(t, "/v1/seller/team", map[string]any{"email": agent.Email, "role": "owner"}), http.StatusBadRequest, "validation_failed")
	requireCode(t, seller.POST(t, "/v1/seller/team", map[string]any{"email": agent.Email}), http.StatusBadRequest, "validation_failed")

	listed := seller.GET(t, "/v1/seller/team").RequireStatus(t, http.StatusOK)
	members := list(t, listed.JSON, "items")
	if len(members) != 2 || str(t, members[0], "email") != colleague.Email || str(t, members[0], "role") != "staff" ||
		str(t, members[1], "email") != agent.Email {
		t.Errorf("the team, most recently added first: %s", listed.Body)
	}
	absent(t, "the team list", listed.Body, agent.DisplayName, colleague.DisplayName, agent.ID.String())
	if got := auditActions(t, h, "user", user.ID); !contains(got, "seller.team_member_added") {
		t.Errorf("audit log = %v", got)
	}

	remove := "/v1/seller/team?email=" + url.QueryEscape(agent.Email)
	seller.DELETE(t, remove).RequireStatus(t, http.StatusOK)
	requireCode(t, seller.DELETE(t, remove), http.StatusNotFound, "not_found")
	requireCode(t, seller.DELETE(t, "/v1/seller/team?email=nobody%40test.alder.example"), http.StatusNotFound, "not_found")
	requireCode(t, seller.DELETE(t, "/v1/seller/team", testkit.NoContract()), http.StatusBadRequest, "validation_failed")
	if left := seller.GET(t, "/v1/seller/team"); len(list(t, left.JSON, "items")) != 1 {
		t.Errorf("after removing one member: %s", left.Body)
	}
	if got := auditActions(t, h, "user", user.ID); !contains(got, "seller.team_member_removed") {
		t.Errorf("audit log = %v", got)
	}
}

func TestSellerTeam_NeedsVerifiedEmailAndHasALimit(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	member := h.VerifiedUser(t)

	unverified := h.SignIn(t, h.User(t))
	requireCode(t, unverified.POST(t, "/v1/seller/team", map[string]any{"email": member.Email, "role": "agent"}),
		http.StatusForbidden, "verification_required")

	user := h.VerifiedUser(t)
	seller := h.SignIn(t, user)
	for range 25 {
		filler := h.User(t)
		exec(t, h, `INSERT INTO seller_team_members (seller_user_id, member_user_id) VALUES ($1, $2)`, user.ID, filler.ID)
	}
	requireCode(t, seller.POST(t, "/v1/seller/team", map[string]any{"email": member.Email, "role": "agent"}),
		http.StatusConflict, "team_limit_reached")
	paged := seller.GET(t, "/v1/seller/team?page=2&page_size=20").RequireStatus(t, http.StatusOK)
	if len(list(t, paged.JSON, "items")) != 5 || num(t, paged.JSON, "page", "total") != 25 {
		t.Errorf("second page of the team: %s", paged.Body)
	}
}

// The answer to adding a member shows whether an address has an account, so the
// operation is limited per account.
func TestSellerTeam_LookupIsRateLimited(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t, testkit.WithRealRateLimits())
	seller := h.SignIn(t, h.VerifiedUser(t))
	limited := false
	for i := range 25 {
		response := seller.POST(t, "/v1/seller/team", map[string]any{"email": fmt.Sprintf("guess-%d@test.alder.example", i), "role": "agent"})
		if response.Status == http.StatusTooManyRequests {
			limited = true
			if response.Header.Get("Retry-After") == "" {
				t.Error("a rate-limited answer carries Retry-After")
			}
			break
		}
		requireCode(t, response, http.StatusUnprocessableEntity, "team_member_not_found")
	}
	if !limited {
		t.Error("25 guesses at email addresses were all answered")
	}
}

// Linking an account gives it no access to the seller's records. What it does is
// close a door: the bid ledger refuses that account on the seller's lots.
func TestSellerTeam_MemberHasNoAccessAndCannotBid(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	sellerUser := h.VerifiedSeller(t, testkit.WithPayoutDestination())
	seller := h.SignIn(t, sellerUser)
	memberUser := h.ApprovedBidder(t)
	member := h.SignIn(t, memberUser)
	seller.POST(t, "/v1/seller/team", map[string]any{"email": memberUser.Email, "role": "agent"}).RequireStatus(t, http.StatusCreated)

	d := completeDraft(t, h, sellerUser, seller, sentinelChassis, sentinelRegistration)
	// Forbidden: everything about the seller's listing, as for any stranger.
	for name, response := range map[string]*testkit.Response{
		"get":      member.GET(t, d.Path),
		"patch":    member.PATCH(t, d.Path, map[string]any{"version": d.Version, "specification": map[string]any{"make": "Toyota"}}),
		"media":    member.GET(t, d.Path+"/media"),
		"preview":  member.GET(t, d.Path+"/preview"),
		"withdraw": member.POST(t, d.Path+"/withdraw", nil),
		"delete":   member.DELETE(t, d.Path),
	} {
		requireCode(t, response, http.StatusNotFound, "not_found")
		absent(t, name+" by a team member", response.Body, sentinelChassis, sentinelReserve, sentinelPickupAddress)
	}
	// The member's own views are their own: no listings, no team, no payout destination.
	if listed := member.GET(t, "/v1/seller/listings"); len(list(t, listed.JSON, "items")) != 0 {
		t.Errorf("the seller's listings appear in a team member's list: %s", listed.Body)
	}
	if team := member.GET(t, "/v1/seller/team"); len(list(t, team.JSON, "items")) != 0 {
		t.Errorf("the seller's team appears as the member's own: %s", team.Body)
	}
	if payout := member.GET(t, "/v1/seller/payout-destination").RequireStatus(t, http.StatusOK); at(t, payout.JSON, "active") != nil {
		t.Errorf("the seller's payout destination is shown to a team member: %s", payout.Body)
	}
	// Allowed: being a seller in their own right.
	own := newDraft(t, member)
	member.GET(t, own.Path).RequireStatus(t, http.StatusOK)

	// The bid ledger refuses the member on the seller's lot, and still accepts
	// anyone else.
	auction := h.PublishedAuction(t, h.Listing(t, sellerUser, testkit.ListingOptions{}), testkit.AuctionOptions{})
	h.AcceptTerms(t, memberUser, auction)
	bid := func(bidder testkit.User) error {
		ctx := ctxFor(t)
		tx, err := h.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `INSERT INTO auction_bidders (auction_id, user_id, alias_no) VALUES ($1, $2, 1)`, auction.ID, bidder.ID); err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO bids (auction_id, bidder_user_id, alias_no, seq, amount_minor, currency,
			                  accepted_at, ends_at_before, ends_at_after, terms_version_id)
			SELECT a.id, $2, 1, 1, a.opening_minor, a.currency, clock_timestamp(), a.ends_at, a.ends_at, a.terms_version_id
			FROM auctions a WHERE a.id = $1`, auction.ID, bidder.ID)
		return err
	}
	if err := bid(memberUser); !pg.IsCheckViolation(err) || !strings.Contains(err.Error(), "associated with the seller") {
		t.Errorf("a bid by a team member: %v, want the ledger's refusal", err)
	}
	stranger := h.ApprovedBidder(t)
	h.AcceptTerms(t, stranger, auction)
	if err := bid(stranger); err != nil {
		t.Errorf("a bid by an unrelated bidder was refused: %v", err)
	}
	// Removed from the team, the account is a bidder like any other again.
	seller.DELETE(t, "/v1/seller/team?email="+url.QueryEscape(memberUser.Email)).RequireStatus(t, http.StatusOK)
	if err := bid(memberUser); err != nil {
		t.Errorf("a bid by a former team member was refused: %v", err)
	}
}
