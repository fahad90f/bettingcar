package testkit

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
	"github.com/fahad90f/bettingcar/internal/platform/secrets"
)

// User is an account made by a fixture.
type User struct {
	ID          uuid.UUID
	Email       string
	DisplayName string
	// Phone is the verified mobile number in E.164 form; empty for a plain User.
	Phone string
	// Roles are the staff roles the account holds; empty for members.
	Roles []string
	// PayoutDestinationID is the seller's active payout destination, set when
	// VerifiedSeller was asked for one.
	PayoutDestinationID uuid.UUID
}

// User inserts an active account that has verified nothing yet. It has no
// password: sign it in with Harness.SignIn, or set users.password_hash with the
// identity domain's own hashing when a test needs to type one.
func (db *DB) User(t testing.TB) User {
	t.Helper()
	return db.insertUser(t, "member", false)
}

// VerifiedUser inserts an account whose email address and mobile number are both
// verified.
func (db *DB) VerifiedUser(t testing.TB) User {
	t.Helper()
	return db.insertUser(t, "member", true)
}

// insertUser adds a users row. kind only makes the generated name and address
// recognisable in a failing test's output.
func (db *DB) insertUser(t testing.TB, kind string, verified bool) User {
	t.Helper()
	tag := randomHex(4)
	user := User{
		ID:          uuid.New(),
		Email:       fmt.Sprintf("%s-%s@test.alder.example", kind, tag),
		DisplayName: fmt.Sprintf("Test %s %s", kind, tag),
	}
	if verified {
		user.Phone = "+923" + uniqueDigits(9)
	}
	db.inTx(t, "User", func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO users (id, email, display_name, legal_name, city,
			                   email_verified_at, phone_e164, phone_verified_at)
			VALUES ($1, $2, $3, $3, 'Lahore',
			        CASE WHEN $4 THEN now() END, nullif($5, ''), CASE WHEN $4 THEN now() END)`,
			user.ID, user.Email, user.DisplayName, verified, user.Phone)
		return err
	})
	return user
}

// ApprovedBidder inserts a verified account with an approved bidder profile: the
// only kind of account the bid ledger accepts bids from. Before it can bid on a
// lot it must also accept that lot's terms (AcceptTerms).
func (db *DB) ApprovedBidder(t testing.TB) User {
	t.Helper()
	bidder := db.insertUser(t, "bidder", true)
	reviewer := db.supportingStaff(t, authz.RoleReviewer)
	nationalID := uniqueDigits(13)
	db.inTx(t, "ApprovedBidder", func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO bidder_profiles (user_id, status, legal_name,
			                             national_id_encrypted, national_id_hmac, national_id_last4,
			                             address_line, city, submitted_at, decided_at, decided_by, decision_reason)
			VALUES ($1, 'approved', $2, $3, $4, $5, '12 Test Street', 'Lahore', now(), now(), $6,
			        'Fixture: the identity document matches the account.')`,
			bidder.ID, bidder.DisplayName,
			db.seal(nationalID, "bidder_profiles", "national_id", bidder.ID),
			db.Keyring.BlindIndex(secrets.PurposeNationalID, nationalID), secrets.Last4(nationalID),
			reviewer.ID)
		return err
	})
	return bidder
}

// Staff inserts a verified account holding the given staff roles (see package
// authz). Harness.SignIn gives it a session that has passed a second factor, which
// every staff route requires.
//
// The account has no enrolled factor of its own (no totp_factors or
// webauthn_credentials row): those formats belong to the identity domain, whose
// tests enrol one through its own code when they need it.
func (db *DB) Staff(t testing.TB, roles ...string) User {
	t.Helper()
	if len(roles) == 0 {
		t.Fatal("testkit: Staff needs at least one role (authz.RoleReviewer, authz.RoleAdmin, ...)")
	}
	for _, role := range roles {
		if !authz.IsRole(role) {
			t.Fatalf("testkit: Staff: %q is not a staff role", role)
		}
	}
	staff := db.insertUser(t, "staff", true)
	staff.Roles = roles
	db.inTx(t, "Staff", func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO staff_roles (user_id, role) SELECT $1, unnest($2::text[])`, staff.ID, roles)
		return err
	})
	return staff
}

// supportingStaff returns the member of staff the fixtures themselves act as when
// a row needs one: the reviewer who approved a profile, the manager who published
// an auction. There is one per role and database, created when first needed.
func (db *DB) supportingStaff(t testing.TB, role string) User {
	t.Helper()
	db.mu.Lock()
	defer db.mu.Unlock()
	if staff, ok := db.staff[role]; ok {
		return staff
	}
	staff := db.Staff(t, role)
	db.staff[role] = staff
	return staff
}

// SellerOption adjusts VerifiedSeller.
type SellerOption func(*sellerOptions)

type sellerOptions struct {
	payoutDestination bool
}

// WithPayoutDestination gives the seller an active payout destination. It is
// activated the only way the schema allows: a member of the finance staff requests
// the change and a different member of the compliance staff approves it, through
// package dualcontrol.
func WithPayoutDestination() SellerOption {
	return func(o *sellerOptions) { o.payoutDestination = true }
}

// VerifiedSeller inserts a verified account with a verified seller profile.
func (db *DB) VerifiedSeller(t testing.TB, opts ...SellerOption) User {
	t.Helper()
	var o sellerOptions
	for _, opt := range opts {
		opt(&o)
	}
	seller := db.insertUser(t, "seller", true)
	reviewer := db.supportingStaff(t, authz.RoleReviewer)
	nationalID := uniqueDigits(13)
	db.inTx(t, "VerifiedSeller", func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO seller_profiles (user_id, seller_type, legal_name,
			                             national_id_encrypted, national_id_hmac, national_id_last4,
			                             address_line, city, status, submitted_at, decided_at, decided_by, decision_reason)
			VALUES ($1, 'individual', $2, $3, $4, $5, '34 Test Avenue', 'Lahore', 'verified', now(), now(), $6,
			        'Fixture: the identity document matches the account.')`,
			seller.ID, seller.DisplayName,
			db.seal(nationalID, "seller_profiles", "national_id", seller.ID),
			db.Keyring.BlindIndex(secrets.PurposeNationalID, nationalID), secrets.Last4(nationalID),
			reviewer.ID)
		return err
	})
	if o.payoutDestination {
		seller.PayoutDestinationID = db.activePayoutDestination(t, seller)
	}
	return seller
}

// activePayoutDestination records a payout destination for the seller and takes it
// through a real two-person approval.
func (db *DB) activePayoutDestination(t testing.TB, seller User) uuid.UUID {
	t.Helper()
	requester := db.supportingStaff(t, authz.RoleFinance)
	approver := db.supportingStaff(t, authz.RoleCompliance)
	destination := uuid.New()
	iban := "PK36ALDR" + uniqueDigits(16)

	approvals := dualcontrol.New()
	approvals.Register(dualcontrol.ActionChangePayoutDestination,
		func(ctx context.Context, tx pgx.Tx, approval dualcontrol.Approval) error {
			_, err := tx.Exec(ctx, `
				UPDATE payout_destinations SET status = 'active', approval_id = $2, activated_at = now()
				WHERE id = $1`, approval.TargetID, approval.ID)
			return err
		})

	db.inTx(t, "VerifiedSeller(WithPayoutDestination)", func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO payout_destinations (id, seller_user_id, bank_name, account_title,
			                                 iban_encrypted, iban_hmac, iban_last4)
			VALUES ($1, $2, 'Test Bank Limited', $3, $4, $5, $6)`,
			destination, seller.ID, seller.DisplayName,
			db.seal(iban, "payout_destinations", "iban", destination),
			db.Keyring.BlindIndex(secrets.PurposeIBAN, iban), secrets.Last4(iban))
		if err != nil {
			return err
		}
		request, err := approvals.Request(ctx, tx, dualcontrol.RequestInput{
			Action:      dualcontrol.ActionChangePayoutDestination,
			TargetID:    destination,
			Reason:      "Fixture: the seller's first payout destination.",
			RequestedBy: requester.ID,
		})
		if err != nil {
			return err
		}
		_, err = approvals.Approve(ctx, tx, request.ID, approver.ID, "Fixture: the bank letter names the seller.")
		return err
	})
	return destination
}
