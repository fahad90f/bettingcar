package seed

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/media"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/secrets"
)

// account is one seeded account while the seed runs.
type account struct {
	key    string
	number int // position among all accounts, from 1
	id     uuid.UUID
	email  string
	name   string
	city   string
	phone  string // verified number, or "" when nothing is verified
	roles  []string
	about  string

	// createdAt is when the account was opened.
	createdAt time.Time
	// bidder and seller are the statuses of the two profiles, "" for none.
	bidder     string
	seller     string
	sellerType string
	payout     bool
	// limitMinor is a personal bid limit, or zero.
	limitMinor int64
	// sellsFor is the key of the seller whose team the account is on.
	sellsFor string

	// destination is the active payout destination of a seller.
	destination      uuid.UUID
	destinationLast4 string
}

// bidLimits are the personal bid limits staff set when they approved a bidder, in
// whole currency units.
var bidLimits = map[string]int64{"usman": 12_000_000}

// addresses of the demo are streets that do not exist.
func homeAddress(number int) string { return fmt.Sprintf("House %d, Demo Street 1, Block D", number) }

// demoPhone, demoNationalID and demoIBAN make numbers with the form of real ones:
// a mobile number in a range of zeros, an identity number whose region is 0, which
// no real one has, and an account at a bank that does not exist, with correct check
// digits.
func demoPhone(number int) string      { return fmt.Sprintf("+92300%07d", number) }
func demoNationalID(number int) string { return fmt.Sprintf("00000-%07d-%d", number, number%10) }

func demoIBAN(country string, number int) string {
	account := fmt.Sprintf("DEMO%016d", number)
	remainder := 0
	for _, c := range account + country + "00" {
		if c >= 'A' {
			remainder = (remainder*100 + int(c-'A') + 10) % 97
		} else {
			remainder = (remainder*10 + int(c-'0')) % 97
		}
	}
	return fmt.Sprintf("%s%02d%s", country, 98-remainder, account)
}

const day = 24 * time.Hour

// seedAccounts creates every account of the inventory with the profiles its
// statuses call for.
func (s *seeder) seedAccounts(ctx context.Context) error {
	s.collectAccounts()
	hashes, err := s.hashPasswords(ctx)
	if err != nil {
		return err
	}
	err = pg.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		for _, key := range s.order {
			if err := insertUser(ctx, tx, s.accounts[key], hashes[key]); err != nil {
				return fmt.Errorf("account %s: %w", key, err)
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("seed: %w", err)
	}

	documents, err := s.identityDocuments(ctx)
	if err != nil {
		return err
	}
	err = pg.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		for _, key := range s.order {
			who := s.accounts[key]
			if err := s.insertProfiles(ctx, tx, who, documents[key]); err != nil {
				return fmt.Errorf("the profiles of %s: %w", key, err)
			}
		}
		for _, key := range s.order {
			who := s.accounts[key]
			if who.payout {
				if err := s.insertPayoutDestination(ctx, tx, who); err != nil {
					return fmt.Errorf("the payout destination of %s: %w", key, err)
				}
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("seed: %w", err)
	}
	return nil
}

// collectAccounts turns the inventory's people into accounts. Members have been
// around for months: long enough to have verified their details, applied and been
// approved.
func (s *seeder) collectAccounts() {
	add := func(who *account) {
		who.id, who.number = uuid.New(), len(s.order)+1
		who.createdAt = s.ago(time.Duration(200-7*who.number)*day - time.Duration(who.number*37)*time.Minute)
		who.limitMinor = s.minor(bidLimits[who.key])
		s.accounts[who.key] = who
		s.order = append(s.order, who.key)
	}
	member := func(spec buyerSpec) *account {
		who := &account{key: spec.Key, email: spec.Email, name: spec.DisplayName, city: spec.City}
		if spec.Bidder != "none" {
			who.bidder = spec.Bidder
		}
		switch spec.Bidder {
		case "approved":
			who.about = "Approved bidder."
		case "pending":
			who.about = "Applied to bid; the application waits for review."
		default:
			who.about = "New account: nothing verified, not applied to bid."
		}
		return who
	}
	for _, spec := range s.inventory.Accounts.Buyers {
		who := member(spec)
		add(who)
		switch who.bidder {
		case "pending":
			who.createdAt = s.ago(4*day + 3*time.Hour)
		case "":
			who.createdAt = s.ago(26 * time.Hour)
		}
	}
	for _, spec := range s.inventory.Accounts.Sellers {
		who := &account{
			key: spec.Key, email: spec.Email, name: spec.DisplayName, city: spec.City,
			seller: spec.Status, sellerType: spec.SellerType, payout: spec.Payout == "active",
		}
		who.about = fmt.Sprintf("Seller (%s), profile %s.", spec.SellerType, spec.Status)
		add(who)
		if who.seller == "pending" {
			who.createdAt = s.ago(9 * day)
		}
		for _, teammate := range spec.Team {
			agent := member(teammate)
			agent.city, agent.sellsFor = spec.City, spec.Key
			agent.about = "Approved bidder. Acts for " + spec.DisplayName + ", so cannot bid on its lots."
			add(agent)
		}
	}
	for _, spec := range s.inventory.Accounts.Staff {
		who := &account{
			key: spec.Key, email: spec.Email, name: spec.DisplayName, roles: spec.Roles,
			about: "Staff: " + strings.ReplaceAll(strings.Join(spec.Roles, ", "), "_", " ") + ".",
		}
		add(who)
		who.createdAt = s.ago(300*day - time.Duration(who.number)*day)
	}
	for _, key := range s.order {
		// Whoever has applied for something, and every member of staff, has verified
		// an email address and a mobile number. The newcomer has verified neither.
		if who := s.accounts[key]; who.bidder != "" || who.seller != "" || len(who.roles) > 0 {
			who.phone = demoPhone(who.number)
		}
	}
}

// hashPasswords hashes the shared password once per member, each with its own salt,
// as a sign-up would. Staff get none.
func (s *seeder) hashPasswords(ctx context.Context) (map[string]string, error) {
	hashes := map[string]string{}
	results := make([]string, len(s.order))
	var tasks []func(context.Context, *media.Module) error
	for i, key := range s.order {
		if len(s.accounts[key].roles) > 0 {
			continue
		}
		tasks = append(tasks, func(ctx context.Context, _ *media.Module) (err error) {
			results[i], err = s.identity.HashDemoPassword(ctx, Password)
			return err
		})
	}
	if err := s.inParallel(ctx, tasks); err != nil {
		return nil, err
	}
	for i, key := range s.order {
		hashes[key] = results[i]
	}
	return hashes, nil
}

func insertUser(ctx context.Context, tx pgx.Tx, who *account, passwordHash string) error {
	var verifiedAt *time.Time
	if who.phone != "" {
		verifiedAt = ptr(who.createdAt.Add(12 * time.Minute))
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO users (id, email, display_name, legal_name, city, email_verified_at, phone_e164, phone_verified_at,
		                   password_hash, password_changed_at, is_demo, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $6, $8, CASE WHEN $8::text IS NOT NULL THEN $9::timestamptz END, true, $9, $9)`,
		who.id, who.email, who.name, orNil(legalName(who)), orNil(who.city), verifiedAt, orNil(who.phone),
		orNil(passwordHash), who.createdAt)
	if err != nil {
		return err
	}
	for _, role := range who.roles {
		if !authz.IsRole(role) {
			return fmt.Errorf("%q is not a staff role", role)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO staff_roles (user_id, role, granted_at) VALUES ($1, $2, $3)`,
			who.id, role, who.createdAt); err != nil {
			return err
		}
	}
	return nil
}

// legalName is the name on an account's documents. The newcomer has not said, and
// staff are known by their first name and their desk.
func legalName(who *account) string {
	if who.bidder == "" && who.seller == "" {
		return ""
	}
	return who.name
}

// identityDocuments uploads the identity document of everyone who has applied for
// something, through the media pipeline.
func (s *seeder) identityDocuments(ctx context.Context) (map[string]uuid.UUID, error) {
	ids := make([]uuid.UUID, len(s.order))
	var tasks []func(context.Context, *media.Module) error
	for i, key := range s.order {
		who := s.accounts[key]
		if who.bidder == "" && who.seller == "" {
			continue
		}
		tasks = append(tasks, func(ctx context.Context, m *media.Module) (err error) {
			page := demoPDF("DEMO DOCUMENT - not a real identity card",
				"Stands in for the identity document of a demo account.",
				"Name: "+who.name,
				"Identity number: "+demoNationalID(who.number)+" (fictitious)",
				"City: "+who.city)
			ids[i], err = m.ImportTrustedDocument(ctx, bytes.NewReader(page), media.TrustedDocument{
				Purpose: media.PurposeIdentityDocument, OwnerID: who.id, Filename: "demo-identity-document.pdf",
			})
			return err
		})
	}
	if err := s.inParallel(ctx, tasks); err != nil {
		return nil, err
	}
	documents := map[string]uuid.UUID{}
	for i, key := range s.order {
		documents[key] = ids[i]
	}
	return documents, nil
}

// insertProfiles writes the bidder and the seller profile of an account in the
// statuses the inventory gives them, with the decision behind each.
func (s *seeder) insertProfiles(ctx context.Context, tx pgx.Tx, who *account, document uuid.UUID) error {
	submittedAt := who.createdAt.Add(35 * time.Minute)
	switch {
	case who.bidder == "pending":
		submittedAt = s.ago(5*time.Hour + 20*time.Minute)
	case who.seller == "pending":
		submittedAt = s.ago(27 * time.Hour)
	}
	decidedAt := submittedAt.Add(21 * time.Hour)
	reviewer := s.accounts["reviewer"]
	nationalID := secrets.Normalize(demoNationalID(who.number))

	if document != uuid.Nil {
		if err := dateAssets(ctx, tx, []uuid.UUID{document}, submittedAt.Add(-4*time.Minute), nil); err != nil {
			return err
		}
	}
	if who.bidder != "" {
		approved := who.bidder == "approved"
		_, err := tx.Exec(ctx, `
			INSERT INTO bidder_profiles (user_id, status, legal_name, national_id_encrypted, national_id_hmac, national_id_last4,
			                             address_line, city, id_document_asset_id, submitted_at,
			                             decided_at, decided_by, decision_reason, bid_limit_minor, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::timestamptz,
			        CASE WHEN $11::boolean THEN $12::timestamptz END, CASE WHEN $11::boolean THEN $13::uuid END,
			        CASE WHEN $11::boolean THEN $14::text END, $15, $10::timestamptz - interval '20 minutes')`,
			who.id, who.bidder, who.name, s.seal(nationalID, "bidder_profiles", "national_id", who.id),
			s.index(secrets.PurposeNationalID, nationalID), secrets.Last4(nationalID),
			homeAddress(who.number), who.city, document, submittedAt,
			approved, decidedAt, reviewer.id, bidderReason, orNil(who.limitMinor))
		if err != nil {
			return err
		}
		s.audit(submittedAt, byUser(who, "bidder.submitted", audit.TargetBidderProfile, who.id.String(), nil))
		if approved {
			metadata := map[string]any{"decision": "approve", "previous_status": "pending", "status": "approved", "currency": s.currency,
				"bid_limit_minor": orNil(who.limitMinor)}
			s.audit(decidedAt, byStaff(reviewer, audit.ActionBidderApproved, audit.TargetBidderProfile, who.id.String(), bidderReason, metadata))
			data := map[string]any{"decision": "approved"}
			if who.limitMinor > 0 {
				data["bid_limit_minor"], data["currency"] = who.limitMinor, s.currency
			}
			s.notice(decidedAt, notify.Notice{
				UserID: who.id, Type: notify.BidderApproved, DedupeKey: "approved:" + decidedAt.Format(time.RFC3339Nano),
				Link: "/account/bidder-approval", Data: data,
			})
		}
	}
	if who.seller != "" {
		verified := who.seller == "verified"
		businessName := ""
		if who.sellerType == "dealer" {
			businessName = who.name
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO seller_profiles (user_id, seller_type, legal_name, business_name,
			                             national_id_encrypted, national_id_hmac, national_id_last4,
			                             address_line, city, id_document_asset_id, status, submitted_at,
			                             decided_at, decided_by, decision_reason, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12::timestamptz,
			        CASE WHEN $13::boolean THEN $14::timestamptz END, CASE WHEN $13::boolean THEN $15::uuid END,
			        CASE WHEN $13::boolean THEN $16::text END, $12::timestamptz - interval '20 minutes')`,
			who.id, who.sellerType, who.name, orNil(businessName),
			s.seal(nationalID, "seller_profiles", "national_id", who.id), s.index(secrets.PurposeNationalID, nationalID),
			secrets.Last4(nationalID), homeAddress(who.number), who.city, document, who.seller, submittedAt,
			verified, decidedAt, reviewer.id, sellerReason)
		if err != nil {
			return err
		}
		s.audit(submittedAt, byUser(who, "seller.profile_submitted", audit.TargetSellerProfile, who.id.String(), nil))
		if verified {
			s.audit(decidedAt, byStaff(reviewer, audit.ActionSellerVerified, audit.TargetSellerProfile, who.id.String(), sellerReason, nil))
			s.notice(decidedAt, notify.Notice{
				UserID: who.id, Type: notify.SellerVerified, DedupeKey: "verified:" + decidedAt.Format(time.RFC3339Nano),
				Link: "/selling/profile",
			})
		}
	}
	if who.sellsFor != "" {
		seller := s.accounts[who.sellsFor]
		addedAt := decidedAt.Add(2 * day)
		_, err := tx.Exec(ctx, `
			INSERT INTO seller_team_members (seller_user_id, member_user_id, role, added_at) VALUES ($1, $2, 'agent', $3)`,
			seller.id, who.id, addedAt)
		if err != nil {
			return err
		}
		s.audit(addedAt, byUser(seller, "seller.team_member_added", audit.TargetSellerProfile, seller.id.String(),
			map[string]any{"member_user_id": who.id.String(), "role": "agent"}))
	}
	return nil
}

const (
	bidderReason = "The identity document is legible and its name and number match the application."
	sellerReason = "The identity document is legible and its name and number match the profile."

	payoutBank          = "Demo Bank Limited"
	payoutRequestReason = "First payout destination. The account title matches the seller's name and the bank letter was seen."
	payoutApproveReason = "Checked against the bank letter on file. The account title and the seller are the same person."
)

// insertPayoutDestination records a seller's payout destination and the two-person
// approval that made it active: finance asked, compliance approved. The database
// refuses an active destination without exactly that. Both happened weeks ago, so
// the approval is written with its own times instead of by dualcontrol, which
// stamps the present; the pending request in the staff queue is a real one.
func (s *seeder) insertPayoutDestination(ctx context.Context, tx pgx.Tx, who *account) error {
	finance, compliance := s.accounts["finance"], s.accounts["compliance"]
	requestedAt := who.createdAt.Add(3 * day)
	approvalAt := requestedAt.Add(5 * time.Hour)
	decidedAt := approvalAt.Add(2 * time.Hour)
	iban := demoIBAN(s.deps.Market.Market.Code, who.number)
	who.destination, who.destinationLast4 = uuid.New(), secrets.Last4(iban)

	_, err := tx.Exec(ctx, `
		INSERT INTO payout_destinations (id, seller_user_id, bank_name, account_title, iban_encrypted, iban_hmac, iban_last4,
		                                 requested_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8)`,
		who.destination, who.id, payoutBank, who.name, s.seal(iban, "payout_destinations", "iban", who.destination),
		s.index(secrets.PurposeIBAN, iban), who.destinationLast4, requestedAt)
	if err != nil {
		return err
	}
	// A request is approved while it is open. It is given an expiry in the future
	// for that and its true one, a day after it was made, together with the decision.
	approvalID := uuid.New()
	_, err = tx.Exec(ctx, `
		INSERT INTO dual_approvals (id, action, target_type, target_id, payload, reason, requested_by, requested_at, expires_at)
		VALUES ($1, $2, $3, $4, jsonb_build_object('seller_user_id', $5::text), $6, $7, $8, clock_timestamp() + interval '1 hour')`,
		approvalID, string(dualcontrol.ActionChangePayoutDestination), dualcontrol.TargetPayoutDestination, who.destination,
		who.id.String(), payoutRequestReason, finance.id, approvalAt)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE dual_approvals
		SET status = 'approved', decided_by = $2, decided_at = $3, decision_reason = $4, executed_at = $3, expires_at = $5
		WHERE id = $1`,
		approvalID, compliance.id, decidedAt, payoutApproveReason, approvalAt.Add(dualcontrol.DefaultTTL))
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE payout_destinations SET status = 'active', approval_id = $2, activated_at = $3 WHERE id = $1`,
		who.destination, approvalID, decidedAt)
	if err != nil {
		return err
	}

	destination := who.destination.String()
	s.audit(requestedAt, byUser(who, audit.ActionPayoutDestinationRequested, audit.TargetPayoutDestination, destination,
		map[string]any{"bank_name": payoutBank, "iban_last4": who.destinationLast4}))
	approvalFacts := map[string]any{
		"action": string(dualcontrol.ActionChangePayoutDestination), "target_type": dualcontrol.TargetPayoutDestination,
		"target_id": destination, "seller_user_id": who.id.String(), "iban_last4": who.destinationLast4,
	}
	s.audit(approvalAt, byStaff(finance, audit.ActionApprovalRequested, audit.TargetApproval, approvalID.String(), payoutRequestReason, approvalFacts))
	s.audit(decidedAt, byStaff(compliance, audit.ActionApprovalApproved, audit.TargetApproval, approvalID.String(), payoutApproveReason, approvalFacts))
	s.audit(decidedAt, byStaff(compliance, audit.ActionPayoutDestinationActivated, audit.TargetPayoutDestination, destination, payoutApproveReason,
		map[string]any{
			"approval_id": approvalID.String(), "requested_by": finance.id.String(),
			"seller_user_id": who.id.String(), "iban_last4": who.destinationLast4,
		}))
	s.notice(decidedAt, notify.Notice{
		UserID: who.id, Type: notify.PayoutDestinationDecided, DedupeKey: destination + ":activated", Link: "/selling/payout",
		Data: map[string]any{
			"payout_destination_id": destination, "decision": "activated",
			"iban_last4": who.destinationLast4, "bank_name": payoutBank,
		},
	})
	return nil
}

// dateAssets gives uploads the time they were sent and, for published images, the
// time they were published. It works only while the listing they belong to is not
// frozen, which is when the seed calls it.
func dateAssets(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, sentAt time.Time, publishedAt *time.Time) error {
	_, err := tx.Exec(ctx, `
		UPDATE media_assets
		SET created_at = $2::timestamptz, scanned_at = $2::timestamptz + interval '5 seconds',
		    published_at = CASE WHEN published_at IS NOT NULL THEN $3::timestamptz END
		WHERE id = ANY($1::uuid[])`, ids, sentAt, publishedAt)
	if err != nil {
		return fmt.Errorf("dating uploads: %w", err)
	}
	return nil
}
