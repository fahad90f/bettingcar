package bidding_test

import (
	"context"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/bidding"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/migrate"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// contractOperation is one operation of api/openapi.yaml.
type contractOperation struct {
	pattern, id string
	tags        []string
	op          *openapi3.Operation
}

func contractOperations(t testing.TB) []contractOperation {
	t.Helper()
	raw, err := os.ReadFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	document, err := openapi3.NewLoader().LoadFromData(raw)
	if err != nil {
		t.Fatal(err)
	}
	var operations []contractOperation
	for path, item := range document.Paths.Map() {
		for method, op := range item.Operations() {
			operations = append(operations, contractOperation{pattern: method + " " + path, id: op.OperationID, tags: op.Tags, op: op})
		}
	}
	return operations
}

// The routes of the domain are exactly the operations the contract tags
// "bidding", and the list is closed: whoever adds a way to change an auction has
// to come past this test and say what it does.
func TestNoOperationTouchesTheLedger(t *testing.T) {
	t.Parallel()
	routed := bidding.New(testkit.NewApp(t).Deps).RoutePatterns()
	slices.Sort(routed)
	operations := contractOperations(t)
	var documented []string
	for _, operation := range operations {
		if slices.Contains(operation.tags, "bidding") {
			documented = append(documented, operation.pattern)
		}
	}
	slices.Sort(documented)
	if !slices.Equal(routed, documented) {
		t.Errorf("the router has\n%s\nand the contract\n%s", strings.Join(routed, "\n"), strings.Join(documented, "\n"))
	}

	// Everything in the whole contract that can change something about an auction
	// or its bids. Placing a bid is the one way into the ledger; the rest edit a
	// draft, publish, cancel, or set the rank on the home page.
	changes := map[string]string{
		"POST /v1/auctions/{auction_id}/bid-quotes":       "createBidQuote",
		"POST /v1/auctions/{auction_id}/bids":             "placeBid",
		"POST /v1/admin/auctions":                         "createAdminAuction",
		"PATCH /v1/admin/auctions/{auction_id}":           "updateAdminAuction",
		"POST /v1/admin/auctions/{auction_id}/publish":    "publishAdminAuction",
		"POST /v1/admin/auctions/{auction_id}/cancel":     "cancelAdminAuction",
		"PUT /v1/admin/auctions/{auction_id}/featured":    "setAdminAuctionFeatured",
		"POST /v1/auctions/{auction_id}/questions":        "",
		"POST /v1/auctions/{auction_id}/viewing-requests": "",
		"POST /v1/auctions/{auction_id}/reports":          "",
		"PUT /v1/me/watchlist/{auction_id}":               "watchAuction",
		"DELETE /v1/me/watchlist/{auction_id}":            "unwatchAuction",
		// The outcome of a sandbox payment, not of an auction.
		"POST /v1/dev/sandbox-payments/{token}/outcome": "decideDevSandboxPayment",
	}
	about := regexp.MustCompile(`auction|/bids|bid-|outcome|winner|/lots`)
	for _, operation := range operations {
		if strings.HasPrefix(operation.pattern, "GET ") || !about.MatchString(operation.pattern) {
			continue
		}
		// Bidder profiles are accounts, not bids.
		if strings.Contains(operation.pattern, "bidder-profile") {
			continue
		}
		if want, known := changes[operation.pattern]; !known || (want != "" && want != operation.id) {
			t.Errorf("%s (%s) can change something about an auction and is not on the list of operations that may", operation.pattern, operation.id)
		}
	}
	for _, operation := range operations {
		if strings.HasPrefix(operation.pattern, "DELETE ") && (strings.Contains(operation.pattern, "/bid") || strings.Contains(operation.pattern, "/auctions")) {
			t.Errorf("%s deletes something of an auction", operation.pattern)
		}
		// No request body anywhere lets a caller say who won, who leads, at
		// what time something was decided, or for whom a bid is placed.
		for _, name := range bodyMembers(operation.op) {
			switch name {
			case "winner", "winner_user_id", "winning_bid_id", "leader", "leader_user_id", "bidder_user_id", "accepted_at", "decided_at",
				"bid_count", "current_bid", "extension_count", "scheduled_ends_at", "seq", "alias":
				t.Errorf("%s accepts %q", operation.pattern, name)
			case "ends_at":
				if operation.id != "createAdminAuction" && operation.id != "updateAdminAuction" {
					t.Errorf("%s accepts %q: only a draft has an end that can be chosen", operation.pattern, name)
				}
			}
		}
	}
}

func bodyMembers(op *openapi3.Operation) []string {
	if op.RequestBody == nil || op.RequestBody.Value == nil {
		return nil
	}
	var names []string
	for _, media := range op.RequestBody.Value.Content {
		if media.Schema != nil && media.Schema.Value != nil {
			for name := range media.Schema.Value.Properties {
				names = append(names, name)
			}
		}
	}
	return names
}

// scene is a set of lots in every state the database has to defend.
type integrityScene struct {
	h *testkit.Harness
	// live has two bids and runs for a day; overdue has two bids, a reserve that
	// is met and a deadline that has passed; closed was sold; draft is a draft.
	live, overdue, closed, draft, scheduled testkit.Auction
	leader, loser                           testkit.User
	manager, compliance                     testkit.User
}

func newIntegrityScene(t *testing.T) *integrityScene {
	t.Helper()
	h := testkit.NewApp(t)
	engine, _ := newEngine(h)
	s := &integrityScene{h: h, leader: h.ApprovedBidder(t), loser: h.ApprovedBidder(t),
		manager: h.Staff(t, authz.RoleAuctionManager), compliance: h.Staff(t, authz.RoleCompliance)}
	// Every record comes from the product's own code, so that commands and
	// events exist to be attacked.
	s.live, _ = liveLot(t, h, testkit.AuctionOptions{})
	for i, user := range []testkit.User{s.loser, s.leader} {
		h.AcceptTerms(t, user, s.live)
		buyer{User: user, client: h.SignIn(t, user)}.mustBid(t, s.live.ID, openingMinor+int64(i)*incrementMinor)
	}
	ended := func() testkit.Auction {
		lot, _ := overdueLot(t, h, openingMinor)
		for i, user := range []testkit.User{s.loser, s.leader} {
			h.AcceptTerms(t, user, lot)
			h.PlaceBidSQLAt(t, lot, user, openingMinor+int64(i)*incrementMinor, lot.EndsAt.Add(-time.Duration(30-i)*time.Minute))
		}
		return lot
	}
	s.overdue, s.closed = ended(), ended()
	if closed, err := engine.CloseAuction(testCtx, s.closed.ID); err != nil || !closed {
		t.Fatalf("closing: closed=%t err=%v", closed, err)
	}
	s.draft = h.DraftAuction(t, h.Listing(t, h.VerifiedSeller(t), testkit.ListingOptions{}), testkit.AuctionOptions{StartsIn: time.Hour, EndsIn: 2 * time.Hour})
	s.scheduled = h.PublishedAuction(t, h.Listing(t, h.VerifiedSeller(t), testkit.ListingOptions{}), testkit.AuctionOptions{StartsIn: time.Hour, EndsIn: 2 * time.Hour})
	return s
}

// The rules hold for whoever holds the application's own database credentials,
// without any of the application's code. Every statement here is run as the user
// the API connects as, and has to fail for the reason given.
func TestTheDatabaseDefendsTheLedger(t *testing.T) {
	t.Parallel()
	s := newIntegrityScene(t)
	h := s.h

	var bidID, loserBid uuid.UUID
	err := h.Pool.QueryRow(testCtx, `
		SELECT (SELECT id FROM bids WHERE auction_id = $1 AND seq = 2), (SELECT id FROM bids WHERE auction_id = $1 AND seq = 1)`,
		s.overdue.ID).Scan(&bidID, &loserBid)
	if err != nil {
		t.Fatal(err)
	}

	type attempt struct {
		name string
		sql  string
		args []any
		// state is the SQLSTATE of the refusal.
		state string
	}
	attempts := []attempt{
		// History is append-only.
		{"rewrite a bid", `UPDATE bids SET amount_minor = amount_minor + 100`, nil, sqlRestrictViolation},
		{"give a bid to somebody else", `UPDATE bids SET bidder_user_id = $1`, []any{s.loser.ID}, sqlRestrictViolation},
		{"delete a bid", `DELETE FROM bids WHERE auction_id = $1`, []any{s.live.ID}, sqlRestrictViolation},
		{"empty the ledger", `TRUNCATE bids CASCADE`, nil, sqlRestrictViolation},
		{"empty the ledger with its auctions", `TRUNCATE auctions CASCADE`, nil, sqlRestrictViolation},
		{"rewrite an event", `UPDATE auction_events SET payload = '{}'`, nil, sqlRestrictViolation},
		{"delete an event", `DELETE FROM auction_events`, nil, sqlRestrictViolation},
		{"empty the event log", `TRUNCATE auction_events`, nil, sqlRestrictViolation},
		{"rewrite an outcome", `UPDATE auction_outcomes SET winner_user_id = $1`, []any{s.loser.ID}, sqlRestrictViolation},
		{"delete an outcome", `DELETE FROM auction_outcomes`, nil, sqlRestrictViolation},
		{"empty the outcomes", `TRUNCATE auction_outcomes CASCADE`, nil, sqlRestrictViolation},
		{"rewrite a stored command", `UPDATE bid_commands SET status = 'rejected', bid_id = NULL, rejection_code = 'auction_closed'`, nil, sqlRestrictViolation},
		{"delete a stored command", `DELETE FROM bid_commands`, nil, sqlRestrictViolation},
		{"empty the command store", `TRUNCATE bid_commands`, nil, sqlRestrictViolation},
		{"rename a bidder", `UPDATE auction_bidders SET alias_no = 9`, nil, sqlRestrictViolation},
		{"empty the aliases", `TRUNCATE auction_bidders`, nil, sqlRestrictViolation},

		// Leader, price, count and deadline follow a bid and nothing else.
		{"change the leader", `UPDATE auctions SET leader_user_id = $2 WHERE id = $1`, []any{s.live.ID, s.loser.ID}, sqlCheckViolation},
		{"change the price", `UPDATE auctions SET current_bid_minor = current_bid_minor - 100 WHERE id = $1`, []any{s.live.ID}, sqlCheckViolation},
		{"hand the lead back to the previous bid", `
			UPDATE auctions SET leader_user_id = $2, current_bid_id = $3, current_bid_minor = $4 WHERE id = $1`,
			[]any{s.overdue.ID, s.loser.ID, loserBid, openingMinor}, sqlCheckViolation},
		{"count a bid nobody placed", `UPDATE auctions SET bid_count = bid_count + 1, version = version + 1 WHERE id = $1`, []any{s.live.ID}, sqlCheckViolation},
		{"count a bid less", `UPDATE auctions SET bid_count = bid_count - 1 WHERE id = $1`, []any{s.live.ID}, sqlCheckViolation},
		{"forget every bid", `
			UPDATE auctions SET bid_count = 0, current_bid_minor = NULL, current_bid_id = NULL, leader_user_id = NULL WHERE id = $1`,
			[]any{s.live.ID}, sqlCheckViolation},
		{"move the deadline later", `UPDATE auctions SET ends_at = ends_at + interval '1 hour' WHERE id = $1`, []any{s.live.ID}, sqlCheckViolation},
		{"move the deadline earlier", `UPDATE auctions SET ends_at = clock_timestamp(), scheduled_ends_at = clock_timestamp() WHERE id = $1`,
			[]any{s.live.ID}, sqlRestrictViolation},
		{"reopen bidding on an overdue lot", `UPDATE auctions SET ends_at = clock_timestamp() + interval '1 hour' WHERE id = $1`, []any{s.overdue.ID}, sqlCheckViolation},
		{"lower the reserve", `UPDATE auctions SET reserve_minor = NULL WHERE id = $1`, []any{s.overdue.ID}, sqlRestrictViolation},
		{"change the increment", `UPDATE auctions SET increment_minor = 100 WHERE id = $1`, []any{s.live.ID}, sqlRestrictViolation},
		{"swap the fee schedule", `UPDATE auctions SET fee_schedule_id = gen_random_uuid() WHERE id = $1`, []any{s.live.ID}, sqlRestrictViolation},
		{"wind the version back", `UPDATE auctions SET version = version - 1 WHERE id = $1`, []any{s.live.ID}, sqlCheckViolation},
		{"delete an auction", `DELETE FROM auctions WHERE id = $1`, []any{s.live.ID}, sqlRestrictViolation},
		{"reopen a closed auction", `UPDATE auctions SET status = 'live', closed_at = NULL WHERE id = $1`, []any{s.closed.ID}, sqlRestrictViolation},

		// Outcomes: one per auction, and the one the ledger gives.
		{"a second outcome", `INSERT INTO auction_outcomes (auction_id, result) VALUES ($1, 'unsold_no_bids')`, []any{s.closed.ID}, sqlCheckViolation},
		{"another winner", `
			INSERT INTO auction_outcomes (auction_id, result, winning_bid_id, winner_user_id, final_amount_minor) VALUES ($1, 'sold', $2, $3, $4)`,
			[]any{s.overdue.ID, loserBid, s.loser.ID, openingMinor + incrementMinor}, sqlCheckViolation},
		{"the right bid with another winner", `
			INSERT INTO auction_outcomes (auction_id, result, winning_bid_id, winner_user_id, final_amount_minor) VALUES ($1, 'sold', $2, $3, $4)`,
			[]any{s.overdue.ID, bidID, s.loser.ID, openingMinor + incrementMinor}, sqlCheckViolation},
		{"another price", `
			INSERT INTO auction_outcomes (auction_id, result, winning_bid_id, winner_user_id, final_amount_minor) VALUES ($1, 'sold', $2, $3, $4)`,
			[]any{s.overdue.ID, bidID, s.leader.ID, openingMinor}, sqlCheckViolation},
		{"unsold when the reserve was met", `
			INSERT INTO auction_outcomes (auction_id, result, final_amount_minor) VALUES ($1, 'unsold_reserve_not_met', $2)`,
			[]any{s.overdue.ID, openingMinor + incrementMinor}, sqlCheckViolation},
		{"unsold when there were bids", `INSERT INTO auction_outcomes (auction_id, result) VALUES ($1, 'unsold_no_bids')`, []any{s.overdue.ID}, sqlCheckViolation},
		{"an outcome before the deadline", `
			INSERT INTO auction_outcomes (auction_id, result, winning_bid_id, winner_user_id, final_amount_minor)
			SELECT id, 'sold', current_bid_id, leader_user_id, current_bid_minor FROM auctions WHERE id = $1`, []any{s.live.ID}, sqlCheckViolation},
		{"close a lot without an outcome", `
			UPDATE auctions SET status = 'closed', closed_at = clock_timestamp(), version = version + 1 WHERE id = $1`, []any{s.overdue.ID}, sqlCheckViolation},
		{"an outcome for a draft", `INSERT INTO auction_outcomes (auction_id, result) VALUES ($1, 'cancelled')`, []any{s.draft.ID}, sqlCheckViolation},

		// A cancellation is an outcome too. Recorded for a lot that has opened,
		// without the approval of two people, it would tell the public that the
		// auction is off while bids still come in, and keep the closer from ever
		// recording the sale.
		{"call a live lot cancelled", `INSERT INTO auction_outcomes (auction_id, result) VALUES ($1, 'cancelled')`, []any{s.live.ID}, sqlCheckViolation},
		{"call a sale cancelled once the deadline has passed", `INSERT INTO auction_outcomes (auction_id, result) VALUES ($1, 'cancelled')`,
			[]any{s.overdue.ID}, sqlCheckViolation},
		{"a cancellation with an invented highest offer", `
			INSERT INTO auction_outcomes (auction_id, result, final_amount_minor) VALUES ($1, 'cancelled', 1234500)`, []any{s.scheduled.ID}, sqlCheckViolation},

		// Publication needs a frozen listing.
		{"publish with an unfrozen listing", `
			UPDATE auctions SET status = 'scheduled', published_at = now(), published_by = $2, fee_schedule_id = $3, terms_version_id = $4 WHERE id = $1`,
			[]any{s.draft.ID, s.manager.ID, s.live.FeeScheduleID, s.live.TermsVersionID}, sqlCheckViolation},
		{"put a draft live", `
			UPDATE auctions SET status = 'live', published_at = now(), fee_schedule_id = $2, terms_version_id = $3 WHERE id = $1`,
			[]any{s.draft.ID, s.live.FeeScheduleID, s.live.TermsVersionID}, sqlCheckViolation},
		{"insert an auction that is already live", `
			INSERT INTO auctions (slug, listing_id, seller_user_id, status, currency, opening_minor, increment_minor, starts_at, scheduled_ends_at, ends_at,
			                      published_at, fee_schedule_id, terms_version_id)
			VALUES ('999-house-lot', $1, $2, 'live', 'PKR', 100, 100, now(), now() + interval '1 day', now() + interval '1 day', now(), $3, $4)`,
			[]any{s.draft.ListingID, s.draft.SellerID, s.live.FeeScheduleID, s.live.TermsVersionID}, sqlCheckViolation},
	}
	before := readLedger(t, h, s.live.ID)
	for _, a := range attempts {
		err := inSQL(t, h, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, a.sql, a.args...)
			return err
		})
		if got := sqlState(err); got != a.state {
			t.Errorf("%s: err = %v (SQLSTATE %q), want it refused with %s", a.name, err, got, a.state)
		}
	}
	if after := readLedger(t, h, s.live.ID); after.Bids != before.Bids || after.Version != before.Version || !after.EndsAt.Equal(before.EndsAt) {
		t.Errorf("the attempts changed the live lot: %+v", after)
	}
}

// Each rule that makes a bid valid is checked again by the ledger itself.
func TestTheLedgerChecksEveryBid(t *testing.T) {
	t.Parallel()
	s := newIntegrityScene(t)
	h := s.h
	stranger := h.ApprovedBidder(t) // approved, terms accepted, no alias yet
	h.AcceptTerms(t, stranger, s.live)
	noTerms := h.ApprovedBidder(t)
	pending := h.ApprovedBidder(t)
	h.AcceptTerms(t, pending, s.live)
	approve(t, h, pending, "pending")
	staff := h.ApprovedBidder(t)
	h.AcceptTerms(t, staff, s.live)
	if _, err := h.Pool.Exec(testCtx, `INSERT INTO staff_roles (user_id, role) VALUES ($1, 'support')`, staff.ID); err != nil {
		t.Fatal(err)
	}

	type bid struct {
		auction    testkit.Auction
		bidder     testkit.User
		minor      int64
		seq        int
		at, before string // SQL expressions over the auction row a
	}
	good := bid{s.live, stranger, openingMinor + 2*incrementMinor, 3, "clock_timestamp()", "a.ends_at"}
	insert := func(b bid) error {
		return inSQL(t, h, func(ctx context.Context, tx pgx.Tx) error {
			var alias int
			if err := tx.QueryRow(ctx, `
				WITH fresh AS (
				  INSERT INTO auction_bidders (auction_id, user_id, alias_no)
				  SELECT $1, $2, coalesce(max(alias_no), 0) + 1 FROM auction_bidders WHERE auction_id = $1
				  ON CONFLICT DO NOTHING RETURNING alias_no)
				SELECT alias_no FROM fresh UNION ALL SELECT alias_no FROM auction_bidders WHERE auction_id = $1 AND user_id = $2 LIMIT 1`,
				b.auction.ID, b.bidder.ID).Scan(&alias); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `
				INSERT INTO bids (auction_id, bidder_user_id, alias_no, seq, amount_minor, currency, accepted_at, ends_at_before, ends_at_after, terms_version_id)
				SELECT a.id, $2, $3, $4, $5, a.currency, `+b.at+`, `+b.before+`, greatest(a.ends_at, `+b.before+`), a.terms_version_id
				FROM auctions a WHERE a.id = $1`, b.auction.ID, b.bidder.ID, alias, b.seq, b.minor)
			return err
		})
	}
	if err := insert(good); err != nil {
		t.Fatalf("a valid bid was refused, so the refusals below prove nothing: %v", err)
	}
	change := func(edit func(*bid)) bid { b := good; edit(&b); return b }
	for name, b := range map[string]bid{
		"by the leader":                    change(func(b *bid) { b.bidder = s.leader }),
		"by the seller":                    change(func(b *bid) { b.bidder = testkit.User{ID: s.live.SellerID} }),
		"by staff":                         change(func(b *bid) { b.bidder = staff }),
		"by someone not approved":          change(func(b *bid) { b.bidder = pending }),
		"without accepted terms":           change(func(b *bid) { b.bidder = noTerms }),
		"below the increment":              change(func(b *bid) { b.minor -= 100 }),
		"off the bid unit":                 change(func(b *bid) { b.minor += 50 }),
		"with a place in the past":         change(func(b *bid) { b.seq = 2 }),
		"with a place left out":            change(func(b *bid) { b.seq = 4 }),
		"dated before now":                 change(func(b *bid) { b.at = "clock_timestamp() - interval '11 seconds'" }),
		"dated in the future":              change(func(b *bid) { b.at = "clock_timestamp() + interval '1 second'" }),
		"dated before the start":           change(func(b *bid) { b.at = "a.starts_at - interval '1 microsecond'" }),
		"against another deadline":         change(func(b *bid) { b.before = "a.ends_at - interval '1 second'" }),
		"on a lot whose deadline has gone": change(func(b *bid) { b.auction, b.bidder = s.overdue, s.loser }),
		"on a closed lot":                  change(func(b *bid) { b.auction, b.bidder = s.closed, s.loser }),
		"on a lot that has not opened":     change(func(b *bid) { b.auction, b.seq, b.minor = s.scheduled, 1, openingMinor }),
		"on a draft":                       change(func(b *bid) { b.auction, b.seq, b.minor = s.draft, 1, openingMinor }),
	} {
		if err := insert(b); sqlState(err) != sqlCheckViolation {
			t.Errorf("a bid %s: err = %v, want a check violation", name, err)
		}
	}
	if l := readLedger(t, h, s.live.ID); l.Bids != 2 {
		t.Errorf("the ledger has %d bids, want 2", l.Bids)
	}
}

// The migration behind the last of those refusals can be taken back and applied
// again on a database that holds auctions.
func TestIntegrityMigrationDownAndUp(t *testing.T) {
	t.Parallel()
	s := newIntegrityScene(t)
	truncate := func() error {
		return inSQL(t, s.h, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `TRUNCATE auction_events`)
			return err
		})
	}
	callOff := func() error {
		return inSQL(t, s.h, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO auction_outcomes (auction_id, result) VALUES ($1, 'cancelled')`, s.live.ID)
			return err
		})
	}
	// Down to the version before it, whatever has been added since.
	applied, err := migrate.Status(testCtx, s.h.URL)
	if err != nil {
		t.Fatal(err)
	}
	steps := 0
	for _, migration := range applied {
		if migration.Version >= 10 {
			steps++
		}
	}
	if err := migrate.Down(testCtx, s.h.URL, steps); err != nil {
		t.Fatalf("Down: %v", err)
	}
	if err := truncate(); err != nil {
		t.Errorf("after Down the event log still refuses TRUNCATE: %v", err)
	}
	if err := callOff(); err != nil {
		t.Errorf("after Down the old outcome guard is not back: %v", err)
	}
	if err := migrate.Up(testCtx, s.h.URL); err != nil {
		t.Fatalf("Up: %v", err)
	}
	if err := truncate(); sqlState(err) != sqlRestrictViolation {
		t.Errorf("after Up again TRUNCATE: %v", err)
	}
	if err := callOff(); sqlState(err) != sqlCheckViolation {
		t.Errorf("after Up again a live lot is called off: %v", err)
	}
}

// Cancelling a lot that has opened takes an approval by a second person, whoever
// asks the database.
func TestTheDatabaseDemandsTwoPeople(t *testing.T) {
	t.Parallel()
	s := newIntegrityScene(t)
	h := s.h
	cancel := func(ctx context.Context, tx pgx.Tx, auction uuid.UUID, approval *uuid.UUID) error {
		if _, err := tx.Exec(ctx, `INSERT INTO auction_outcomes (auction_id, result) VALUES ($1, 'cancelled')`, auction); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			UPDATE auctions SET status = 'cancelled', cancelled_at = clock_timestamp(), cancel_reason = 'By hand.', cancel_approval_id = $2, version = version + 1
			WHERE id = $1`, auction, approval)
		return err
	}
	request := func(ctx context.Context, tx pgx.Tx, auction uuid.UUID) (id uuid.UUID, err error) {
		err = tx.QueryRow(ctx, `
			INSERT INTO dual_approvals (action, target_type, target_id, reason, requested_by, expires_at)
			VALUES ('cancel_live_auction', 'auction', $1, 'By hand, in the database.', $2, now() + interval '1 hour') RETURNING id`,
			auction, s.manager.ID).Scan(&id)
		return id, err
	}
	decide := func(ctx context.Context, tx pgx.Tx, approval, by uuid.UUID) error {
		_, err := tx.Exec(ctx, `UPDATE dual_approvals SET status = 'approved', decided_by = $2, decided_at = now() WHERE id = $1`, approval, by)
		return err
	}

	for name, attempt := range map[string]func(ctx context.Context, tx pgx.Tx) error{
		"with no approval": func(ctx context.Context, tx pgx.Tx) error { return cancel(ctx, tx, s.live.ID, nil) },
		"with a request nobody approved": func(ctx context.Context, tx pgx.Tx) error {
			id, err := request(ctx, tx, s.live.ID)
			if err != nil {
				return err
			}
			return cancel(ctx, tx, s.live.ID, &id)
		},
		"with one's own approval": func(ctx context.Context, tx pgx.Tx) error {
			id, err := request(ctx, tx, s.live.ID)
			if err != nil {
				return err
			}
			return decide(ctx, tx, id, s.manager.ID)
		},
		"with a member's approval": func(ctx context.Context, tx pgx.Tx) error {
			id, err := request(ctx, tx, s.live.ID)
			if err != nil {
				return err
			}
			return decide(ctx, tx, id, s.loser.ID)
		},
		"with the approval of another lot": func(ctx context.Context, tx pgx.Tx) error {
			id, err := request(ctx, tx, s.overdue.ID)
			if err != nil {
				return err
			}
			if err := decide(ctx, tx, id, s.compliance.ID); err != nil {
				return err
			}
			return cancel(ctx, tx, s.live.ID, &id)
		},
		"with an approval that comes after the deadline": func(ctx context.Context, tx pgx.Tx) error {
			id, err := request(ctx, tx, s.overdue.ID)
			if err != nil {
				return err
			}
			if err := decide(ctx, tx, id, s.compliance.ID); err != nil {
				return err
			}
			return cancel(ctx, tx, s.overdue.ID, &id)
		},
	} {
		if err := inSQL(t, h, attempt); sqlState(err) != sqlCheckViolation {
			t.Errorf("cancelling a live lot %s: err = %v, want a check violation", name, err)
		}
	}
	// Two people, and it goes through; so does one person before the start.
	err := inSQL(t, h, func(ctx context.Context, tx pgx.Tx) error {
		id, err := request(ctx, tx, s.live.ID)
		if err != nil {
			return err
		}
		if err := decide(ctx, tx, id, s.compliance.ID); err != nil {
			return err
		}
		return cancel(ctx, tx, s.live.ID, &id)
	})
	if err != nil {
		t.Errorf("cancelling a live lot with two people: %v", err)
	}
	if err := inSQL(t, h, func(ctx context.Context, tx pgx.Tx) error { return cancel(ctx, tx, s.scheduled.ID, nil) }); err != nil {
		t.Errorf("cancelling a lot before it opens: %v", err)
	}
}
