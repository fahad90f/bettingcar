package auctions_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

func viewingPath(l lot) string { return "/v1/auctions/" + l.Auction.ID.String() + "/viewing-requests" }
func sellerViewingsPath(l lot) string {
	return "/v1/seller/listings/" + l.Listing.ID.String() + "/viewing-requests"
}
func respondPath(id any) string { return fmt.Sprintf("/v1/seller/viewing-requests/%v/respond", id) }

var viewingBody = map[string]any{
	"preferred_window": "Saturday or Sunday morning, any time before noon",
	"message":          "I would like to bring my own mechanic.",
}

func TestViewingRequestLifecycle(t *testing.T) {
	t.Parallel()
	d := newDesk(t)

	// The buyer asks. It is a request, not a booking.
	created := d.askerC.POST(t, viewingPath(d.lot), viewingBody).RequireStatus(t, http.StatusCreated)
	request := object(t, created)
	id := fmt.Sprint(request["id"])
	if request["status"] != "requested" || request["preferred_window"] != viewingBody["preferred_window"] ||
		request["message"] != viewingBody["message"] || request["response_note"] != nil || request["responded_at"] != nil {
		t.Errorf("the new request = %v", request)
	}
	if ref := request["lot"].(map[string]any); ref["auction_id"] != d.lot.Auction.ID.String() || ref["slug"] != d.lot.Auction.Slug {
		t.Errorf("the request names the lot %v", ref)
	}

	// The seller is told that a request waits, and sees it under an alias.
	received := d.noticesFor(t, notify.ViewingRequestReceived, d.seller.ID)
	if len(received) != 1 || received[0].Text("viewing_request_id") != id || received[0].Text("auction_id") != d.lot.Auction.ID.String() {
		t.Fatalf("the seller's notice = %+v", received)
	}
	listed := d.sellerC.GET(t, sellerViewingsPath(d.lot)).RequireStatus(t, http.StatusOK)
	requireNoStore(t, "the seller's viewing requests", listed)
	entries := items(t, listed)
	if len(entries) != 1 || entries[0]["id"] != id || entries[0]["requested_by"] != "Member" || entries[0]["status"] != "requested" ||
		entries[0]["message"] != viewingBody["message"] {
		t.Fatalf("the seller's list = %v", entries)
	}

	// The seller confirms with a note; the buyer reads it in their own list.
	const note = "Saturday at 11:00 works. Meet me at the gate of Phase 5."
	confirmed := object(t, d.sellerC.POST(t, respondPath(id), map[string]any{"status": "confirmed", "response_note": note}).RequireStatus(t, http.StatusOK))
	if confirmed["status"] != "confirmed" || confirmed["response_note"] != note || confirmed["responded_at"] == nil || confirmed["requested_by"] != "Member" {
		t.Errorf("the confirmed request = %v", confirmed)
	}
	mine := d.askerC.GET(t, "/v1/me/viewing-requests").RequireStatus(t, http.StatusOK)
	requireNoStore(t, "my viewing requests", mine)
	own := items(t, mine)
	if len(own) != 1 || own[0]["id"] != id || own[0]["status"] != "confirmed" || own[0]["response_note"] != note {
		t.Errorf("the buyer's list = %v", own)
	}
	updates := d.noticesFor(t, notify.ViewingRequestUpdated, d.asker.ID)
	if len(updates) != 1 || updates[0].Text("status") != "confirmed" || updates[0].Text("viewing_request_id") != id {
		t.Errorf("the buyer's notice = %+v", updates)
	}

	// A confirmed viewing can be cancelled; a reply without a note keeps the note.
	cancelled := object(t, d.sellerC.POST(t, respondPath(id), map[string]any{"status": "cancelled"}).RequireStatus(t, http.StatusOK))
	if cancelled["status"] != "cancelled" || cancelled["response_note"] != note {
		t.Errorf("the cancelled request = %v", cancelled)
	}
	if got := d.noticesFor(t, notify.ViewingRequestUpdated, d.asker.ID); len(got) != 2 || got[1].Text("status") != "cancelled" {
		t.Errorf("the buyer's notices = %+v", got)
	}

	// No contact details are exchanged: neither side's response names the other,
	// and no notice carries what the two wrote to each other.
	sellerSide := d.sellerC.GET(t, sellerViewingsPath(d.lot)).Body
	for _, private := range []string{d.asker.Email, d.asker.DisplayName, d.asker.Phone, d.asker.ID.String()} {
		if strings.Contains(string(sellerSide), private) {
			t.Errorf("the seller's list contains the buyer's %q", private)
		}
	}
	buyerSide := d.askerC.GET(t, "/v1/me/viewing-requests").Body
	for _, private := range []string{d.seller.Email, d.seller.DisplayName, d.seller.Phone, d.seller.ID.String(), "7 Fixture Lane"} {
		if strings.Contains(string(buyerSide), private) {
			t.Errorf("the buyer's list contains the seller's %q", private)
		}
	}
	for _, kind := range []notify.Type{notify.ViewingRequestReceived, notify.ViewingRequestUpdated} {
		for _, notice := range d.notices(t, kind) {
			text := fmt.Sprint(notice.Data)
			for _, private := range []string{"mechanic", "Phase 5", "Saturday", d.asker.Email, d.seller.Email, d.asker.DisplayName, d.seller.DisplayName} {
				if strings.Contains(text, private) {
					t.Errorf("a %s notice carries %q: %v", kind, private, notice.Data)
				}
			}
		}
	}
}

func TestViewingRequestRules(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	post := func(client *testkit.Client, l lot, body any, opts ...testkit.RequestOption) *testkit.Response {
		return client.POST(t, viewingPath(l), body, opts...)
	}

	// Who may ask.
	requireProblem(t, post(d.visitor, d.lot, viewingBody), http.StatusUnauthorized, "unauthenticated")
	requireProblem(t, post(d.SignIn(t, d.User(t)), d.lot, viewingBody), http.StatusForbidden, "verification_required")
	requireProblem(t, post(d.askerC, d.lot, viewingBody, testkit.WithoutCSRF()), http.StatusForbidden, "csrf_invalid")
	requireProblem(t, post(d.sellerC, d.lot, viewingBody), http.StatusForbidden, "forbidden")
	agent := d.VerifiedUser(t)
	d.exec(t, `INSERT INTO seller_team_members (seller_user_id, member_user_id) VALUES ($1, $2)`, d.seller.ID, agent.ID)
	requireProblem(t, post(d.SignIn(t, agent), d.lot, viewingBody), http.StatusForbidden, "forbidden")

	// Only a lot that offers viewings, and only while it is upcoming or live.
	noViewing := d.world.lot(t, d.seller, spec{NoViewing: true})
	requireProblem(t, post(d.askerC, noViewing, viewingBody), http.StatusConflict, "viewing_not_available")
	for name, l := range map[string]lot{
		"a lot awaiting its result": d.world.lot(t, d.seller, ended(spec{})),
		"a closed lot":              d.world.lot(t, d.seller, ended(spec{Close: true})),
		"a cancelled lot":           d.world.lot(t, d.seller, spec{StartsIn: time.Hour, EndsIn: 25 * time.Hour, Cancel: true}),
	} {
		response := post(d.askerC, l, viewingBody)
		if response.Status != http.StatusConflict || response.Code() != "viewing_not_available" {
			t.Errorf("a request for %s: %d %s, want 409 viewing_not_available", name, response.Status, response.Code())
		}
	}
	requireProblem(t, post(d.askerC, d.world.lot(t, d.seller, spec{Draft: true}), viewingBody), http.StatusNotFound, "not_found")
	requireProblem(t, d.askerC.POST(t, "/v1/auctions/"+uuid.NewString()+"/viewing-requests", viewingBody), http.StatusNotFound, "not_found")
	requireInvalid(t, d.askerC.POST(t, "/v1/auctions/x/viewing-requests", viewingBody), "auction_id")
	upcoming := d.world.lot(t, d.seller, spec{StartsIn: time.Hour, EndsIn: 25 * time.Hour})
	post(d.askerC, upcoming, viewingBody).RequireStatus(t, http.StatusCreated)

	// What a request must say.
	for _, tc := range []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{}, "preferred_window"},
		{map[string]any{"message": "no window"}, "preferred_window"},
		{map[string]any{"preferred_window": "ok"}, "preferred_window"},
		{map[string]any{"preferred_window": "      "}, "preferred_window"},
		{map[string]any{"preferred_window": strings.Repeat("w", 201)}, "preferred_window"},
		{map[string]any{"preferred_window": "Saturday", "message": strings.Repeat("m", 1001)}, "message"},
		{map[string]any{"preferred_window": "Saturday", "phone": "0300 1234567"}, "phone"},
	} {
		requireInvalid(t, post(d.askerC, d.lot, tc.body), tc.field)
	}
	if stored := scalar[int](t, d.world, `SELECT count(*)::int FROM viewing_requests WHERE auction_id = $1`, d.lot.Auction.ID); stored != 0 {
		t.Fatalf("%d refused requests were stored", stored)
	}

	// One open request per person and lot.
	first := object(t, post(d.askerC, d.lot, map[string]any{"preferred_window": "Saturday morning"}).RequireStatus(t, http.StatusCreated))
	if first["message"] != nil {
		t.Errorf("a request without a message has message %v", first["message"])
	}
	requireProblem(t, post(d.askerC, d.lot, viewingBody), http.StatusConflict, "viewing_request_exists")
	// Someone else can ask about the same lot, and the same person about another.
	second := object(t, post(d.SignIn(t, d.bidder), d.lot, viewingBody).RequireStatus(t, http.StatusCreated))
	// Still one while it is confirmed.
	d.sellerC.POST(t, respondPath(first["id"]), map[string]any{"status": "confirmed"}).RequireStatus(t, http.StatusOK)
	requireProblem(t, post(d.askerC, d.lot, viewingBody), http.StatusConflict, "viewing_request_exists")
	// Once it is cancelled the buyer may ask again.
	d.sellerC.POST(t, respondPath(first["id"]), map[string]any{"status": "cancelled"}).RequireStatus(t, http.StatusOK)
	again := object(t, post(d.askerC, d.lot, viewingBody).RequireStatus(t, http.StatusCreated))
	// And after a decline.
	d.sellerC.POST(t, respondPath(again["id"]), map[string]any{"status": "declined", "response_note": "Sorry, the car is away."}).RequireStatus(t, http.StatusOK)
	post(d.askerC, d.lot, viewingBody).RequireStatus(t, http.StatusCreated)

	// The buyer's list is newest first and theirs alone; the seller sees the
	// bidder under their alias in this auction.
	mine := d.askerC.GET(t, "/v1/me/viewing-requests").RequireStatus(t, http.StatusOK)
	var statuses []string
	for _, entry := range items(t, mine) {
		statuses = append(statuses, fmt.Sprint(entry["status"]))
		if entry["id"] == second["id"] {
			t.Error("the buyer's list holds someone else's request")
		}
	}
	if want := []string{"requested", "declined", "cancelled", "requested"}; !slices.Equal(statuses, want) || total(t, mine) != 4 {
		t.Errorf("the buyer's requests are %v, want %v", statuses, want)
	}
	paged := d.askerC.GET(t, "/v1/me/viewing-requests"+query("page_size", "3", "page", "2")).RequireStatus(t, http.StatusOK)
	if len(items(t, paged)) != 1 || total(t, paged) != 4 {
		t.Errorf("the second page of three = %s", paged.Body)
	}
	requireProblem(t, d.visitor.GET(t, "/v1/me/viewing-requests"), http.StatusUnauthorized, "unauthenticated")
	requireInvalid(t, d.askerC.GET(t, "/v1/me/viewing-requests"+query("page", "0")), "page")
	aliases := map[string]int{}
	for _, entry := range items(t, d.sellerC.GET(t, sellerViewingsPath(d.lot)).RequireStatus(t, http.StatusOK)) {
		aliases[fmt.Sprint(entry["requested_by"])]++
	}
	if aliases["Bidder 1"] != 1 || aliases["Member"] != 3 || len(aliases) != 2 {
		t.Errorf("the seller sees the requesters as %v", aliases)
	}
}

func TestRespondingToViewingRequests(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	request := func() string {
		t.Helper()
		buyer := d.SignIn(t, d.VerifiedUser(t))
		return fmt.Sprint(object(t, buyer.POST(t, viewingPath(d.lot), viewingBody).RequireStatus(t, http.StatusCreated))["id"])
	}
	respond := func(client *testkit.Client, id string, body any, opts ...testkit.RequestOption) *testkit.Response {
		return client.POST(t, respondPath(id), body, opts...)
	}
	status := func(id string) string {
		return scalar[string](t, d.world, `SELECT status FROM viewing_requests WHERE id = $1`, id)
	}
	confirm := map[string]any{"status": "confirmed"}
	id := request()

	// Only the seller of the lot, or their team, may answer. To anyone else the
	// request does not exist.
	requireProblem(t, respond(d.visitor, id, confirm), http.StatusUnauthorized, "unauthenticated")
	for name, client := range map[string]*testkit.Client{
		"another seller": d.otherSellerC, "a member": d.askerC, "a moderator": d.moderatorC,
	} {
		if response := respond(client, id, confirm); response.Status != http.StatusNotFound {
			t.Errorf("%s answers the request: %d %s, want 404", name, response.Status, response.Code())
		}
		if response := client.GET(t, sellerViewingsPath(d.lot)); response.Status != http.StatusNotFound {
			t.Errorf("%s reads the seller's requests: %d, want 404", name, response.Status)
		}
	}
	requireProblem(t, respond(d.sellerC, uuid.NewString(), confirm), http.StatusNotFound, "not_found")
	requireInvalid(t, respond(d.sellerC, "nope", confirm), "id")
	requireProblem(t, respond(d.sellerC, id, confirm, testkit.WithoutCSRF()), http.StatusForbidden, "csrf_invalid")
	for _, tc := range []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{}, "status"},
		{map[string]any{"status": "requested"}, "status"},
		{map[string]any{"status": "accepted"}, "status"},
		{map[string]any{"status": "confirmed", "response_note": ""}, "response_note"},
		{map[string]any{"status": "confirmed", "response_note": strings.Repeat("n", 1001)}, "response_note"},
		{map[string]any{"status": "confirmed", "address": "House 27"}, "address"},
	} {
		requireInvalid(t, respond(d.sellerC, id, tc.body), tc.field)
	}
	if status(id) != "requested" {
		t.Fatalf("a refused answer changed the request to %s", status(id))
	}

	// requested -> confirmed or declined; confirmed -> cancelled; nothing else.
	closed := func(step, id, to string) {
		t.Helper()
		before := status(id)
		response := respond(d.sellerC, id, map[string]any{"status": to})
		if response.Status != http.StatusConflict || response.Code() != "viewing_request_closed" {
			t.Errorf("%s: %d %s, want 409 viewing_request_closed", step, response.Status, response.Code())
		}
		if status(id) != before {
			t.Errorf("%s: the request went from %s to %s", step, before, status(id))
		}
	}
	closed("a requested viewing cannot be cancelled", id, "cancelled")
	respond(d.sellerC, id, confirm).RequireStatus(t, http.StatusOK)
	closed("a confirmed viewing cannot be confirmed again", id, "confirmed")
	closed("a confirmed viewing cannot be declined", id, "declined")
	respond(d.sellerC, id, map[string]any{"status": "cancelled"}).RequireStatus(t, http.StatusOK)
	for _, to := range []string{"confirmed", "declined", "cancelled"} {
		closed("a cancelled viewing is final", id, to)
	}
	declined := request()
	respond(d.sellerC, declined, map[string]any{"status": "declined"}).RequireStatus(t, http.StatusOK)
	for _, to := range []string{"confirmed", "declined", "cancelled"} {
		closed("a declined viewing is final", declined, to)
	}

	// A member of the seller's team answers for the seller.
	agent := d.VerifiedUser(t)
	d.exec(t, `INSERT INTO seller_team_members (seller_user_id, member_user_id) VALUES ($1, $2)`, d.seller.ID, agent.ID)
	agentC := d.SignIn(t, agent)
	fromAgent := request()
	agentC.GET(t, sellerViewingsPath(d.lot)).RequireStatus(t, http.StatusOK)
	respond(agentC, fromAgent, confirm).RequireStatus(t, http.StatusOK)

	// A listing without a published auction has no requests; someone else's
	// listing does not exist.
	unpublished := d.world.lot(t, d.seller, spec{Draft: true})
	if response := d.sellerC.GET(t, sellerViewingsPath(unpublished)).RequireStatus(t, http.StatusOK); total(t, response) != 0 {
		t.Errorf("a listing without a published auction lists %s", response.Body)
	}
	requireProblem(t, d.sellerC.GET(t, "/v1/seller/listings/"+uuid.NewString()+"/viewing-requests"), http.StatusNotFound, "not_found")
	requireProblem(t, d.visitor.GET(t, sellerViewingsPath(d.lot)), http.StatusUnauthorized, "unauthenticated")
	requireInvalid(t, d.sellerC.GET(t, sellerViewingsPath(d.lot)+query("page_size", "100")), "page_size")
}
