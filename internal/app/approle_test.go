package app_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// asApplicationRole makes the application under test work as the group role
// alder_app, the way a deployment does, instead of as the owner of the tables. The
// role belongs to the whole server, so the test is skipped where the test account
// may not create it.
func asApplicationRole(t *testing.T) testkit.Option {
	t.Helper()
	return testkit.WithConfig(func(cfg *config.Config) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		owner, err := pgx.Connect(ctx, cfg.DatabaseURL)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = owner.Close(ctx) }()

		var exists, assumable bool
		const known = `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'alder_app')`
		if err := owner.QueryRow(ctx, known).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		if !exists {
			_, err := owner.Exec(ctx, `CREATE ROLE alder_app NOLOGIN`)
			var refused *pgconn.PgError
			switch {
			case errors.As(err, &refused) && refused.Code == "42501":
				t.Skip("the test account may not create the role alder_app; run against a server where it exists")
			case errors.As(err, &refused) && (refused.Code == "42710" || refused.Code == "23505"):
				// Another test process created it in the meantime.
			case err != nil:
				t.Fatal(err)
			}
		}
		if err := owner.QueryRow(ctx, `SELECT pg_has_role(current_user, 'alder_app', 'SET')`).Scan(&assumable); err != nil {
			t.Fatal(err)
		}
		if !assumable {
			t.Skip("the test account may not become alder_app; grant it the role to run this test")
		}
		if _, err := owner.Exec(ctx, `SELECT alder_apply_app_grants()`); err != nil {
			t.Fatal(err)
		}
		cfg.DatabaseURL += "&role=alder_app"
	})
}

// The runtime role is what keeps a compromised API process from rewriting history,
// so the service has to be able to run as it.
func TestTheServiceRunsAsTheApplicationRole(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t, asApplicationRole(t))
	ctx := context.Background()

	var role string
	var owns bool
	if err := h.Pool.QueryRow(ctx, `
		SELECT current_user, pg_has_role(current_user, relowner, 'USAGE') FROM pg_class
		WHERE oid = 'public.bids'::regclass`).Scan(&role, &owns); err != nil {
		t.Fatal(err)
	}
	if role != "alder_app" || owns {
		t.Fatalf("connected as %s, member of the owner: %v", role, owns)
	}

	if got := readiness(t, h.GET(t, "/readyz")); got != "ready database=ok migrations=ok" {
		t.Errorf("/readyz = %s", got)
	}

	visitor := h.NewClient()
	visitor.POST(t, "/v1/auth/sign-up", map[string]any{
		"email": "approle@example.test", "password": journeyPassword, "display_name": "Runtime Role",
	}).RequireStatus(t, http.StatusCreated)
	visitor.GET(t, "/v1/me").RequireStatus(t, http.StatusOK)

	auction := h.PublishedAuction(t, h.Listing(t, h.VerifiedSeller(t), testkit.ListingOptions{}), testkit.AuctionOptions{})
	bidder := h.ApprovedBidder(t)
	h.AcceptTerms(t, bidder, auction)
	h.PlaceBidSQL(t, auction, bidder, auction.OpeningMinor)
	h.GET(t, "/v1/auctions/"+auction.ID.String()+"/state").RequireStatus(t, http.StatusOK)
}

// What the runtime role may never do, whatever the application is made to send.
func TestTheApplicationRoleCannotRewriteHistory(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t, asApplicationRole(t))
	ctx := context.Background()

	const notAllowed = "42501" // insufficient_privilege
	refused := func(what, sql, want string, args ...any) {
		t.Helper()
		_, err := h.Pool.Exec(ctx, sql, args...)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != want {
			t.Errorf("%s: %v, want it refused with %s", what, err, want)
		}
	}

	for _, table := range []string{
		"audit_log", "bids", "bid_commands", "auction_events", "auction_outcomes", "auction_bidders",
		"terms_acceptances", "listing_reviews", "settlement_lines", "invoices", "payment_events", "case_events",
	} {
		refused("deleting from "+table, "DELETE FROM "+table, notAllowed)
		refused("truncating "+table, "TRUNCATE "+table+" CASCADE", notAllowed)
		var updatable bool
		if err := h.Pool.QueryRow(ctx, `SELECT has_table_privilege($1, 'UPDATE') OR has_any_column_privilege($1, 'UPDATE')`, table).Scan(&updatable); err != nil {
			t.Fatal(err)
		}
		if updatable {
			t.Errorf("%s can be updated", table)
		}
	}
	refused("disabling the guard of the bid ledger", `ALTER TABLE bids DISABLE TRIGGER bids_guard`, notAllowed)
	refused("replacing the guard", `CREATE OR REPLACE FUNCTION bids_guard() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RETURN NEW; END'`, notAllowed)
	refused("switching triggers off for a session", `SET session_replication_role = replica`, notAllowed)
	refused("changing the migration history", `DELETE FROM goose_db_version`, notAllowed)
	refused("inserting into the migration history", `INSERT INTO goose_db_version (version_id, is_applied) VALUES (99999, true)`, notAllowed)

	// A bid counts as decided when the database says so. The switch that lets
	// demo data carry past times must not be in the runtime role's hands: with it,
	// a bid could be entered after the deadline and dated before it.
	auction := h.PublishedAuction(t, h.Listing(t, h.VerifiedSeller(t), testkit.ListingOptions{}),
		testkit.AuctionOptions{StartsIn: -time.Hour})
	bidder := h.ApprovedBidder(t)
	h.AcceptTerms(t, bidder, auction)
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL alder.seed_mode = 'on'`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO auction_bidders (auction_id, user_id, alias_no) VALUES ($1, $2, 1)`, auction.ID, bidder.ID); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO bids (auction_id, bidder_user_id, alias_no, seq, amount_minor, currency,
		                  accepted_at, ends_at_before, ends_at_after, terms_version_id)
		SELECT id, $2, 1, 1, opening_minor, currency, clock_timestamp() - interval '30 minutes', ends_at, ends_at, terms_version_id
		FROM auctions WHERE id = $1`, auction.ID, bidder.ID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Errorf("a back-dated bid by the runtime role: %v, want it refused by the guard", err)
	}
}
