package dualcontrol

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/jobs/scratchdb"
)

// These tests run the two real actions against the tables that guard them. The
// schema only lets a payout destination become active, or an open auction be
// cancelled, when an approved two-person approval exists, so they prove that an
// executor sees its approval already approved.

func TestApprovedPayoutDestinationChangeActivatesTheDestination(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	finance, compliance, seller := db.Staff(t, "finance"), db.Staff(t, "compliance"), db.User(t)

	var destination uuid.UUID
	if err := db.Pool.QueryRow(ctx, `
		INSERT INTO payout_destinations (seller_user_id, bank_name, account_title, iban_encrypted, iban_hmac, iban_last4)
		VALUES ($1, 'Sample Bank', 'Test Seller', '\x01', '\x02', '9000') RETURNING id`, seller).Scan(&destination); err != nil {
		t.Fatal(err)
	}
	activate := `UPDATE payout_destinations SET status = 'active', approval_id = $2, activated_at = now() WHERE id = $1`

	svc := New()
	svc.Register(ActionChangePayoutDestination, func(ctx context.Context, tx pgx.Tx, a Approval) error {
		_, err := tx.Exec(ctx, activate, a.TargetID, a.ID)
		return err
	})

	var pending Approval
	if err := inTx(db, func(tx pgx.Tx) (err error) {
		pending, err = svc.Request(ctx, tx, RequestInput{
			Action: ActionChangePayoutDestination, TargetID: destination,
			Reason: "Seller moved banks; statement checked.", RequestedBy: finance,
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// While the request is only pending, the schema refuses the activation.
	if _, err := db.Pool.Exec(ctx, activate, destination, pending.ID); pgCode(err) != "23514" {
		t.Fatalf("a destination was activated on a pending approval: %v", err)
	}

	if err := inTx(db, func(tx pgx.Tx) error {
		_, err := svc.Approve(ctx, tx, pending.ID, compliance, "Verified against the bank letter.")
		return err
	}); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	var status string
	var approvalID uuid.UUID
	if err := db.Pool.QueryRow(ctx,
		`SELECT status, approval_id FROM payout_destinations WHERE id = $1`, destination).Scan(&status, &approvalID); err != nil {
		t.Fatal(err)
	}
	if status != "active" || approvalID != pending.ID {
		t.Fatalf("destination is %s under approval %s", status, approvalID)
	}
}

func TestApprovedCancellationCancelsAnOpenAuction(t *testing.T) {
	db := scratchdb.New(t)
	ctx := context.Background()
	manager, compliance := db.Staff(t, "auction_manager"), db.Staff(t, "compliance")
	auction := openAuction(t, db)

	cancel := func(ctx context.Context, tx pgx.Tx, auctionID uuid.UUID, approvalID *uuid.UUID, reason string) error {
		if _, err := tx.Exec(ctx,
			`INSERT INTO auction_outcomes (auction_id, result, decided_by) VALUES ($1, 'cancelled', 'staff')`, auctionID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			UPDATE auctions SET status = 'cancelled', cancelled_at = now(), cancel_reason = $2,
			       cancel_approval_id = $3, version = version + 1
			WHERE id = $1`, auctionID, reason, approvalID)
		return err
	}

	// Without an approval the schema refuses to cancel a lot that is open.
	err := inTx(db, func(tx pgx.Tx) error { return cancel(ctx, tx, auction, nil, "No approval at all.") })
	if pgCode(err) != "23514" {
		t.Fatalf("an open auction was cancelled without two people: %v", err)
	}

	svc := New()
	svc.Register(ActionCancelLiveAuction, func(ctx context.Context, tx pgx.Tx, a Approval) error {
		return cancel(ctx, tx, a.TargetID, &a.ID, a.Reason)
	})
	var pending Approval
	if err := inTx(db, func(tx pgx.Tx) (err error) {
		pending, err = svc.Request(ctx, tx, RequestInput{
			Action: ActionCancelLiveAuction, TargetType: TargetAuction, TargetID: auction,
			Reason: "Vehicle damaged in storage; cannot be sold as described.", RequestedBy: manager,
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var approved Approval
	if err := inTx(db, func(tx pgx.Tx) (err error) {
		approved, err = svc.Approve(ctx, tx, pending.ID, compliance, "Damage report reviewed.")
		return err
	}); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if approved.ExecutedAt == nil {
		t.Fatal("the approval was not stamped as executed")
	}

	var status, reason string
	var approvalID uuid.UUID
	if err := db.Pool.QueryRow(ctx,
		`SELECT status, cancel_reason, cancel_approval_id FROM auctions WHERE id = $1`, auction).
		Scan(&status, &reason, &approvalID); err != nil {
		t.Fatal(err)
	}
	if status != "cancelled" || approvalID != pending.ID || reason != pending.Reason {
		t.Fatalf("auction is %s (%q) under approval %s", status, reason, approvalID)
	}
}

// openAuction publishes an auction whose bidding window has already opened.
func openAuction(t *testing.T, db *scratchdb.DB) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	seller := db.User(t)
	now := time.Now()

	var listing, feeSchedule, terms, auction uuid.UUID
	steps := []struct {
		sql  string
		args []any
		dest *uuid.UUID
	}{
		{`INSERT INTO listings (seller_user_id, status, frozen_at) VALUES ($1, 'in_auction', now()) RETURNING id`,
			[]any{seller}, &listing},
		{`INSERT INTO fee_schedules (code, version, label, currency, buyer_fee_bps, seller_commission_bps,
		                            payment_window_hours, status, published_at)
		  VALUES ('TEST', 1, 'Test schedule', 'PKR', 100, 200, 72, 'published', now()) RETURNING id`, nil, &feeSchedule},
		{`INSERT INTO terms_versions (kind, version, title, body_markdown, content_sha256, status, published_at)
		  VALUES ('buyer_terms', 'test', 'Buyer Terms', 'Terms.', '\x00', 'published', now()) RETURNING id`, nil, &terms},
	}
	for _, step := range steps {
		if err := db.Pool.QueryRow(ctx, step.sql, step.args...).Scan(step.dest); err != nil {
			t.Fatalf("fixture: %v", err)
		}
	}
	if err := db.Pool.QueryRow(ctx, `
		INSERT INTO auctions (slug, listing_id, seller_user_id, currency, opening_minor, increment_minor,
		                      starts_at, scheduled_ends_at, ends_at, fee_schedule_id, terms_version_id)
		VALUES ('test-lot', $1, $2, 'PKR', 100000, 10000, $3, $4, $4, $5, $6) RETURNING id`,
		listing, seller, now.Add(-time.Hour), now.Add(time.Hour), feeSchedule, terms).Scan(&auction); err != nil {
		t.Fatalf("fixture: inserting the auction: %v", err)
	}
	if _, err := db.Pool.Exec(ctx,
		`UPDATE auctions SET status = 'scheduled', published_at = now() WHERE id = $1`, auction); err != nil {
		t.Fatalf("fixture: publishing the auction: %v", err)
	}
	return auction
}
