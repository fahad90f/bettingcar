package app_test

import (
	"context"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
	"github.com/fahad90f/bettingcar/internal/settlement"
)

// operation is one entry of the API contract.
type operation struct {
	id, method, path string
	needsSession     bool
	// example is the request body the contract shows, which the server accepts.
	example any
}

func contractOperations(t *testing.T) []operation {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile(filepath.Join("..", "..", "api", "openapi.yaml"))
	if err != nil {
		t.Fatalf("loading the contract: %v", err)
	}
	var all []operation
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			next := operation{id: op.OperationID, method: method, path: path, needsSession: op.Security != nil && len(*op.Security) > 0}
			if op.RequestBody != nil {
				if media := op.RequestBody.Value.Content.Get("application/json"); media != nil {
					next.example = media.Example
					for _, name := range slices.Sorted(maps(media.Examples)) {
						if next.example == nil {
							next.example = media.Examples[name].Value.Value
						}
					}
				}
			}
			all = append(all, next)
		}
	}
	slices.SortFunc(all, func(a, b operation) int { return strings.Compare(a.id, b.id) })
	if len(all) < 100 {
		t.Fatalf("only %d operations in the contract", len(all))
	}
	return all
}

func maps[V any](m map[string]V) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		for name := range m {
			if !yield(name) {
				return
			}
		}
	}
}

var pathParameter = regexp.MustCompile(`\{[a-z_]+\}`)

// Every operation the contract closes to visitors refuses them, and every staff
// operation refuses members and staff who have not passed a second factor, before
// anything about the request is looked at.
func TestEveryOperationIsClosedToWhomTheContractSays(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	visitor, member := h.NewClient(), h.SignIn(t, h.VerifiedUser(t))
	admin := h.Staff(t, authz.RoleAdmin)
	unverified := h.SignIn(t, admin)
	if _, err := h.Pool.Exec(context.Background(),
		`UPDATE sessions SET mfa_method = NULL, mfa_verified_at = NULL WHERE user_id = $1`, admin.ID); err != nil {
		t.Fatal(err)
	}

	checked := 0
	for _, op := range contractOperations(t) {
		path := pathParameter.ReplaceAllString(op.path, uuid.NewString())
		call := func(client *testkit.Client) *testkit.Response {
			return client.Do(t, op.method, path, op.example, testkit.NoContract())
		}
		if !op.needsSession {
			if strings.HasPrefix(op.path, "/v1/admin/") || strings.HasPrefix(op.path, "/v1/me/") || strings.HasPrefix(op.path, "/v1/seller/") {
				t.Errorf("%s: %s %s is open to visitors in the contract", op.id, op.method, op.path)
			}
			continue
		}
		checked++
		if got := call(visitor); got.Status != http.StatusUnauthorized {
			t.Errorf("%s as a visitor: %d %s, want 401", op.id, got.Status, got.Code())
		}
		if !strings.HasPrefix(op.path, "/v1/admin/") {
			continue
		}
		if got := call(member); got.Status != http.StatusForbidden || got.Code() != "forbidden" {
			t.Errorf("%s as a member: %d %s, want 403 forbidden", op.id, got.Status, got.Code())
		}
		if got := call(unverified); got.Status != http.StatusForbidden || got.Code() != "mfa_required" {
			t.Errorf("%s as an administrator without a second factor: %d %s, want 403 mfa_required", op.id, got.Status, got.Code())
		}
	}
	if checked < 80 {
		t.Errorf("only %d operations need a session", checked)
	}
}

// Somebody else's record is not there: a stranger who knows its id gets the answer
// of an id nobody has. Every operation on a private record is listed; one that is
// added to the contract without an entry here fails the test.
func TestStrangersDoNotReachPrivateRecords(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	ctx := context.Background()
	insert := func(sql string, args ...any) string {
		t.Helper()
		var id uuid.UUID
		if err := h.Pool.QueryRow(ctx, sql+" RETURNING id", args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id.String()
	}

	// A sale, and a draft of the same seller.
	seller, buyer, runnerUp := h.VerifiedSeller(t, testkit.WithPayoutDestination()), h.ApprovedBidder(t), h.ApprovedBidder(t)
	sold := h.PublishedAuction(t, h.Listing(t, seller, testkit.ListingOptions{}),
		testkit.AuctionOptions{StartsIn: -3 * time.Hour, EndsIn: -time.Minute})
	for i, bidder := range []testkit.User{runnerUp, buyer} {
		h.AcceptTerms(t, bidder, sold)
		h.PlaceBidSQLAt(t, sold, bidder, sold.OpeningMinor+int64(i)*sold.IncrementMinor, sold.StartsAt.Add(time.Duration(i+1)*time.Hour))
	}
	outcome := h.CloseAuctionSQL(t, sold)
	if err := pgx.BeginFunc(ctx, h.Pool, func(tx pgx.Tx) error {
		return settlement.New(h.Deps).OpenForSoldAuction(ctx, tx, sold.ID, outcome.ClosedAt)
	}); err != nil {
		t.Fatal(err)
	}
	var sale, invoice string
	if err := h.Pool.QueryRow(ctx, `
		SELECT s.id, i.id FROM settlements s JOIN invoices i ON i.settlement_id = s.id AND i.kind = 'buyer_invoice'
		WHERE s.auction_id = $1`, sold.ID).Scan(&sale, &invoice); err != nil {
		t.Fatal(err)
	}
	draft := h.Listing(t, seller, testkit.ListingOptions{Status: testkit.ListingDraft}).ID.String()
	live := h.PublishedAuction(t, h.Listing(t, seller, testkit.ListingOptions{}), testkit.AuctionOptions{})
	file := insert(`INSERT INTO media_assets (owner_user_id, listing_id, purpose, visibility, status, scan_status, metadata_stripped, original_key, detected_content_type, byte_size)
		VALUES ($1, $2, 'ownership_document', 'private', 'ready', 'clean', true, 'originals/x', 'application/pdf', 10)`, seller.ID, draft)
	upload := insert(`INSERT INTO media_assets (owner_user_id, listing_id, purpose, visibility) VALUES ($1, $2, 'ownership_document', 'private')`, seller.ID, draft)
	question := insert(`INSERT INTO lot_questions (auction_id, asker_user_id, body, status) VALUES ($1, $2, 'Has it been in an accident?', 'published')`, live.ID, buyer.ID)
	viewing := insert(`INSERT INTO viewing_requests (auction_id, user_id, preferred_window) VALUES ($1, $2, 'Saturday morning')`, live.ID, buyer.ID)
	search := insert(`INSERT INTO saved_searches (user_id, name, params) VALUES ($1, 'Civics', '{"make": "Honda"}')`, buyer.ID)
	notification := insert(`INSERT INTO notifications (user_id, type, title, body, dedupe_key) VALUES ($1, 'outbid', 'Outbid', 'Outbid', 'x')`, buyer.ID)
	passkey := insert(`INSERT INTO webauthn_credentials (user_id, credential_id, public_key) VALUES ($1, '\x01', '\x02')`, buyer.ID)
	h.SignIn(t, buyer)
	session := insert(`UPDATE sessions SET last_seen_at = last_seen_at WHERE user_id = $1`, buyer.ID)
	const command = "0123456789abcdef0123456789abcdef"

	records := map[string]string{
		"/v1/me/invoices/{id}":                         invoice,
		"/v1/me/bid-commands/{idempotency_key}":        command,
		"/v1/me/notifications/{id}/read":               notification,
		"/v1/me/passkeys/{id}":                         passkey,
		"/v1/me/saved-searches/{id}":                   search,
		"/v1/me/sessions/{id}":                         session,
		"/v1/me/settlements/{id}":                      sale,
		"/v1/me/settlements/{id}/checkout":             sale,
		"/v1/me/settlements/{id}/disputes":             sale,
		"/v1/me/settlements/{id}/messages":             sale,
		"/v1/me/settlements/{id}/payment":              sale,
		"/v1/me/settlements/{id}/pickup":               sale,
		"/v1/me/settlements/{id}/steps/{code}/confirm": sale,
		"/v1/media/{asset_id}":                         file,
		"/v1/media/{asset_id}/access":                  file,
		"/v1/uploads/{asset_id}/content":               upload,
		"/v1/seller/listings/{id}":                     draft,
		"/v1/seller/listings/{id}/disclosures":         draft,
		"/v1/seller/listings/{id}/findings":            draft,
		"/v1/seller/listings/{id}/media":               draft,
		"/v1/seller/listings/{id}/preview":             draft,
		"/v1/seller/listings/{id}/proceeds-estimate":   draft,
		"/v1/seller/listings/{id}/questions":           live.ListingID.String(),
		"/v1/seller/listings/{id}/relist":              sold.ListingID.String(),
		"/v1/seller/listings/{id}/resubmit":            draft,
		"/v1/seller/listings/{id}/service-records":     draft,
		"/v1/seller/listings/{id}/submit":              draft,
		"/v1/seller/listings/{id}/viewing-requests":    live.ListingID.String(),
		"/v1/seller/listings/{id}/withdraw":            draft,
		"/v1/seller/questions/{id}/answer":             question,
		"/v1/seller/viewing-requests/{id}/respond":     viewing,
	}
	// Bodies the server accepts, for the operations whose contract shows none.
	bodies := map[string]any{
		"answerQuestion":               map[string]any{"body": "No, never."},
		"confirmSettlementStep":        map[string]any{},
		"openSettlementDispute":        map[string]any{"reason_code": "other", "details": "Nothing to do with me."},
		"replaceListingDisclosures":    map[string]any{"version": 1, "disclosures": []any{}},
		"replaceListingFindings":       map[string]any{"version": 1, "findings": []any{}},
		"replaceListingServiceRecords": map[string]any{"version": 1, "service_records": []any{}},
		"respondToViewingRequest":      map[string]any{"status": "declined"},
		"sendSettlementMessage":        map[string]any{"case_number": 1, "body": "Hello."},
		"setSettlementPickup":          map[string]any{"location": "My own yard", "pickup_at": time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)},
	}
	// Addressed by a public lot, and about the caller alone.
	about := []string{"/v1/auctions/", "/v1/me/watchlist/"}

	// The strangers: another seller, the bidder who lost, and staff whose roles do
	// not make them a party.
	other := h.VerifiedSeller(t)
	strangers := map[string]*testkit.Client{
		"another seller":     h.SignIn(t, other),
		"the runner-up":      h.SignIn(t, runnerUp),
		"an auction manager": h.SignIn(t, h.Staff(t, authz.RoleAuctionManager)),
		"a reviewer":         h.SignIn(t, h.Staff(t, authz.RoleReviewer)),
	}
	owners := []*testkit.Client{h.SignIn(t, seller), h.SignIn(t, buyer)}

	for _, op := range contractOperations(t) {
		if !op.needsSession || !strings.Contains(op.path, "{") || strings.HasPrefix(op.path, "/v1/admin/") ||
			slices.ContainsFunc(about, func(prefix string) bool { return strings.HasPrefix(op.path, prefix) }) {
			continue
		}
		id, listed := records[op.path]
		if !listed {
			t.Errorf("%s (%s %s) has no private record in this test: add one", op.id, op.method, op.path)
			continue
		}
		path := pathParameter.ReplaceAllString(strings.ReplaceAll(op.path, "{code}", "vehicle_collected"), id)
		body := op.example
		if body == nil {
			body = bodies[op.id]
		}
		for who, client := range strangers {
			got := client.Do(t, op.method, path, body, testkit.NoContract())
			unknown := client.Do(t, op.method, strings.ReplaceAll(path, id, uuid.NewString()), body, testkit.NoContract())
			if got.Status != http.StatusNotFound && got.Status != http.StatusForbidden {
				t.Errorf("%s as %s: %d %s %s", op.id, who, got.Status, got.Code(), got.Body)
			}
			if got.Status != unknown.Status || got.Code() != unknown.Code() {
				t.Errorf("%s as %s: %d %s for a record, %d %s for no record: its existence shows",
					op.id, who, got.Status, got.Code(), unknown.Status, unknown.Code())
			}
		}
		if op.method == http.MethodGet && id != command {
			reached := slices.ContainsFunc(owners, func(c *testkit.Client) bool {
				return c.GET(t, path, testkit.NoContract()).Status != http.StatusNotFound
			})
			if !reached {
				t.Errorf("%s: not even its owner reaches %s, so the test proves nothing", op.id, path)
			}
		}
	}
}
