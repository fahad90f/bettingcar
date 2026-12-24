package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// The journeys walk the product from the outside: every step is an HTTP request of
// a person with their own session, the workers run as they do in production, and
// messages are read from the local mailbox. What they add to the tests of each
// domain is that the domains fit together.

const (
	journeyPassword = "correct-horse-battery-9"
	journeyChassis  = "NLHFE1650N0204531"
	journeyPlate    = "LEB-9473"
	// The reserve is an amount nobody bids, so that finding it anywhere is a leak.
	journeyReserve = "8431337"
	journeyAddress = "House 27, Street 4, Sentinel Colony, Lahore"
	journeyReason  = "Checked against the documents provided."
)

type journey struct {
	t *testing.T
	h *testkit.Harness
	// outsiders collects every response body that somebody other than the seller
	// and staff received, to look through once at the end.
	mu        sync.Mutex
	outsiders [][]byte
}

// newJourney starts the application with its public address on a real listener, so
// that the payment sandbox can deliver its events, and with its workers running.
func newJourney(t *testing.T) *journey {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h := testkit.NewApp(t, testkit.WithConfig(func(cfg *config.Config) { cfg.APIPublicURL = "http://" + listener.Addr().String() }))
	server := &http.Server{Handler: h.App.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = server.Serve(listener) }()

	ctx, stop := context.WithCancel(context.Background())
	workers := make(chan error, 1)
	go func() { workers <- h.App.RunWorkers(ctx) }()
	t.Cleanup(func() {
		stop()
		if err := <-workers; err != nil {
			t.Errorf("the workers did not stop cleanly: %v", err)
		}
		_ = server.Close()
	})
	return &journey{t: t, h: h}
}

// eventually waits for something a worker does after a request has been answered.
func (j *journey) eventually(what string, within time.Duration, done func() bool) {
	j.t.Helper()
	for deadline := time.Now().Add(within); ; time.Sleep(25 * time.Millisecond) {
		if done() {
			return
		}
		if time.Now().After(deadline) {
			j.t.Fatalf("%s did not happen within %s", what, within)
		}
	}
}

// person is somebody with a browser of their own.
type person struct {
	*testkit.Client
	j     *journey
	Email string
	Name  string
	Phone string
}

func (p *person) get(path string) map[string]any {
	p.j.t.Helper()
	return p.keep(p.GET(p.j.t, path).RequireStatus(p.j.t, http.StatusOK))
}

func (p *person) send(method, path string, body any, status int, opts ...testkit.RequestOption) map[string]any {
	p.j.t.Helper()
	return p.keep(p.Do(p.j.t, method, path, body, opts...).RequireStatus(p.j.t, status))
}

func (p *person) keep(r *testkit.Response) map[string]any {
	p.j.t.Helper()
	p.j.mu.Lock()
	if p.Name != "" && !strings.HasPrefix(p.Name, "Seller") {
		p.j.outsiders = append(p.j.outsiders, r.Body)
	}
	p.j.mu.Unlock()
	var out map[string]any
	if len(r.Body) > 0 {
		if err := json.Unmarshal(r.Body, &out); err != nil {
			p.j.t.Fatalf("a response that is not an object: %s", r.Body)
		}
	}
	return out
}

// at reads a value inside a decoded document; list positions are ints.
func (j *journey) at(doc any, path ...any) any {
	j.t.Helper()
	for _, step := range path {
		switch key := step.(type) {
		case string:
			m, ok := doc.(map[string]any)
			if !ok {
				j.t.Fatalf("%v: no object at %q in %v", path, key, doc)
			}
			doc = m[key]
		case int:
			l, ok := doc.([]any)
			if !ok || key >= len(l) {
				j.t.Fatalf("%v: no item %d in %v", path, key, doc)
			}
			doc = l[key]
		}
	}
	return doc
}

func (j *journey) text(doc any, path ...any) string {
	j.t.Helper()
	s, ok := j.at(doc, path...).(string)
	if !ok {
		j.t.Fatalf("%v is not text: %v", path, j.at(doc, path...))
	}
	return s
}

func (j *journey) want(what string, got, want any) {
	j.t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		j.t.Errorf("%s = %v, want %v", what, got, want)
	}
}

// message reads the newest captured message of a template to an address.
func (j *journey) message(to, template string) map[string]any {
	j.t.Helper()
	box := j.h.NewClient().GET(j.t, "/v1/dev/mailbox?to="+url.QueryEscape(to)).RequireStatus(j.t, http.StatusOK)
	var list struct{ Items []map[string]any }
	box.Decode(j.t, &list)
	for _, m := range list.Items {
		if m["template"] == template {
			return m
		}
	}
	j.t.Fatalf("no %s message to %s: %s", template, to, box.Body)
	return nil
}

// join signs somebody up and verifies their email address and mobile number, the
// way a newcomer who came from a lot page does.
func (j *journey) join(name, slug, phone string) *person {
	j.t.Helper()
	p := &person{Client: j.h.NewClient(), j: j, Name: name, Email: slug + "@test.alder.example", Phone: phone}
	p.send(http.MethodPost, "/v1/auth/sign-up", map[string]any{
		"email": p.Email, "password": journeyPassword, "display_name": name, "next": "/auctions",
	}, http.StatusCreated)

	link, err := url.Parse(j.text(j.message(p.Email, "email_verify"), "links", 0))
	if err != nil {
		j.t.Fatal(err)
	}
	verified := p.send(http.MethodPost, "/v1/auth/email/verify", map[string]any{"token": link.Query().Get("token")}, http.StatusOK)
	j.want("where verification leads back to", verified["next"], "/auctions")

	p.send(http.MethodPost, "/v1/auth/phone/start", map[string]any{"phone": phone}, http.StatusAccepted)
	code := j.text(j.message(phone, "phone_otp"), "codes", 0)
	p.send(http.MethodPost, "/v1/auth/phone/verify", map[string]any{"code": code}, http.StatusOK)

	// The account works with its password in another browser too.
	again := &person{Client: j.h.NewClient(), j: j, Name: name, Email: p.Email, Phone: phone}
	again.send(http.MethodPost, "/v1/auth/sign-in", map[string]any{"email": p.Email, "password": journeyPassword}, http.StatusOK)
	session := again.get("/v1/session")
	j.want("email and phone verified", fmt.Sprint(session["email_verified"], session["phone_verified"]), "true true")
	return again
}

func (j *journey) staff(role string) *person {
	j.t.Helper()
	return &person{Client: j.h.SignIn(j.t, j.h.Staff(j.t, role)), j: j}
}

func (j *journey) reauthenticate(p *person) {
	j.t.Helper()
	p.send(http.MethodPost, "/v1/auth/reauth", map[string]any{"password": journeyPassword}, http.StatusOK)
}

// upload sends a file through quarantine and returns its id.
func (j *journey) upload(p *person, input map[string]any) uuid.UUID {
	j.t.Helper()
	data, kind := journeyPDF, "application/pdf"
	input["filename"] = "document.pdf"
	if input["purpose"] == "listing_photo" || input["purpose"] == "identity_document" {
		data, kind = journeyPhoto(j.t), "image/jpeg"
		input["filename"] = "IMG_0001.jpg"
	}
	input["content_type"], input["byte_size"] = kind, len(data)
	ticket := p.send(http.MethodPost, "/v1/uploads", input, http.StatusCreated)
	p.send(http.MethodPut, j.text(ticket, "upload_path"), testkit.RawBody{ContentType: kind, Data: data}, http.StatusOK)
	return uuid.MustParse(j.text(ticket, "asset_id"))
}

func (j *journey) processed(p *person, ids ...uuid.UUID) {
	j.t.Helper()
	for _, id := range ids {
		j.eventually("processing an upload", 20*time.Second, func() bool {
			return p.get("/v1/media/" + id.String())["status"] == "ready"
		})
	}
}

// shows opens the address of a picture the way a browser does.
func (j *journey) shows(p *person, address string) {
	j.t.Helper()
	picture := p.GET(j.t, address).RequireStatus(j.t, http.StatusOK)
	if _, err := jpeg.Decode(bytes.NewReader(picture.Body)); err != nil {
		j.t.Errorf("%s is not a picture: %v", address, err)
	}
}

var journeyPDF = []byte("%PDF-1.4\n1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj\n2 0 obj << /Type /Pages /Kids [] /Count 0 >> endobj\ntrailer << /Root 1 0 R >>\n%%EOF\n")

var journeyPhotoBytes = sync.OnceValues(func() ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, 1280, 960))
	for y := range 960 {
		for x := range 1280 {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x / 5), G: uint8(y / 4), B: 128, A: 255})
		}
	}
	var out bytes.Buffer
	err := jpeg.Encode(&out, img, nil)
	return out.Bytes(), err
})

func journeyPhoto(t *testing.T) []byte {
	t.Helper()
	data, err := journeyPhotoBytes()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// verifiedSeller takes a person through the seller profile and its review.
func (j *journey) verifiedSeller(p *person, reviewer *person, nationalID string) {
	j.t.Helper()
	document := j.upload(p, map[string]any{"purpose": "identity_document"})
	j.processed(p, document)
	p.send(http.MethodPut, "/v1/seller/profile", map[string]any{
		"seller_type": "individual", "legal_name": p.Name, "business_name": nil, "address_line": "1 Test Road", "city": "Lahore",
		"national_id_number": nationalID, "id_document_asset_id": document,
	}, http.StatusOK)
	p.send(http.MethodPost, "/v1/seller/profile/submit", nil, http.StatusOK)
	id := j.text(p.get("/v1/session"), "user", "id")
	reviewer.send(http.MethodPost, "/v1/admin/seller-profiles/"+id+"/decision", map[string]any{"decision": "verify", "reason": journeyReason}, http.StatusOK)
}

// approvedBidder takes a person through the bidder profile and its review.
func (j *journey) approvedBidder(p *person, reviewer *person, nationalID string) {
	j.t.Helper()
	document := j.upload(p, map[string]any{"purpose": "identity_document"})
	j.processed(p, document)
	p.send(http.MethodPut, "/v1/me/bidder-profile", map[string]any{
		"legal_name": p.Name, "address_line": "2 Test Road", "city": "Karachi", "national_id_number": nationalID, "id_document_asset_id": document,
	}, http.StatusOK)
	p.send(http.MethodPost, "/v1/me/bidder-profile/submit", nil, http.StatusOK)
	id := j.text(p.get("/v1/session"), "user", "id")
	reviewer.send(http.MethodPost, "/v1/admin/bidder-profiles/"+id+"/decision", map[string]any{"decision": "approve", "reason": journeyReason}, http.StatusOK)
}

// approvedListing takes a vehicle from an empty draft to an approved listing.
func (j *journey) approvedListing(seller, reviewer *person) string {
	j.t.Helper()
	created := seller.send(http.MethodPost, "/v1/seller/listings", nil, http.StatusCreated)
	id := j.text(created, "id")
	path := "/v1/seller/listings/" + id
	var uploads []uuid.UUID
	for _, slot := range j.h.Deps.Market.RequiredPhotoSlots() {
		uploads = append(uploads, j.upload(seller, map[string]any{"purpose": "listing_photo", "listing_id": id, "category": slot.Category, "slot": slot.Code}))
	}
	closeup := j.upload(seller, map[string]any{"purpose": "listing_photo", "listing_id": id, "category": "faults"})
	photos := append(uploads, closeup)
	j.processed(seller, append(photos, j.upload(seller, map[string]any{"purpose": "ownership_document", "listing_id": id}))...)

	// The seller sees each photograph as soon as it is processed, long before any
	// of it is public, and the listing has a cover to be recognised by.
	guided := seller.get(path + "/media")
	j.shows(seller, j.text(guided, "slots", 0, "assets", 0, "preview", "sources", 0, "url"))
	j.shows(seller, j.text(seller.get("/v1/seller/listings"), "items", 0, "cover", "sources", 0, "url"))

	saved := seller.send(http.MethodPatch, path, map[string]any{
		"version":        created["version"],
		"authority":      map[string]any{"authority_to_sell": "registered_owner", "owners_count": 1, "ownership_notes": "Bought new by the seller in 2022."},
		"identification": map[string]any{"chassis_number": journeyChassis, "registration_number": journeyPlate, "registration_region": "Punjab", "registration_year": 2022, "registration_status": "registered"},
		"specification": map[string]any{"make": "Honda", "model": "Civic", "trim": "RS", "year": 2022, "body_type": "sedan", "fuel_type": "petrol", "transmission": "cvt",
			"drivetrain": "fwd", "engine_cc": 1498, "exterior_color": "Meteoroid Grey", "seats": 5, "assembly": "local", "mileage_km": 38400},
		"history":    map[string]any{"accident_history": "none_declared", "lien_status": "none_declared", "seller_description": "Used for the daily commute."},
		"collection": map[string]any{"pickup_city": "Lahore", "pickup_address": journeyAddress, "viewing_available": false},
		"reserve":    map[string]any{"reserve_choice": "reserve", "reserve": journeyReserve, "proposed_opening_bid": "7900000"},
	}, http.StatusOK)
	saved = seller.send(http.MethodPut, path+"/findings", map[string]any{"version": saved["version"], "findings": []map[string]any{
		{"area": "Left rear door", "finding": "Paint scratch", "severity": "minor", "closeup_asset_id": closeup},
	}}, http.StatusOK)
	terms := j.text(seller.get(path), "terms", "current", "version")
	seller.send(http.MethodPost, path+"/submit", map[string]any{"version": saved["version"], "accept_seller_terms_version": terms}, http.StatusOK)

	// The reviewer looks at every photograph, records an inspection and approves.
	review := "/v1/admin/listings/" + id
	for _, photo := range photos {
		reviewer.send(http.MethodPost, "/v1/admin/media/"+photo.String()+"/redaction", map[string]any{"status": "not_required", "reason": "No number plate or personal detail is visible."}, http.StatusOK)
	}
	reviewer.send(http.MethodPost, review+"/inspections", map[string]any{
		"source": "independent", "inspected_on": time.Now().UTC().AddDate(0, 0, -2).Format(time.DateOnly), "inspector_org": "Lahore Vehicle Inspection Services",
		"summary": "Sound mechanically.", "checklist": []map[string]any{{"section": "Engine", "item": "Oil leaks", "result": "pass", "note": nil}}, "reason": journeyReason,
	}, http.StatusCreated)
	approved := reviewer.send(http.MethodPost, review+"/review", map[string]any{"decision": "approved", "reason": journeyReason}, http.StatusOK)
	j.want("status after the review", approved["status"], "approved")
	for _, photo := range photos {
		j.eventually("publishing the photographs", 20*time.Second, func() bool {
			return seller.get("/v1/media/" + photo.String())["status"] == "published"
		})
	}
	return id
}

// publishedAuction drafts and publishes an auction that opens in a moment and
// stays open for openFor. The extension rule is shortened on the draft, before the
// terms freeze, so that an extension can be watched in seconds; the engine and the
// database apply it exactly as they apply 120 seconds.
func (j *journey) publishedAuction(manager *person, listing string, openFor, extension time.Duration) (id string, lot any) {
	j.t.Helper()
	starts := time.Now().UTC().Add(1500 * time.Millisecond)
	draft := manager.send(http.MethodPost, "/v1/admin/auctions", map[string]any{
		"listing_id": listing, "opening_bid": "7900000", "increment": "25000", "reserve": journeyReserve,
		"starts_at": starts.Format(time.RFC3339Nano), "ends_at": starts.Add(openFor).Format(time.RFC3339Nano), "reason": journeyReason,
	}, http.StatusCreated)
	id = j.text(draft, "auction_id")
	seconds := int(extension / time.Second)
	if _, err := j.h.Pool.Exec(context.Background(), `UPDATE auctions SET extension_window_seconds = $2, extension_seconds = $2 WHERE id = $1`, id, seconds); err != nil {
		j.t.Fatal(err)
	}
	published := manager.send(http.MethodPost, "/v1/admin/auctions/"+id+"/publish", map[string]any{"reason": journeyReason}, http.StatusOK)
	// The phase follows the clock; the status follows the worker, whose change also
	// makes quotes issued before it stale.
	j.eventually("the start of the auction", 10*time.Second, func() bool {
		state := j.state(id)
		return state["phase"] == "live" && state["status"] == "live"
	})
	return id, published["lot_number"]
}

func (j *journey) state(auction string) map[string]any {
	j.t.Helper()
	visitor := &person{Client: j.h.NewClient(), j: j, Name: "Visitor"}
	return visitor.get("/v1/auctions/" + auction + "/state")
}

// bid reviews an amount and confirms it, accepting the buyer terms on the way.
func (j *journey) bid(p *person, auction, amount string) map[string]any {
	j.t.Helper()
	path := "/v1/auctions/" + auction
	in := map[string]any{"amount": amount}
	if me := p.get(path + "/me"); j.at(me, "terms", "accepted") != true {
		in["accept_terms_version"] = j.text(me, "terms", "version")
	}
	quote := p.send(http.MethodPost, path+"/bid-quotes", in, http.StatusCreated)
	key := uuid.NewString()
	confirm := map[string]any{"quote_id": quote["quote_id"], "amount": amount}
	placed := p.send(http.MethodPost, path+"/bids", confirm, http.StatusCreated, testkit.WithHeader("Idempotency-Key", key))
	// A lost answer is recovered with the same key and changes nothing.
	repeated := p.send(http.MethodPost, path+"/bids", confirm, http.StatusCreated, testkit.WithHeader("Idempotency-Key", key))
	j.want("the repeated confirmation's bid", j.at(repeated, "bid", "seq"), j.at(placed, "bid", "seq"))
	return placed
}

func (j *journey) notified(p *person, kind string) {
	j.t.Helper()
	j.eventually(p.Name+" being told "+kind, 10*time.Second, func() bool {
		for _, n := range j.at(p.get("/v1/me/notifications"), "items").([]any) {
			if j.at(n, "type") == kind {
				return true
			}
		}
		return false
	})
}

// leaks looks through everything outsiders were sent.
func (j *journey) leaks(marks ...string) {
	j.t.Helper()
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, body := range j.outsiders {
		for _, mark := range marks {
			if bytes.Contains(body, []byte(mark)) {
				j.t.Errorf("a buyer or visitor was sent %q: %.600s", mark, body)
			}
		}
	}
	if len(j.outsiders) < 20 {
		j.t.Errorf("only %d responses were looked through", len(j.outsiders))
	}
}

// From an empty draft to the seller's proceeds, with two buyers bidding against
// each other in between.
func TestJourneyFromSubmissionToHandover(t *testing.T) {
	t.Parallel()
	j := newJourney(t)
	reviewer, manager, finance, compliance := j.staff(authz.RoleReviewer), j.staff(authz.RoleAuctionManager), j.staff(authz.RoleFinance), j.staff(authz.RoleCompliance)
	seller := j.join("Seller Sana", "sana", "+923001110001")
	ayesha := j.join("Ayesha Khan", "ayesha", "+923001110002")
	bilal := j.join("Bilal Ahmed", "bilal", "+923001110003")

	j.verifiedSeller(seller, reviewer, "35202-1111111-1")
	listing := j.approvedListing(seller, reviewer)
	j.approvedBidder(ayesha, reviewer, "35202-2222222-2")
	j.approvedBidder(bilal, reviewer, "35202-3333333-3")

	auction, lot := j.publishedAuction(manager, listing, 9*time.Second, 5*time.Second)
	visitor := &person{Client: j.h.NewClient(), j: j, Name: "Visitor"}
	page := visitor.get(fmt.Sprintf("/v1/lots/%v", lot))
	j.want("title", page["title"], "2022 Honda Civic RS")
	j.want("reserve status before any bid", j.at(page, "state", "reserve_status"), "reserve_not_met")
	j.want("photographs", j.at(page, "media", "total"), len(j.h.Deps.Market.RequiredPhotoSlots())+1)
	if j.at(page, "condition", "findings", 0, "closeup") == nil {
		t.Errorf("the finding has no close-up: %v", j.at(page, "condition", "findings", 0))
	}

	// The seller cannot bid on the lot, and a visitor learns what bidding costs.
	seller.POST(t, "/v1/auctions/"+auction+"/bid-quotes", map[string]any{"amount": "7900000"}).RequireStatus(t, http.StatusForbidden)
	estimate := visitor.send(http.MethodPost, "/v1/fees/buyer-estimate", map[string]any{"amount": "8475000"}, http.StatusOK)
	j.want("estimated total for PKR 8,475,000", j.at(estimate, "total", "amount"), "8559750.00")

	watching := ayesha.Stream(t, "/v1/auctions/"+auction+"/events")
	j.want("first event", watching.Next(t, 5*time.Second).Type, "snapshot")

	first := j.bid(ayesha, auction, "8400000")
	j.want("reserve status after PKR 8,400,000", j.at(first, "state", "reserve_status"), "reserve_not_met")
	j.want("event after the first bid", watching.Next(t, 5*time.Second).Type, "update")
	second := j.bid(bilal, auction, "8450000")
	j.want("reserve status after PKR 8,450,000", j.at(second, "state", "reserve_status"), "reserve_met")
	j.want("next minimum", j.at(second, "state", "min_next_bid", "amount"), "8475000.00")
	j.notified(ayesha, "outbid")
	j.want("Ayesha's standing", ayesha.get("/v1/auctions/" + auction + "/me")["is_outbid"], true)

	// A bid in the last seconds moves the deadline, once for each accepted bid.
	scheduled, err := time.Parse(time.RFC3339Nano, j.text(second, "state", "scheduled_ends_at"))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Until(scheduled.Add(-2 * time.Second)))
	last := j.bid(ayesha, auction, "8475000")
	j.want("the late bid extended the auction", last["extended"], true)
	extended, err := time.Parse(time.RFC3339Nano, j.text(last, "state", "ends_at"))
	if err != nil || !extended.After(scheduled) {
		t.Fatalf("the deadline is %s after a late bid, want later than %s (%v)", extended, scheduled, err)
	}
	j.notified(bilal, "outbid")

	j.eventually("the sale", 15*time.Second, func() bool { return j.state(auction)["phase"] == "closed" })
	final := j.state(auction)
	j.want("result", fmt.Sprint(final["result"], " ", j.at(final, "final_amount", "amount"), " ", final["bid_count"]), "sold 8475000.00 3")
	j.notified(ayesha, "auction_won")

	// The settlement: the same figures the review showed, for each side its own.
	var settlement string
	j.eventually("the settlement", 10*time.Second, func() bool {
		wins := j.at(ayesha.get("/v1/me/wins"), "items").([]any)
		if len(wins) == 1 {
			settlement = j.text(wins, 0, "id")
		}
		return settlement != ""
	})
	path := "/v1/me/settlements/" + settlement
	mine := ayesha.get(path)
	j.want("buyer total", j.at(mine, "buyer_costs", "total", "amount"), "8559750.00")
	j.want("what the buyer sees of the seller's proceeds", mine["seller_proceeds"], nil)
	theirs := seller.get(path)
	j.want("seller net proceeds", j.at(theirs, "seller_proceeds", "net_proceeds", "amount"), "8302500.00")
	bilal.GET(t, path).RequireStatus(t, http.StatusNotFound)
	j.want("Bilal's wins", len(j.at(bilal.get("/v1/me/wins"), "items").([]any)), 0)

	// Payment happens on the provider's page; only its signed event settles it.
	checkout := ayesha.send(http.MethodPost, path+"/checkout", nil, http.StatusOK)
	hosted, err := url.Parse(j.text(checkout, "redirect_url"))
	if err != nil {
		t.Fatal(err)
	}
	token := hosted.Path[strings.LastIndex(hosted.Path, "/")+1:]
	visitor.send(http.MethodPost, "/v1/dev/sandbox-payments/"+token+"/outcome", map[string]any{"outcome": "succeed"}, http.StatusOK)
	j.eventually("the payment", 10*time.Second, func() bool {
		return j.at(ayesha.get(path), "status") != "awaiting_payment" && j.at(ayesha.get(path), "payment", "paid_at") != nil
	})

	// Handover: a place both agree to, documents, collection, transfer, completion.
	pickup := map[string]any{"pickup_at": time.Now().UTC().Add(48 * time.Hour).Truncate(time.Second).Format(time.RFC3339), "location": "Main gate, Liberty Market, Lahore", "contact_note": nil}
	seller.send(http.MethodPut, path+"/pickup", pickup, http.StatusOK)
	agreed := ayesha.send(http.MethodPut, path+"/pickup", pickup, http.StatusOK)
	j.want("pickup agreed", j.at(agreed, "pickup", "agreed"), true)
	confirm := func(p *person, step string, purpose string) {
		t.Helper()
		body := map[string]any{}
		if purpose != "" {
			evidence := j.upload(p, map[string]any{"purpose": purpose, "settlement_id": settlement})
			j.processed(p, evidence)
			body["evidence_asset_id"] = evidence
		}
		p.send(http.MethodPost, path+"/steps/"+step+"/confirm", body, http.StatusOK)
	}
	ayesha.POST(t, path+"/steps/transfer_completed/confirm", map[string]any{}).RequireStatus(t, http.StatusConflict)
	confirm(seller, "documents_ready", "")
	confirm(seller, "vehicle_collected", "")
	confirm(ayesha, "vehicle_collected", "handover_evidence")
	confirm(ayesha, "transfer_submitted", "")
	confirm(ayesha, "transfer_completed", "transfer_evidence")
	confirm(ayesha, "completion_confirmed", "")
	confirm(seller, "completion_confirmed", "")
	j.want("status after both confirmed", ayesha.get(path)["status"], "completed")

	// The proceeds need a destination that two different members of staff approved.
	payout := "/v1/admin/settlements/" + settlement + "/payout"
	release := map[string]any{"action": "release", "reference": "HBL-2026-000417", "reason": "Sent by bank transfer and checked on the statement."}
	finance.POST(t, payout, release).RequireStatus(t, http.StatusUnprocessableEntity)
	destination := map[string]any{"account_title": "Seller Sana", "bank_name": "Habib Bank", "iban": "PK36SCBL0000001123456702"}
	j.reauthenticate(seller)
	seller.send(http.MethodPost, "/v1/seller/payout-destination", destination, http.StatusCreated)
	pending := j.at(finance.get("/v1/admin/payout-destinations?status=pending_approval"), "items").([]any)
	approval := finance.send(http.MethodPost, "/v1/admin/payout-destinations/"+j.text(pending, 0, "id")+"/request-approval", map[string]any{"reason": "The account title matches the seller's name."}, http.StatusCreated)
	decide := "/v1/admin/approvals/" + j.text(approval, "id") + "/approve"
	finance.POST(t, decide, map[string]any{"reason": journeyReason}).RequireStatus(t, http.StatusForbidden)
	compliance.send(http.MethodPost, decide, map[string]any{"reason": journeyReason}, http.StatusOK)
	released := finance.send(http.MethodPost, payout, release, http.StatusOK)
	j.want("payout", j.at(released, "payout", "status"), "released")
	j.notified(seller, "payout_released")

	// Every privileged step is on the record with its reason.
	for _, action := range []string{
		audit.ActionSellerVerified, audit.ActionMediaPublished, audit.ActionListingApproved, audit.ActionBidderApproved, audit.ActionAuctionPublished,
		audit.ActionBidAccepted, audit.ActionAuctionClosed, audit.ActionSettlementOpened, audit.ActionPaymentSucceeded, audit.ActionSettlementCompleted,
		audit.ActionApprovalRequested, audit.ActionApprovalApproved, audit.ActionPayoutDestinationActivated, audit.ActionPayoutReleased,
	} {
		var n int
		if err := j.h.Pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = $1 AND (actor_kind <> 'staff' OR reason <> '')`, action).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			t.Errorf("the audit log has no %s", action)
		}
	}

	j.leaks(journeyReserve, journeyChassis, journeyPlate, "PK36SCBL", seller.Email, seller.Phone)
	for _, own := range []struct {
		reader *person
		other  *person
	}{{ayesha, bilal}, {bilal, ayesha}} {
		body := own.reader.GET(t, "/v1/auctions/"+auction+"/bids").RequireStatus(t, http.StatusOK).Body
		if bytes.Contains(body, []byte(own.other.Name)) || bytes.Contains(body, []byte(own.other.Email)) {
			t.Errorf("the bid history names another bidder: %s", body)
		}
	}
}

// A lot whose reserve is not met ends unsold: no settlement, nobody charged.
func TestJourneyReserveNotMet(t *testing.T) {
	t.Parallel()
	j := newJourney(t)
	reviewer, manager := j.staff(authz.RoleReviewer), j.staff(authz.RoleAuctionManager)
	seller := j.join("Seller Nadia", "nadia", "+923001110011")
	hina := j.join("Hina Raza", "hina", "+923001110012")
	j.verifiedSeller(seller, reviewer, "35202-4444444-4")
	listing := j.approvedListing(seller, reviewer)
	j.approvedBidder(hina, reviewer, "35202-5555555-5")
	auction, lot := j.publishedAuction(manager, listing, 5*time.Second, time.Second)
	j.bid(hina, auction, "7950000")

	j.eventually("the close", 15*time.Second, func() bool { return j.state(auction)["phase"] == "closed" })
	j.want("result", j.state(auction)["result"], "unsold_reserve_not_met")
	card := (&person{Client: j.h.NewClient(), j: j, Name: "Visitor"}).get("/v1/auctions?view=results")
	j.want("how the price of an unsold lot is labelled", j.at(card, "items", 0, "display_price", "kind"), "final_offer")
	j.want("lot in the results", j.at(card, "items", 0, "lot_number"), lot)
	var settlements, orders int
	if err := j.h.Pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM settlements), (SELECT count(*) FROM payment_orders)`).Scan(&settlements, &orders); err != nil {
		t.Fatal(err)
	}
	if settlements != 0 || orders != 0 {
		t.Errorf("%d settlements and %d payment orders after an unsold lot", settlements, orders)
	}
	j.leaks(journeyReserve, journeyChassis, journeyPlate)
}
