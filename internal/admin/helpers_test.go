package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/secrets"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// A reason long enough for the contract, as a member of staff would write one.
const reason = "Checked against the record and agreed with the duty manager."

const testTimeout = 30 * time.Second

func testContext(t testing.TB) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	t.Cleanup(cancel)
	return ctx
}

// exec runs a statement on the test's database and fails the test when the
// database refuses it.
func exec(t testing.TB, h *testkit.Harness, sql string, args ...any) {
	t.Helper()
	if _, err := h.Pool.Exec(testContext(t), sql, args...); err != nil {
		t.Fatalf("%s: %v", strings.Join(strings.Fields(sql), " "), err)
	}
}

// scalar reads one value.
func scalar[T any](t testing.TB, h *testkit.Harness, sql string, args ...any) T {
	t.Helper()
	var value T
	if err := h.Pool.QueryRow(testContext(t), sql, args...).Scan(&value); err != nil {
		t.Fatalf("%s: %v", strings.Join(strings.Fields(sql), " "), err)
	}
	return value
}

// withoutSecondFactor signs a member of staff in and then takes the second factor
// off the session, which is what a staff account has between its password and its
// code.
func withoutSecondFactor(t testing.TB, h *testkit.Harness, user testkit.User) *testkit.Client {
	t.Helper()
	client := h.SignIn(t, user)
	exec(t, h, `UPDATE sessions SET mfa_method = NULL, mfa_verified_at = NULL WHERE user_id = $1`, user.ID)
	return client
}

// staleVerification makes every session of the user look as if its last fresh
// verification was an hour ago.
func staleVerification(t testing.TB, h *testkit.Harness, user testkit.User) {
	t.Helper()
	exec(t, h, `UPDATE sessions SET reauthenticated_at = now() - interval '1 hour' WHERE user_id = $1`, user.ID)
}

// visitorOptions returns what a browser without a session sends with a
// state-changing request: the anonymous CSRF token, when the session endpoint
// hands one out. Without it the request would be refused for the missing token
// before the route could say what it thinks of a visitor.
func visitorOptions(t testing.TB, client *testkit.Client) []testkit.RequestOption {
	t.Helper()
	session := client.GET(t, "/v1/session", testkit.NoContract())
	document, _ := session.JSON.(map[string]any)
	token, _ := document["csrf_token"].(string)
	if session.Status != http.StatusOK || token == "" {
		return nil
	}
	return []testkit.RequestOption{testkit.WithHeader("X-CSRF-Token", token)}
}

// object returns the JSON object of a response, failing the test for anything else.
func object(t testing.TB, response *testkit.Response) map[string]any {
	t.Helper()
	document, ok := response.JSON.(map[string]any)
	if !ok {
		t.Fatalf("the %d response is not a JSON object: %s", response.Status, response.Body)
	}
	return document
}

// items returns the "items" of a list response as objects.
func items(t testing.TB, response *testkit.Response) []map[string]any {
	t.Helper()
	list, ok := object(t, response)["items"].([]any)
	if !ok {
		t.Fatalf("the response has no items: %s", response.Body)
	}
	out := make([]map[string]any, len(list))
	for i, item := range list {
		out[i], _ = item.(map[string]any)
	}
	return out
}

// number reads a JSON number of a decoded response.
func number(t testing.TB, value any) int64 {
	t.Helper()
	n, ok := value.(json.Number)
	if !ok {
		t.Fatalf("%v (%T) is not a number", value, value)
	}
	i, err := n.Int64()
	if err != nil {
		t.Fatalf("%v is not a whole number", value)
	}
	return i
}

// requireProblem fails the test unless the response is the problem with this status
// and code.
func requireProblem(t testing.TB, response *testkit.Response, status int, code string) {
	t.Helper()
	if response.Status != status || response.Code() != code {
		t.Fatalf("got %d %q, want %d %q\nbody: %s", response.Status, response.Code(), status, code, response.Body)
	}
}

// auditRow is one entry of the audit log, as a test reads it.
type auditRow struct {
	ID        int64
	Actor     *uuid.UUID
	ActorKind string
	Action    string
	TargetID  string
	Reason    string
	Metadata  map[string]any
}

// auditEntries returns the entries with the action, oldest first. A target id
// narrows them to one record; "" takes every target.
func auditEntries(t testing.TB, h *testkit.Harness, action, targetID string) []auditRow {
	t.Helper()
	rows, err := h.Pool.Query(testContext(t), `
		SELECT id, actor_user_id, actor_kind, action, target_id, COALESCE(reason, ''), metadata
		FROM audit_log
		WHERE action = $1 AND ($2 = '' OR target_id = $2)
		ORDER BY id`, action, targetID)
	if err != nil {
		t.Fatalf("reading the audit log: %v", err)
	}
	entries, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (auditRow, error) {
		var (
			entry auditRow
			raw   []byte
		)
		if err := row.Scan(&entry.ID, &entry.Actor, &entry.ActorKind, &entry.Action, &entry.TargetID, &entry.Reason, &raw); err != nil {
			return auditRow{}, err
		}
		return entry, json.Unmarshal(raw, &entry.Metadata)
	})
	if err != nil {
		t.Fatalf("reading the audit log: %v", err)
	}
	return entries
}

// requireAudit fails the test unless exactly one entry with the action exists for
// the target, written by the actor with the reason, and returns it.
func requireAudit(t testing.TB, h *testkit.Harness, action, targetID string, actor testkit.User, wantReason string) auditRow {
	t.Helper()
	entries := auditEntries(t, h, action, targetID)
	if len(entries) != 1 {
		t.Fatalf("%d audit entries %s for %s, want exactly one: %+v", len(entries), action, targetID, entries)
	}
	entry := entries[0]
	if entry.Actor == nil || *entry.Actor != actor.ID || entry.ActorKind != "staff" {
		t.Errorf("audit entry %s was written for %v (%s), want the member of staff %s", action, entry.Actor, entry.ActorKind, actor.ID)
	}
	if entry.Reason != wantReason {
		t.Errorf("audit entry %s has the reason %q, want %q", action, entry.Reason, wantReason)
	}
	return entry
}

// openCase opens a case through casework, the way the owning domain does.
func openCase(t testing.TB, h *testkit.Harness, in casework.OpenInput) casework.Case {
	t.Helper()
	if in.Title == "" {
		in.Title = "A " + strings.ReplaceAll(string(in.Type), "_", " ") + " case opened by a test"
	}
	c, _, err := h.Deps.Cases.Open(testContext(t), h.Pool, in)
	if err != nil {
		t.Fatalf("opening a %s case: %v", in.Type, err)
	}
	return c
}

// reportCase opens a report case with the report behind it, sent by a visitor who
// left an address.
func reportCase(t testing.TB, h *testkit.Harness, auction testkit.Auction, reporterEmail string) casework.Case {
	t.Helper()
	c := openCase(t, h, casework.OpenInput{
		Type:         casework.TypeReport,
		Title:        "Report on a lot: misleading photos",
		Summary:      "The gallery shows alloy wheels, but the description says steel wheels.",
		AuctionID:    &auction.ID,
		ListingID:    &auction.ListingID,
		OpenedByKind: casework.ActorUser,
	})
	exec(t, h, `
		INSERT INTO listing_reports (auction_id, reporter_email, reason_code, details, case_id)
		VALUES ($1, nullif($2, ''), 'misleading_photos',
		        'The gallery shows alloy wheels, but the description says steel wheels.', $3)`,
		auction.ID, reporterEmail, c.ID)
	return c
}

// liveAuction publishes a lot that is open for bidding now.
func liveAuction(t testing.TB, h *testkit.Harness) testkit.Auction {
	t.Helper()
	return h.PublishedAuction(t, h.Listing(t, h.VerifiedSeller(t), testkit.ListingOptions{}), testkit.AuctionOptions{})
}

// payout is a payout destination a test recorded, with the account number that was
// stored encrypted and must never come back.
type payout struct {
	ID   uuid.UUID
	IBAN string
}

// pendingPayout records a payout destination that waits for its two-person
// approval, the way the seller's own request does.
func pendingPayout(t testing.TB, h *testkit.Harness, seller testkit.User) payout {
	t.Helper()
	destination := payout{ID: uuid.New(), IBAN: "PK36ALDR" + strings.ToUpper(strings.ReplaceAll(uuid.NewString(), "-", "")[:16])}
	exec(t, h, `
		INSERT INTO payout_destinations (id, seller_user_id, bank_name, account_title, iban_encrypted, iban_hmac, iban_last4)
		VALUES ($1, $2, 'Test Bank Limited', $3, $4, $5, $6)`,
		destination.ID, seller.ID, seller.DisplayName,
		h.Keyring.Encrypt([]byte(destination.IBAN), testkit.FieldAAD("payout_destinations", "iban", destination.ID)),
		h.Keyring.BlindIndex(secrets.PurposeIBAN, destination.IBAN), secrets.Last4(destination.IBAN))
	return destination
}

// pendingPayoutDestination is pendingPayout for a test that needs only the id.
func pendingPayoutDestination(t testing.TB, h *testkit.Harness, seller testkit.User) uuid.UUID {
	t.Helper()
	return pendingPayout(t, h, seller).ID
}

// executors are the stand-ins for the two-person actions' executors, which the
// bidding and vehicles domains own. They are installed only where the owning
// domain has not registered the real one: the platform accepts one executor per
// action.
type executors struct {
	// cancelInstalled and payoutInstalled say whether the stand-in is in place.
	cancelInstalled bool
	payoutInstalled bool
	// cancelCalls counts the runs of the cancellation stand-in.
	cancelCalls atomic.Int32
	// refuseCancel makes the cancellation stand-in decline, as the real one does
	// for an auction that has closed in the meantime.
	refuseCancel atomic.Bool
}

// installExecutors registers the stand-ins on the harness's approvals service.
func installExecutors(t testing.TB, h *testkit.Harness) *executors {
	t.Helper()
	doubles := &executors{}
	doubles.cancelInstalled = register(func() {
		h.Deps.Approvals.Register(dualcontrol.ActionCancelLiveAuction,
			func(ctx context.Context, tx pgx.Tx, approval dualcontrol.Approval) error {
				doubles.cancelCalls.Add(1)
				if doubles.refuseCancel.Load() {
					return apperr.Conflict("auction_not_live", "The auction has already closed.")
				}
				return nil
			})
	})
	doubles.payoutInstalled = register(func() {
		h.Deps.Approvals.Register(dualcontrol.ActionChangePayoutDestination,
			func(ctx context.Context, tx pgx.Tx, approval dualcontrol.Approval) error {
				if _, err := tx.Exec(ctx, `
					UPDATE payout_destinations SET status = 'superseded'
					WHERE status = 'active'
					  AND seller_user_id = (SELECT seller_user_id FROM payout_destinations WHERE id = $1)`,
					approval.TargetID); err != nil {
					return err
				}
				_, err := tx.Exec(ctx, `
					UPDATE payout_destinations SET status = 'active', approval_id = $2, activated_at = now()
					WHERE id = $1`, approval.TargetID, approval.ID)
				return err
			})
	})
	return doubles
}

// register runs a registration and reports whether the platform accepted it. It
// refuses, by panicking, when the owning domain's own registration came first.
func register(registration func()) (accepted bool) {
	defer func() {
		if recover() != nil {
			accepted = false
		}
	}()
	registration()
	return true
}

// requestApproval files a two-person request the way the owning domain's endpoint
// does, through dualcontrol.
func requestApproval(t testing.TB, h *testkit.Harness, action dualcontrol.Action, target uuid.UUID, requester testkit.User) dualcontrol.Approval {
	t.Helper()
	ctx := testContext(t)
	var approval dualcontrol.Approval
	err := pg.InTx(ctx, h.Pool, func(tx pgx.Tx) (err error) {
		approval, err = h.Deps.Approvals.Request(ctx, tx, dualcontrol.RequestInput{
			Action:      action,
			TargetID:    target,
			Reason:      "The seller reports collision damage, so the lot can no longer be sold as described.",
			RequestedBy: requester.ID,
		})
		return err
	})
	if err != nil {
		t.Fatalf("requesting %s: %v", action, err)
	}
	return approval
}

// cancellationRequest files a request to cancel a live lot, made by a new auction
// manager, and returns both.
func cancellationRequest(t testing.TB, h *testkit.Harness) (dualcontrol.Approval, testkit.User) {
	t.Helper()
	requester := h.Staff(t, authz.RoleAuctionManager)
	return requestApproval(t, h, dualcontrol.ActionCancelLiveAuction, liveAuction(t, h).ID, requester), requester
}

// resolverMissing reports whether nothing is registered to resolve cases of the
// type. It tries a resolution on a scratch case inside a transaction that is rolled
// back, so it leaves nothing behind whichever way it goes.
func resolverMissing(t testing.TB, h *testkit.Harness, caseType casework.Type) bool {
	t.Helper()
	ctx := testContext(t)
	by := h.Staff(t, authz.RoleAdmin)
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		t.Fatalf("resolverMissing: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	scratch, _, err := h.Deps.Cases.Open(ctx, tx, casework.OpenInput{Type: caseType, Title: "Probe: is a resolver registered?"})
	if err != nil {
		t.Fatalf("resolverMissing: %v", err)
	}
	_, err = h.Deps.Cases.Resolve(ctx, tx, scratch.ID, casework.ResolveInput{By: by.ID, Reason: "Probing for a resolver."})
	return errors.Is(err, casework.ErrNoResolver)
}

// sale is a lot that sold, with the settlement opened for it.
type sale struct {
	SettlementID uuid.UUID
	Auction      testkit.Auction
	Listing      testkit.Listing
	Buyer        testkit.User
	Seller       testkit.User
}

// soldLot takes a lot through bidding and closing and opens its settlement, the
// rows the settlement domain writes when a lot sells. Fees are zero: nothing here
// depends on them.
func soldLot(t testing.TB, h *testkit.Harness) sale {
	t.Helper()
	seller := h.VerifiedSeller(t)
	listing := h.Listing(t, seller, testkit.ListingOptions{})
	auction := h.PublishedAuction(t, listing, testkit.AuctionOptions{StartsIn: -2 * time.Hour, EndsIn: -time.Hour})
	buyer := h.ApprovedBidder(t)
	h.AcceptTerms(t, buyer, auction)
	bid := h.PlaceBidSQLAt(t, auction, buyer, auction.OpeningMinor, auction.StartsAt.Add(10*time.Minute))
	h.CloseAuctionSQL(t, auction)

	settlement := uuid.New()
	exec(t, h, `
		INSERT INTO settlements (id, auction_id, listing_id, buyer_user_id, seller_user_id, winning_bid_id,
		                         fee_schedule_id, currency, hammer_minor, buyer_fee_minor, buyer_total_minor,
		                         seller_commission_minor, seller_net_minor, payment_due_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 0, $9, 0, $9, now() + interval '3 days')`,
		settlement, auction.ID, listing.ID, buyer.ID, seller.ID, bid.ID, auction.FeeScheduleID, auction.Currency, bid.AmountMinor)
	return sale{SettlementID: settlement, Auction: h.LoadAuction(t, auction.ID), Listing: listing, Buyer: buyer, Seller: seller}
}

// executorMissing reports whether nothing is registered to carry the action out. It
// files a request inside a transaction that is rolled back.
func executorMissing(t testing.TB, h *testkit.Harness, action dualcontrol.Action) bool {
	t.Helper()
	ctx := testContext(t)
	requester := h.Staff(t, authz.RoleAdmin)
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		t.Fatalf("executorMissing: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = h.Deps.Approvals.Request(ctx, tx, dualcontrol.RequestInput{
		Action: action, TargetID: uuid.New(), Reason: "Probing for an executor.", RequestedBy: requester.ID,
	})
	return errors.Is(err, dualcontrol.ErrNoExecutor)
}
