package lotview_test

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/secrets"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// secret is a confidential value planted in the database, and what it is.
type secret struct {
	what  string
	value string
}

// leaks returns the secrets that appear in a document. Text is compared without
// regard to case. A secret that is not itself an identifier is looked for with the
// document's identifiers blanked, so that a run of digits cannot be found inside a
// random id.
func leaks(document []byte, planted []secret) []secret {
	raw := strings.ToLower(string(document))
	blanked := strings.ToLower(withoutUUIDs(document))
	var found []secret
	for _, s := range planted {
		needle := strings.ToLower(s.value)
		haystack := blanked
		if anyUUID.MatchString(needle) {
			haystack = raw
		}
		if strings.Contains(haystack, needle) {
			found = append(found, s)
		}
	}
	return found
}

// TestNothingConfidentialLeaves builds lots whose confidential values are
// unmistakable and reads them through every method, as a visitor and as signed-in
// accounts that watch them. None of the values may appear anywhere in the JSON.
func TestNothingConfidentialLeaves(t *testing.T) {
	t.Parallel()
	w := newWorld(t)

	var planted []secret
	plant := func(what, value string) {
		t.Helper()
		if len(value) < 4 {
			t.Fatalf("the secret for %s (%q) is too short to prove anything", what, value)
		}
		planted = append(planted, secret{what, value})
	}
	// identify gives an account an unmistakable name, address and number, and
	// collects everything that identifies it.
	identify := func(role string, user testkit.User, profileTable string, n int) {
		t.Helper()
		name := fmt.Sprintf("%sNAME Tariq Zulfiqar %d", role, n)
		legal := fmt.Sprintf("%sLEGAL Tariq Mahmood Zulfiqar %d", role, n)
		email := fmt.Sprintf("%s-secret-%d@leak.example", strings.ToLower(role), n)
		phone := fmt.Sprintf("+92301555%04d", 4000+n)
		address := fmt.Sprintf("%sADDRESS %d Hidden Road, Gulberg", role, n)
		// The number is stored the way the product stores it: encrypted, with its
		// blind index. The display suffix is given letters no id or amount has.
		nationalID := fmt.Sprintf("352017766554%d", n)
		last4 := fmt.Sprintf("Q%dZ7", n)
		ciphertext := w.Keyring.Encrypt([]byte(nationalID), testkit.FieldAAD(profileTable, "national_id", user.ID))
		w.exec(t, `UPDATE users SET display_name = $2, legal_name = $3, email = $4, phone_e164 = $5 WHERE id = $1`,
			user.ID, name, legal, email, phone)
		w.exec(t, `
			UPDATE `+profileTable+`
			SET legal_name = $2, address_line = $3, national_id_last4 = $4, national_id_encrypted = $5, national_id_hmac = $6
			WHERE user_id = $1`,
			user.ID, legal, address, last4, ciphertext, w.Keyring.BlindIndex(secrets.PurposeNationalID, nationalID))
		who := strings.ToLower(role)
		plant("the "+who+"'s national id", nationalID)
		plant("the "+who+"'s display name", name)
		plant("the "+who+"'s legal name", legal)
		plant("the "+who+"'s name, in part", "Zulfiqar")
		plant("the "+who+"'s email address", email)
		plant("the "+who+"'s phone number", phone)
		plant("the "+who+"'s phone number without the plus", strings.TrimPrefix(phone, "+"))
		plant("the "+who+"'s address", address)
		plant("the "+who+"'s national id, last four", last4)
		plant("the "+who+"'s national id, encrypted (base64)", base64.StdEncoding.EncodeToString(ciphertext))
		plant("the "+who+"'s national id, encrypted (hex)", hex.EncodeToString(ciphertext))
		plant("the "+who+"'s account id", user.ID.String())
	}

	seller := w.VerifiedSeller(t, testkit.WithPayoutDestination())
	identify("SELLER", seller, "seller_profiles", 1)
	w.exec(t, `UPDATE seller_profiles SET business_name = 'SELLERBUSINESS Zulfiqar Motors' WHERE user_id = $1`, seller.ID)
	plant("the seller's business name", "SELLERBUSINESS")
	plant("the seller's payout destination", seller.PayoutDestinationID.String())
	plant("the seller's bank", "Test Bank Limited")

	first, second := w.ApprovedBidder(t), w.ApprovedBidder(t)
	identify("BIDDER", first, "bidder_profiles", 2)
	identify("BIDDER", second, "bidder_profiles", 3)

	plant("the reserve", hiddenReserveMajor)
	plant("the reserve in minor units", hiddenReserveMinor)
	plant("the pickup address", "PICKUPADDRESS")
	plant("the pickup address, in part", "99 Private Lane")
	plant("an original's storage key", "ORIGINALKEY")
	plant("the private bucket", "originals/")
	plant("an original's file name", "FILENAME")
	plant("the inspector's name", "INSPECTORNAME")
	plant("the inspector's name, in part", "Javed Person")
	plant("a verification note", "VERIFICATIONNOTE")
	plant("a checklist key nobody published", "PRIVATECHECKLISTKEY")
	plant("the text of an image awaiting review", "AWAITINGREVIEW")
	plant("the text of an image taken down", "TAKENDOWN")
	plant("a question nobody published", "PENDINGQUESTION")
	plant("a viewing request", "VIEWINGMESSAGE")
	plant("the reason of a review", "Fixture: review recorded")

	// A lot of the kind asked for, with every confidential column filled.
	type lot struct {
		listing testkit.Listing
		auction testkit.Auction
	}
	var lots []lot
	build := func(options testkit.AuctionOptions, amounts []int64, close bool) {
		t.Helper()
		listing := w.Listing(t, seller, testkit.ListingOptions{})
		w.exec(t, `UPDATE listings SET pickup_address_private = 'PICKUPADDRESS 99 Private Lane, DHA Phase 5' WHERE id = $1`, listing.ID)
		e := w.furnish(t, listing)
		options.Reserve = hiddenReserve
		auction := w.PublishedAuction(t, listing, options)
		for i, amount := range amounts {
			bidder := []testkit.User{first, second}[i%2]
			w.AcceptTerms(t, bidder, auction)
			if close {
				w.PlaceBidSQLAt(t, auction, bidder, amount, auction.StartsAt.Add(time.Duration(i+1)*10*time.Minute))
			} else {
				w.PlaceBidSQL(t, auction, bidder, amount)
			}
		}
		if close {
			w.CloseAuctionSQL(t, auction)
		}
		w.exec(t, `INSERT INTO lot_questions (auction_id, asker_user_id, body) VALUES ($1, $2, 'PENDINGQUESTION is the reserve high?')`,
			auction.ID, first.ID)
		w.exec(t, `INSERT INTO viewing_requests (auction_id, user_id, preferred_window, message) VALUES ($1, $2, 'Saturday morning', 'VIEWINGMESSAGE call me')`,
			auction.ID, second.ID)

		var vin, registration []byte
		if err := w.Pool.QueryRow(w.ctx, `SELECT vin_encrypted, registration_no_encrypted FROM listings WHERE id = $1`, listing.ID).Scan(&vin, &registration); err != nil {
			t.Fatal(err)
		}
		n := len(lots) + 1
		plant(fmt.Sprintf("the full chassis number of lot %d", n), listing.VIN)
		plant(fmt.Sprintf("more than six characters of the chassis number of lot %d", n), listing.VIN[len(listing.VIN)-7:])
		plant(fmt.Sprintf("the chassis number of lot %d, encrypted", n), base64.StdEncoding.EncodeToString(vin))
		plant(fmt.Sprintf("the registration number of lot %d", n), listing.RegistrationNo)
		plant(fmt.Sprintf("the registration number of lot %d without its dash", n), strings.ReplaceAll(listing.RegistrationNo, "-", ""))
		plant(fmt.Sprintf("the registration number of lot %d, encrypted", n), base64.StdEncoding.EncodeToString(registration))
		for what, a := range map[string]asset{"awaiting review": e.AwaitingReview, "taken down": e.TakenDown, "private": e.Private} {
			plant(fmt.Sprintf("the asset %s of lot %d", what, n), a.ID.String())
			for _, key := range a.Keys {
				plant(fmt.Sprintf("a rendition of the asset %s of lot %d", what, n), key)
			}
		}
		plant(fmt.Sprintf("the reviewer of lot %d", n), e.Reviewer.ID.String())
		lots = append(lots, lot{listing, w.LoadAuction(t, auction.ID)})
	}
	ended := testkit.AuctionOptions{StartsIn: -2 * time.Hour, EndsIn: -time.Minute}
	build(testkit.AuctionOptions{}, []int64{rupees(8_000_000), rupees(8_025_000)}, false)      // live, reserve not met
	build(ended, []int64{rupees(8_000_000), rupees(8_025_000), rupees(8_050_000)}, true)       // unsold, reserve not met
	build(ended, []int64{rupees(8_000_000), rupees(9_200_000)}, true)                          // sold above the reserve
	build(testkit.AuctionOptions{StartsIn: 2 * time.Hour, EndsIn: 26 * time.Hour}, nil, false) // upcoming
	build(testkit.AuctionOptions{StartsIn: -time.Hour, EndsIn: 20 * time.Minute, ExtensionWindowSeconds: 1800, ExtensionSeconds: 1800},
		[]int64{rupees(8_000_000)}, false) // extended

	// The planted values are really there: the scan finds each of them in a
	// document that does carry it.
	for _, s := range planted {
		control := []byte(fmt.Sprintf(`{"id":"%s","note":%q}`, uuid.New(), "x "+s.value+" y"))
		if len(leaks(control, []secret{s})) != 1 {
			t.Fatalf("the scan does not find %s (%q) where it is present", s.what, s.value)
		}
	}
	var stored int
	if err := w.Pool.QueryRow(w.ctx, `
		SELECT count(*) FROM listings l JOIN auctions a ON a.listing_id = l.id
		WHERE l.pickup_address_private LIKE 'PICKUPADDRESS%' AND l.reserve_minor = $1 AND a.reserve_minor = $1
		  AND l.vin_encrypted IS NOT NULL AND l.registration_no_encrypted IS NOT NULL`, int64(hiddenReserve)).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != len(lots) {
		t.Fatalf("%d of %d lots hold the planted values; the fixtures did not write what this test looks for", stored, len(lots))
	}

	// The audiences: a visitor, the leading bidder watching every lot, the seller
	// watching their own lots, and an account that has nothing to do with them.
	stranger := w.VerifiedUser(t)
	for _, l := range lots {
		for _, account := range []testkit.User{first, seller} {
			w.exec(t, `INSERT INTO watchlist (user_id, auction_id) VALUES ($1, $2)`, account.ID, l.auction.ID)
		}
	}
	audiences := map[string]lotview.CardOptions{
		"a visitor":           {},
		"the leading bidder":  {WatcherID: &first.ID},
		"the seller":          {WatcherID: &seller.ID},
		"an unrelated member": {WatcherID: &stranger.ID},
	}

	documents := map[string][]byte{}
	read := func(name string, value any, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		documents[name] = encode(t, value)
	}
	var all []uuid.UUID
	for _, l := range lots {
		all = append(all, l.auction.ID)
	}
	states, err := w.reader.States(w.ctx, w.Pool, all)
	read("States", states, err)
	refs, err := w.reader.Refs(w.ctx, w.Pool, all)
	read("Refs", refs, err)
	for audience, options := range audiences {
		cards, err := w.reader.Cards(w.ctx, w.Pool, all, options)
		read("Cards for "+audience, cards, err)
		if len(cards) != len(lots) {
			t.Fatalf("Cards for %s returned %d cards, want %d", audience, len(cards), len(lots))
		}
		for _, card := range cards {
			conform(t, "LotCard", card)
		}
	}
	for i, l := range lots {
		n := fmt.Sprintf(" of lot %d", i+1)
		state, err := w.reader.State(w.ctx, w.Pool, l.auction.ID)
		read("State"+n, state, err)
		conform(t, "AuctionState", state)
		ref, err := w.reader.Ref(w.ctx, w.Pool, l.auction.ID)
		read("Ref"+n, ref, err)
		for audience, options := range audiences {
			card, err := w.reader.Card(w.ctx, w.Pool, l.auction.ID, options)
			read("Card"+n+" for "+audience, card, err)
		}
		detail, err := w.reader.DetailByLotNumber(w.ctx, w.Pool, l.auction.LotNumber)
		read("DetailByLotNumber"+n, detail, err)
		conform(t, "LotDetail", detail)
		preview, err := w.reader.PreviewByListing(w.ctx, w.Pool, l.listing.ID)
		read("PreviewByListing"+n, preview, err)
		conform(t, "SellerListingPreview", preview)
		bids, total, err := w.reader.Bids(w.ctx, w.Pool, l.auction.ID, 100, 0)
		read("Bids"+n, map[string]any{"items": bids, "total": total}, err)
	}

	if len(documents) < 40 {
		t.Fatalf("only %d documents were read; the test lost part of its coverage", len(documents))
	}
	for name, document := range documents {
		for _, found := range leaks(document, planted) {
			t.Errorf("%s carries %s (%q):\n%s", name, found.what, found.value, document)
		}
	}

	// The page does show the six characters it is allowed to, so the scan above
	// is not passing because the vehicle is missing altogether.
	for i, l := range lots {
		detail := string(documents[fmt.Sprintf("DetailByLotNumber of lot %d", i+1)])
		if !strings.Contains(detail, `"chassis_number_masked":"******`+l.listing.VIN[len(l.listing.VIN)-6:]+`"`) {
			t.Errorf("lot %d does not show the masked chassis number", i+1)
		}
		if !strings.Contains(detail, `"reserve_status":"reserve_`) {
			t.Errorf("lot %d does not say whether its reserve was met", i+1)
		}
	}
}
