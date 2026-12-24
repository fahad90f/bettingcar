package settlement_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
	"github.com/fahad90f/bettingcar/internal/settlement"
	"github.com/fahad90f/bettingcar/internal/settlement/payments"
)

// The acceptance figures: a winning bid of PKR 8,475,000 on the sample schedule.
const (
	hammerMinor     = 847_500_000
	buyerFeeMinor   = 8_475_000
	buyerTotalMinor = 855_975_000
	commissionMinor = 16_950_000
	docFeeMinor     = 300_000
	sellerNetMinor  = 830_250_000
	runnerUpMinor   = 845_000_000
	incrementMinor  = 2_500_000
)

// newApp builds the application with its public address on a real listener.
//
// The sandbox delivers its webhook events over HTTP to the configured public
// address of the API, as it does when the product runs. The kit serves the
// application on a port that is only known once the application exists, so this
// reserves a second loopback port first, names it as API_PUBLIC_URL and serves the
// very same handler there. Nothing in the application knows it is under test.
func newApp(t *testing.T, opts ...testkit.Option) *testkit.Harness {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserving the API's public address: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	public := testkit.WithConfig(func(cfg *config.Config) { cfg.APIPublicURL = "http://" + listener.Addr().String() })
	h := testkit.NewApp(t, append([]testkit.Option{public}, opts...)...)

	server := &http.Server{Handler: h.App.Handler(), ReadHeaderTimeout: 10 * time.Second}
	served := make(chan struct{})
	go func() {
		defer close(served)
		_ = server.Serve(listener)
	}()
	t.Cleanup(func() {
		_ = server.Close()
		<-served
	})
	return h
}

// sale is a lot that has sold and whose settlement is open.
type sale struct {
	Seller   testkit.User
	Buyer    testkit.User
	RunnerUp testkit.User
	Auction  testkit.Auction
	Outcome  testkit.Outcome
	// ID is the settlement.
	ID uuid.UUID
}

type saleOptions struct {
	withoutPayoutDestination bool
}

type saleOption func(*saleOptions)

// sellerWithoutPayoutDestination leaves the seller with nowhere to be paid.
func sellerWithoutPayoutDestination() saleOption {
	return func(o *saleOptions) { o.withoutPayoutDestination = true }
}

// newSale sells the acceptance lot: a 2022 Honda Civic RS that closed at
// PKR 8,475,000 after a runner-up bid of PKR 8,450,000, and opens its settlement
// the way the closing transaction does.
func newSale(t *testing.T, h *testkit.Harness, opts ...saleOption) sale {
	t.Helper()
	var o saleOptions
	for _, opt := range opts {
		opt(&o)
	}
	var s sale
	if o.withoutPayoutDestination {
		s.Seller = h.VerifiedSeller(t)
	} else {
		s.Seller = h.VerifiedSeller(t, testkit.WithPayoutDestination())
	}
	s.Auction = h.PublishedAuction(t, h.Listing(t, s.Seller, testkit.ListingOptions{}),
		testkit.AuctionOptions{Increment: incrementMinor, StartsIn: -3 * time.Hour, EndsIn: -time.Minute})
	s.RunnerUp, s.Buyer = h.ApprovedBidder(t), h.ApprovedBidder(t)
	h.AcceptTerms(t, s.RunnerUp, s.Auction)
	h.AcceptTerms(t, s.Buyer, s.Auction)
	h.PlaceBidSQLAt(t, s.Auction, s.RunnerUp, runnerUpMinor, s.Auction.StartsAt.Add(time.Hour))
	h.PlaceBidSQLAt(t, s.Auction, s.Buyer, hammerMinor, s.Auction.StartsAt.Add(2*time.Hour))
	s.Outcome = h.CloseAuctionSQL(t, s.Auction)
	if s.Outcome.Result != "sold" {
		t.Fatalf("the fixture lot closed as %q, want sold", s.Outcome.Result)
	}
	openSettlement(t, h, s.Auction.ID, s.Outcome.ClosedAt)
	s.ID = one[uuid.UUID](t, h, `SELECT id FROM settlements WHERE auction_id = $1`, s.Auction.ID)
	return s
}

// openSettlement calls the seam the bidding domain calls, in a transaction.
func openSettlement(t *testing.T, h *testkit.Harness, auctionID uuid.UUID, closedAt time.Time) {
	t.Helper()
	ctx := context.Background()
	err := pg.InTx(ctx, h.Pool, func(tx pgx.Tx) error {
		return settlement.New(h.Deps).OpenForSoldAuction(ctx, tx, auctionID, closedAt)
	})
	if err != nil {
		t.Fatalf("OpenForSoldAuction: %v", err)
	}
}

// one runs a query that returns one value.
func one[T any](t *testing.T, h *testkit.Harness, sql string, args ...any) T {
	t.Helper()
	var value T
	if err := h.Pool.QueryRow(context.Background(), sql, args...).Scan(&value); err != nil {
		t.Fatalf("query %q: %v", sql, err)
	}
	return value
}

// exec runs a statement the test needs to set a scene: move a deadline into the
// past, lose a queued delivery, change the provider's ledger.
func exec(t *testing.T, h *testkit.Harness, sql string, args ...any) {
	t.Helper()
	if _, err := h.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("exec %q: %v", sql, err)
	}
}

func settlementPath(id uuid.UUID, rest ...string) string {
	return "/v1/me/settlements/" + id.String() + strings.Join(rest, "")
}

func adminPath(id uuid.UUID, rest ...string) string {
	return "/v1/admin/settlements/" + id.String() + strings.Join(rest, "")
}

// object reads a JSON object response.
func object(t *testing.T, r *testkit.Response) map[string]any {
	t.Helper()
	document, ok := r.JSON.(map[string]any)
	if !ok {
		t.Fatalf("the %d response is not a JSON object: %s", r.Status, r.Body)
	}
	return document
}

// at follows a path of object members and array indexes into a decoded response.
func at(t *testing.T, document any, path ...any) any {
	t.Helper()
	current := document
	for _, step := range path {
		switch key := step.(type) {
		case string:
			members, ok := current.(map[string]any)
			if !ok {
				t.Fatalf("%v: %v is not an object", path, current)
			}
			current = members[key]
		case int:
			items, ok := current.([]any)
			if !ok || key >= len(items) {
				t.Fatalf("%v: no item %d in %v", path, key, current)
			}
			current = items[key]
		}
	}
	return current
}

func text(t *testing.T, document any, path ...any) string {
	t.Helper()
	value, _ := at(t, document, path...).(string)
	return value
}

// step returns the checklist entry with the given code.
func step(t *testing.T, detail map[string]any, code string) map[string]any {
	t.Helper()
	for _, item := range detail["checklist"].([]any) {
		entry := item.(map[string]any)
		if entry["code"] == code {
			return entry
		}
	}
	t.Fatalf("the checklist has no step %q", code)
	return nil
}

// requireProblem checks the status and the problem code of a refusal.
func requireProblem(t *testing.T, r *testkit.Response, status int, code string) {
	t.Helper()
	if r.Status != status || r.Code() != code {
		t.Fatalf("answer = %d %q, want %d %q\nbody: %s", r.Status, r.Code(), status, code, r.Body)
	}
}

// checkout opens the hosted checkout as the buyer and returns the order and the
// sandbox's checkout token.
func checkout(t *testing.T, buyer *testkit.Client, id uuid.UUID) (orderID uuid.UUID, token string) {
	t.Helper()
	answer := object(t, buyer.POST(t, settlementPath(id, "/checkout"), nil).RequireStatus(t, http.StatusOK))
	redirect, err := url.Parse(text(t, answer, "redirect_url"))
	if err != nil {
		t.Fatalf("redirect_url: %v", err)
	}
	token = redirect.Path[strings.LastIndex(redirect.Path, "/")+1:]
	if !strings.HasPrefix(redirect.Path, settlement.SandboxPagePath+"/") {
		t.Fatalf("redirect_url = %q, want the sandbox's hosted page", redirect)
	}
	return uuid.MustParse(text(t, answer, "order_id")), token
}

// decide chooses an outcome on the sandbox's hosted page.
func decide(t *testing.T, client *testkit.Client, token string, outcome payments.Outcome) {
	t.Helper()
	client.POST(t, "/v1/dev/sandbox-payments/"+token+"/outcome", map[string]any{"outcome": string(outcome)}).
		RequireStatus(t, http.StatusOK)
}

// pay takes a sale through a successful sandbox payment and its webhook.
func pay(t *testing.T, h *testkit.Harness, s sale) (orderID uuid.UUID) {
	t.Helper()
	buyer := h.SignIn(t, s.Buyer)
	orderID, token := checkout(t, buyer, s.ID)
	decide(t, buyer, token, payments.OutcomeSucceed)
	h.RunJobs(t)
	if status := settlementStatus(t, h, s.ID); status != "paid" {
		t.Fatalf("after a successful payment the settlement is %q, want paid", status)
	}
	return orderID
}

func settlementStatus(t *testing.T, h *testkit.Harness, id uuid.UUID) string {
	t.Helper()
	return one[string](t, h, `SELECT status FROM settlements WHERE id = $1`, id)
}

func orderStatus(t *testing.T, h *testkit.Harness, id uuid.UUID) string {
	t.Helper()
	return one[string](t, h, `SELECT status FROM payment_orders WHERE id = $1`, id)
}

// requireUnpaid fails unless the settlement is exactly as unpaid as it was: no
// payment time, no succeeded order.
func requireUnpaid(t *testing.T, h *testkit.Harness, id uuid.UUID) {
	t.Helper()
	paid := one[bool](t, h, `SELECT paid_at IS NOT NULL FROM settlements WHERE id = $1`, id)
	succeeded := one[int](t, h, `
		SELECT count(*) FROM payment_orders
		WHERE settlement_id = $1 AND status IN ('succeeded', 'partially_refunded', 'refunded')`, id)
	if paid || succeeded != 0 {
		t.Fatalf("the settlement counts as paid (paid_at set: %t, orders that succeeded: %d)", paid, succeeded)
	}
}

// eventOutcomes lists what was done with the events stored for an order, oldest
// first, as "type:outcome".
func eventOutcomes(t *testing.T, h *testkit.Harness, orderID uuid.UUID) []string {
	t.Helper()
	rows, err := h.Pool.Query(context.Background(), `
		SELECT event_type || ':' || outcome FROM payment_events WHERE order_id = $1 ORDER BY received_at, id`, orderID)
	if err != nil {
		t.Fatal(err)
	}
	outcomes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return outcomes
}

// notices lists the notification types queued for a user, in order.
func notices(t *testing.T, h *testkit.Harness, user testkit.User) []string {
	t.Helper()
	rows, err := h.Pool.Query(context.Background(), `
		SELECT payload->>'type' FROM jobs
		WHERE kind = 'notification.dispatch' AND payload->>'user_id' = $1 ORDER BY id`, user.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	types, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return types
}

func contains(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

// audited counts audit entries for an action on a target.
func audited(t *testing.T, h *testkit.Harness, action, targetID string) int {
	t.Helper()
	return one[int](t, h, `SELECT count(*) FROM audit_log WHERE action = $1 AND target_id = $2`, action, targetID)
}

// webhookEvent is the body of a provider event, as a test writes one by hand.
type webhookEvent struct {
	ID      string           `json:"id"`
	Type    string           `json:"type"`
	Created string           `json:"created"`
	Data    webhookEventData `json:"data"`
}

type webhookEventData struct {
	PaymentRef    string `json:"payment_ref"`
	MerchantOrder string `json:"merchant_order"`
	Amount        string `json:"amount"`
	Currency      string `json:"currency"`
	Refunded      string `json:"refunded"`
}

// succeededEvent is a payment_succeeded event for an order as the sandbox would
// write it. Tests change one member to make it wrong.
func succeededEvent(t *testing.T, h *testkit.Harness, orderID uuid.UUID) webhookEvent {
	t.Helper()
	ref := one[string](t, h, `SELECT provider_ref FROM payment_orders WHERE id = $1`, orderID)
	return webhookEvent{
		ID: "evt_test_" + uuid.NewString(), Type: "payment_succeeded", Created: time.Now().UTC().Format(time.RFC3339Nano),
		Data: webhookEventData{
			PaymentRef: ref, MerchantOrder: orderID.String(), Amount: "8559750.00", Currency: "PKR", Refunded: "0.00",
		},
	}
}

// deliver posts a webhook body to the endpoint, signed with secret at signedAt,
// through the kit's client so that the exchange is checked against the contract.
func deliver(t *testing.T, h *testkit.Harness, body []byte, secret string, signedAt time.Time) *testkit.Response {
	t.Helper()
	return h.NewClient().POST(t, settlement.WebhookPath+"sandbox",
		testkit.RawBody{ContentType: "application/json", Data: body},
		testkit.WithHeader(payments.HeaderTimestamp, strconv.FormatInt(signedAt.Unix(), 10)),
		testkit.WithHeader(payments.HeaderSignature, payments.SignWebhook(secret, signedAt.Unix(), body)))
}

// deliverEvent signs an event correctly and posts it.
func deliverEvent(t *testing.T, h *testkit.Harness, event webhookEvent) *testkit.Response {
	t.Helper()
	body, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	return deliver(t, h, body, h.Config.SandboxWebhookSecret, time.Now())
}

// evidence inserts a processed private upload of the owner for a settlement, as
// the media domain leaves one after its checks.
func evidence(t *testing.T, h *testkit.Harness, owner testkit.User, settlementID uuid.UUID, purpose string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	exec(t, h, `
		INSERT INTO media_assets (id, owner_user_id, settlement_id, purpose, visibility, status, scan_status,
		                          original_filename, detected_content_type, byte_size, metadata_stripped)
		VALUES ($1, $2, $3, $4, 'private', 'ready', 'skipped_local', 'evidence.pdf', 'application/pdf', 20480, true)`,
		id, owner.ID, settlementID, purpose)
	return id
}

// resolve closes a case through the staff operation, which runs this domain's
// resolver in the transaction that closes the case.
func resolve(t *testing.T, staff *testkit.Client, caseID uuid.UUID, decision map[string]any) *testkit.Response {
	t.Helper()
	return staff.POST(t, "/v1/admin/cases/"+caseID.String()+"/resolve", decision)
}

// module is the domain on the harness's database, for running its periodic tasks.
func module(h *testkit.Harness) *settlement.Module { return settlement.New(h.Deps) }

// confirm confirms a handover step as the client.
func confirm(t *testing.T, client *testkit.Client, id uuid.UUID, code string, body map[string]any) *testkit.Response {
	t.Helper()
	if body == nil {
		body = map[string]any{}
	}
	return client.POST(t, settlementPath(id, "/steps/", code, "/confirm"), body)
}

// pickupTerms is an arrangement a party can propose, days from now.
func pickupTerms(days int, location string) map[string]any {
	return map[string]any{
		"pickup_at": time.Now().Add(time.Duration(days) * 24 * time.Hour).UTC().Truncate(time.Second).Format(time.RFC3339),
		"location":  location,
	}
}

// agreePickup has the seller propose a pickup and the buyer accept it.
func agreePickup(t *testing.T, h *testkit.Harness, s sale) {
	t.Helper()
	terms := pickupTerms(2, "House 27, Street 4, Phase 5, DHA, Lahore")
	h.SignIn(t, s.Seller).PUT(t, settlementPath(s.ID, "/pickup"), terms).RequireStatus(t, http.StatusOK)
	h.SignIn(t, s.Buyer).PUT(t, settlementPath(s.ID, "/pickup"), terms).RequireStatus(t, http.StatusOK)
}

// completeHandover takes a paid sale through every step the parties confirm.
func completeHandover(t *testing.T, h *testkit.Harness, s sale) {
	t.Helper()
	agreePickup(t, h, s)
	buyer, seller := h.SignIn(t, s.Buyer), h.SignIn(t, s.Seller)
	papers := evidence(t, h, s.Buyer, s.ID, "transfer_evidence")
	for _, step := range []struct {
		by   *testkit.Client
		code string
		body map[string]any
	}{
		{seller, "documents_ready", nil},
		{seller, "vehicle_collected", nil},
		{buyer, "vehicle_collected", nil},
		{buyer, "transfer_submitted", nil},
		{buyer, "transfer_completed", map[string]any{"evidence_asset_id": papers}},
		{buyer, "completion_confirmed", nil},
		{seller, "completion_confirmed", nil},
	} {
		confirm(t, step.by, s.ID, step.code, step.body).RequireStatus(t, http.StatusOK)
	}
	if status := settlementStatus(t, h, s.ID); status != "completed" {
		t.Fatalf("after both parties confirmed the handover the settlement is %q, want completed", status)
	}
}

// dispute raises a dispute as the client and returns the case.
func dispute(t *testing.T, h *testkit.Harness, client *testkit.Client, id uuid.UUID) uuid.UUID {
	t.Helper()
	client.POST(t, settlementPath(id, "/disputes"), map[string]any{
		"reason_code": "not_as_described", "details": "The odometer reads 52,180 km; the lot page says 38,400 km.",
	}).RequireStatus(t, http.StatusCreated)
	return caseOf(t, h, id, casework.TypeDispute)
}

// stale moves the last proof of identity of every session of a user into the past.
func stale(t *testing.T, h *testkit.Harness, user testkit.User) {
	t.Helper()
	exec(t, h, `UPDATE sessions SET reauthenticated_at = now() - interval '11 minutes' WHERE user_id = $1`, user.ID)
}

// adminDetail reads the settlement as a member of staff.
func adminDetail(t *testing.T, staff *testkit.Client, id uuid.UUID) map[string]any {
	t.Helper()
	return object(t, staff.GET(t, adminPath(id)).RequireStatus(t, http.StatusOK))
}

// sandboxRefunded is what the provider's own ledger says was returned.
func sandboxRefunded(t *testing.T, h *testkit.Harness, orderID uuid.UUID) int64 {
	t.Helper()
	return one[int64](t, h, `SELECT refunded_minor FROM sandbox_psp.payments WHERE merchant_order = $1`, orderID.String())
}

// openFindings counts the open discrepancies about an order.
func openFindings(t *testing.T, h *testkit.Harness, orderID uuid.UUID) int {
	t.Helper()
	return one[int](t, h, `SELECT count(*) FROM payment_discrepancies WHERE order_id = $1 AND cleared_at IS NULL`, orderID)
}

// caseOf returns the newest case of a type about a settlement.
func caseOf(t *testing.T, h *testkit.Harness, settlementID uuid.UUID, caseType casework.Type) uuid.UUID {
	t.Helper()
	return one[uuid.UUID](t, h, `
		SELECT id FROM cases WHERE settlement_id = $1 AND type = $2 ORDER BY created_at DESC, case_number DESC LIMIT 1`,
		settlementID, string(caseType))
}

func caseCount(t *testing.T, h *testkit.Harness, settlementID uuid.UUID, caseType casework.Type) int {
	t.Helper()
	return one[int](t, h, `SELECT count(*) FROM cases WHERE settlement_id = $1 AND type = $2`, settlementID, string(caseType))
}

// makeOverdue moves the payment deadline of a settlement into the past.
func makeOverdue(t *testing.T, h *testkit.Harness, id uuid.UUID) {
	t.Helper()
	exec(t, h, `UPDATE settlements SET payment_due_at = now() - interval '1 hour' WHERE id = $1`, id)
}

func describe(v any) string { return fmt.Sprintf("%v", v) }

// abandonable sends a state-changing request in a new session of a member of staff
// and returns a function that breaks the connection before the answer arrives, as a
// closed browser tab or a proxy that has waited long enough does.
func abandonable(t *testing.T, h *testkit.Harness, staff testkit.User, path, body string) (abandon func()) {
	t.Helper()
	token, session, err := h.Deps.Auth.Sessions.Create(t.Context(), h.Pool, authn.CreateParams{
		UserID: staff.ID, Method: authn.MethodPassword, MFAMethod: authn.MFATOTP,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, h.Server.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set(authn.HeaderCSRFToken, session.CSRFToken)
	request.AddCookie(&http.Cookie{Name: h.Config.SessionCookieName, Value: token})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		if response, err := http.DefaultClient.Do(request); err == nil {
			_ = response.Body.Close()
		}
	}()
	t.Cleanup(cancel)
	return func() { cancel(); <-finished }
}
