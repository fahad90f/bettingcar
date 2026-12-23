package bidding_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// approve gives an existing account an approved bidder profile, the way the
// identity domain's review does.
func approve(t testing.TB, h *testkit.Harness, user testkit.User, status string) {
	t.Helper()
	_, err := h.Pool.Exec(testCtx, `
		INSERT INTO bidder_profiles (user_id, status, legal_name, address_line, city, submitted_at)
		VALUES ($1, $2, 'Test profile', '1 Test Road', 'Lahore', now())
		ON CONFLICT (user_id) DO UPDATE SET status = EXCLUDED.status`, user.ID, status)
	if err != nil {
		t.Fatalf("setting the bidder profile of %s to %s: %v", user.Email, status, err)
	}
}

func blockerCodes(t testing.TB, r *testkit.Response, path ...string) []string {
	t.Helper()
	var codes []string
	for _, blocker := range field[[]any](t, r, path...) {
		codes = append(codes, as[string](t, at(t, blocker, "code"), "blocker code"))
	}
	return codes
}

// Test 10 of the brief, first half: who may not bid, each refused with the
// documented code through the API, on the quote and on the bid alike.
func TestWhoMayNotBid(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, seller := liveLot(t, h, testkit.AuctionOptions{})

	// The seller is also an approved bidder with accepted terms, so that the only
	// thing in the way is that the lot is theirs.
	approve(t, h, seller, "approved")
	h.AcceptTerms(t, seller, auction)

	teamMember := h.ApprovedBidder(t)
	h.AcceptTerms(t, teamMember, auction)
	if _, err := h.Pool.Exec(testCtx, `INSERT INTO seller_team_members (seller_user_id, member_user_id) VALUES ($1, $2)`, seller.ID, teamMember.ID); err != nil {
		t.Fatal(err)
	}
	staff := h.Staff(t, authz.RoleAuctionManager)
	admin := h.Staff(t, authz.RoleAdmin)
	// A member of staff who was an approved bidder before joining.
	formerBidder := h.Staff(t, authz.RoleSupport)
	approve(t, h, formerBidder, "approved")
	h.AcceptTerms(t, formerBidder, auction)

	noProfile := h.VerifiedUser(t)
	draftProfile, pending, rejected, suspended := h.VerifiedUser(t), h.VerifiedUser(t), h.VerifiedUser(t), h.VerifiedUser(t)
	approve(t, h, draftProfile, "draft")
	approve(t, h, pending, "pending")
	approve(t, h, rejected, "rejected")
	approve(t, h, suspended, "suspended")
	unverified := h.User(t)
	// Approved, but the mobile number was never verified.
	phoneless := h.ApprovedBidder(t)
	if _, err := h.Pool.Exec(testCtx, `UPDATE users SET phone_verified_at = NULL WHERE id = $1`, phoneless.ID); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		user     testkit.User
		blockers []string
	}{
		{"the seller on their own lot", seller, []string{"own_lot"}},
		{"an account on the seller's team", teamMember, []string{"seller_team"}},
		{"a member of staff", staff, []string{"staff_account"}},
		{"an administrator", admin, []string{"staff_account"}},
		{"staff who were approved to bid before", formerBidder, []string{"staff_account"}},
		{"a verified account without bidder approval", noProfile, []string{"bidder_approval_required"}},
		{"an application that was never submitted", draftProfile, []string{"bidder_approval_required"}},
		{"an application awaiting a decision", pending, []string{"bidder_approval_pending"}},
		{"an application that was refused", rejected, []string{"bidder_approval_rejected"}},
		{"a bidder whose approval is suspended", suspended, []string{"bidder_approval_suspended"}},
		{"an account that has verified nothing", unverified, []string{"email_unverified", "phone_unverified", "bidder_approval_required"}},
		{"an approved bidder without a verified mobile number", phoneless, []string{"phone_unverified"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := h.SignIn(t, tt.user)

			quote := client.POST(t, auctionPath(auction.ID, "/bid-quotes"), map[string]any{"amount": amount(openingMinor), "accept_terms_version": termsVersion})
			requireCode(t, quote, http.StatusForbidden, "not_eligible")
			if got := blockerCodes(t, quote, "blockers"); !slices.Equal(got, tt.blockers) {
				t.Errorf("quote blockers = %v, want %v", got, tt.blockers)
			}
			// Every blocker says what is wrong in words, and where to fix it when
			// the account can.
			for _, blocker := range field[[]any](t, quote, "blockers") {
				if as[string](t, at(t, blocker, "message"), "message") == "" {
					t.Errorf("a blocker has no message: %v", blocker)
				}
			}

			// Confirming is refused the same way, whatever quote is named, and the
			// refusal is stored under its key.
			key := newKey()
			bid := client.POST(t, auctionPath(auction.ID, "/bids"),
				map[string]any{"quote_id": uuid.NewString(), "amount": amount(openingMinor)}, testkit.WithHeader("Idempotency-Key", key))
			requireCode(t, bid, http.StatusForbidden, "not_eligible")
			if got := blockerCodes(t, bid, "blockers"); !slices.Equal(got, tt.blockers) {
				t.Errorf("bid blockers = %v, want %v", got, tt.blockers)
			}
			stored := client.GET(t, "/v1/me/bid-commands/"+key).RequireStatus(t, http.StatusOK)
			if field[string](t, stored, "rejection_code") != "not_eligible" || field[int64](t, stored, "http_status") != http.StatusForbidden {
				t.Errorf("stored outcome = %s", stored.Body)
			}

			// The caller can ask why, and gets the same list.
			me := client.GET(t, auctionPath(auction.ID, "/me")).RequireStatus(t, http.StatusOK)
			if field[bool](t, me, "can_bid") {
				t.Errorf("can_bid is true for %s", tt.name)
			}
			if got := blockerCodes(t, me, "blockers"); !slices.Equal(got, tt.blockers) {
				t.Errorf("standing blockers = %v, want %v", got, tt.blockers)
			}
		})
	}

	// None of it reached the ledger, and no terms were recorded for a refused quote.
	if l := readLedger(t, h, auction.ID); l.Bids != 0 || l.Version != auction.Version || l.Events != 0 || l.Rejected != int64(len(tests)) {
		t.Fatalf("ledger after the refusals = %+v", l)
	}
	if n := count(t, h, `SELECT count(*) FROM bid_quotes WHERE auction_id = $1`, auction.ID); n != 0 {
		t.Fatalf("%d quotes were issued to accounts that may not bid", n)
	}
	if n := count(t, h, `SELECT count(*) FROM terms_acceptances WHERE user_id = ANY($1)`, []uuid.UUID{noProfile.ID, pending.ID, unverified.ID, staff.ID}); n != 0 {
		t.Fatalf("%d terms acceptances were recorded for refused quotes", n)
	}

	// Without a session there is nothing to explain.
	requireAnonymousRefusal(t, h.POST(t, auctionPath(auction.ID, "/bid-quotes"), map[string]any{"amount": amount(openingMinor)}))
	requireAnonymousRefusal(t, h.POST(t, auctionPath(auction.ID, "/bids"), map[string]any{"quote_id": uuid.NewString(), "amount": amount(openingMinor)},
		testkit.WithHeader("Idempotency-Key", newKey())))
	requireCode(t, h.GET(t, auctionPath(auction.ID, "/me")), http.StatusUnauthorized, "unauthenticated")
	requireCode(t, h.GET(t, "/v1/me/bids"), http.StatusUnauthorized, "unauthenticated")
	requireCode(t, h.GET(t, "/v1/me/overview"), http.StatusUnauthorized, "unauthenticated")
}

// requireAnonymousRefusal accepts either way the platform turns away a
// state-changing request that carries no session: not signed in, or no CSRF pair.
func requireAnonymousRefusal(t testing.TB, r *testkit.Response) {
	t.Helper()
	unauthenticated := r.Status == http.StatusUnauthorized && r.Code() == "unauthenticated"
	noCSRF := r.Status == http.StatusForbidden && r.Code() == "csrf_invalid"
	if !unauthenticated && !noCSRF {
		t.Fatalf("an anonymous request was answered %d %q\nbody: %s", r.Status, r.Code(), r.Body)
	}
}

// An account that stops being eligible after it reviewed a quote cannot confirm
// it: eligibility is decided under the lock, at decision time.
func TestEligibilityIsDecidedAtConfirmation(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, seller := liveLot(t, h, testkit.AuctionOptions{})

	suspendedLater := newBuyer(t, h, auction)
	quoteA := suspendedLater.quote(t, auction.ID, openingMinor)
	approve(t, h, suspendedLater.User, "suspended")
	refused := requireCode(t, suspendedLater.confirm(t, auction.ID, quoteA, openingMinor, newKey()), http.StatusForbidden, "not_eligible")
	if got := blockerCodes(t, refused, "blockers"); !slices.Equal(got, []string{"bidder_approval_suspended"}) {
		t.Errorf("blockers = %v", got)
	}

	joinsTeam := newBuyer(t, h, auction)
	quoteB := joinsTeam.quote(t, auction.ID, openingMinor)
	if _, err := h.Pool.Exec(testCtx, `INSERT INTO seller_team_members (seller_user_id, member_user_id) VALUES ($1, $2)`, seller.ID, joinsTeam.ID); err != nil {
		t.Fatal(err)
	}
	refused = requireCode(t, joinsTeam.confirm(t, auction.ID, quoteB, openingMinor, newKey()), http.StatusForbidden, "not_eligible")
	if got := blockerCodes(t, refused, "blockers"); !slices.Equal(got, []string{"seller_team"}) {
		t.Errorf("blockers = %v", got)
	}

	becomesStaff := newBuyer(t, h, auction)
	quoteC := becomesStaff.quote(t, auction.ID, openingMinor)
	if _, err := h.Pool.Exec(testCtx, `INSERT INTO staff_roles (user_id, role) VALUES ($1, 'support')`, becomesStaff.ID); err != nil {
		t.Fatal(err)
	}
	// The member's session predates the role and has no second factor; the bid is
	// refused all the same, for what the account now is.
	refused = requireCode(t, becomesStaff.confirm(t, auction.ID, quoteC, openingMinor, newKey()), http.StatusForbidden, "not_eligible")
	if got := blockerCodes(t, refused, "blockers"); !slices.Equal(got, []string{"staff_account"}) {
		t.Errorf("blockers = %v", got)
	}

	// An account suspended outright has no session left at all.
	gone := newBuyer(t, h, auction)
	quoteD := gone.quote(t, auction.ID, openingMinor)
	if _, err := h.Pool.Exec(testCtx, `UPDATE users SET status = 'suspended', status_changed_at = now() WHERE id = $1`, gone.ID); err != nil {
		t.Fatal(err)
	}
	// The token of the dead session is refused first; as the visitor this client now
	// is, it is asked to sign in.
	requireCode(t, gone.confirm(t, auction.ID, quoteD, openingMinor, newKey()), http.StatusForbidden, "csrf_invalid")
	requireCode(t, gone.client.GET(t, auctionPath(auction.ID, "/me")), http.StatusUnauthorized, "unauthenticated")
	if n := count(t, h, `SELECT count(*) FROM bid_commands WHERE user_id = $1`, gone.ID); n != 0 {
		t.Errorf("%d commands were stored for a suspended account", n)
	}

	// A personal bid limit stops a bid above it and nothing below it.
	limited := newBuyer(t, h, auction)
	if _, err := h.Pool.Exec(testCtx, `UPDATE bidder_profiles SET bid_limit_minor = $2 WHERE user_id = $1`, limited.ID, openingMinor+incrementMinor); err != nil {
		t.Fatal(err)
	}
	requireCode(t, limited.client.POST(t, auctionPath(auction.ID, "/bid-quotes"), map[string]any{"amount": amount(openingMinor + 2*incrementMinor)}),
		http.StatusForbidden, "bid_limit_exceeded")
	me := limited.client.GET(t, auctionPath(auction.ID, "/me")).RequireStatus(t, http.StatusOK)
	if got := field[string](t, me, "bid_limit", "amount"); got != amount(openingMinor+incrementMinor) {
		t.Errorf("bid_limit = %s", got)
	}

	if l := readLedger(t, h, auction.ID); l.Bids != 0 || l.Version != auction.Version {
		t.Fatalf("ledger = %+v", l)
	}
	limited.mustBid(t, auction.ID, openingMinor)
}

// Test 10 of the brief: a bidder who has not accepted the auction's published
// terms cannot bid, and accepting records the version, the time and the address.
func TestTermsMustBeAcceptedAndAreRecorded(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	auction, _ := liveLot(t, h, testkit.AuctionOptions{})
	user := h.ApprovedBidder(t) // approved, but has accepted nothing
	client := h.SignIn(t, user)
	quotes := auctionPath(auction.ID, "/bid-quotes")

	me := client.GET(t, auctionPath(auction.ID, "/me")).RequireStatus(t, http.StatusOK)
	if !field[bool](t, me, "can_bid") || field[bool](t, me, "terms", "accepted") || field[string](t, me, "terms", "version") != termsVersion ||
		object(t, me)["terms"].(map[string]any)["accepted_at"] != nil {
		t.Fatalf("standing before accepting = %s", me.Body)
	}

	needed := requireCode(t, client.POST(t, quotes, map[string]any{"amount": amount(openingMinor)}),
		http.StatusUnprocessableEntity, "terms_acceptance_required")
	if detail := field[string](t, needed, "detail"); !strings.Contains(detail, termsVersion) {
		t.Errorf("the refusal does not name the version to accept: %q", detail)
	}
	requireCode(t, client.POST(t, quotes, map[string]any{"amount": amount(openingMinor), "accept_terms_version": "9.9"}),
		http.StatusUnprocessableEntity, "terms_version_mismatch")
	requireCode(t, client.POST(t, quotes, map[string]any{"amount": amount(openingMinor), "accept_terms_version": "not a version!"}),
		http.StatusBadRequest, "validation_failed")
	if n := count(t, h, `SELECT count(*) FROM terms_acceptances WHERE user_id = $1`, user.ID); n != 0 {
		t.Fatalf("%d acceptances were recorded for refused quotes", n)
	}
	// A quote that would be refused for the amount records no acceptance either.
	requireCode(t, client.POST(t, quotes, map[string]any{"amount": amount(openingMinor - 100), "accept_terms_version": termsVersion}),
		http.StatusConflict, "bid_too_low")
	if n := count(t, h, `SELECT count(*) FROM terms_acceptances WHERE user_id = $1`, user.ID); n != 0 {
		t.Fatalf("an acceptance was recorded without a quote")
	}
	// Without accepted terms the ledger itself refuses the account.
	requireCode(t, client.POST(t, auctionPath(auction.ID, "/bids"),
		map[string]any{"quote_id": uuid.NewString(), "amount": amount(openingMinor)}, testkit.WithHeader("Idempotency-Key", newKey())),
		http.StatusUnprocessableEntity, "quote_mismatch")

	before := time.Now().Add(-time.Second)
	quote := client.POST(t, quotes, map[string]any{"amount": amount(openingMinor), "accept_terms_version": termsVersion}).
		RequireStatus(t, http.StatusCreated)

	var (
		acceptedAt time.Time
		ip, agent  string
	)
	err := h.Pool.QueryRow(testCtx, `
		SELECT accepted_at, host(ip), user_agent FROM terms_acceptances WHERE user_id = $1 AND terms_version_id = $2`,
		user.ID, auction.TermsVersionID).Scan(&acceptedAt, &ip, &agent)
	if err != nil {
		t.Fatalf("the acceptance was not recorded against the auction's terms version: %v", err)
	}
	if acceptedAt.Before(before) || acceptedAt.After(time.Now().Add(time.Second)) || ip != client.IP.String() || agent == "" {
		t.Errorf("acceptance recorded at %s from %s with %q; want now, from %s", acceptedAt, ip, agent, client.IP)
	}
	if !timeField(t, quote, "issued_at").Equal(acceptedAt) {
		t.Errorf("the acceptance (%s) and the quote (%s) carry different times", acceptedAt, timeField(t, quote, "issued_at"))
	}

	me = client.GET(t, auctionPath(auction.ID, "/me")).RequireStatus(t, http.StatusOK)
	if !field[bool](t, me, "terms", "accepted") || !timeField(t, me, "terms", "accepted_at").Equal(acceptedAt) {
		t.Errorf("standing after accepting = %s", me.Body)
	}

	// The bid is bound to the same version.
	client.POST(t, auctionPath(auction.ID, "/bids"), map[string]any{"quote_id": field[string](t, quote, "quote_id"), "amount": amount(openingMinor)},
		testkit.WithHeader("Idempotency-Key", newKey())).RequireStatus(t, http.StatusCreated)
	if n := count(t, h, `SELECT count(*) FROM bids WHERE auction_id = $1 AND bidder_user_id = $2 AND terms_version_id = $3`,
		auction.ID, user.ID, auction.TermsVersionID); n != 1 {
		t.Fatalf("the bid is not bound to the accepted terms version")
	}
	// Later quotes need no second acceptance, and sending it again changes nothing.
	rival := newBuyer(t, h, auction)
	rival.mustBid(t, auction.ID, openingMinor+incrementMinor)
	client.POST(t, quotes, map[string]any{"amount": amount(openingMinor + 2*incrementMinor)}).RequireStatus(t, http.StatusCreated)
	client.POST(t, quotes, map[string]any{"amount": amount(openingMinor + 2*incrementMinor), "accept_terms_version": termsVersion}).RequireStatus(t, http.StatusCreated)
	if n := count(t, h, `SELECT count(*) FROM terms_acceptances WHERE user_id = $1`, user.ID); n != 1 {
		t.Fatalf("%d acceptances, want the one", n)
	}
}

// listenTo collects what is sent on a PostgreSQL notification channel until the
// test ends.
func listenTo(t testing.TB, h *testkit.Harness, channel string) func() []string {
	t.Helper()
	conn, err := pgx.Connect(testCtx, h.URL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(testCtx, "LISTEN "+pgx.Identifier{channel}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	var (
		mu       sync.Mutex
		payloads []string
	)
	ctx, stop := context.WithCancel(testCtx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			note, err := conn.WaitForNotification(ctx)
			if err != nil {
				return
			}
			mu.Lock()
			payloads = append(payloads, note.Payload)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		stop()
		<-done
		_ = conn.Close(context.Background())
	})
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(payloads)
	}
}

// Test 10 of the brief, second half: no response, event or command outcome
// contains the reserve value or another bidder's identity.
func TestNothingLeaksTheReserveOrABidder(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	engine, _ := newEngine(h)
	// A reserve no other number in the test resembles: PKR 9,123,456.78. The lot
	// ends soon so that the closing notices are covered as well.
	const reserve = int64(912_345_678)
	sentinels := []string{"912345678", "9123456.78", "9,123,456"}
	auction, seller := liveLot(t, h, testkit.AuctionOptions{Reserve: reserve, EndsIn: 6 * time.Second, ExtensionWindowSeconds: 1, ExtensionSeconds: 1})
	alice, bilal := newBuyer(t, h, auction), newBuyer(t, h, auction)
	visitor := h.NewClient()

	userEvents := listenTo(t, h, "user_events")
	auctionEvents := listenTo(t, h, "auction_events")
	stream := visitor.Stream(t, auctionPath(auction.ID, "/events"))

	// What each party is shown. Alice must never learn who Bilal is, nor the
	// visitor who either of them is.
	var publicBodies, aliceBodies [][]byte
	see := func(into *[][]byte, r *testkit.Response) *testkit.Response {
		*into = append(*into, r.Body)
		return r
	}
	quotePath, bidPath := auctionPath(auction.ID, "/bid-quotes"), auctionPath(auction.ID, "/bids")

	aliceKey := newKey()
	aliceQuote := see(&aliceBodies, alice.client.POST(t, quotePath, map[string]any{"amount": amount(openingMinor)})).RequireStatus(t, http.StatusCreated)
	see(&aliceBodies, alice.confirm(t, auction.ID, field[string](t, aliceQuote, "quote_id"), openingMinor, aliceKey)).RequireStatus(t, http.StatusCreated)
	bilal.mustBid(t, auction.ID, openingMinor+incrementMinor)
	// Rejections of every kind, for Alice: a stale quote, a low amount, leading.
	staleQuote := see(&aliceBodies, alice.client.POST(t, quotePath, map[string]any{"amount": amount(openingMinor + 2*incrementMinor)})).RequireStatus(t, http.StatusCreated)
	bilalAgain := newBuyer(t, h, auction)
	bilalAgain.mustBid(t, auction.ID, openingMinor+2*incrementMinor)
	staleKey := newKey()
	requireCode(t, see(&aliceBodies, alice.confirm(t, auction.ID, field[string](t, staleQuote, "quote_id"), openingMinor+2*incrementMinor, staleKey)),
		http.StatusConflict, "quote_stale")
	requireCode(t, see(&aliceBodies, alice.client.POST(t, quotePath, map[string]any{"amount": amount(openingMinor)})), http.StatusConflict, "bid_too_low")
	see(&aliceBodies, alice.client.POST(t, bidPath, map[string]any{"quote_id": uuid.NewString(), "amount": amount(openingMinor + 3*incrementMinor)},
		testkit.WithHeader("Idempotency-Key", newKey())))
	alice.mustBid(t, auction.ID, openingMinor+3*incrementMinor)
	requireCode(t, see(&aliceBodies, alice.client.POST(t, quotePath, map[string]any{"amount": amount(openingMinor + 4*incrementMinor)})), http.StatusConflict, "already_leading")
	for _, path := range []string{"/v1/me/bid-commands/" + aliceKey, "/v1/me/bid-commands/" + staleKey, auctionPath(auction.ID, "/me"), "/v1/me/bids", "/v1/me/overview"} {
		see(&aliceBodies, alice.client.GET(t, path)).RequireStatus(t, http.StatusOK)
	}
	for _, path := range []string{auctionPath(auction.ID, "/state"), auctionPath(auction.ID, "/bids")} {
		see(&publicBodies, visitor.GET(t, path)).RequireStatus(t, http.StatusOK)
		see(&aliceBodies, alice.client.GET(t, path)).RequireStatus(t, http.StatusOK)
	}

	// The close: the highest bid is far below the reserve, so the lot is unsold.
	waitUntil(t, h, readLedger(t, h, auction.ID).EndsAt)
	if closed, err := engine.CloseAuction(testCtx, auction.ID); err != nil || !closed {
		t.Fatalf("closing: closed=%t err=%v", closed, err)
	}
	final := see(&publicBodies, visitor.GET(t, auctionPath(auction.ID, "/state"))).RequireStatus(t, http.StatusOK)
	if field[string](t, final, "result") != "unsold_reserve_not_met" || field[string](t, final, "reserve_status") != "reserve_not_met" {
		t.Fatalf("final state = %s", final.Body)
	}
	see(&aliceBodies, alice.client.GET(t, "/v1/me/bids")).RequireStatus(t, http.StatusOK)

	// The stream: a snapshot, four bids and the close.
	for range 6 {
		event := stream.Next(t, 10*time.Second)
		publicBodies = append(publicBodies, event.Data)
	}

	// Everything the engine stored or announced about this lot.
	var stored [][]byte
	collect := func(sql string, args ...any) {
		t.Helper()
		rows, err := h.Pool.Query(testCtx, sql, args...)
		if err != nil {
			t.Fatal(err)
		}
		texts, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range texts {
			stored = append(stored, []byte(text))
		}
	}
	collect(`SELECT payload::text FROM auction_events WHERE auction_id = $1`, auction.ID)
	collect(`SELECT response::text FROM bid_commands WHERE auction_id = $1`, auction.ID)
	collect(`SELECT breakdown::text FROM bid_quotes WHERE auction_id = $1`, auction.ID)
	collect(`SELECT payload::text FROM jobs`)
	collect(`SELECT metadata::text || coalesce(reason, '') FROM audit_log`)
	if len(stored) < 20 {
		t.Fatalf("only %d stored documents were found: the leak test is not looking at much", len(stored))
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(userEvents()) < 10 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	for _, payload := range append(userEvents(), auctionEvents()...) {
		stored = append(stored, []byte(payload))
	}

	// The reserve value appears nowhere at all.
	everything := slices.Concat(publicBodies, aliceBodies, stored)
	for _, document := range everything {
		for _, sentinel := range sentinels {
			if bytes.Contains(document, []byte(sentinel)) {
				t.Errorf("the reserve value (%s) appears in: %s", sentinel, document)
			}
		}
		if bytes.Contains(document, []byte(`"reserve_minor"`)) || bytes.Contains(document, []byte(`"reserve":`)) {
			t.Errorf("a reserve field appears in: %s", document)
		}
	}

	// Nobody is shown anybody else's identity: not the bidders', not the seller's.
	identities := func(users ...testkit.User) []string {
		var marks []string
		for _, user := range users {
			marks = append(marks, user.ID.String(), user.Email, user.DisplayName, user.Phone)
		}
		return marks
	}
	for _, document := range publicBodies {
		for _, mark := range identities(alice.User, bilal.User, bilalAgain.User, seller) {
			if mark != "" && bytes.Contains(document, []byte(mark)) {
				t.Errorf("a public document names an account (%s): %s", mark, document)
			}
		}
	}
	for _, document := range aliceBodies {
		for _, mark := range identities(bilal.User, bilalAgain.User, seller) {
			if mark != "" && bytes.Contains(document, []byte(mark)) {
				t.Errorf("a response to one bidder names another account (%s): %s", mark, document)
			}
		}
	}
	// What is stored for the public, and what is stored as one bidder's outcome,
	// names nobody either.
	var publicStored [][]byte
	stored = stored[:0]
	collect(`SELECT payload::text FROM auction_events WHERE auction_id = $1`, auction.ID)
	collect(`SELECT response::text FROM bid_commands WHERE auction_id = $1`, auction.ID)
	publicStored = append(publicStored, stored...)
	for _, payload := range auctionEvents() {
		publicStored = append(publicStored, []byte(payload))
	}
	for _, document := range publicStored {
		for _, mark := range identities(alice.User, bilal.User, bilalAgain.User, seller) {
			if mark != "" && bytes.Contains(document, []byte(mark)) {
				t.Errorf("a stored event or command outcome names an account (%s): %s", mark, document)
			}
		}
	}
	// A notice, and a message on a user's own stream, names its recipient and
	// nobody else.
	everyone := []testkit.User{alice.User, bilal.User, bilalAgain.User, seller}
	checkRecipient := func(kind string, document []byte) {
		recipients := 0
		for _, user := range everyone {
			if bytes.Contains(document, []byte(user.ID.String())) {
				recipients++
			}
			for _, mark := range []string{user.Email, user.DisplayName, user.Phone} {
				if bytes.Contains(document, []byte(mark)) {
					t.Errorf("a %s carries personal details (%s): %s", kind, mark, document)
				}
			}
		}
		if recipients != 1 {
			t.Errorf("a %s names %d accounts, want its recipient alone: %s", kind, recipients, document)
		}
	}
	for _, payload := range jobsOf(t, h, "notification.dispatch") {
		document, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		checkRecipient("notice", document)
	}
	standing := userEvents()
	if len(standing) < 10 {
		t.Errorf("only %d standing changes were announced, want at least 10 (seven for the bids, three for the close)", len(standing))
	}
	for _, payload := range standing {
		checkRecipient("standing change", []byte(payload))
		if strings.Contains(payload, "amount") || strings.Contains(payload, "minor") {
			t.Errorf("a standing change carries a price: %s", payload)
		}
	}
}
