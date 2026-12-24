package auctions_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/auctions"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

const moderationReason = "Read and checked against the listing; nothing personal in it."

// desk is one lot with the people around its questions.
type desk struct {
	*world
	lot lot

	seller, otherSeller testkit.User
	// asker has a verified address and nothing else; bidder has bid on the lot;
	// approved is an approved bidder who has not.
	asker, bidder, approved testkit.User
	moderator               testkit.User

	visitor, askerC, sellerC, otherSellerC, moderatorC *testkit.Client
}

func newDesk(t *testing.T, opts ...testkit.Option) *desk {
	t.Helper()
	w := newWorld(t, opts...)
	d := &desk{world: w, seller: w.VerifiedSeller(t), otherSeller: w.VerifiedSeller(t)}
	d.lot = w.lot(t, d.seller, spec{Bids: []int64{rupees(8_000_000)}})
	d.bidder = w.bidders[0]
	d.asker, d.approved = w.VerifiedUser(t), w.ApprovedBidder(t)
	d.moderator = w.Staff(t, authz.RoleSupport)
	d.visitor = w.Client
	d.askerC, d.sellerC = w.SignIn(t, d.asker), w.SignIn(t, d.seller)
	d.otherSellerC, d.moderatorC = w.SignIn(t, d.otherSeller), w.SignIn(t, d.moderator)
	return d
}

func questionsPath(l lot) string { return "/v1/auctions/" + l.Auction.ID.String() + "/questions" }
func sellerQuestionsPath(l lot) string {
	return "/v1/seller/listings/" + l.Listing.ID.String() + "/questions"
}

// ask asks a question as client and returns its id.
func (d *desk) ask(t *testing.T, client *testkit.Client, l lot, body string) string {
	t.Helper()
	response := client.POST(t, questionsPath(l), map[string]any{"body": body}).RequireStatus(t, http.StatusCreated)
	return fmt.Sprint(object(t, response)["id"])
}

// moderate decides on a question or its answer as the desk's moderator.
func (d *desk) moderate(t *testing.T, id, target, decision string) *testkit.Response {
	t.Helper()
	return d.moderatorC.POST(t, "/v1/admin/questions/"+id+"/moderate",
		map[string]any{"target": target, "decision": decision, "reason": moderationReason})
}

func (d *desk) publish(t *testing.T, id, target string) {
	t.Helper()
	d.moderate(t, id, target, "publish").RequireStatus(t, http.StatusOK)
}

// bodies returns the question texts of a list response, in order.
func bodies(t *testing.T, r *testkit.Response) []string {
	t.Helper()
	var out []string
	for _, item := range items(t, r) {
		out = append(out, fmt.Sprint(item["body"]))
	}
	return out
}

// TestQuestionLifecycle follows one question from the moment it is asked to its
// published answer, and looks at it through the eyes of everyone involved at
// every step.
func TestQuestionLifecycle(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	const question = "Has the timing chain ever been inspected or replaced?"
	const answer = "It was checked at the 30,000 km service and needed no work."

	public := func() *testkit.Response {
		return d.visitor.GET(t, questionsPath(d.lot)).RequireStatus(t, http.StatusOK)
	}
	sellerView := func() *testkit.Response {
		response := d.sellerC.GET(t, sellerQuestionsPath(d.lot)).RequireStatus(t, http.StatusOK)
		requireNoStore(t, "the seller's questions", response)
		return response
	}
	queue := func() *testkit.Response {
		response := d.moderatorC.GET(t, "/v1/admin/questions"+query("status", "pending")).RequireStatus(t, http.StatusOK)
		requireNoStore(t, "the moderation queue", response)
		return response
	}
	questionsCount := func() int {
		return number(t, object(t, d.visitor.GET(t, fmt.Sprintf("/v1/lots/%d", d.lot.Auction.LotNumber)))["questions_count"])
	}

	// 1. Asked: stored pending, shown to nobody but moderators.
	asked := d.askerC.POST(t, questionsPath(d.lot), map[string]any{"body": "  " + question + "  "}).RequireStatus(t, http.StatusCreated)
	submitted := object(t, asked)
	id := fmt.Sprint(submitted["id"])
	if submitted["status"] != "pending" || submitted["body"] != question || submitted["auction_id"] != d.lot.Auction.ID.String() {
		t.Errorf("the submitted question = %v", submitted)
	}
	for who, response := range map[string]*testkit.Response{
		"a visitor": public(), "the asker": d.askerC.GET(t, questionsPath(d.lot)), "the seller, on the public page": d.sellerC.GET(t, questionsPath(d.lot)),
		"the seller, in their own list": sellerView(),
	} {
		if got := bodies(t, response); len(got) != 0 || total(t, response) != 0 {
			t.Errorf("%s sees a question that awaits moderation: %v", who, got)
		}
	}
	if questionsCount() != 0 {
		t.Error("the lot page counts a question that is not published")
	}
	requireProblem(t, d.otherSellerC.GET(t, sellerQuestionsPath(d.lot)), http.StatusNotFound, "not_found")
	if got := d.noticesFor(t, notify.QuestionReceived, d.seller.ID); len(got) != 0 {
		t.Errorf("the seller was told about a question nobody has published: %v", got)
	}
	// Moderators see it, with the account behind it.
	pending := items(t, queue())
	if len(pending) != 1 || pending[0]["id"] != id || pending[0]["status"] != "pending" || pending[0]["answer"] != nil ||
		pending[0]["moderated_by"] != nil || pending[0]["moderated_at"] != nil {
		t.Fatalf("the moderation queue = %v", pending)
	}
	asker := pending[0]["asker"].(map[string]any)
	if asker["id"] != d.asker.ID.String() || asker["email"] != d.asker.Email || asker["display_name"] != d.asker.DisplayName {
		t.Errorf("the moderator sees the asker as %v", asker)
	}
	if ref := pending[0]["auction"].(map[string]any); ref["auction_id"] != d.lot.Auction.ID.String() || ref["status"] != "live" ||
		number(t, ref["lot_number"]) != d.lot.Auction.LotNumber || ref["title"] != "2022 Honda Civic RS" {
		t.Errorf("the question's lot = %v", ref)
	}

	// 2. Published: on the lot page without the asker's identity, and the seller
	// is asked to answer.
	decided := object(t, d.moderate(t, id, "question", "publish").RequireStatus(t, http.StatusOK))
	if decided["status"] != "published" || decided["moderation_reason"] != moderationReason ||
		decided["moderated_by"].(map[string]any)["id"] != d.moderator.ID.String() || decided["moderated_at"] == nil {
		t.Errorf("the decided question = %v", decided)
	}
	shown := items(t, public())
	if len(shown) != 1 || shown[0]["id"] != id || shown[0]["body"] != question || shown[0]["asked_by"] != "Member" || shown[0]["answer"] != nil {
		t.Fatalf("the public list = %v", shown)
	}
	if questionsCount() != 1 {
		t.Errorf("the lot page counts %d questions, want 1", questionsCount())
	}
	listed := items(t, sellerView())
	if len(listed) != 1 || listed[0]["id"] != id || listed[0]["asked_by"] != "Member" || listed[0]["answer"] != nil || listed[0]["can_answer"] != true {
		t.Fatalf("the seller's list = %v", listed)
	}
	if ref := listed[0]["lot"].(map[string]any); ref["auction_id"] != d.lot.Auction.ID.String() || ref["slug"] != d.lot.Auction.Slug {
		t.Errorf("the seller's question names the lot %v", ref)
	}
	received := d.noticesFor(t, notify.QuestionReceived, d.seller.ID)
	if len(received) != 1 || received[0].Text("question_id") != id || received[0].Text("auction_id") != d.lot.Auction.ID.String() ||
		received[0].Link != "/selling/listings/"+d.lot.Listing.ID.String() {
		t.Errorf("the seller's notice = %+v", received)
	}
	if len(items(t, queue())) != 0 {
		t.Error("a decided question is still in the queue")
	}

	// 3. Answered: the answer waits for moderation. The public still sees none.
	answered := object(t, d.sellerC.POST(t, "/v1/seller/questions/"+id+"/answer", map[string]any{"body": answer}).RequireStatus(t, http.StatusOK))
	given := answered["answer"].(map[string]any)
	if given["body"] != answer || given["status"] != "pending" || given["answered_by_role"] != "seller" || answered["can_answer"] != false {
		t.Errorf("the answered question = %v", answered)
	}
	if got := items(t, public()); got[0]["answer"] != nil {
		t.Errorf("the public sees an answer that awaits moderation: %v", got[0]["answer"])
	}
	if strings.Contains(string(public().Body), answer) {
		t.Error("the text of a pending answer is in the public response")
	}
	waiting := items(t, queue())
	if len(waiting) != 1 || waiting[0]["status"] != "published" {
		t.Fatalf("the queue with a pending answer = %v", waiting)
	}
	pendingAnswer := waiting[0]["answer"].(map[string]any)
	if pendingAnswer["status"] != "pending" || pendingAnswer["body"] != answer ||
		pendingAnswer["answered_by"].(map[string]any)["email"] != d.seller.Email {
		t.Errorf("the moderator sees the answer as %v", pendingAnswer)
	}
	if got := d.noticesFor(t, notify.QuestionAnswered, d.asker.ID); len(got) != 0 {
		t.Errorf("the asker was told about an answer nobody has published: %v", got)
	}

	// 4. The answer is published: everyone sees it, and the asker is told.
	d.publish(t, id, "answer")
	final := items(t, public())[0]
	publishedAnswer := final["answer"].(map[string]any)
	if publishedAnswer["body"] != answer || publishedAnswer["answered_by_role"] != "seller" || publishedAnswer["answered_at"] == nil {
		t.Errorf("the published answer = %v", publishedAnswer)
	}
	if got := items(t, sellerView())[0]; got["answer"].(map[string]any)["status"] != "published" || got["can_answer"] != false {
		t.Errorf("the seller's list after publication = %v", got)
	}
	told := d.noticesFor(t, notify.QuestionAnswered, d.asker.ID)
	if len(told) != 1 || told[0].Text("question_id") != id || told[0].Link != "/lots/"+d.lot.Auction.Slug {
		t.Errorf("the asker's notice = %+v", told)
	}
	if len(items(t, queue())) != 0 {
		t.Error("the queue is not empty after both decisions")
	}

	// Neither audience outside staff ever learns who asked.
	for who, response := range map[string]*testkit.Response{"the public list": public(), "the seller's list": sellerView()} {
		for _, private := range []string{d.asker.Email, d.asker.DisplayName, d.asker.ID.String(), d.seller.Email, d.seller.DisplayName, d.seller.ID.String()} {
			if strings.Contains(string(response.Body), private) {
				t.Errorf("%s contains %q", who, private)
			}
		}
	}
	// No notice carries the text of a question or an answer.
	for _, kind := range []notify.Type{notify.QuestionReceived, notify.QuestionAnswered} {
		for _, notice := range d.notices(t, kind) {
			if text := fmt.Sprint(notice.Data); strings.Contains(text, "timing chain") || strings.Contains(text, "30,000") {
				t.Errorf("a %s notice quotes the text: %v", kind, notice.Data)
			}
		}
	}
}

// The asker appears under their alias in the auction, or as "Bidder" or "Member".
func TestQuestionsShowAnAliasNotAPerson(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	first := d.ask(t, d.SignIn(t, d.bidder), d.lot, "Is the second key with the car?")
	second := d.ask(t, d.SignIn(t, d.approved), d.lot, "Are the tyres the original set?")
	third := d.ask(t, d.askerC, d.lot, "Is there a service book?")
	rejected := d.ask(t, d.askerC, d.lot, "REJECTEDQUESTION why is it so expensive?")
	for _, id := range []string{first, second, third} {
		d.publish(t, id, "question")
	}
	d.moderate(t, rejected, "question", "reject").RequireStatus(t, http.StatusOK)

	want := map[string]string{first: "Bidder 1", second: "Bidder", third: "Member"}
	for who, response := range map[string]*testkit.Response{
		"the public list":   d.visitor.GET(t, questionsPath(d.lot)).RequireStatus(t, http.StatusOK),
		"the seller's list": d.sellerC.GET(t, sellerQuestionsPath(d.lot)).RequireStatus(t, http.StatusOK),
	} {
		got := map[string]string{}
		for _, item := range items(t, response) {
			got[fmt.Sprint(item["id"])] = fmt.Sprint(item["asked_by"])
		}
		for id, alias := range want {
			if got[id] != alias {
				t.Errorf("%s shows the asker of %s as %q, want %q", who, id, got[id], alias)
			}
		}
		// Newest first, and the rejected question nowhere.
		if order := bodies(t, response); len(order) != 3 || order[0] != "Is there a service book?" || order[2] != "Is the second key with the car?" {
			t.Errorf("%s lists %v", who, order)
		}
		if strings.Contains(string(response.Body), "REJECTEDQUESTION") {
			t.Errorf("%s shows a rejected question", who)
		}
		for _, person := range []testkit.User{d.bidder, d.approved, d.asker} {
			if strings.Contains(string(response.Body), person.Email) || strings.Contains(string(response.Body), person.DisplayName) {
				t.Errorf("%s names %s", who, person.DisplayName)
			}
		}
	}

	// The same person is "Bidder 1" here and unknown on a lot they have not bid on.
	other := d.world.lot(t, d.otherSeller, spec{})
	elsewhere := d.ask(t, d.SignIn(t, d.bidder), other, "Does the sunroof work?")
	d.publish(t, elsewhere, "question")
	if got := items(t, d.visitor.GET(t, questionsPath(other)))[0]["asked_by"]; got != "Bidder" {
		t.Errorf("on another lot the bidder appears as %q, want Bidder", got)
	}

	// Pages of the public list.
	paged := d.visitor.GET(t, questionsPath(d.lot)+query("page_size", "2", "page", "2")).RequireStatus(t, http.StatusOK)
	if got := bodies(t, paged); len(got) != 1 || got[0] != "Is the second key with the car?" || total(t, paged) != 3 {
		t.Errorf("the second page of two = %v of %d", got, total(t, paged))
	}
	requireInvalid(t, d.visitor.GET(t, questionsPath(d.lot)+query("page_size", "0")), "page_size")
}

func TestAskQuestionRules(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	const fine = "Does the car have its second key?"
	post := func(client *testkit.Client, l lot, body any, opts ...testkit.RequestOption) *testkit.Response {
		return client.POST(t, questionsPath(l), body, opts...)
	}
	stored := func() int { return scalar[int](t, d.world, `SELECT count(*)::int FROM lot_questions`) }

	// Who may ask.
	requireProblem(t, post(d.visitor, d.lot, map[string]any{"body": fine}), http.StatusUnauthorized, "unauthenticated")
	unverified := d.SignIn(t, d.User(t))
	requireProblem(t, post(unverified, d.lot, map[string]any{"body": fine}), http.StatusForbidden, "verification_required")
	requireProblem(t, post(d.askerC, d.lot, map[string]any{"body": fine}, testkit.WithoutCSRF()), http.StatusForbidden, "csrf_invalid")
	// The seller cannot ask on their own lot, and nor can anyone on their team.
	requireProblem(t, post(d.sellerC, d.lot, map[string]any{"body": fine}), http.StatusForbidden, "forbidden")
	agent := d.VerifiedUser(t)
	d.exec(t, `INSERT INTO seller_team_members (seller_user_id, member_user_id) VALUES ($1, $2)`, d.seller.ID, agent.ID)
	requireProblem(t, post(d.SignIn(t, agent), d.lot, map[string]any{"body": fine}), http.StatusForbidden, "forbidden")
	// Another seller is a buyer here.
	post(d.otherSellerC, d.lot, map[string]any{"body": fine}).RequireStatus(t, http.StatusCreated)

	// Which lots take questions: published ones that have not ended.
	upcoming := d.world.lot(t, d.seller, spec{StartsIn: time.Hour, EndsIn: 25 * time.Hour})
	post(d.askerC, upcoming, map[string]any{"body": fine}).RequireStatus(t, http.StatusCreated)
	confirming := d.world.lot(t, d.seller, ended(spec{}))
	closed := d.world.lot(t, d.seller, ended(spec{Close: true}))
	cancelled := d.world.lot(t, d.seller, spec{StartsIn: time.Hour, EndsIn: 25 * time.Hour, Cancel: true})
	for name, l := range map[string]lot{"a lot awaiting its result": confirming, "a closed lot": closed, "a cancelled lot": cancelled} {
		response := post(d.askerC, l, map[string]any{"body": fine})
		if response.Status != http.StatusConflict || response.Code() != "questions_closed" {
			t.Errorf("asking on %s: %d %s, want 409 questions_closed", name, response.Status, response.Code())
		}
	}
	draft := d.world.lot(t, d.seller, spec{Draft: true})
	requireProblem(t, post(d.askerC, draft, map[string]any{"body": fine}), http.StatusNotFound, "not_found")
	requireProblem(t, d.askerC.POST(t, "/v1/auctions/"+uuid.NewString()+"/questions", map[string]any{"body": fine}), http.StatusNotFound, "not_found")
	requireInvalid(t, d.askerC.POST(t, "/v1/auctions/not-a-uuid/questions", map[string]any{"body": fine}), "auction_id")
	// The public list of a draft does not exist either.
	requireProblem(t, d.visitor.GET(t, questionsPath(draft)), http.StatusNotFound, "not_found")
	requireProblem(t, d.visitor.GET(t, "/v1/auctions/"+uuid.NewString()+"/questions"), http.StatusNotFound, "not_found")
	// A closed lot keeps its questions readable.
	d.visitor.GET(t, questionsPath(closed)).RequireStatus(t, http.StatusOK)

	// What may be asked.
	before := stored()
	for _, body := range []any{
		map[string]any{},
		map[string]any{"body": "Why?"},
		map[string]any{"body": "    a   "},
		map[string]any{"body": strings.Repeat("x", 1001)},
		map[string]any{"body": 12345},
	} {
		requireInvalid(t, post(d.askerC, d.lot, body), "body")
	}
	requireInvalid(t, post(d.askerC, d.lot, map[string]any{"body": fine, "auction_id": d.lot.Auction.ID}), "auction_id")
	// The boundaries themselves are fine.
	post(d.askerC, d.lot, map[string]any{"body": "Why??"}).RequireStatus(t, http.StatusCreated)
	post(d.askerC, d.lot, map[string]any{"body": strings.Repeat("x", 1000)}).RequireStatus(t, http.StatusCreated)
	if got := stored(); got != before+2 {
		t.Errorf("%d questions were stored by the validation cases, want 2", got-before)
	}

	// Contact details are refused before anything is stored.
	before = stored()
	for _, body := range []string{
		"Call me on 0300 1234567 and we can talk.",
		"My number is +92 300 1234567, is it available?",
		"WhatsApp 03001234567 please",
		"Write to buyer@example.com with the service history.",
		"Mail me: buyer (at) example dot com",
		"See https://example.com/my-offer for my offer.",
		"More photos at www.example.org please?",
		"Message me on wa.me/923001234567",
	} {
		response := post(d.askerC, d.lot, map[string]any{"body": body})
		requireInvalid(t, response, "body")
		if codes := fieldCodes(t, response); !slices.Contains(codes, "body:contact_details") {
			t.Errorf("%q was refused as %v, want body:contact_details", body, codes)
		}
	}
	if got := stored(); got != before {
		t.Errorf("%d questions with contact details were stored", got-before)
	}
	// An honest question with numbers in it is not mistaken for one.
	for _, body := range []string{
		"Was it serviced in 2019 2020 and 2021?",
		"Would you accept between 8000000-8500000 for it?",
		"Is the mileage really 38,400 km and not 138400?",
		"Was the 1.5 litre engine rebuilt at 120000 - 130000 km?",
	} {
		post(d.askerC, d.lot, map[string]any{"body": body}).RequireStatus(t, http.StatusCreated)
	}
}

func TestQuestionsAreRateLimitedPerAccount(t *testing.T) {
	t.Parallel()
	d := newDesk(t, testkit.WithRealRateLimits())
	body := map[string]any{"body": "Does the car have its second key?"}
	for range 10 {
		d.askerC.POST(t, questionsPath(d.lot), body).RequireStatus(t, http.StatusCreated)
	}
	refused := d.askerC.POST(t, questionsPath(d.lot), body)
	requireProblem(t, refused, http.StatusTooManyRequests, "rate_limited")
	if refused.Header.Get("Retry-After") == "" {
		t.Error("the refusal does not say when to try again")
	}
	// The limit is the account's own: someone else can still ask.
	d.SignIn(t, d.approved).POST(t, questionsPath(d.lot), body).RequireStatus(t, http.StatusCreated)
}

func TestAnswerRules(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	answerPath := func(id string) string { return "/v1/seller/questions/" + id + "/answer" }
	fine := map[string]any{"body": "Yes, both keys are with the car."}

	pending := d.ask(t, d.askerC, d.lot, "Is the second key with the car?")
	published := d.ask(t, d.askerC, d.lot, "Are the tyres the original set?")
	d.publish(t, published, "question")

	// A question that is not published does not exist for the seller yet.
	requireProblem(t, d.sellerC.POST(t, answerPath(pending), fine), http.StatusNotFound, "not_found")
	// Nor does any question exist for people who do not sell the lot.
	requireProblem(t, d.otherSellerC.POST(t, answerPath(published), fine), http.StatusNotFound, "not_found")
	requireProblem(t, d.askerC.POST(t, answerPath(published), fine), http.StatusNotFound, "not_found")
	requireProblem(t, d.moderatorC.POST(t, answerPath(published), fine), http.StatusNotFound, "not_found")
	requireProblem(t, d.visitor.POST(t, answerPath(published), fine), http.StatusUnauthorized, "unauthenticated")
	requireProblem(t, d.sellerC.POST(t, answerPath(uuid.NewString()), fine), http.StatusNotFound, "not_found")
	requireInvalid(t, d.sellerC.POST(t, answerPath("nope"), fine), "id")
	requireProblem(t, d.sellerC.POST(t, answerPath(published), fine, testkit.WithoutCSRF()), http.StatusForbidden, "csrf_invalid")

	// What an answer may say.
	for _, body := range []any{map[string]any{}, map[string]any{"body": ""}, map[string]any{"body": "   "}, map[string]any{"body": strings.Repeat("y", 2001)}} {
		requireInvalid(t, d.sellerC.POST(t, answerPath(published), body), "body")
	}
	contact := d.sellerC.POST(t, answerPath(published), map[string]any{"body": "Yes. Call me on 0321-7654321 to see it."})
	if codes := fieldCodes(t, contact); contact.Status != http.StatusBadRequest || !slices.Contains(codes, "body:contact_details") {
		t.Errorf("an answer with a phone number: %d %v", contact.Status, codes)
	}
	if answered := scalar[int](t, d.world, `SELECT count(*)::int FROM lot_questions WHERE answer_body IS NOT NULL`); answered != 0 {
		t.Errorf("%d refused answers were stored", answered)
	}

	// A member of the seller's team answers for the seller.
	agent := d.VerifiedUser(t)
	d.exec(t, `INSERT INTO seller_team_members (seller_user_id, member_user_id) VALUES ($1, $2)`, d.seller.ID, agent.ID)
	agentC := d.SignIn(t, agent)
	if got := bodies(t, agentC.GET(t, sellerQuestionsPath(d.lot)).RequireStatus(t, http.StatusOK)); len(got) != 1 {
		t.Errorf("the seller's agent sees %v, want the published question", got)
	}
	agentC.POST(t, answerPath(published), fine).RequireStatus(t, http.StatusOK)
	if by := scalar[uuid.UUID](t, d.world, `SELECT answered_by_user_id FROM lot_questions WHERE id = $1`, published); by != agent.ID {
		t.Errorf("the answer is recorded as %s's, want the agent's", by)
	}

	// One answer at a time: while one is pending, another is refused.
	requireProblem(t, d.sellerC.POST(t, answerPath(published), fine), http.StatusConflict, "question_already_answered")
	// A rejected answer can be replaced.
	d.moderate(t, published, "answer", "reject").RequireStatus(t, http.StatusOK)
	listed := items(t, d.sellerC.GET(t, sellerQuestionsPath(d.lot)))[0]
	if listed["answer"].(map[string]any)["status"] != "rejected" || listed["can_answer"] != true {
		t.Errorf("after the rejection the seller sees %v", listed)
	}
	if got := items(t, d.visitor.GET(t, questionsPath(d.lot)))[0]["answer"]; got != nil {
		t.Errorf("the public sees a rejected answer: %v", got)
	}
	replaced := object(t, d.sellerC.POST(t, answerPath(published), map[string]any{"body": "They are a newer set, fitted in 2025."}).RequireStatus(t, http.StatusOK))
	if got := replaced["answer"].(map[string]any); got["body"] != "They are a newer set, fitted in 2025." || got["status"] != "pending" {
		t.Errorf("the replaced answer = %v", got)
	}
	// A published answer is final.
	d.publish(t, published, "answer")
	requireProblem(t, d.sellerC.POST(t, answerPath(published), fine), http.StatusConflict, "question_already_answered")

	// The filter for what still needs an answer.
	d.publish(t, pending, "question")
	all := d.sellerC.GET(t, sellerQuestionsPath(d.lot)).RequireStatus(t, http.StatusOK)
	open := d.sellerC.GET(t, sellerQuestionsPath(d.lot)+query("unanswered", "true")).RequireStatus(t, http.StatusOK)
	if total(t, all) != 2 || total(t, open) != 1 || bodies(t, open)[0] != "Is the second key with the car?" {
		t.Errorf("all = %v, unanswered = %v", bodies(t, all), bodies(t, open))
	}
	if got := total(t, d.sellerC.GET(t, sellerQuestionsPath(d.lot)+query("unanswered", "false"))); got != 2 {
		t.Errorf("unanswered=false lists %d", got)
	}
	requireInvalid(t, d.sellerC.GET(t, sellerQuestionsPath(d.lot)+query("unanswered", "maybe")), "unanswered")
	requireInvalid(t, d.sellerC.GET(t, sellerQuestionsPath(d.lot)+query("page", "0")), "page")
	requireProblem(t, d.visitor.GET(t, sellerQuestionsPath(d.lot)), http.StatusUnauthorized, "unauthenticated")
	requireProblem(t, d.askerC.GET(t, sellerQuestionsPath(d.lot)), http.StatusNotFound, "not_found")
	requireProblem(t, d.sellerC.GET(t, "/v1/seller/listings/"+uuid.NewString()+"/questions"), http.StatusNotFound, "not_found")

	// A listing whose auction is not published has no questions.
	unpublished := d.world.lot(t, d.seller, spec{Draft: true})
	if response := d.sellerC.GET(t, sellerQuestionsPath(unpublished)).RequireStatus(t, http.StatusOK); total(t, response) != 0 {
		t.Errorf("a listing without a published auction lists %s", response.Body)
	}

	// Once the auction has ended nothing more can be answered.
	ending := d.world.lot(t, d.seller, spec{StartsIn: time.Hour, EndsIn: 25 * time.Hour})
	late := d.ask(t, d.askerC, ending, "Can it be delivered to Multan?")
	d.publish(t, late, "question")
	d.cancelScheduled(t, ending.Auction)
	if got := items(t, d.sellerC.GET(t, sellerQuestionsPath(ending)))[0]; got["can_answer"] != false {
		t.Errorf("a question on an ended lot can still be answered: %v", got)
	}
	requireProblem(t, d.sellerC.POST(t, answerPath(late), fine), http.StatusConflict, "questions_closed")
}

func TestModeration(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	moderatePath := func(id string) string { return "/v1/admin/questions/" + id + "/moderate" }
	decision := func(target, decision string) map[string]any {
		return map[string]any{"target": target, "decision": decision, "reason": moderationReason}
	}
	id := d.ask(t, d.askerC, d.lot, "Is the second key with the car?")
	audited := func() int {
		return scalar[int](t, d.world, `SELECT count(*)::int FROM audit_log WHERE target_type = 'lot_question'`)
	}

	// Who may moderate: staff whose role grants questions.moderate, and nobody else.
	requireProblem(t, d.visitor.GET(t, "/v1/admin/questions"), http.StatusUnauthorized, "unauthenticated")
	requireProblem(t, d.visitor.POST(t, moderatePath(id), decision("question", "publish")), http.StatusUnauthorized, "unauthenticated")
	for name, client := range map[string]*testkit.Client{
		"a member":             d.askerC,
		"the seller":           d.sellerC,
		"a reviewer":           d.SignIn(t, d.Staff(t, authz.RoleReviewer)),
		"an auction manager":   d.SignIn(t, d.Staff(t, authz.RoleAuctionManager)),
		"finance":              d.SignIn(t, d.Staff(t, authz.RoleFinance)),
		"compliance":           d.SignIn(t, d.Staff(t, authz.RoleCompliance)),
		"reviewer and finance": d.SignIn(t, d.Staff(t, authz.RoleReviewer, authz.RoleFinance)),
	} {
		for what, response := range map[string]*testkit.Response{
			"read the queue": client.GET(t, "/v1/admin/questions"),
			"decide":         client.POST(t, moderatePath(id), decision("question", "publish")),
		} {
			if response.Status != http.StatusForbidden || response.Code() != "forbidden" {
				t.Errorf("%s tries to %s: %d %s, want 403 forbidden", name, what, response.Status, response.Code())
			}
		}
	}
	if status := scalar[string](t, d.world, `SELECT status FROM lot_questions WHERE id = $1`, id); status != "pending" || audited() != 0 {
		t.Fatalf("a refused decision left the question %s with %d audit entries", status, audited())
	}
	requireProblem(t, d.moderatorC.POST(t, moderatePath(id), decision("question", "publish"), testkit.WithoutCSRF()), http.StatusForbidden, "csrf_invalid")

	// What a decision must carry.
	for _, tc := range []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{"decision": "publish", "reason": moderationReason}, "target"},
		{map[string]any{"target": "question", "reason": moderationReason}, "decision"},
		{map[string]any{"target": "question", "decision": "publish"}, "reason"},
		{map[string]any{"target": "question", "decision": "publish", "reason": "ok"}, "reason"},
		{map[string]any{"target": "question", "decision": "publish", "reason": "   too short   "}, "reason"},
		{map[string]any{"target": "question", "decision": "publish", "reason": strings.Repeat("r", 1001)}, "reason"},
		{map[string]any{"target": "seller", "decision": "publish", "reason": moderationReason}, "target"},
		{map[string]any{"target": "question", "decision": "delete", "reason": moderationReason}, "decision"},
		{map[string]any{"target": "question", "decision": "publish", "reason": moderationReason, "note": "x"}, "note"},
	} {
		requireInvalid(t, d.moderatorC.POST(t, moderatePath(id), tc.body), tc.field)
	}
	requireProblem(t, d.moderatorC.POST(t, moderatePath(uuid.NewString()), decision("question", "publish")), http.StatusNotFound, "not_found")
	requireInvalid(t, d.moderatorC.POST(t, moderatePath("nope"), decision("question", "publish")), "id")

	// A decision applies only to something that is waiting for one.
	notApplicable := func(step, target, verdict string) {
		t.Helper()
		before := audited()
		response := d.moderatorC.POST(t, moderatePath(id), decision(target, verdict))
		if response.Status != http.StatusConflict || response.Code() != "decision_not_applicable" {
			t.Errorf("%s: %d %s, want 409 decision_not_applicable", step, response.Status, response.Code())
		}
		if audited() != before {
			t.Errorf("%s: a refused decision was audited", step)
		}
	}
	notApplicable("an answer that does not exist", "answer", "publish")
	d.publish(t, id, "question")
	notApplicable("a question decided before", "question", "publish")
	notApplicable("a published question cannot be rejected", "question", "reject")
	notApplicable("still no answer", "answer", "reject")
	d.sellerC.POST(t, "/v1/seller/questions/"+id+"/answer", map[string]any{"body": "Yes, both keys."}).RequireStatus(t, http.StatusOK)
	d.moderate(t, id, "answer", "reject").RequireStatus(t, http.StatusOK)
	notApplicable("an answer decided before", "answer", "publish")

	// A rejected question is final and takes no answer.
	gone := d.ask(t, d.askerC, d.lot, "Why so expensive?")
	d.moderate(t, gone, "question", "reject").RequireStatus(t, http.StatusOK)
	requireProblem(t, d.moderatorC.POST(t, moderatePath(gone), decision("question", "publish")), http.StatusConflict, "decision_not_applicable")
	requireProblem(t, d.sellerC.POST(t, "/v1/seller/questions/"+gone+"/answer", map[string]any{"body": "Because."}), http.StatusNotFound, "not_found")
	if got := d.noticesFor(t, notify.QuestionReceived, d.seller.ID); len(got) != 1 {
		t.Errorf("the seller has %d notices, want one: only the published question asks for an answer", len(got))
	}

	// Every decision is in the audit log with who, what and why. The text is not.
	type entry struct {
		Action, Kind, Reason, Target string
		Actor                        uuid.UUID
		Roles                        []string
		Metadata                     string
	}
	rows, err := d.Pool.Query(d.ctx, `
		SELECT action, actor_kind, reason, target_id, actor_user_id, actor_roles, metadata::text
		FROM audit_log WHERE target_type = 'lot_question' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var entries []entry
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.Action, &e.Kind, &e.Reason, &e.Target, &e.Actor, &e.Roles, &e.Metadata); err != nil {
			t.Fatal(err)
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, e := range entries {
		actions = append(actions, e.Action+" "+e.Target)
		if e.Kind != "staff" || e.Reason != moderationReason || e.Actor != d.moderator.ID || !slices.Equal(e.Roles, []string{"support"}) ||
			!strings.Contains(e.Metadata, d.lot.Auction.ID.String()) || strings.Contains(e.Metadata, "key") {
			t.Errorf("audit entry = %+v", e)
		}
	}
	want := []string{"question.published " + id, "question_answer.rejected " + id, "question.rejected " + gone}
	if !slices.Equal(actions, want) {
		t.Errorf("audited decisions = %v, want %v", actions, want)
	}
	// An administrator holds every permission, this one included.
	admin := d.SignIn(t, d.Staff(t, authz.RoleAdmin))
	admin.GET(t, "/v1/admin/questions").RequireStatus(t, http.StatusOK)
}

func TestModerationQueueAndFilters(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	other := d.world.lot(t, d.otherSeller, spec{})

	// Oldest first in the queue: these are asked in this order.
	pendingFirst := d.ask(t, d.askerC, d.lot, "First, still pending.")
	published := d.ask(t, d.askerC, d.lot, "Second, published and answered.")
	rejected := d.ask(t, d.askerC, d.lot, "Third, rejected.")
	elsewhere := d.ask(t, d.askerC, other, "Fourth, on another lot.")
	plain := d.ask(t, d.askerC, d.lot, "Fifth, published without an answer.")
	d.publish(t, published, "question")
	d.publish(t, plain, "question")
	d.moderate(t, rejected, "question", "reject").RequireStatus(t, http.StatusOK)
	d.sellerC.POST(t, "/v1/seller/questions/"+published+"/answer", map[string]any{"body": "An answer awaiting review."}).RequireStatus(t, http.StatusOK)

	list := func(pairs ...string) []string {
		t.Helper()
		var ids []string
		for _, item := range items(t, d.moderatorC.GET(t, "/v1/admin/questions"+query(pairs...)).RequireStatus(t, http.StatusOK)) {
			ids = append(ids, fmt.Sprint(item["id"]))
		}
		return ids
	}
	// The queue holds what awaits a decision, own text or answer, oldest waiting
	// first: the pending answer was written after the fourth question was asked.
	if got, want := list("status", "pending"), []string{pendingFirst, elsewhere, published}; !slices.Equal(got, want) {
		t.Errorf("the queue = %v, want %v", got, want)
	}
	// The other filters select by the question's own status, newest first.
	if got, want := list("status", "published"), []string{plain, published}; !slices.Equal(got, want) {
		t.Errorf("published = %v, want %v", got, want)
	}
	if got, want := list("status", "rejected"), []string{rejected}; !slices.Equal(got, want) {
		t.Errorf("rejected = %v, want %v", got, want)
	}
	if got, want := list(), []string{plain, elsewhere, rejected, published, pendingFirst}; !slices.Equal(got, want) {
		t.Errorf("without a filter = %v, want %v", got, want)
	}
	if got, want := list("auction_id", other.Auction.ID.String()), []string{elsewhere}; !slices.Equal(got, want) {
		t.Errorf("by lot = %v, want %v", got, want)
	}
	if got, want := list("status", "pending", "auction_id", d.lot.Auction.ID.String()), []string{pendingFirst, published}; !slices.Equal(got, want) {
		t.Errorf("the queue of one lot = %v, want %v", got, want)
	}
	if got := list("auction_id", uuid.NewString()); len(got) != 0 {
		t.Errorf("an unknown lot lists %v", got)
	}
	paged := d.moderatorC.GET(t, "/v1/admin/questions"+query("page_size", "2", "page", "3")).RequireStatus(t, http.StatusOK)
	if entries := items(t, paged); len(entries) != 1 || entries[0]["id"] != pendingFirst || total(t, paged) != 5 {
		t.Errorf("the third page of two = %s", paged.Body)
	}
	requireInvalid(t, d.moderatorC.GET(t, "/v1/admin/questions"+query("status", "draft")), "status")
	requireInvalid(t, d.moderatorC.GET(t, "/v1/admin/questions"+query("auction_id", "lot-24")), "auction_id")
	requireInvalid(t, d.moderatorC.GET(t, "/v1/admin/questions"+query("page_size", "61")), "page_size")
}

func TestContactDetailsAreRecognised(t *testing.T) {
	t.Parallel()
	refused := []string{
		"0300 1234567", "0300-1234567", "(0300) 1234567", "03001234567", "+92 300 1234567", "+923001234567",
		"923001234567", "3001234567", "042 35761234", "0092 300 1234567", "call 0321.7654321 now",
		"a@b.pk", "first.last+tag@mail.example.com", "name (at) example", "name [at] example dot com",
		"http://example.com", "HTTPS://EXAMPLE.COM/x", "www.example.pk", "example.com", "my-shop.pk", "wa.me/1", "t.me/someone",
	}
	accepted := []string{
		"", "Is it the 1.5 or the 1.8 litre engine?", "Mileage 38,400 km, registered 2022.",
		"Was it serviced in 2019 2020 and 2021?", "between 8000000-8500000", "120000 - 130000 km",
		"Is the price 8475000 firm?", "Engine 1498 cc, 5 seats, 2 keys.", "Is it at the dealer's, e.g. in Lahore?",
		"I saw the car.it looks fine", "R@nge of the EV?", "Lot 024, 14 bids at 09:42:17", "38400", "8 475 000",
	}
	for _, text := range refused {
		if !auctions.ContainsContactDetails(text) {
			t.Errorf("%q is not recognised as contact details", text)
		}
	}
	for _, text := range accepted {
		if auctions.ContainsContactDetails(text) {
			t.Errorf("%q is taken for contact details", text)
		}
	}
}
