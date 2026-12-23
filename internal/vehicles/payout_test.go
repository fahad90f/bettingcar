package vehicles_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// The account number every payout test asks to be paid to. Its electronic form
// must never appear in a response, an audit entry or a job.
const sentinelAccount = "0000001123456702"

func payoutBody(iban string) map[string]any {
	return map[string]any{"bank_name": "Standard Chartered Bank (Pakistan)", "account_title": "Sana Javed", "iban": iban}
}

// spaced writes an IBAN the way a bank statement prints it.
func spaced(iban string) string {
	var groups []string
	for len(iban) > 4 {
		groups, iban = append(groups, iban[:4]), iban[4:]
	}
	return strings.ToLower(strings.Join(append(groups, iban), " "))
}

// decide runs a second-seat decision in a transaction of its own, as the admin
// domain's approval operations do.
func decide(t testing.TB, h *testkit.Harness, fn func(ctx context.Context, tx pgx.Tx) error) error {
	t.Helper()
	ctx := ctxFor(t)
	return pg.InTx(ctx, h.Pool, func(tx pgx.Tx) error { return fn(ctx, tx) })
}

func TestRequestPayoutDestination(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)
	iban := validIBAN(sentinelAccount)

	h.GET(t, "/v1/seller/payout-destination").RequireStatus(t, http.StatusUnauthorized)
	none := seller.GET(t, "/v1/seller/payout-destination").RequireStatus(t, http.StatusOK)
	if at(t, none.JSON, "active") != nil || at(t, none.JSON, "pending") != nil || at(t, none.JSON, "last_rejected") != nil {
		t.Errorf("a seller without a destination: %s", none.Body)
	}

	for name, body := range map[string]map[string]any{
		"wrong check digits": payoutBody("PK00ALDR" + sentinelAccount),
		"not an IBAN":        payoutBody("1234567890123456"),
		"no bank":            {"account_title": "Sana Javed", "iban": iban},
		"short title":        {"bank_name": "Bank", "account_title": "S", "iban": iban},
	} {
		refused := seller.POST(t, "/v1/seller/payout-destination", body)
		if refused.Status != http.StatusBadRequest || refused.Code() != "validation_failed" {
			t.Errorf("%s: got %d %q", name, refused.Status, refused.Code())
		}
		absent(t, "a refused request ("+name+")", refused.Body, sentinelAccount)
	}

	created := seller.POST(t, "/v1/seller/payout-destination", payoutBody(spaced(iban))).RequireStatus(t, http.StatusCreated)
	if str(t, created.JSON, "status") != "pending_approval" || str(t, created.JSON, "iban_last4") != "6702" || at(t, created.JSON, "activated_at") != nil {
		t.Fatalf("the request creates a pending destination: %s", created.Body)
	}
	absent(t, "the new destination", created.Body, iban, sentinelAccount)
	id := uuid.MustParse(str(t, created.JSON, "id"))

	// Only one request waits at a time.
	requireCode(t, seller.POST(t, "/v1/seller/payout-destination", payoutBody(validIBAN("0000009999999999"))),
		http.StatusConflict, "payout_change_pending")

	shown := seller.GET(t, "/v1/seller/payout-destination").RequireStatus(t, http.StatusOK)
	if str(t, shown.JSON, "pending", "id") != id.String() || at(t, shown.JSON, "active") != nil {
		t.Errorf("the request is pending and nothing is active: %s", shown.Body)
	}
	absent(t, "the seller's destinations", shown.Body, iban, sentinelAccount)
	if shown.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", shown.Header.Get("Cache-Control"))
	}

	// At rest: ciphertext bound to the row, a blind index, the last four characters.
	var encrypted, index []byte
	var last4 string
	scan(t, h, `SELECT iban_encrypted, iban_hmac, iban_last4 FROM payout_destinations WHERE id = $1`, []any{id}, &encrypted, &index, &last4)
	if strings.Contains(string(encrypted), sentinelAccount) {
		t.Fatal("the IBAN is stored in clear")
	}
	if plain, err := h.Keyring.Decrypt(encrypted, testkit.FieldAAD("payout_destinations", "iban", id)); err != nil || string(plain) != iban {
		t.Errorf("the IBAN decrypts to %q (%v), want the electronic form", plain, err)
	}
	if string(index) != string(h.Keyring.BlindIndex("iban", iban)) || last4 != "6702" {
		t.Errorf("the blind index or the suffix %q do not match", last4)
	}

	// Audited, and the account holder is told by a notice they cannot switch off.
	if got := auditActions(t, h, "payout_destination", id); !contains(got, "payout_destination.requested") {
		t.Errorf("audit log = %v, want payout_destination.requested", got)
	}
	if notices(t, h, user.ID, "account_security") != 1 {
		t.Error("the account-security notification was not enqueued")
	}
	if n := count(t, h, `SELECT count(*) FROM audit_log WHERE metadata::text LIKE '%' || $1 || '%'`, sentinelAccount); n != 0 {
		t.Errorf("%d audit entries carry the account number", n)
	}
	if n := count(t, h, `SELECT count(*) FROM jobs WHERE payload::text LIKE '%' || $1 || '%'`, sentinelAccount); n != 0 {
		t.Errorf("%d job payloads carry the account number", n)
	}
}

func TestRequestPayoutDestination_NeedsFreshVerification(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)
	body := payoutBody(validIBAN(sentinelAccount))

	// The session proved who it is too long ago.
	exec(t, h, `UPDATE sessions SET reauthenticated_at = now() - interval '11 minutes' WHERE user_id = $1`, user.ID)
	requireCode(t, seller.POST(t, "/v1/seller/payout-destination", body), http.StatusForbidden, "reauth_required")
	exec(t, h, `UPDATE sessions SET reauthenticated_at = NULL WHERE user_id = $1`, user.ID)
	requireCode(t, seller.POST(t, "/v1/seller/payout-destination", body), http.StatusForbidden, "reauth_required")
	if n := count(t, h, `SELECT count(*) FROM payout_destinations WHERE seller_user_id = $1`, user.ID); n != 0 {
		t.Fatalf("a request without fresh verification stored %d destinations", n)
	}
	// Reading stays possible; only the change needs it.
	seller.GET(t, "/v1/seller/payout-destination").RequireStatus(t, http.StatusOK)

	exec(t, h, `UPDATE sessions SET reauthenticated_at = now() WHERE user_id = $1`, user.ID)
	seller.POST(t, "/v1/seller/payout-destination", body).RequireStatus(t, http.StatusCreated)

	// An unverified email address, and a seller profile that was never submitted.
	requireCode(t, h.SignIn(t, h.User(t)).POST(t, "/v1/seller/payout-destination", body), http.StatusForbidden, "verification_required")
	requireCode(t, h.SignIn(t, h.VerifiedUser(t)).POST(t, "/v1/seller/payout-destination", body), http.StatusConflict, "seller_profile_required")
	requireCode(t, seller.POST(t, "/v1/seller/payout-destination", body, testkit.WithoutCSRF()), http.StatusForbidden, "csrf_invalid")
}

// The whole life of a change of payout destination: requested by the seller,
// pending until two different members of staff have agreed, and every step in
// the audit log.
func TestPayoutDestination_TwoPersonApproval(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t, testkit.WithPayoutDestination())
	seller := h.SignIn(t, user)
	previous := user.PayoutDestinationID
	iban := validIBAN(sentinelAccount)

	created := seller.POST(t, "/v1/seller/payout-destination", payoutBody(iban)).RequireStatus(t, http.StatusCreated)
	id := uuid.MustParse(str(t, created.JSON, "id"))
	before := seller.GET(t, "/v1/seller/payout-destination")
	if str(t, before.JSON, "active", "id") != previous.String() || str(t, before.JSON, "pending", "id") != id.String() {
		t.Fatalf("until approval the previous destination stays in force: %s", before.Body)
	}

	// The database refuses an activation that no approval stands behind.
	if _, err := h.Pool.Exec(ctxFor(t), `UPDATE payout_destinations SET status = 'active', activated_at = now() WHERE id = $1`, id); err == nil {
		t.Fatal("a payout destination was activated in SQL without an approval")
	}

	financeUser, complianceUser := h.Staff(t, "finance"), h.Staff(t, "compliance")
	finance, compliance := h.SignIn(t, financeUser), h.SignIn(t, complianceUser)
	path := "/v1/admin/payout-destinations/" + id.String() + "/request-approval"
	reason := map[string]any{"reason": "Account title matches the seller's legal name on her verified profile."}

	// The queue shows the destination waiting for its first seat.
	queue := finance.GET(t, "/v1/admin/payout-destinations?status=pending_approval").RequireStatus(t, http.StatusOK)
	items := list(t, queue.JSON, "items")
	if len(items) != 1 || str(t, items[0], "id") != id.String() || at(t, items[0], "approval") != nil ||
		str(t, items[0], "replaces", "id") != previous.String() || str(t, items[0], "seller", "email") != user.Email ||
		str(t, items[0], "iban_last4") != "6702" {
		t.Fatalf("the queue: %s", queue.Body)
	}
	absent(t, "the staff queue", queue.Body, iban, sentinelAccount)

	requireCode(t, finance.POST(t, path, map[string]any{"reason": "too short"}), http.StatusBadRequest, "validation_failed")
	requireCode(t, finance.POST(t, "/v1/admin/payout-destinations/"+uuid.NewString()+"/request-approval", reason), http.StatusNotFound, "not_found")
	requireCode(t, finance.POST(t, "/v1/admin/payout-destinations/"+previous.String()+"/request-approval", reason),
		http.StatusConflict, "decision_not_applicable")

	// First seat.
	requested := finance.POST(t, path, reason).RequireStatus(t, http.StatusCreated)
	approvalID := uuid.MustParse(str(t, requested.JSON, "id"))
	if str(t, requested.JSON, "action") != "change_payout_destination" || str(t, requested.JSON, "status") != "pending" ||
		str(t, requested.JSON, "target_id") != id.String() || str(t, requested.JSON, "requested_by", "id") != financeUser.ID.String() ||
		at(t, requested.JSON, "can_decide") != false || str(t, requested.JSON, "payout_destination", "status") != "pending_approval" ||
		str(t, requested.JSON, "payout_destination", "approval", "id") != approvalID.String() {
		t.Fatalf("the approval request: %s", requested.Body)
	}
	absent(t, "the approval request", requested.Body, iban, sentinelAccount)
	requireCode(t, finance.POST(t, path, reason), http.StatusConflict, "approval_already_pending")

	// Still pending for the seller: one seat is not two.
	if waiting := seller.GET(t, "/v1/seller/payout-destination"); str(t, waiting.JSON, "active", "id") != previous.String() ||
		str(t, waiting.JSON, "pending", "status") != "pending_approval" {
		t.Errorf("after the first seat the destination is still pending: %s", waiting.Body)
	}

	// The same person cannot take the second seat.
	err := decide(t, h, func(ctx context.Context, tx pgx.Tx) error {
		_, err := h.Deps.Approvals.Approve(ctx, tx, approvalID, financeUser.ID, "Approving my own request.")
		return err
	})
	if !errors.Is(err, dualcontrol.ErrSamePerson) {
		t.Fatalf("the requester approving their own request: %v, want ErrSamePerson", err)
	}
	if status := seller.GET(t, "/v1/seller/payout-destination"); str(t, status.JSON, "pending", "id") != id.String() {
		t.Errorf("a same-person approval changed the destination: %s", status.Body)
	}
	// Nor does the database let one person fill both seats.
	_, err = h.Pool.Exec(ctxFor(t), `
		UPDATE dual_approvals SET status = 'approved', decided_by = requested_by, decided_at = now(), decision_reason = 'self'
		WHERE id = $1`, approvalID)
	if !pg.IsCheckViolation(err, "dual_approvals_distinct_people") {
		t.Errorf("one person in both seats in SQL: %v, want the CHECK constraint", err)
	}

	// Second seat: a different member of staff. Approving and activating are one
	// transaction.
	err = decide(t, h, func(ctx context.Context, tx pgx.Tx) error {
		approved, err := h.Deps.Approvals.Approve(ctx, tx, approvalID, complianceUser.ID, "Confirmed against the bank letter the seller sent.")
		if err == nil && approved.ExecutedAt == nil {
			t.Error("an approved request has been carried out")
		}
		return err
	})
	if err != nil {
		t.Fatalf("the second seat: %v", err)
	}

	after := seller.GET(t, "/v1/seller/payout-destination").RequireStatus(t, http.StatusOK)
	if str(t, after.JSON, "active", "id") != id.String() || at(t, after.JSON, "active", "activated_at") == nil || at(t, after.JSON, "pending") != nil {
		t.Fatalf("after the second seat the new destination is in force: %s", after.Body)
	}
	var previousStatus string
	scan(t, h, `SELECT status FROM payout_destinations WHERE id = $1`, []any{previous}, &previousStatus)
	if previousStatus != "superseded" {
		t.Errorf("the previous destination is %s, want superseded", previousStatus)
	}
	if notices(t, h, user.ID, "payout_destination_decided") != 1 {
		t.Error("the seller was not told that the destination is active")
	}

	// Every step is in the audit log, with who did it.
	destination := auditActions(t, h, "payout_destination", id)
	if !contains(destination, "payout_destination.requested") || !contains(destination, "payout_destination.activated") {
		t.Errorf("audit log of the destination = %v", destination)
	}
	if got := auditActions(t, h, "dual_approval", approvalID); !contains(got, "approval.requested") {
		t.Errorf("audit log of the approval = %v", got)
	}
	var actor uuid.UUID
	var actorReason string
	scan(t, h, `SELECT actor_user_id, reason FROM audit_log WHERE action = 'payout_destination.activated' AND target_id = $1`,
		[]any{id.String()}, &actor, &actorReason)
	if actor != complianceUser.ID || actorReason == "" {
		t.Errorf("the activation is recorded for %s with reason %q, want the approver and their reason", actor, actorReason)
	}
	if n := count(t, h, `SELECT count(*) FROM audit_log WHERE metadata::text LIKE '%' || $1 || '%'`, sentinelAccount); n != 0 {
		t.Errorf("%d audit entries carry the account number", n)
	}

	// The queue after the decision.
	if done := compliance.GET(t, "/v1/admin/payout-destinations?status=active"); len(list(t, done.JSON, "items")) != 1 ||
		str(t, done.JSON, "items", 0, "approval", "status") != "approved" {
		t.Errorf("the active destinations: %s", done.Body)
	}
	requireCode(t, finance.POST(t, path, reason), http.StatusConflict, "decision_not_applicable")
}

func TestPayoutDestination_RejectedApprovalClosesTheRequest(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)
	created := seller.POST(t, "/v1/seller/payout-destination", payoutBody(validIBAN(sentinelAccount))).RequireStatus(t, http.StatusCreated)
	id := uuid.MustParse(str(t, created.JSON, "id"))

	financeUser, complianceUser := h.Staff(t, "finance"), h.Staff(t, "compliance")
	finance := h.SignIn(t, financeUser)
	path := "/v1/admin/payout-destinations/" + id.String() + "/request-approval"
	requested := finance.POST(t, path, map[string]any{"reason": "Please check the account title against the profile."}).
		RequireStatus(t, http.StatusCreated)
	approvalID := uuid.MustParse(str(t, requested.JSON, "id"))

	// The requester cannot reject their own request either.
	err := decide(t, h, func(ctx context.Context, tx pgx.Tx) error {
		_, err := h.Deps.Approvals.Reject(ctx, tx, approvalID, financeUser.ID, "Rejecting my own request.")
		return err
	})
	if !errors.Is(err, dualcontrol.ErrSamePerson) {
		t.Fatalf("the requester rejecting their own request: %v, want ErrSamePerson", err)
	}
	err = decide(t, h, func(ctx context.Context, tx pgx.Tx) error {
		_, err := h.Deps.Approvals.Reject(ctx, tx, approvalID, complianceUser.ID, "The account title does not match the seller's legal name.")
		return err
	})
	if err != nil {
		t.Fatalf("rejecting: %v", err)
	}

	shown := seller.GET(t, "/v1/seller/payout-destination").RequireStatus(t, http.StatusOK)
	if at(t, shown.JSON, "pending") != nil || at(t, shown.JSON, "active") != nil ||
		str(t, shown.JSON, "last_rejected", "id") != id.String() ||
		str(t, shown.JSON, "last_rejected", "rejection_reason") != "The account title does not match the seller's legal name." {
		t.Fatalf("a rejected request is shown as rejected with its reason: %s", shown.Body)
	}
	if got := auditActions(t, h, "payout_destination", id); !contains(got, "payout_destination.rejected") {
		t.Errorf("audit log = %v, want payout_destination.rejected", got)
	}
	if notices(t, h, user.ID, "payout_destination_decided") != 1 {
		t.Error("the seller was not told about the rejection")
	}
	// Reading again does not record or notify twice.
	seller.GET(t, "/v1/seller/payout-destination").RequireStatus(t, http.StatusOK)
	h.RunJobs(t)
	if n := count(t, h, `SELECT count(*) FROM audit_log WHERE action = 'payout_destination.rejected' AND target_id = $1`, id.String()); n != 1 {
		t.Errorf("the rejection is recorded %d times", n)
	}

	// The closed request cannot be put forward again; a new one can be made.
	requireCode(t, finance.POST(t, path, map[string]any{"reason": "Trying the rejected destination again."}),
		http.StatusConflict, "decision_not_applicable")
	seller.POST(t, "/v1/seller/payout-destination", payoutBody(validIBAN("0000004444333322"))).RequireStatus(t, http.StatusCreated)
}

func TestPayoutDestination_StaffAccess(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedSeller(t)
	seller := h.SignIn(t, user)
	created := seller.POST(t, "/v1/seller/payout-destination", payoutBody(validIBAN(sentinelAccount))).RequireStatus(t, http.StatusCreated)
	path := "/v1/admin/payout-destinations/" + str(t, created.JSON, "id") + "/request-approval"
	reason := map[string]any{"reason": "Account title matches the seller's legal name."}

	h.GET(t, "/v1/admin/payout-destinations").RequireStatus(t, http.StatusUnauthorized)
	h.POST(t, path, reason).RequireStatus(t, http.StatusUnauthorized)
	// The seller, another member, and staff whose role has nothing to do with payouts.
	for name, client := range map[string]*testkit.Client{
		"the seller":      seller,
		"another member":  h.SignIn(t, h.VerifiedSeller(t)),
		"a reviewer":      h.SignIn(t, h.Staff(t, "reviewer")),
		"auction manager": h.SignIn(t, h.Staff(t, "auction_manager")),
		"support":         h.SignIn(t, h.Staff(t, "support")),
	} {
		if got := client.GET(t, "/v1/admin/payout-destinations"); got.Status != http.StatusForbidden || got.Code() != "forbidden" {
			t.Errorf("%s listing payout destinations: %d %q", name, got.Status, got.Code())
		}
		if got := client.POST(t, path, reason); got.Status != http.StatusForbidden || got.Code() != "forbidden" {
			t.Errorf("%s requesting approval: %d %q", name, got.Status, got.Code())
		}
	}
	// The second seat's role reads the queue but cannot take the first seat.
	compliance := h.SignIn(t, h.Staff(t, "compliance"))
	compliance.GET(t, "/v1/admin/payout-destinations").RequireStatus(t, http.StatusOK)
	requireCode(t, compliance.POST(t, path, reason), http.StatusForbidden, "forbidden")
	requireCode(t, h.SignIn(t, h.Staff(t, "finance")).GET(t, "/v1/admin/payout-destinations?status=nonsense"), http.StatusBadRequest, "validation_failed")

	// A staff session that has not passed its second factor is told so.
	financeUser := h.Staff(t, "finance")
	finance := h.SignIn(t, financeUser)
	exec(t, h, `UPDATE sessions SET mfa_verified_at = NULL, mfa_method = NULL WHERE user_id = $1`, financeUser.ID)
	requireCode(t, finance.GET(t, "/v1/admin/payout-destinations"), http.StatusForbidden, "mfa_required")
	requireCode(t, finance.POST(t, path, reason), http.StatusForbidden, "mfa_required")

	// Another seller never sees this destination among their own.
	if theirs := h.SignIn(t, h.VerifiedSeller(t)).GET(t, "/v1/seller/payout-destination"); at(t, theirs.JSON, "pending") != nil {
		t.Errorf("another seller sees this seller's destination: %s", theirs.Body)
	}
}

// A member of finance who is also a seller takes no seat in the approval of
// their own bank account.
func TestPayoutDestination_OwnDestinationIsNotTheirsToApprove(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	financeUser := h.Staff(t, "finance")
	exec(t, h, `INSERT INTO seller_profiles (user_id, status, submitted_at) VALUES ($1, 'pending', now())`, financeUser.ID)
	finance := h.SignIn(t, financeUser)
	created := finance.POST(t, "/v1/seller/payout-destination", payoutBody(validIBAN(sentinelAccount))).RequireStatus(t, http.StatusCreated)
	requireCode(t, finance.POST(t, "/v1/admin/payout-destinations/"+str(t, created.JSON, "id")+"/request-approval",
		map[string]any{"reason": "It is my own account, so it must be right."}), http.StatusForbidden, "forbidden")
}
