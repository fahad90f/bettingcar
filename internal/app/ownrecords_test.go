package app_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// A member of staff who sells, or is on the team of somebody who does, leaves the
// decisions about those lots to others. The listing, the seller profile, the payout
// destination and the sale have their own tests; here are the photographs, the
// public questions and the cases.
func TestStaffDoNotDecideAboutTheirOwnLots(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	const reason = "Looked at closely and decided."

	seller, colleague, uninvolved := h.VerifiedSeller(t), h.VerifiedUser(t), h.VerifiedUser(t)
	for _, user := range []testkit.User{seller, colleague, uninvolved} {
		exec(`INSERT INTO staff_roles (user_id, role) SELECT $1, unnest($2::text[])`, user.ID,
			[]string{authz.RoleReviewer, authz.RoleSupport, authz.RoleCompliance})
	}
	exec(`INSERT INTO seller_team_members (seller_user_id, member_user_id) VALUES ($1, $2)`, seller.ID, colleague.ID)

	approved := h.Listing(t, seller, testkit.ListingOptions{})
	auction := h.PublishedAuction(t, h.Listing(t, seller, testkit.ListingOptions{}), testkit.AuctionOptions{})
	bidder := h.ApprovedBidder(t)

	photo := func(listing *uuid.UUID, purpose string) uuid.UUID {
		id := uuid.New()
		visibility, category := "public_after_review", any("exterior")
		if purpose != "listing_photo" {
			visibility, category = "private", nil
		}
		exec(`INSERT INTO media_assets (id, owner_user_id, listing_id, purpose, visibility, category, status, scan_status, metadata_stripped)
		      VALUES ($1, $2, $3, $4, $5, $6, 'ready', 'clean', true)`, id, seller.ID, listing, purpose, visibility, category)
		return id
	}
	question := func() uuid.UUID {
		id := uuid.New()
		exec(`INSERT INTO lot_questions (id, auction_id, asker_user_id, body) VALUES ($1, $2, $3, 'Has it been in an accident?')`, id, auction.ID, bidder.ID)
		return id
	}
	open := func(in casework.OpenInput) uuid.UUID {
		in.Title, in.OpenedByKind = "A case about the lot", casework.ActorSystem
		var opened casework.Case
		err := pgx.BeginFunc(ctx, h.Pool, func(tx pgx.Tx) (err error) {
			opened, _, err = h.Deps.Cases.Open(ctx, tx, in)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return opened.ID
	}

	decisions := []struct {
		name string
		path func() string
		body map[string]any
		// refusal is how the operation says no: the same person with the same
		// permission may decide about anybody else's lot.
		status int
		code   string
	}{
		{"the redaction review of a photograph", func() string {
			return "/v1/admin/media/" + photo(&approved.ID, "listing_photo").String() + "/redaction"
		},
			map[string]any{"status": "not_required", "reason": reason}, http.StatusForbidden, "forbidden"},
		{"rejecting a photograph", func() string { return "/v1/admin/media/" + photo(&approved.ID, "listing_photo").String() + "/reject" },
			map[string]any{"reason": reason}, http.StatusForbidden, "forbidden"},
		{"a question on the lot", func() string { return "/v1/admin/questions/" + question().String() + "/moderate" },
			map[string]any{"target": "question", "decision": "reject", "reason": reason}, http.StatusForbidden, "forbidden"},
		{"a report about the lot", func() string {
			return "/v1/admin/cases/" + open(casework.OpenInput{Type: casework.TypeReport, AuctionID: &auction.ID, ListingID: &auction.ListingID}).String() + "/resolve"
		}, map[string]any{"dismiss": true, "reason": reason}, http.StatusUnprocessableEntity, "resolution_blocked"},
		{"suspicious bidding on the lot", func() string {
			return "/v1/admin/cases/" + open(casework.OpenInput{Type: casework.TypeSuspiciousBidding, AuctionID: &auction.ID, SubjectUserID: &bidder.ID}).String() + "/resolve"
		}, map[string]any{"dismiss": true, "reason": reason}, http.StatusUnprocessableEntity, "resolution_blocked"},
	}
	for _, tt := range decisions {
		for who, user := range map[string]testkit.User{"the seller": seller, "a member of the seller's team": colleague} {
			got := h.SignIn(t, user).POST(t, tt.path(), tt.body)
			if got.Status != tt.status || got.Code() != tt.code {
				t.Errorf("%s by %s: %d %s, want %d %s", tt.name, who, got.Status, got.Code(), tt.status, tt.code)
			}
		}
		if got := h.SignIn(t, uninvolved).POST(t, tt.path(), tt.body); got.Status != http.StatusOK {
			t.Errorf("%s by somebody else: %d %s, want 200", tt.name, got.Status, got.Body)
		}
	}

	// Without a lot behind them: a document of one's own account, and a case about
	// oneself.
	own := h.SignIn(t, seller)
	document := photo(nil, "identity_document")
	if got := own.POST(t, "/v1/admin/media/"+document.String()+"/reject", map[string]any{"reason": reason}); got.Status != http.StatusForbidden {
		t.Errorf("rejecting one's own identity document: %d, want 403", got.Status)
	}
	about := open(casework.OpenInput{Type: casework.TypeSupportRequest, SubjectUserID: &seller.ID})
	if got := own.POST(t, "/v1/admin/cases/"+about.String()+"/resolve", map[string]any{"dismiss": true, "reason": reason}); got.Code() != "resolution_blocked" {
		t.Errorf("closing the case about oneself: %d %s, want it blocked", got.Status, got.Code())
	}
}

// Cancelling a lot whose bidding has opened takes two people, and neither of them
// may be the seller, act for the seller or have bid on the lot: with one of them in
// a seat, the second pair of eyes is not a second pair.
func TestNeitherSeatOfALiveCancellationIsAParty(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.Pool.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	const reason = "The vehicle was damaged on its way to the yard."

	seller, colleague, bidder := h.VerifiedSeller(t), h.VerifiedUser(t), h.ApprovedBidder(t)
	parties := map[string]testkit.User{"the seller": seller, "a member of the seller's team": colleague, "a bidder": bidder}
	exec(`INSERT INTO seller_team_members (seller_user_id, member_user_id) VALUES ($1, $2)`, seller.ID, colleague.ID)

	auction := h.PublishedAuction(t, h.Listing(t, seller, testkit.ListingOptions{}), testkit.AuctionOptions{StartsIn: -time.Hour})
	h.AcceptTerms(t, bidder, auction)
	h.PlaceBidSQL(t, auction, bidder, auction.OpeningMinor)
	// Staff accounts cannot bid, so the bidder joins the staff afterwards.
	for _, user := range parties {
		exec(`INSERT INTO staff_roles (user_id, role) SELECT $1, unnest($2::text[])`, user.ID,
			[]string{authz.RoleAuctionManager, authz.RoleCompliance})
	}
	cancel := "/v1/admin/auctions/" + auction.ID.String() + "/cancel"
	body := map[string]any{"reason": reason}

	for who, user := range parties {
		if got := h.SignIn(t, user).POST(t, cancel, body); got.Status != http.StatusForbidden {
			t.Errorf("%s asks for the cancellation: %d %s, want 403", who, got.Status, got.Code())
		}
	}
	// Whatever was filed above is taken away, so that the second seat is tried on a
	// request made by somebody who may make it.
	exec(`UPDATE dual_approvals SET status = 'withdrawn', decided_at = now(), decision_reason = 'test' WHERE status = 'pending'`)
	var request struct {
		ID uuid.UUID `json:"id"`
	}
	h.SignIn(t, h.Staff(t, authz.RoleAuctionManager)).POST(t, cancel, body).RequireStatus(t, http.StatusAccepted).Decode(t, &request)
	approve := "/v1/admin/approvals/" + request.ID.String() + "/approve"
	for who, user := range parties {
		if got := h.SignIn(t, user).POST(t, approve, body); got.Status != http.StatusConflict || got.Code() != "approval_not_executable" {
			t.Fatalf("%s approves the cancellation: %d %s, want 409 approval_not_executable", who, got.Status, got.Code())
		}
	}
	h.SignIn(t, h.Staff(t, authz.RoleCompliance)).POST(t, approve, body).RequireStatus(t, http.StatusOK)
}
