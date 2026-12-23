package admin_test

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

func approvalPath(approval dualcontrol.Approval, action string) string {
	path := "/v1/admin/approvals/" + approval.ID.String()
	if action != "" {
		path += "/" + action
	}
	return path
}

func approvalStatus(t testing.TB, h *testkit.Harness, approval dualcontrol.Approval) string {
	t.Helper()
	return scalar[string](t, h, `SELECT status FROM dual_approvals WHERE id = $1`, approval.ID)
}

var decisionBody = map[string]any{"reason": reason}

func TestListAndGetApprovals(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	installExecutors(t, h)

	// A seller who is already paid to one account asks to be paid to another.
	seller := h.VerifiedSeller(t, testkit.WithPayoutDestination())
	destination := pendingPayout(t, h, seller)
	financeOfficer := h.Staff(t, authz.RoleFinance)
	cancellation, manager := cancellationRequest(t, h)
	payoutRequest := requestApproval(t, h, dualcontrol.ActionChangePayoutDestination, destination.ID, financeOfficer)
	rejected, _ := cancellationRequest(t, h)
	compliance := h.SignIn(t, h.Staff(t, authz.RoleCompliance))
	compliance.POST(t, approvalPath(rejected, "reject"), decisionBody).RequireStatus(t, http.StatusOK)

	ids := func(response *testkit.Response) []string {
		var out []string
		for _, item := range items(t, response) {
			out = append(out, item["id"].(string))
		}
		return out
	}
	same := func(got []string, want ...dualcontrol.Approval) bool {
		if len(got) != len(want) {
			return false
		}
		for i := range got {
			if got[i] != want[i].ID.String() {
				return false
			}
		}
		return true
	}

	t.Run("the queue, newest first, with what each request is about", func(t *testing.T) {
		// The fixture's own activation of the seller's first destination is in
		// the table too, as an approved request.
		list := compliance.GET(t, "/v1/admin/approvals?status=pending").RequireStatus(t, http.StatusOK)
		if got := ids(list); !same(got, payoutRequest, cancellation) {
			t.Fatalf("pending requests = %v, want the payout request and then the cancellation", got)
		}
		payoutItem, cancelItem := items(t, list)[0], items(t, list)[1]

		lot, _ := cancelItem["auction"].(map[string]any)
		if cancelItem["action"] != "cancel_live_auction" || cancelItem["target_type"] != "auction" ||
			lot["auction_id"] != cancellation.TargetID.String() || lot["status"] != "live" || cancelItem["payout_destination"] != nil {
			t.Errorf("the cancellation = %v, want it to name its live lot and no payout destination", cancelItem)
		}
		if by, _ := cancelItem["requested_by"].(map[string]any); by["id"] != manager.ID.String() || by["display_name"] != manager.DisplayName {
			t.Errorf("requested_by = %v, want the auction manager", cancelItem["requested_by"])
		}
		if cancelItem["status"] != "pending" || cancelItem["decided_by"] != nil || cancelItem["executed_at"] != nil || cancelItem["can_decide"] != true {
			t.Errorf("the cancellation = %v, want it pending and decidable by compliance", cancelItem)
		}

		account, _ := payoutItem["payout_destination"].(map[string]any)
		if payoutItem["auction"] != nil || account["id"] != destination.ID.String() || account["status"] != "pending_approval" ||
			account["iban_last4"] != destination.IBAN[len(destination.IBAN)-4:] {
			t.Errorf("the payout request = %v, want its pending destination by its last four characters", payoutItem)
		}
		if owner, _ := account["seller"].(map[string]any); owner["id"] != seller.ID.String() {
			t.Errorf("payout_destination.seller = %v, want the seller", account["seller"])
		}
		if ref, _ := account["approval"].(map[string]any); ref["id"] != payoutRequest.ID.String() || ref["status"] != "pending" {
			t.Errorf("payout_destination.approval = %v, want this request", account["approval"])
		}
		if replaces, _ := account["replaces"].(map[string]any); replaces["id"] != seller.PayoutDestinationID.String() || replaces["status"] != "active" {
			t.Errorf("payout_destination.replaces = %v, want the seller's active destination", account["replaces"])
		}
		// The account number is stored encrypted and never leaves in full.
		if strings.Contains(string(list.Body), destination.IBAN) || strings.Contains(string(list.Body), destination.IBAN[4:]) {
			t.Errorf("the response carries the account number: %s", list.Body)
		}
	})

	t.Run("filters and pages", func(t *testing.T) {
		if got := ids(compliance.GET(t, "/v1/admin/approvals?status=rejected").RequireStatus(t, http.StatusOK)); !same(got, rejected) {
			t.Errorf("rejected requests = %v, want the one that was rejected", got)
		}
		byAction := compliance.GET(t, "/v1/admin/approvals?action=cancel_live_auction").RequireStatus(t, http.StatusOK)
		if got := ids(byAction); !same(got, rejected, cancellation) {
			t.Errorf("cancellation requests = %v, want both, newest first", got)
		}
		second := compliance.GET(t, "/v1/admin/approvals?action=cancel_live_auction&page=2&page_size=1").RequireStatus(t, http.StatusOK)
		page := object(t, second)["page"].(map[string]any)
		if got := ids(second); !same(got, cancellation) || number(t, page["total"]) != 2 {
			t.Errorf("page 2 = %v of %v, want the older cancellation of two", got, page)
		}
		beyond := compliance.GET(t, "/v1/admin/approvals?action=cancel_live_auction&page=5&page_size=1").RequireStatus(t, http.StatusOK)
		if page := object(t, beyond)["page"].(map[string]any); len(items(t, beyond)) != 0 || number(t, page["total"]) != 2 {
			t.Errorf("a page past the end = %s, want no items and the true total", beyond.Body)
		}
		for _, query := range []string{"status=open", "action=delete_bids", "page=0", "page_size=500"} {
			requireProblem(t, compliance.GET(t, "/v1/admin/approvals?"+query), http.StatusBadRequest, "validation_failed")
		}
	})

	t.Run("a session sees the requests of the actions it has a seat in", func(t *testing.T) {
		managerList := h.SignIn(t, manager).GET(t, "/v1/admin/approvals?status=pending").RequireStatus(t, http.StatusOK)
		if got := ids(managerList); !same(got, cancellation) {
			t.Errorf("the auction manager sees %v, want only the cancellation", got)
		}
		// Whoever asked cannot decide; whoever only holds the asking seat cannot either.
		if items(t, managerList)[0]["can_decide"] != false {
			t.Errorf("can_decide is true for the person who made the request")
		}
		financeList := h.SignIn(t, financeOfficer).GET(t, "/v1/admin/approvals?status=pending").RequireStatus(t, http.StatusOK)
		if got := ids(financeList); !same(got, payoutRequest) || items(t, financeList)[0]["can_decide"] != false {
			t.Errorf("finance sees %s, want only its payout request, which it cannot decide", financeList.Body)
		}
	})

	t.Run("one request", func(t *testing.T) {
		got := object(t, compliance.GET(t, approvalPath(payoutRequest, "")).RequireStatus(t, http.StatusOK))
		if got["id"] != payoutRequest.ID.String() || got["reason"] != payoutRequest.Reason || got["can_decide"] != true {
			t.Errorf("approval = %v", got)
		}
		done := object(t, compliance.GET(t, approvalPath(rejected, "")).RequireStatus(t, http.StatusOK))
		if done["status"] != "rejected" || done["can_decide"] != false || done["decision_reason"] != reason || done["executed_at"] != nil {
			t.Errorf("the rejected request = %v", done)
		}
		requireProblem(t, compliance.GET(t, "/v1/admin/approvals/"+uuid.NewString()), http.StatusNotFound, "not_found")
		requireProblem(t, compliance.GET(t, "/v1/admin/approvals/latest"), http.StatusBadRequest, "validation_failed")
	})
}

func TestApproveCarriesTheActionOut(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	doubles := installExecutors(t, h)
	officer := h.Staff(t, authz.RoleCompliance)
	compliance := h.SignIn(t, officer)

	t.Run("a live cancellation", func(t *testing.T) {
		approval, manager := cancellationRequest(t, h)
		lot := h.LoadAuction(t, approval.TargetID)
		got := object(t, compliance.POST(t, approvalPath(approval, "approve"), decisionBody).RequireStatus(t, http.StatusOK))

		if got["status"] != "approved" || got["executed_at"] == nil || got["decided_at"] == nil ||
			got["decision_reason"] != reason || got["can_decide"] != false {
			t.Errorf("approval = %v, want it approved and executed with the reason", got)
		}
		if by, _ := got["decided_by"].(map[string]any); by["id"] != officer.ID.String() {
			t.Errorf("decided_by = %v, want the compliance officer", got["decided_by"])
		}
		if doubles.cancelInstalled && doubles.cancelCalls.Load() != 1 {
			t.Errorf("the executor ran %d times, want exactly once", doubles.cancelCalls.Load())
		}
		entry := requireAudit(t, h, "approval.approved", approval.ID.String(), officer, reason)
		if entry.Metadata["action"] != "cancel_live_auction" || entry.Metadata["target_id"] != approval.TargetID.String() ||
			entry.Metadata["requested_by"] != manager.ID.String() || entry.Metadata["requester_notice"] != "captured" {
			t.Errorf("audit metadata = %v", entry.Metadata)
		}

		// The person who asked is told, by name of the lot and not of anybody's bank.
		var to, subject, body string
		if err := h.Pool.QueryRow(testContext(t), `
			SELECT to_address, subject, body_text FROM email_messages
			WHERE template = 'approval_decided' AND dedupe_key = $1`, "approval_decided:"+approval.ID.String()).
			Scan(&to, &subject, &body); err != nil {
			t.Fatalf("the requester's email: %v", err)
		}
		wantLot := fmt.Sprintf("Lot %03d", lot.LotNumber)
		if to != manager.Email || !strings.Contains(subject, wantLot) || !strings.Contains(subject, "approved") ||
			!strings.Contains(body, reason) || !strings.Contains(body, officer.DisplayName) {
			t.Errorf("the email to %s: %q / %q, want the decision on %s with its reason", to, subject, body, wantLot)
		}
	})

	t.Run("a payout destination", func(t *testing.T) {
		seller := h.VerifiedSeller(t)
		destination := pendingPayout(t, h, seller)
		approval := requestApproval(t, h, dualcontrol.ActionChangePayoutDestination, destination.ID, h.Staff(t, authz.RoleFinance))
		got := object(t, compliance.POST(t, approvalPath(approval, "approve"), decisionBody).RequireStatus(t, http.StatusOK))

		account, _ := got["payout_destination"].(map[string]any)
		if got["status"] != "approved" || account["status"] != "active" || account["activated_at"] == nil {
			t.Errorf("approval = %v, want the destination active in the same answer", got)
		}
		if status := scalar[string](t, h, `SELECT status FROM payout_destinations WHERE id = $1`, destination.ID); status != "active" {
			t.Errorf("the destination is %s after the approval, want active", status)
		}
		body := scalar[string](t, h, `SELECT body_text FROM email_messages WHERE dedupe_key = $1`, "approval_decided:"+approval.ID.String())
		if strings.Contains(body, destination.IBAN[len(destination.IBAN)-4:]) || strings.Contains(body, "Test Bank") {
			t.Errorf("the requester's email carries payout details: %q", body)
		}
	})

	t.Run("what is sent is checked", func(t *testing.T) {
		approval, _ := cancellationRequest(t, h)
		for name, body := range map[string]any{
			"no reason":        map[string]any{},
			"a short reason":   map[string]any{"reason": "ok"},
			"an unknown field": map[string]any{"reason": reason, "force": true},
		} {
			requireStatus(t, name, compliance.POST(t, approvalPath(approval, "approve"), body), http.StatusBadRequest)
		}
		requireProblem(t, compliance.POST(t, "/v1/admin/approvals/"+uuid.NewString()+"/approve", decisionBody),
			http.StatusNotFound, "not_found")
		if status := approvalStatus(t, h, approval); status != "pending" {
			t.Errorf("the request is %s after invalid approvals, want pending", status)
		}
	})
}

// TestApprovalNeedsTwoPeople: the second seat is a different person, whatever that
// person's roles. An admin holds both permissions and still cannot fill both seats.
func TestApprovalNeedsTwoPeople(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	doubles := installExecutors(t, h)

	admin := h.Staff(t, authz.RoleAdmin)
	both := h.Staff(t, authz.RoleAuctionManager, authz.RoleCompliance)
	for name, requester := range map[string]testkit.User{
		"an admin":                     admin,
		"a holder of both permissions": both,
	} {
		t.Run(name, func(t *testing.T) {
			approval := requestApproval(t, h, dualcontrol.ActionCancelLiveAuction, liveAuction(t, h).ID, requester)
			client := h.SignIn(t, requester)
			calls := doubles.cancelCalls.Load()

			requireProblem(t, client.POST(t, approvalPath(approval, "approve"), decisionBody), http.StatusConflict, "same_person_approval")
			requireProblem(t, client.POST(t, approvalPath(approval, "reject"), decisionBody), http.StatusConflict, "same_person_approval")
			if got := object(t, client.GET(t, approvalPath(approval, "")).RequireStatus(t, http.StatusOK)); got["can_decide"] != false {
				t.Errorf("can_decide is true for the person who made the request")
			}
			if status := approvalStatus(t, h, approval); status != "pending" {
				t.Errorf("the request is %s, want it still pending", status)
			}
			if doubles.cancelCalls.Load() != calls {
				t.Errorf("the executor ran for an approval by the requester")
			}
			if n := len(auditEntries(t, h, "approval.approved", approval.ID.String())); n != 0 {
				t.Errorf("an approval by the requester was audited as given")
			}

			// The database refuses the same person in both seats to any code path.
			_, err := h.Pool.Exec(testContext(t), `
				UPDATE dual_approvals SET status = 'approved', decided_by = requested_by, decided_at = now()
				WHERE id = $1`, approval.ID)
			if err == nil {
				t.Fatal("the database accepted the requester as the approver")
			}

			// A second person, even with the very same roles, can.
			second := h.SignIn(t, h.Staff(t, requester.Roles...))
			second.POST(t, approvalPath(approval, "approve"), decisionBody).RequireStatus(t, http.StatusOK)
		})
	}

	t.Run("the requester without the deciding permission", func(t *testing.T) {
		approval, manager := cancellationRequest(t, h)
		client := h.SignIn(t, manager)
		requireProblem(t, client.POST(t, approvalPath(approval, "approve"), decisionBody), http.StatusForbidden, "forbidden")
		requireProblem(t, client.POST(t, approvalPath(approval, "reject"), decisionBody), http.StatusForbidden, "forbidden")
	})
}

func TestApproveNeedsFreshVerification(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	doubles := installExecutors(t, h)
	officer := h.Staff(t, authz.RoleCompliance)
	approval, _ := cancellationRequest(t, h)

	stale := h.SignIn(t, officer)
	staleVerification(t, h, officer)
	requireProblem(t, stale.POST(t, approvalPath(approval, "approve"), decisionBody), http.StatusForbidden, "reauth_required")
	if status := approvalStatus(t, h, approval); status != "pending" || doubles.cancelCalls.Load() != 0 {
		t.Fatalf("the request is %s after %d executor runs, want pending and none", status, doubles.cancelCalls.Load())
	}
	// Reading and rejecting change nothing that needs the proof.
	stale.GET(t, approvalPath(approval, "")).RequireStatus(t, http.StatusOK)

	// Having proved who they are again, the same person approves.
	h.SignIn(t, officer).POST(t, approvalPath(approval, "approve"), decisionBody).RequireStatus(t, http.StatusOK)

	other, _ := cancellationRequest(t, h)
	stale.POST(t, approvalPath(other, "reject"), decisionBody).RequireStatus(t, http.StatusOK)
}

func TestExpiredApprovalCannotBeDecided(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	doubles := installExecutors(t, h)
	compliance := h.SignIn(t, h.Staff(t, authz.RoleCompliance))
	approval, manager := cancellationRequest(t, h)
	// Nobody decided in time, and the sweeper has not come round yet.
	exec(t, h, `UPDATE dual_approvals SET expires_at = now() - interval '1 second' WHERE id = $1`, approval.ID)

	// It already reads as expired, before anything has marked it.
	if got := object(t, compliance.GET(t, approvalPath(approval, "")).RequireStatus(t, http.StatusOK)); got["status"] != "expired" || got["can_decide"] != false {
		t.Errorf("approval = %v, want it shown as expired and not decidable", got)
	}
	list := compliance.GET(t, "/v1/admin/approvals?status=expired").RequireStatus(t, http.StatusOK)
	if rows := items(t, list); len(rows) != 1 || rows[0]["id"] != approval.ID.String() {
		t.Errorf("expired requests = %s, want this one", list.Body)
	}
	if rows := items(t, compliance.GET(t, "/v1/admin/approvals?status=pending").RequireStatus(t, http.StatusOK)); len(rows) != 0 {
		t.Errorf("an expired request is still listed as pending: %v", rows)
	}

	requireProblem(t, compliance.POST(t, approvalPath(approval, "approve"), decisionBody), http.StatusConflict, "approval_expired")
	if status := approvalStatus(t, h, approval); status != "expired" {
		t.Errorf("the request is stored as %s after the refused approval, want expired", status)
	}
	if doubles.cancelCalls.Load() != 0 {
		t.Errorf("the executor ran for an expired request")
	}
	expiries := auditEntries(t, h, "approval.expired", approval.ID.String())
	if len(expiries) != 1 || expiries[0].ActorKind != "system" || expiries[0].Metadata["requested_by"] != manager.ID.String() {
		t.Errorf("audit entries of the expiry = %+v, want one by the system", expiries)
	}

	// There is nothing left to approve, reject or withdraw, and nothing more to record.
	requireProblem(t, compliance.POST(t, approvalPath(approval, "approve"), decisionBody), http.StatusConflict, "approval_expired")
	requireProblem(t, compliance.POST(t, approvalPath(approval, "reject"), decisionBody), http.StatusConflict, "approval_expired")
	requireProblem(t, h.SignIn(t, manager).POST(t, approvalPath(approval, "withdraw"), decisionBody), http.StatusConflict, "approval_expired")
	if n := len(auditEntries(t, h, "approval.expired", approval.ID.String())); n != 1 {
		t.Errorf("%d audit entries of the expiry after more attempts, want still one", n)
	}
	for _, action := range []string{"approval.approved", "approval.rejected", "approval.withdrawn"} {
		if n := len(auditEntries(t, h, action, approval.ID.String())); n != 0 {
			t.Errorf("an expired request has %d %s entries", n, action)
		}
	}
}

func TestRejectAndWithdrawApprovals(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	doubles := installExecutors(t, h)
	officer := h.Staff(t, authz.RoleCompliance)
	compliance := h.SignIn(t, officer)

	t.Run("a rejected request is closed for good", func(t *testing.T) {
		approval, manager := cancellationRequest(t, h)
		got := object(t, compliance.POST(t, approvalPath(approval, "reject"), decisionBody).RequireStatus(t, http.StatusOK))
		if got["status"] != "rejected" || got["executed_at"] != nil || got["decision_reason"] != reason {
			t.Errorf("approval = %v, want it rejected and not executed", got)
		}
		entry := requireAudit(t, h, "approval.rejected", approval.ID.String(), officer, reason)
		if entry.Metadata["requester_notice"] != "captured" {
			t.Errorf("audit metadata = %v, want the notice to the requester", entry.Metadata)
		}
		subject := scalar[string](t, h, `SELECT subject FROM email_messages WHERE dedupe_key = $1`, "approval_decided:"+approval.ID.String())
		to := scalar[string](t, h, `SELECT to_address FROM email_messages WHERE dedupe_key = $1`, "approval_decided:"+approval.ID.String())
		if to != manager.Email || !strings.Contains(subject, "rejected") {
			t.Errorf("the email to %s says %q, want the rejection to the requester", to, subject)
		}

		// Nobody can approve it afterwards, however fresh their verification.
		later := h.SignIn(t, h.Staff(t, authz.RoleCompliance))
		requireProblem(t, later.POST(t, approvalPath(approval, "approve"), decisionBody), http.StatusConflict, "approval_not_pending")
		requireProblem(t, later.POST(t, approvalPath(approval, "reject"), decisionBody), http.StatusConflict, "approval_not_pending")
		requireProblem(t, h.SignIn(t, manager).POST(t, approvalPath(approval, "withdraw"), decisionBody), http.StatusConflict, "approval_not_pending")
		if doubles.cancelCalls.Load() != 0 || approvalStatus(t, h, approval) != "rejected" {
			t.Errorf("the rejected request is %s after %d executor runs", approvalStatus(t, h, approval), doubles.cancelCalls.Load())
		}
		if n := len(auditEntries(t, h, "approval.approved", approval.ID.String())); n != 0 {
			t.Errorf("a rejected request was audited as approved")
		}
	})

	t.Run("only the person who asked takes a request back", func(t *testing.T) {
		approval, manager := cancellationRequest(t, h)
		colleague := h.SignIn(t, h.Staff(t, authz.RoleAuctionManager))
		requireProblem(t, colleague.POST(t, approvalPath(approval, "withdraw"), decisionBody), http.StatusForbidden, "forbidden")
		requireProblem(t, h.SignIn(t, h.Staff(t, authz.RoleAdmin)).POST(t, approvalPath(approval, "withdraw"), decisionBody),
			http.StatusForbidden, "forbidden")
		if status := approvalStatus(t, h, approval); status != "pending" {
			t.Fatalf("the request is %s after refused withdrawals, want pending", status)
		}

		emails := scalar[int](t, h, `SELECT count(*) FROM email_messages`)
		got := object(t, h.SignIn(t, manager).POST(t, approvalPath(approval, "withdraw"), decisionBody).RequireStatus(t, http.StatusOK))
		if got["status"] != "withdrawn" || got["decided_by"] != nil || got["decided_at"] == nil || got["decision_reason"] != reason || got["executed_at"] != nil {
			t.Errorf("approval = %v, want it withdrawn with the reason and no decider", got)
		}
		requireAudit(t, h, "approval.withdrawn", approval.ID.String(), manager, reason)
		if after := scalar[int](t, h, `SELECT count(*) FROM email_messages`); after != emails {
			t.Errorf("a withdrawal queued %d emails: the requester needs no telling", after-emails)
		}
		requireProblem(t, compliance.POST(t, approvalPath(approval, "approve"), decisionBody), http.StatusConflict, "approval_not_pending")
		requireProblem(t, colleague.POST(t, approvalPath(approval, "withdraw"), decisionBody), http.StatusForbidden, "forbidden")
	})
}

// TestConcurrentApprovalsRunTheActionOnce: two different approvers approve the same
// request at the same moment. One of them carries the action out; the other is told
// that the request is no longer pending.
func TestConcurrentApprovalsRunTheActionOnce(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	doubles := installExecutors(t, h)

	const rounds = 8
	for round := range rounds {
		approval, _ := cancellationRequest(t, h)
		approvers := []*testkit.Client{
			h.SignIn(t, h.Staff(t, authz.RoleCompliance)),
			h.SignIn(t, h.Staff(t, authz.RoleAdmin)),
			h.SignIn(t, h.Staff(t, authz.RoleCompliance)),
		}
		calls := doubles.cancelCalls.Load()

		responses := make([]*testkit.Response, len(approvers))
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i, client := range approvers {
			wg.Go(func() {
				<-start
				responses[i] = client.POST(t, approvalPath(approval, "approve"), decisionBody)
			})
		}
		close(start)
		wg.Wait()

		approved := 0
		for _, response := range responses {
			switch {
			case response.Status == http.StatusOK:
				approved++
			case response.Status == http.StatusConflict && response.Code() == "approval_not_pending":
			default:
				t.Fatalf("round %d: an approver got %d %q\n%s", round, response.Status, response.Code(), response.Body)
			}
		}
		if approved != 1 {
			t.Fatalf("round %d: %d approvals succeeded, want exactly one", round, approved)
		}
		if doubles.cancelInstalled {
			if ran := doubles.cancelCalls.Load() - calls; ran != 1 {
				t.Fatalf("round %d: the executor ran %d times, want exactly once", round, ran)
			}
		}
		if n := len(auditEntries(t, h, "approval.approved", approval.ID.String())); n != 1 {
			t.Fatalf("round %d: %d audit entries of the approval, want exactly one", round, n)
		}
		if n := scalar[int](t, h, `SELECT count(*) FROM email_messages WHERE dedupe_key = $1`, "approval_decided:"+approval.ID.String()); n != 1 {
			t.Fatalf("round %d: the requester was told %d times, want once", round, n)
		}
	}
}

// TestApprovalThatCannotBeCarriedOut: when the action is no longer possible the
// approval is not recorded either. The request stays pending, to be rejected.
func TestApprovalThatCannotBeCarriedOut(t *testing.T) {
	t.Parallel()

	t.Run("the executor declines", func(t *testing.T) {
		h := testkit.NewApp(t)
		doubles := installExecutors(t, h)
		if !doubles.cancelInstalled {
			t.Skip("the bidding domain's executor is registered in this build; this test needs a stand-in it can steer")
		}
		officer := h.Staff(t, authz.RoleCompliance)
		compliance := h.SignIn(t, officer)
		approval, _ := cancellationRequest(t, h)

		doubles.refuseCancel.Store(true)
		refused := compliance.POST(t, approvalPath(approval, "approve"), decisionBody)
		requireProblem(t, refused, http.StatusConflict, "approval_not_executable")
		if detail, _ := object(t, refused)["detail"].(string); !strings.Contains(detail, "The auction has already closed.") {
			t.Errorf("detail = %q, want the executor's own words", detail)
		}
		var decidedBy *uuid.UUID
		if err := h.Pool.QueryRow(testContext(t), `SELECT decided_by FROM dual_approvals WHERE id = $1`, approval.ID).Scan(&decidedBy); err != nil {
			t.Fatal(err)
		}
		if status := approvalStatus(t, h, approval); status != "pending" || decidedBy != nil {
			t.Errorf("the request is %s (decided by %v) after the executor declined, want pending and undecided", status, decidedBy)
		}
		if n := len(auditEntries(t, h, "approval.approved", approval.ID.String())); n != 0 {
			t.Errorf("an approval that was not carried out was audited as given")
		}
		if n := scalar[int](t, h, `SELECT count(*) FROM email_messages WHERE dedupe_key = $1`, "approval_decided:"+approval.ID.String()); n != 0 {
			t.Errorf("the requester was told of an approval that did not happen")
		}

		// Still pending: it can be rejected, as the contract advises.
		compliance.POST(t, approvalPath(approval, "reject"), decisionBody).RequireStatus(t, http.StatusOK)
	})

	t.Run("nothing is registered to carry the action out", func(t *testing.T) {
		h := testkit.NewApp(t)
		if !executorMissing(t, h, dualcontrol.ActionCancelLiveAuction) {
			t.Skip("the bidding domain's executor is registered in this build")
		}
		manager := h.Staff(t, authz.RoleAuctionManager)
		id := uuid.New()
		exec(t, h, `
			INSERT INTO dual_approvals (id, action, target_type, target_id, reason, requested_by, expires_at)
			VALUES ($1, 'cancel_live_auction', 'auction', $2, 'The seller reports collision damage.', $3, now() + interval '1 day')`,
			id, liveAuction(t, h).ID, manager.ID)
		compliance := h.SignIn(t, h.Staff(t, authz.RoleCompliance))
		refused := compliance.POST(t, "/v1/admin/approvals/"+id.String()+"/approve", decisionBody)
		requireProblem(t, refused, http.StatusConflict, "approval_not_executable")
		if status := scalar[string](t, h, `SELECT status FROM dual_approvals WHERE id = $1`, id); status != "pending" {
			t.Errorf("the request is %s, want it still pending", status)
		}
	})
}
