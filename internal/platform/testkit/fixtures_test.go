package testkit

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/secrets"
)

// The fixtures write through every constraint and trigger of the schema; these
// tests check the rows they leave and that the schema's rules are still in force
// around them.

func TestAccountFixtures(t *testing.T) {
	t.Parallel()
	db := NewDB(t)
	ctx := context.Background()

	type account struct {
		emailVerified, phoneVerified bool
		bidder, seller               *string
		roles                        []string
	}
	load := func(u User) account {
		t.Helper()
		var a account
		err := db.Pool.QueryRow(ctx, `
			SELECT u.email_verified_at IS NOT NULL, u.phone_verified_at IS NOT NULL,
			       (SELECT status FROM bidder_profiles WHERE user_id = u.id),
			       (SELECT status FROM seller_profiles WHERE user_id = u.id),
			       coalesce((SELECT array_agg(role ORDER BY role) FROM staff_roles WHERE user_id = u.id), '{}')
			FROM users u WHERE u.id = $1 AND u.email = $2 AND u.status = 'active'`, u.ID, u.Email).
			Scan(&a.emailVerified, &a.phoneVerified, &a.bidder, &a.seller, &a.roles)
		if err != nil {
			t.Fatalf("loading %s: %v", u.Email, err)
		}
		return a
	}

	if a := load(db.User(t)); a.emailVerified || a.phoneVerified || a.bidder != nil || a.seller != nil || len(a.roles) != 0 {
		t.Errorf("User = %+v, want an account that has verified nothing", a)
	}
	verified := db.VerifiedUser(t)
	if a := load(verified); !a.emailVerified || !a.phoneVerified || verified.Phone == "" {
		t.Errorf("VerifiedUser = %+v (phone %q), want email and phone verified", a, verified.Phone)
	}
	if a := load(db.ApprovedBidder(t)); !a.emailVerified || !a.phoneVerified || a.bidder == nil || *a.bidder != "approved" {
		t.Errorf("ApprovedBidder = %+v, want a verified account with an approved bidder profile", a)
	}
	staff := db.Staff(t, authz.RoleFinance, authz.RoleCompliance)
	if a := load(staff); len(a.roles) != 2 || a.roles[0] != authz.RoleCompliance || a.roles[1] != authz.RoleFinance {
		t.Errorf("Staff roles = %v, want compliance and finance", a.roles)
	}
	if a := load(db.VerifiedSeller(t)); a.seller == nil || *a.seller != "verified" {
		t.Errorf("VerifiedSeller = %+v, want a verified seller profile", a)
	}

	// Two accounts never collide on the columns that are unique.
	for range 20 {
		db.VerifiedUser(t)
	}

	wantFailure(t, func(tb testing.TB) { db.Staff(tb) }, "at least one role")
	wantFailure(t, func(tb testing.TB) { db.Staff(tb, "janitor") }, `"janitor" is not a staff role`)
}

func TestApprovedBidderStoresItsIdentityNumberEncrypted(t *testing.T) {
	t.Parallel()
	db := NewDB(t)
	bidder := db.ApprovedBidder(t)

	var encrypted, hmac []byte
	var last4 string
	var decidedByStaff bool
	err := db.Pool.QueryRow(context.Background(), `
		SELECT p.national_id_encrypted, p.national_id_hmac, p.national_id_last4,
		       EXISTS (SELECT 1 FROM staff_roles s WHERE s.user_id = p.decided_by AND s.role = 'reviewer')
		FROM bidder_profiles p WHERE p.user_id = $1`, bidder.ID).Scan(&encrypted, &hmac, &last4, &decidedByStaff)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := db.Keyring.Decrypt(encrypted, FieldAAD("bidder_profiles", "national_id", bidder.ID))
	if err != nil {
		t.Fatalf("the stored value does not decrypt with FieldAAD: %v", err)
	}
	if string(hmac) != string(db.Keyring.BlindIndex(secrets.PurposeNationalID, string(plain))) || last4 != secrets.Last4(string(plain)) {
		t.Error("the blind index or the display suffix does not belong to the encrypted value")
	}
	if !decidedByStaff {
		t.Error("the profile was not decided by a reviewer")
	}
	// Bound to its row: the same ciphertext is useless for another account.
	if _, err := db.Keyring.Decrypt(encrypted, FieldAAD("bidder_profiles", "national_id", uuid.New())); err == nil {
		t.Error("the ciphertext decrypted for a different user id")
	}
}

func TestVerifiedSellerWithPayoutDestination(t *testing.T) {
	t.Parallel()
	db := NewDB(t)
	ctx := context.Background()

	plain := db.VerifiedSeller(t)
	if plain.PayoutDestinationID != uuid.Nil {
		t.Error("a seller got a payout destination without asking for one")
	}
	seller := db.VerifiedSeller(t, WithPayoutDestination())

	var status, approvalStatus string
	var requesterRole, approverRole string
	var executed, distinct bool
	err := db.Pool.QueryRow(ctx, `
		SELECT d.status, a.status, a.executed_at IS NOT NULL, a.requested_by <> a.decided_by,
		       (SELECT role FROM staff_roles WHERE user_id = a.requested_by),
		       (SELECT role FROM staff_roles WHERE user_id = a.decided_by)
		FROM payout_destinations d JOIN dual_approvals a ON a.id = d.approval_id
		WHERE d.id = $1 AND d.seller_user_id = $2 AND a.target_id = d.id
		  AND a.action = 'change_payout_destination' AND d.activated_at IS NOT NULL`,
		seller.PayoutDestinationID, seller.ID).
		Scan(&status, &approvalStatus, &executed, &distinct, &requesterRole, &approverRole)
	if err != nil {
		t.Fatalf("loading the destination and its approval: %v", err)
	}
	if status != "active" || approvalStatus != "approved" || !executed || !distinct {
		t.Errorf("destination %s, approval %s (executed %t, two people %t); want an active destination behind an executed two-person approval",
			status, approvalStatus, executed, distinct)
	}
	if requesterRole != authz.RoleFinance || approverRole != authz.RoleCompliance {
		t.Errorf("requested by %s and approved by %s, want finance and compliance", requesterRole, approverRole)
	}

	// The rule the fixture went through is still the only way: a destination
	// cannot be switched on directly.
	_, err = db.Pool.Exec(ctx, `
		WITH d AS (
		  INSERT INTO payout_destinations (seller_user_id, bank_name, account_title, iban_encrypted, iban_hmac, iban_last4)
		  VALUES ($1, 'Bank', 'Title', '\x00', '\x00', '0000') RETURNING id)
		UPDATE payout_destinations p SET status = 'active' FROM d WHERE p.id = d.id`, plain.ID)
	if err != nil {
		t.Fatalf("inserting a pending destination: %v", err)
	}
	_, err = db.Pool.Exec(ctx, `UPDATE payout_destinations SET status = 'active' WHERE seller_user_id = $1`, plain.ID)
	if err == nil {
		t.Error("a payout destination was activated without a two-person approval")
	}
}

func TestListingFixture(t *testing.T) {
	t.Parallel()
	db := NewDB(t)
	ctx := context.Background()
	seller := db.VerifiedSeller(t)

	listing := db.Listing(t, seller, ListingOptions{})
	if listing.Status != ListingApproved || listing.Make != "Honda" || listing.ModelYear != 2022 {
		t.Errorf("default listing = %+v, want an approved 2022 Honda", listing)
	}
	var (
		vinEncrypted, vinHMAC []byte
		vinLast6, reserve     string
		reviews               int
		approvedByReviewer    bool
		public                int
	)
	err := db.Pool.QueryRow(ctx, `
		SELECT l.vin_encrypted, l.vin_hmac, l.vin_last6, l.reserve_choice,
		       (SELECT count(*) FROM listing_reviews r WHERE r.listing_id = l.id AND r.decision = 'approved'),
		       EXISTS (SELECT 1 FROM staff_roles s WHERE s.user_id = l.approved_by),
		       (SELECT count(*) FROM public_listings p WHERE p.listing_id = l.id)
		FROM listings l
		WHERE l.id = $1 AND l.seller_user_id = $2 AND l.submitted_at IS NOT NULL AND l.approved_at IS NOT NULL
		  AND l.seller_terms_version_id IS NOT NULL AND l.frozen_at IS NULL`, listing.ID, seller.ID).
		Scan(&vinEncrypted, &vinHMAC, &vinLast6, &reserve, &reviews, &approvedByReviewer, &public)
	if err != nil {
		t.Fatalf("loading the listing: %v", err)
	}
	vin, err := db.Keyring.Decrypt(vinEncrypted, FieldAAD("listings", "vin", listing.ID))
	if err != nil || string(vin) != listing.VIN {
		t.Errorf("stored chassis number = %q, %v; want %q", vin, err, listing.VIN)
	}
	if string(vinHMAC) != string(db.Keyring.BlindIndex(secrets.PurposeVIN, listing.VIN)) || vinLast6 != listing.VIN[len(listing.VIN)-6:] {
		t.Error("the chassis number's blind index or suffix is wrong")
	}
	if reserve != "no_reserve" || reviews != 1 || !approvedByReviewer {
		t.Errorf("reserve %s, %d approval reviews, approved by staff %t; want no_reserve, 1, true", reserve, reviews, approvedByReviewer)
	}
	if public != 0 {
		t.Error("a listing that is not in an auction is visible in public_listings")
	}

	// Every status the fixture offers is accepted by the schema, and each listing
	// is a different vehicle (the active-vehicle index is unique on the chassis).
	for _, status := range []string{ListingDraft, ListingSubmitted, ListingChangesRequested, ListingApproved, ListingRejected} {
		l := db.Listing(t, seller, ListingOptions{Status: status, Make: "Toyota", Model: "Corolla", Trim: "Altis", ReserveMinor: 450_000_000})
		var stored string
		var revision int
		if err := db.Pool.QueryRow(ctx, `SELECT status, revision FROM listings WHERE id = $1 AND reserve_minor = 450000000`, l.ID).
			Scan(&stored, &revision); err != nil {
			t.Fatalf("%s listing: %v", status, err)
		}
		if stored != status || (revision == 0) != (status == ListingDraft) {
			t.Errorf("%s listing stored as %s at revision %d", status, stored, revision)
		}
	}
	wantFailure(t, func(tb testing.TB) { db.Listing(tb, seller, ListingOptions{Status: "in_auction"}) }, "cannot be created directly")
}

func TestAuctionFixtures(t *testing.T) {
	t.Parallel()
	db := NewDB(t)
	ctx := context.Background()
	seller := db.VerifiedSeller(t)

	draft := db.DraftAuction(t, db.Listing(t, seller, ListingOptions{}), AuctionOptions{})
	if draft.Status != "draft" || draft.Version != 1 || draft.FeeScheduleID != nil || draft.TermsVersionID != nil {
		t.Errorf("draft = %+v, want an unpublished draft at version 1", draft)
	}
	if draft.OpeningMinor != defaultOpeningMinor || draft.IncrementMinor != 2_500_000 || draft.BidUnitMinor != 100 || draft.ReserveMinor != nil {
		t.Errorf("draft terms = opening %d, increment %d, unit %d, reserve %v; want the market defaults",
			draft.OpeningMinor, draft.IncrementMinor, draft.BidUnitMinor, draft.ReserveMinor)
	}
	if want := "-2022-honda-civic-rs"; len(draft.Slug) < len(want) || draft.Slug[len(draft.Slug)-len(want):] != want {
		t.Errorf("slug = %q, want a lot number followed by %q", draft.Slug, want)
	}
	if n := countRows(t, db, `SELECT count(*) FROM public_auctions WHERE auction_id = $1`, draft.ID); n != 0 {
		t.Error("a draft is visible in public_auctions")
	}

	phase := func(a Auction) string {
		t.Helper()
		var phase string
		if err := db.Pool.QueryRow(ctx, `SELECT phase FROM public_auctions WHERE auction_id = $1`, a.ID).Scan(&phase); err != nil {
			t.Fatalf("public_auctions for lot %d: %v", a.LotNumber, err)
		}
		return phase
	}

	live := db.PublishedAuction(t, db.Listing(t, seller, ListingOptions{}), AuctionOptions{})
	if live.Status != "live" || live.Version != 2 || live.FeeScheduleID == nil || live.TermsVersionID == nil {
		t.Errorf("published and open = %+v, want a live auction at version 2 with frozen fee schedule and terms", live)
	}
	if got := live.EndsAt.Sub(live.StartsAt); got != defaultAuctionLength {
		t.Errorf("default length = %s, want %s", got, defaultAuctionLength)
	}
	if phase(live) != "live" {
		t.Errorf("public phase = %s, want live", phase(live))
	}
	if n := countRows(t, db, `SELECT count(*) FROM listings WHERE id = $1 AND status = 'in_auction' AND frozen_at IS NOT NULL`, live.ListingID); n != 1 {
		t.Error("publishing did not freeze the listing and mark it as in auction")
	}
	if n := countRows(t, db, `SELECT count(*) FROM public_listings WHERE listing_id = $1`, live.ListingID); n != 1 {
		t.Error("the frozen listing is not visible in public_listings")
	}
	// Frozen means frozen, for fixtures as for everyone else.
	if _, err := db.Pool.Exec(ctx, `UPDATE listings SET mileage_km = 1 WHERE id = $1`, live.ListingID); err == nil {
		t.Error("a frozen listing accepted a change to its mileage")
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE auctions SET opening_minor = 100 WHERE id = $1`, live.ID); err == nil {
		t.Error("a published auction accepted a change to its opening price")
	}

	upcoming := db.PublishedAuction(t, db.Listing(t, seller, ListingOptions{}), AuctionOptions{StartsIn: time.Hour, EndsIn: 3 * time.Hour})
	if upcoming.Status != "scheduled" || upcoming.Version != 1 || phase(upcoming) != "upcoming" {
		t.Errorf("published for later = status %s, version %d, phase %s; want scheduled, 1, upcoming",
			upcoming.Status, upcoming.Version, phase(upcoming))
	}

	overdue := db.PublishedAuction(t, db.Listing(t, seller, ListingOptions{}), AuctionOptions{StartsIn: -2 * time.Hour, EndsIn: -time.Minute})
	if overdue.Status != "live" || phase(overdue) != "confirming" {
		t.Errorf("past its deadline = status %s, phase %s; want live and confirming", overdue.Status, phase(overdue))
	}

	custom := db.PublishedAuction(t, db.Listing(t, seller, ListingOptions{}), AuctionOptions{
		Opening: 100_000_000, Increment: 1_000_000, Reserve: 150_000_000, ExtensionWindowSeconds: 30, ExtensionSeconds: 45,
	})
	if custom.OpeningMinor != 100_000_000 || custom.IncrementMinor != 1_000_000 || custom.ReserveMinor == nil || *custom.ReserveMinor != 150_000_000 {
		t.Errorf("custom terms = %+v", custom)
	}
	if n := countRows(t, db, `
		SELECT count(*) FROM auctions a JOIN listings l ON l.id = a.listing_id
		WHERE a.id = $1 AND a.extension_window_seconds = 30 AND a.extension_seconds = 45
		  AND l.reserve_choice = 'reserve' AND l.reserve_minor = a.reserve_minor`, custom.ID); n != 1 {
		t.Error("the extension rule was not stored, or the listing's reserve does not agree with the auction's")
	}
	// A reserve given on the listing carries over to its auction.
	withReserve := db.DraftAuction(t, db.Listing(t, seller, ListingOptions{ReserveMinor: 900_000_000}), AuctionOptions{})
	if withReserve.ReserveMinor == nil || *withReserve.ReserveMinor != 900_000_000 {
		t.Errorf("reserve taken from the listing = %v, want 900000000", withReserve.ReserveMinor)
	}

	submitted := db.Listing(t, seller, ListingOptions{Status: ListingSubmitted})
	wantFailure(t, func(tb testing.TB) { db.DraftAuction(tb, submitted, AuctionOptions{}) }, "approved listing")
	approved := db.Listing(t, seller, ListingOptions{})
	wantFailure(t, func(tb testing.TB) {
		db.PublishedAuction(tb, approved, AuctionOptions{StartsIn: time.Hour, EndsIn: time.Minute})
	}, "EndsIn", "StartsIn")
	// A fixture that fails leaves nothing behind: the listing is still usable.
	db.PublishedAuction(t, approved, AuctionOptions{})
}

func TestPlaceBidSQLAppendsToTheLedger(t *testing.T) {
	t.Parallel()
	db := NewDB(t)
	ctx := context.Background()
	seller := db.VerifiedSeller(t)
	auction := db.PublishedAuction(t, db.Listing(t, seller, ListingOptions{}), AuctionOptions{})
	first, second := db.ApprovedBidder(t), db.ApprovedBidder(t)
	db.AcceptTerms(t, first, auction)
	db.AcceptTerms(t, second, auction)
	db.AcceptTerms(t, second, auction) // accepting twice is not an error

	bid1 := db.PlaceBidSQL(t, auction, first, auction.OpeningMinor)
	bid2 := db.PlaceBidSQL(t, auction, second, auction.OpeningMinor+auction.IncrementMinor)
	bid3 := db.PlaceBidSQL(t, auction, first, auction.OpeningMinor+3*auction.IncrementMinor)

	if bid1.Seq != 1 || bid2.Seq != 2 || bid3.Seq != 3 {
		t.Errorf("sequence numbers = %d, %d, %d; want 1, 2, 3", bid1.Seq, bid2.Seq, bid3.Seq)
	}
	if bid1.AliasNo != 1 || bid2.AliasNo != 2 || bid3.AliasNo != 1 {
		t.Errorf("aliases = %d, %d, %d; want a stable alias per bidder: 1, 2, 1", bid1.AliasNo, bid2.AliasNo, bid3.AliasNo)
	}
	if bid1.Extended || bid3.EndsAt != auction.EndsAt {
		t.Errorf("a bid a day before the deadline moved it: %+v", bid3)
	}

	after := db.LoadAuction(t, auction.ID)
	if after.BidCount != 3 || after.CurrentBidMinor == nil || *after.CurrentBidMinor != bid3.AmountMinor || after.Version != auction.Version+3 {
		t.Errorf("auction after three bids = count %d, price %v, version %d (was %d)",
			after.BidCount, after.CurrentBidMinor, after.Version, auction.Version)
	}
	var leaderAlias, publicBids int
	if err := db.Pool.QueryRow(ctx, `SELECT leader_alias_no, (SELECT count(*) FROM public_bids WHERE auction_id = $1)
		FROM public_auctions WHERE auction_id = $1`, auction.ID).Scan(&leaderAlias, &publicBids); err != nil {
		t.Fatal(err)
	}
	if leaderAlias != 1 || publicBids != 3 {
		t.Errorf("public view: leader alias %d with %d bids, want alias 1 and 3 bids", leaderAlias, publicBids)
	}

	// The ledger's own rules decide, for the fixture as for the engine.
	wantFailure(t, func(tb testing.TB) { db.PlaceBidSQL(tb, auction, first, bid3.AmountMinor+auction.IncrementMinor) },
		"the current leader cannot outbid themselves")
	wantFailure(t, func(tb testing.TB) { db.PlaceBidSQL(tb, auction, second, bid3.AmountMinor+100) },
		"minimum increment")
	stranger := db.ApprovedBidder(t)
	wantFailure(t, func(tb testing.TB) { db.PlaceBidSQL(tb, auction, stranger, bid3.AmountMinor+auction.IncrementMinor) },
		"has not accepted the terms")
	db.AcceptTerms(t, seller, auction)
	wantFailure(t, func(tb testing.TB) { db.PlaceBidSQL(tb, auction, seller, bid3.AmountMinor+auction.IncrementMinor) },
		"sellers cannot bid on their own lots")
	unapproved := db.VerifiedUser(t)
	db.AcceptTerms(t, unapproved, auction)
	wantFailure(t, func(tb testing.TB) { db.PlaceBidSQL(tb, auction, unapproved, bid3.AmountMinor+auction.IncrementMinor) },
		"not an approved, active account")
	// A refused bid leaves the ledger and the auction untouched.
	if untouched := db.LoadAuction(t, auction.ID); untouched.BidCount != 3 || untouched.Version != after.Version {
		t.Errorf("refused bids changed the auction: %+v", untouched)
	}

	draft := db.DraftAuction(t, db.Listing(t, seller, ListingOptions{}), AuctionOptions{})
	wantFailure(t, func(tb testing.TB) { db.AcceptTerms(tb, first, draft) }, "still a draft")
}

func TestPlaceBidSQLExtendsTheDeadline(t *testing.T) {
	t.Parallel()
	db := NewDB(t)
	seller := db.VerifiedSeller(t)
	// Twenty seconds to go and a two-minute window: every bid extends.
	auction := db.PublishedAuction(t, db.Listing(t, seller, ListingOptions{}), AuctionOptions{StartsIn: -time.Hour, EndsIn: 20 * time.Second})
	bidder := db.ApprovedBidder(t)
	db.AcceptTerms(t, bidder, auction)

	bid := db.PlaceBidSQL(t, auction, bidder, auction.OpeningMinor)
	if !bid.Extended {
		t.Fatalf("a bid %s before the deadline did not extend it: %+v", auction.EndsAt.Sub(bid.AcceptedAt), bid)
	}
	if want := bid.AcceptedAt.Add(2 * time.Minute); !bid.EndsAt.Equal(want) {
		t.Errorf("new deadline = %s, want the acceptance time plus the extension, %s", bid.EndsAt, want)
	}
	after := db.LoadAuction(t, auction.ID)
	if !after.EndsAt.Equal(bid.EndsAt) {
		t.Errorf("the auction's deadline = %s, want the bid's %s", after.EndsAt, bid.EndsAt)
	}
	if n := countRows(t, db, `SELECT extension_count FROM auctions WHERE id = $1`, auction.ID); n != 1 {
		t.Errorf("extension count = %d, want 1", n)
	}
}

func TestCloseAuctionSQL(t *testing.T) {
	t.Parallel()
	db := NewDB(t)
	seller := db.VerifiedSeller(t)
	over := AuctionOptions{StartsIn: -3 * time.Hour, EndsIn: -time.Minute}
	history := func(auction Auction, amounts ...int64) (last Bid, bidders []User) {
		t.Helper()
		bidders = []User{db.ApprovedBidder(t), db.ApprovedBidder(t)}
		for i, amount := range amounts {
			bidder := bidders[i%2]
			db.AcceptTerms(t, bidder, auction)
			last = db.PlaceBidSQLAt(t, auction, bidder, amount, auction.StartsAt.Add(time.Duration(i+1)*10*time.Minute))
		}
		return last, bidders
	}

	t.Run("sold", func(t *testing.T) {
		auction := db.PublishedAuction(t, db.Listing(t, seller, ListingOptions{}), over)
		last, bidders := history(auction, auction.OpeningMinor, auction.OpeningMinor+auction.IncrementMinor)
		if want := auction.StartsAt.Add(20 * time.Minute); !last.AcceptedAt.Equal(want) || last.Extended {
			t.Errorf("historical bid accepted at %s (extended %t), want %s and no extension", last.AcceptedAt, last.Extended, want)
		}
		outcome := db.CloseAuctionSQL(t, auction)
		if outcome.Result != "sold" || outcome.WinnerID == nil || *outcome.WinnerID != bidders[1].ID ||
			outcome.WinningBidID == nil || *outcome.WinningBidID != last.ID || *outcome.FinalAmountMinor != last.AmountMinor {
			t.Errorf("outcome = %+v, want the second bidder winning with the last bid", outcome)
		}
		closed := db.LoadAuction(t, auction.ID)
		if closed.Status != "closed" || closed.Version != auction.Version+3 {
			t.Errorf("closed auction = status %s at version %d, want closed at %d", closed.Status, closed.Version, auction.Version+3)
		}
		wantFailure(t, func(tb testing.TB) { db.CloseAuctionSQL(tb, auction) }, "cannot receive an outcome")
	})

	t.Run("reserve not met", func(t *testing.T) {
		opts := over
		opts.Reserve = defaultOpeningMinor * 2
		auction := db.PublishedAuction(t, db.Listing(t, seller, ListingOptions{}), opts)
		last, _ := history(auction, auction.OpeningMinor)
		outcome := db.CloseAuctionSQL(t, auction)
		if outcome.Result != "unsold_reserve_not_met" || outcome.WinnerID != nil || outcome.WinningBidID != nil ||
			outcome.FinalAmountMinor == nil || *outcome.FinalAmountMinor != last.AmountMinor {
			t.Errorf("outcome = %+v, want unsold with the highest offer recorded and no winner", outcome)
		}
	})

	t.Run("no bids", func(t *testing.T) {
		auction := db.PublishedAuction(t, db.Listing(t, seller, ListingOptions{}), over)
		if outcome := db.CloseAuctionSQL(t, auction); outcome.Result != "unsold_no_bids" || outcome.FinalAmountMinor != nil {
			t.Errorf("outcome = %+v, want unsold_no_bids", outcome)
		}
	})

	t.Run("not before the deadline", func(t *testing.T) {
		auction := db.PublishedAuction(t, db.Listing(t, seller, ListingOptions{}), AuctionOptions{})
		wantFailure(t, func(tb testing.TB) { db.CloseAuctionSQL(tb, auction) }, "cannot close before its deadline")
		// History belongs inside the bidding window, even in seed mode.
		bidder := db.ApprovedBidder(t)
		db.AcceptTerms(t, bidder, auction)
		wantFailure(t, func(tb testing.TB) {
			db.PlaceBidSQLAt(tb, auction, bidder, auction.OpeningMinor, auction.StartsAt.Add(-time.Hour))
		}, "outside the bidding window")
	})
}

func countRows(t *testing.T, db *DB, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := db.Pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}
