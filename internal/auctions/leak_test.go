package auctions_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// secret is a confidential value planted in the database, and what it is.
type secret struct {
	what  string
	value string
}

var anyUUID = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

// leaks returns the secrets that appear in a document, compared without regard to
// case. A secret that is not itself an identifier is looked for with the
// document's identifiers blanked, so that a run of digits cannot be found inside a
// random id.
func leaks(document []byte, planted []secret) []secret {
	raw := strings.ToLower(string(document))
	blanked := strings.ToLower(anyUUID.ReplaceAllString(string(document), "<id>"))
	var found []secret
	for _, s := range planted {
		needle, haystack := strings.ToLower(s.value), blanked
		if anyUUID.MatchString(needle) {
			haystack = raw
		}
		if strings.Contains(haystack, needle) {
			found = append(found, s)
		}
	}
	return found
}

const (
	hiddenReserve      = 913_377_700 // PKR 9,133,777.00
	hiddenReserveMajor = "9133777"
	hiddenReserveMinor = "913377700"
)

// TestNothingConfidentialLeaves fills every confidential column around a set of
// lots with unmistakable values and then reads every public response of this
// domain, as a visitor and as signed-in accounts that have nothing to do with the
// lots. None of the values may appear anywhere.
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
	// identify gives an account an unmistakable name, address and number.
	identify := func(role string, user testkit.User, n int) testkit.User {
		t.Helper()
		name := fmt.Sprintf("%sNAME Tariq Zulfiqar %d", role, n)
		legal := fmt.Sprintf("%sLEGAL Tariq Mahmood Zulfiqar %d", role, n)
		email := fmt.Sprintf("%s-secret-%d@leak.example", strings.ToLower(role), n)
		phone := fmt.Sprintf("+92301555%04d", 4000+n)
		w.exec(t, `UPDATE users SET display_name = $2, legal_name = $3, email = $4, phone_e164 = $5 WHERE id = $1`,
			user.ID, name, legal, email, phone)
		who := strings.ToLower(role)
		plant("the "+who+"'s display name", name)
		plant("the "+who+"'s legal name", legal)
		plant("the "+who+"'s name, in part", "Zulfiqar")
		plant("the "+who+"'s email address", email)
		plant("the "+who+"'s phone number", phone)
		plant("the "+who+"'s phone number without the plus", strings.TrimPrefix(phone, "+"))
		plant("the "+who+"'s account id", user.ID.String())
		user.DisplayName, user.Email, user.Phone = name, email, phone
		return user
	}

	seller := identify("SELLER", w.VerifiedSeller(t), 1)
	w.exec(t, `UPDATE seller_profiles SET business_name = 'SELLERBUSINESS Zulfiqar Motors', address_line = 'SELLERADDRESS 1 Hidden Road' WHERE user_id = $1`, seller.ID)
	plant("the seller's business name", "SELLERBUSINESS")
	plant("the seller's address", "SELLERADDRESS")
	for len(w.bidders) < 2 {
		w.bidders = append(w.bidders, w.ApprovedBidder(t))
	}
	for i := range w.bidders {
		w.bidders[i] = identify("BIDDER", w.bidders[i], 2+i)
	}
	asker := identify("ASKER", w.VerifiedUser(t), 4)
	moderator := identify("STAFF", w.Staff(t, authz.RoleSupport), 5)

	plant("the reserve", hiddenReserveMajor)
	plant("the reserve in minor units", hiddenReserveMinor)
	plant("the pickup address", "PICKUPADDRESS")
	plant("the pickup address, in part", "99 Private Lane")
	plant("the private file name of an image", "ORIGINALFILENAME")
	plant("the private bucket", "originals/")
	plant("a question nobody published", "PENDINGQUESTION")
	plant("a question that was rejected", "REJECTEDQUESTION")
	plant("an answer nobody published", "PENDINGANSWER")
	plant("a viewing request", "VIEWINGMESSAGE")
	plant("the reply to a viewing request", "VIEWINGREPLY")
	plant("a report", "REPORTDETAILS")
	plant("the reporter's address", "reporter-secret@leak.example")
	plant("the reason of a moderation decision", "MODERATIONREASON")
	plant("the reason a lot was cancelled", "withdrawn by the seller")
	plant("the reason of a review", "Fixture: review recorded")
	plant("a lot nobody published", "DRAFTMAKE")

	// build makes a lot with every confidential column filled.
	var lots []lot
	build := func(s spec) lot {
		t.Helper()
		l := w.lot(t, seller, s)
		plant(fmt.Sprintf("the full chassis number of lot %d", l.Auction.LotNumber), l.Listing.VIN)
		plant(fmt.Sprintf("the registration number of lot %d", l.Auction.LotNumber), l.Listing.RegistrationNo)
		plant(fmt.Sprintf("the listing id of lot %d", l.Auction.LotNumber), l.Listing.ID.String())
		if !s.Draft {
			lots = append(lots, l)
		}
		return l
	}
	// The pickup address is set, and an image added, while the listing can still
	// change; the kit's fixture address is planted as well.
	plant("the kit's pickup address", "7 Fixture Lane")
	live := build(spec{Reserve: hiddenReserve, Bids: []int64{rupees(8_000_000), rupees(8_025_000)}, Featured: 1})
	upcoming := build(spec{Reserve: hiddenReserve, StartsIn: time.Hour, EndsIn: 25 * time.Hour})
	sold := build(ended(spec{Reserve: hiddenReserve, Bids: []int64{rupees(8_000_000), rupees(9_200_000)}, Close: true}))
	unsold := build(ended(spec{Reserve: hiddenReserve, Bids: []int64{rupees(8_000_000), rupees(8_025_000)}, Close: true}))
	cancelled := build(spec{Reserve: hiddenReserve, StartsIn: 2 * time.Hour, EndsIn: 26 * time.Hour, Cancel: true})
	draft := build(spec{Make: "DRAFTMAKE", Model: "Hidden", Trim: "X", Year: 2020, Reserve: hiddenReserve, Draft: true})
	// Images are added before publication, so one more lot carries them.
	listing := w.Listing(t, seller, testkit.ListingOptions{ReserveMinor: hiddenReserve})
	w.exec(t, `UPDATE listings SET pickup_address_private = 'PICKUPADDRESS 99 Private Lane, DHA Phase 5' WHERE id = $1`, listing.ID)
	w.addImage(t, listing, image{Author: "Fixture Photographer", License: "CC BY-SA 4.0"})
	w.addImage(t, listing, image{Author: "AWAITINGREVIEWAUTHOR", License: "CC0", Status: "ready"})
	plant("the credit of an image nobody published", "AWAITINGREVIEWAUTHOR")
	plant("the full chassis number of the lot with images", listing.VIN)
	plant("the registration number of the lot with images", listing.RegistrationNo)
	withImages := lot{Listing: listing, Seller: seller, Auction: w.PublishedAuction(t, listing, testkit.AuctionOptions{})}
	lots = append(lots, withImages)

	// Questions in every state, a viewing request with its reply, and a report.
	askerC, sellerC, moderatorC := w.SignIn(t, asker), w.SignIn(t, seller), w.SignIn(t, moderator)
	ask := func(body string) string {
		return fmt.Sprint(object(t, askerC.POST(t, questionsPath(live), map[string]any{"body": body}).RequireStatus(t, http.StatusCreated))["id"])
	}
	decide := func(id, target, decision string) {
		moderatorC.POST(t, "/v1/admin/questions/"+id+"/moderate", map[string]any{
			"target": target, "decision": decision, "reason": "MODERATIONREASON read and decided",
		}).RequireStatus(t, http.StatusOK)
	}
	ask("PENDINGQUESTION is the price negotiable?")
	decide(ask("REJECTEDQUESTION why so expensive?"), "question", "reject")
	answered := ask("Is the second key with the car?")
	decide(answered, "question", "publish")
	sellerC.POST(t, "/v1/seller/questions/"+answered+"/answer", map[string]any{"body": "PENDINGANSWER yes, both."}).RequireStatus(t, http.StatusOK)
	public := ask("Are the tyres original?")
	decide(public, "question", "publish")
	sellerC.POST(t, "/v1/seller/questions/"+public+"/answer", map[string]any{"body": "They were replaced in 2025."}).RequireStatus(t, http.StatusOK)
	decide(public, "answer", "publish")
	// A bidder asks too: the alias is all that may show.
	byBidder := fmt.Sprint(object(t, w.SignIn(t, w.bidders[0]).POST(t, questionsPath(live), map[string]any{"body": "Is there a service book?"}).RequireStatus(t, http.StatusCreated))["id"])
	decide(byBidder, "question", "publish")

	viewing := object(t, askerC.POST(t, viewingPath(live), map[string]any{
		"preferred_window": "Saturday morning", "message": "VIEWINGMESSAGE I will bring a mechanic.",
	}).RequireStatus(t, http.StatusCreated))
	sellerC.POST(t, respondPath(viewing["id"]), map[string]any{"status": "confirmed", "response_note": "VIEWINGREPLY at the gate."}).RequireStatus(t, http.StatusOK)
	w.POST(t, reportPath(live), map[string]any{
		"reason_code": "suspected_fraud", "details": "REPORTDETAILS the photographs are of another car.", "reporter_email": "reporter-secret@leak.example",
	}).RequireStatus(t, http.StatusCreated)

	// Who reads: a visitor, an unrelated member who watches every lot, and an
	// unrelated approved bidder.
	member := w.SignIn(t, w.VerifiedUser(t))
	for _, l := range lots {
		member.PUT(t, watchPath(l), nil).RequireStatus(t, http.StatusOK)
	}
	readers := map[string]*testkit.Client{"a visitor": w.Client, "a member": member, "a bidder": w.SignIn(t, w.ApprovedBidder(t))}

	gets := []string{
		"/v1/home",
		"/v1/auctions", "/v1/auctions" + query("view", "upcoming"), "/v1/auctions" + query("view", "results"),
		"/v1/auctions" + query("view", "results", "outcome", "sold"), "/v1/auctions" + query("view", "results", "outcome", "unsold"),
		"/v1/auctions" + query("q", "honda civic", "sort", "price_desc", "reserve", "reserve_not_met"),
		"/v1/auctions" + query("q", "DRAFTMAKE"), "/v1/auctions" + query("make", "Honda", "price_max", "9133777"),
		"/v1/auctions/facets", "/v1/auctions/facets" + query("view", "upcoming"), "/v1/auctions/facets" + query("view", "results"),
		"/v1/sitemap/lots", "/v1/photo-credits",
		"/v1/meta", "/v1/terms", "/v1/terms/buyer_terms", "/v1/terms/buyer_terms/versions", "/v1/terms/buyer_terms/versions/0.1-draft",
		"/v1/fees/schedule",
		// The draft, asked for directly: the refusal must not describe it either.
		fmt.Sprintf("/v1/lots/%d", draft.Auction.LotNumber), questionsPath(draft),
	}
	for _, l := range lots {
		gets = append(gets, fmt.Sprintf("/v1/lots/%d", l.Auction.LotNumber), questionsPath(l), questionsPath(l)+query("page_size", "1", "page", "2"))
	}
	checked := 0
	check := func(who, what string, response *testkit.Response) {
		t.Helper()
		checked++
		body := response.Body
		// A search echoes the filters it was asked for. What the caller typed is
		// not a leak; everything else in the response is checked.
		if document, ok := response.JSON.(map[string]any); ok && document["applied_filters"] != nil {
			rest := map[string]any{}
			for key, value := range document {
				if key != "applied_filters" {
					rest[key] = value
				}
			}
			var err error
			if body, err = json.Marshal(rest); err != nil {
				t.Fatal(err)
			}
		}
		for _, found := range leaks(body, planted) {
			t.Errorf("%s: %s contains %s (%q)", who, what, found.what, found.value)
		}
	}
	for who, client := range readers {
		for _, path := range gets {
			check(who, "GET "+path, client.GET(t, path))
		}
		// Estimates priced with a lot's frozen schedule, and without one.
		for _, l := range lots {
			check(who, "the buyer estimate of a lot", client.POST(t, "/v1/fees/buyer-estimate",
				map[string]any{"amount": "8475000", "auction_id": l.Auction.ID}).RequireStatus(t, http.StatusOK))
		}
		check(who, "the buyer estimate of the draft", client.POST(t, "/v1/fees/buyer-estimate",
			map[string]any{"amount": "8475000", "auction_id": draft.Auction.ID}))
		check(who, "the seller estimate", client.POST(t, "/v1/fees/seller-estimate", map[string]any{"sale_price": "8475000"}))
	}
	// The member's own lists show the same public lots.
	check("a member", "GET /v1/me/watchlist", member.GET(t, "/v1/me/watchlist").RequireStatus(t, http.StatusOK))
	if checked < 100 {
		t.Fatalf("only %d responses were checked", checked)
	}

	// The checks above prove something only if the public data is really there.
	page := object(t, w.GET(t, fmt.Sprintf("/v1/lots/%d", live.Auction.LotNumber)).RequireStatus(t, http.StatusOK))
	vehicle := page["vehicle"].(map[string]any)
	if masked := fmt.Sprint(vehicle["chassis_number_masked"]); masked != "******"+live.Listing.VIN[len(live.Listing.VIN)-6:] {
		t.Errorf("the chassis number is shown as %q, want the mask and the last six characters", masked)
	}
	if vehicle["pickup_city"] != "Lahore" || vehicle["registration_region"] != "Punjab" {
		t.Errorf("the lot page says %v, %v", vehicle["pickup_city"], vehicle["registration_region"])
	}
	if state := page["state"].(map[string]any); state["reserve_status"] != "reserve_not_met" || state["leader_alias"] != "Bidder 2" {
		t.Errorf("the live lot's state: reserve %v, leader %v", state["reserve_status"], state["leader_alias"])
	}
	if number(t, page["questions_count"]) != 3 {
		t.Errorf("the lot page counts %v questions, want the three that are published", page["questions_count"])
	}
	questions := items(t, w.GET(t, questionsPath(live)).RequireStatus(t, http.StatusOK))
	var shown []string
	for _, q := range questions {
		answer := "no answer"
		if a, ok := q["answer"].(map[string]any); ok {
			answer = fmt.Sprint(a["body"])
		}
		shown = append(shown, fmt.Sprintf("%v by %v: %s", q["body"], q["asked_by"], answer))
	}
	wantShown := []string{
		"Is there a service book? by Bidder 1: no answer",
		"Are the tyres original? by Member: They were replaced in 2025.",
		"Is the second key with the car? by Member: no answer",
	}
	if strings.Join(shown, "|") != strings.Join(wantShown, "|") {
		t.Errorf("the public questions are\n  %s\nwant\n  %s", strings.Join(shown, "\n  "), strings.Join(wantShown, "\n  "))
	}
	credits := items(t, w.GET(t, "/v1/photo-credits").RequireStatus(t, http.StatusOK))
	if len(credits) != 1 || credits[0]["credit"].(map[string]any)["author"] != "Fixture Photographer" {
		t.Errorf("the photo credits = %v", credits)
	}

	// A sale price and a final offer are told apart wherever a lot is listed: the
	// sold lot shows what it sold for, the lot that missed its reserve shows a
	// final offer and never a sale.
	kinds := func(what string, cards []map[string]any) {
		t.Helper()
		seen := map[int]string{}
		for _, card := range cards {
			price := card["display_price"].(map[string]any)
			seen[number(t, card["lot_number"])] = fmt.Sprintf("%v %v", price["kind"], price["amount"].(map[string]any)["amount"])
		}
		if got := seen[sold.Auction.LotNumber]; got != "sold_for 9200000.00" {
			t.Errorf("%s: the sold lot shows %q, want sold_for 9200000.00", what, got)
		}
		if got := seen[unsold.Auction.LotNumber]; got != "final_offer 8025000.00" {
			t.Errorf("%s: the unsold lot shows %q, want final_offer 8025000.00", what, got)
		}
	}
	// The cancelled lot of this test ended without a bid; it is filtered out here.
	withPrice := func(cards []map[string]any) []map[string]any {
		var out []map[string]any
		for _, card := range cards {
			if card["display_price"].(map[string]any)["amount"] != nil {
				out = append(out, card)
			}
		}
		return out
	}
	kinds("the results view", withPrice(items(t, w.GET(t, "/v1/auctions"+query("view", "results")))))
	kinds("the home page", objects(t, object(t, w.GET(t, "/v1/home"))["recent_results"]))
	kinds("the watchlist", withPrice(items(t, member.GET(t, "/v1/me/watchlist"))))
	for l, want := range map[*lot][2]string{&sold: {"sold", "9200000.00"}, &unsold: {"unsold_reserve_not_met", "8025000.00"}} {
		state := object(t, w.GET(t, fmt.Sprintf("/v1/lots/%d", l.Auction.LotNumber)))["state"].(map[string]any)
		if state["result"] != want[0] || state["final_amount"].(map[string]any)["amount"] != want[1] {
			t.Errorf("lot %d: result %v with final amount %v, want %s with %s", l.Auction.LotNumber, state["result"], state["final_amount"], want[0], want[1])
		}
	}
	if state := object(t, w.GET(t, fmt.Sprintf("/v1/lots/%d", unsold.Auction.LotNumber)))["state"].(map[string]any); state["reserve_status"] != "reserve_not_met" {
		t.Errorf("the unsold lot's reserve status is %v", state["reserve_status"])
	}
	_, _ = upcoming, cancelled

	// The two private audiences each see their side and nothing of the other's
	// account: the seller reads aliases, the buyer reads the lot.
	sellerSecrets, buyerSecrets := []secret{}, []secret{}
	for _, s := range planted {
		switch {
		case strings.HasPrefix(s.what, "the asker's"), strings.HasPrefix(s.what, "the bidder's"), strings.HasPrefix(s.what, "the staff's"),
			strings.Contains(s.what, "report"), s.value == "PENDINGQUESTION", s.value == "REJECTEDQUESTION", s.value == "MODERATIONREASON":
			sellerSecrets = append(sellerSecrets, s)
		}
		switch {
		case strings.HasPrefix(s.what, "the seller's"), strings.HasPrefix(s.what, "the bidder's"), strings.HasPrefix(s.what, "the staff's"),
			strings.Contains(s.what, "reserve"), strings.Contains(s.what, "pickup"), strings.Contains(s.what, "chassis"),
			strings.Contains(s.what, "registration number"), s.value == "PENDINGANSWER", s.value == "MODERATIONREASON":
			buyerSecrets = append(buyerSecrets, s)
		}
	}
	for _, path := range []string{sellerQuestionsPath(live), sellerViewingsPath(live), sellerQuestionsPath(live) + query("unanswered", "true")} {
		for _, found := range leaks(sellerC.GET(t, path).RequireStatus(t, http.StatusOK).Body, sellerSecrets) {
			t.Errorf("the seller: GET %s contains %s (%q)", path, found.what, found.value)
		}
	}
	for _, path := range []string{"/v1/me/viewing-requests", "/v1/me/watchlist", "/v1/me/saved-searches", questionsPath(live)} {
		for _, found := range leaks(askerC.GET(t, path).RequireStatus(t, http.StatusOK).Body, buyerSecrets) {
			t.Errorf("the asker: GET %s contains %s (%q)", path, found.what, found.value)
		}
	}
	// What the two wrote to each other does reach the other, and only them.
	if body := string(askerC.GET(t, "/v1/me/viewing-requests").Body); !strings.Contains(body, "VIEWINGREPLY") {
		t.Error("the buyer does not see the seller's reply to their viewing request")
	}
	if body := string(sellerC.GET(t, sellerViewingsPath(live)).Body); !strings.Contains(body, "VIEWINGMESSAGE") {
		t.Error("the seller does not see the message of the viewing request")
	}

	// Nothing confidential was put into a job or an audit entry either: neither
	// the texts, nor anyone's name, address or number.
	var journal []secret
	for _, s := range planted {
		if !strings.HasSuffix(s.what, "account id") && !strings.Contains(s.what, "listing id") && s.value != "MODERATIONREASON" {
			journal = append(journal, s)
		}
	}
	for what, sql := range map[string]string{
		"the job payloads":  `SELECT coalesce(string_agg(payload::text, ' '), '') FROM jobs`,
		"the audit entries": `SELECT coalesce(string_agg(metadata::text || ' ' || action || ' ' || target_id, ' '), '') FROM audit_log`,
	} {
		for _, found := range leaks([]byte(scalar[string](t, w, sql)), journal) {
			t.Errorf("%s contain %s (%q)", what, found.what, found.value)
		}
	}
}
