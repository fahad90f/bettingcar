package admin_test

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// attempt is one operation as the access test calls it.
type attempt struct {
	method string
	path   string
	body   any
	// success is the status the operation answers the right caller with.
	success int
	// public marks the one operation that needs no session at all.
	public bool
	// allowed is the member of staff the operation must succeed for: the right
	// role and, where the operation is tied to a person, the right person.
	allowed testkit.User
	// refusedRole is a staff role whose permissions do not open the operation,
	// chosen as close to the right one as the role table allows. It is empty for
	// the operation every staff role may call.
	refusedRole string
}

// adminOperations has one entry for every operation tagged `admin` in the
// contract. Each builds the records its operation needs and says who may call it.
// TestEveryAdminOperationIsGuarded fails for an operation of the tag that has no
// entry here, so a new operation cannot be added without saying who it is for.
var adminOperations = map[string]func(t *testing.T, h *testkit.Harness) attempt{
	"getAdminOverview": func(t *testing.T, h *testkit.Harness) attempt {
		// Every member of staff may read the overview; what it shows them differs.
		return attempt{method: http.MethodGet, path: "/v1/admin/overview", success: http.StatusOK,
			allowed: h.Staff(t, authz.RoleReviewer)}
	},
	"listAdminCases": func(t *testing.T, h *testkit.Harness) attempt {
		return attempt{method: http.MethodGet, path: "/v1/admin/cases", success: http.StatusOK,
			allowed: h.Staff(t, authz.RoleSupport), refusedRole: authz.RoleReviewer}
	},
	"getAdminCase": func(t *testing.T, h *testkit.Harness) attempt {
		c := openCase(t, h, casework.OpenInput{Type: casework.TypeSupportRequest})
		return attempt{method: http.MethodGet, path: "/v1/admin/cases/" + c.ID.String(), success: http.StatusOK,
			allowed: h.Staff(t, authz.RoleSupport), refusedRole: authz.RoleReviewer}
	},
	"addAdminCaseEvent": func(t *testing.T, h *testkit.Harness) attempt {
		c := openCase(t, h, casework.OpenInput{Type: casework.TypeSupportRequest})
		return attempt{method: http.MethodPost, path: "/v1/admin/cases/" + c.ID.String() + "/events",
			body:    map[string]any{"body": "Asked the reviewer to look at the photographs.", "visible_to_parties": false},
			success: http.StatusCreated, allowed: h.Staff(t, authz.RoleSupport), refusedRole: authz.RoleReviewer}
	},
	"assignAdminCase": func(t *testing.T, h *testkit.Harness) attempt {
		c := openCase(t, h, casework.OpenInput{Type: casework.TypeSupportRequest})
		supporter := h.Staff(t, authz.RoleSupport)
		return attempt{method: http.MethodPost, path: "/v1/admin/cases/" + c.ID.String() + "/assign",
			body:    map[string]any{"assignee_id": supporter.ID, "reason": reason},
			success: http.StatusOK, allowed: supporter, refusedRole: authz.RoleReviewer}
	},
	"setAdminCaseStatus": func(t *testing.T, h *testkit.Harness) attempt {
		c := openCase(t, h, casework.OpenInput{Type: casework.TypeSupportRequest})
		return attempt{method: http.MethodPost, path: "/v1/admin/cases/" + c.ID.String() + "/status",
			body:    map[string]any{"status": "in_review", "reason": reason},
			success: http.StatusOK, allowed: h.Staff(t, authz.RoleSupport), refusedRole: authz.RoleReviewer}
	},
	"resolveAdminCase": func(t *testing.T, h *testkit.Harness) attempt {
		c := openCase(t, h, casework.OpenInput{Type: casework.TypeSupportRequest})
		return attempt{method: http.MethodPost, path: "/v1/admin/cases/" + c.ID.String() + "/resolve",
			body:    map[string]any{"resolution_code": "answered", "reason": reason},
			success: http.StatusOK, allowed: h.Staff(t, authz.RoleSupport), refusedRole: authz.RoleReviewer}
	},
	"listAdminApprovals": func(t *testing.T, h *testkit.Harness) attempt {
		return attempt{method: http.MethodGet, path: "/v1/admin/approvals", success: http.StatusOK,
			allowed: h.Staff(t, authz.RoleCompliance), refusedRole: authz.RoleSupport}
	},
	"getAdminApproval": func(t *testing.T, h *testkit.Harness) attempt {
		approval, _ := cancellationRequest(t, h)
		return attempt{method: http.MethodGet, path: "/v1/admin/approvals/" + approval.ID.String(), success: http.StatusOK,
			allowed: h.Staff(t, authz.RoleCompliance), refusedRole: authz.RoleSupport}
	},
	"approveAdminApproval": func(t *testing.T, h *testkit.Harness) attempt {
		approval, _ := cancellationRequest(t, h)
		// An auction manager holds the other seat of this action, and only that.
		return attempt{method: http.MethodPost, path: "/v1/admin/approvals/" + approval.ID.String() + "/approve",
			body: map[string]any{"reason": reason}, success: http.StatusOK,
			allowed: h.Staff(t, authz.RoleCompliance), refusedRole: authz.RoleAuctionManager}
	},
	"rejectAdminApproval": func(t *testing.T, h *testkit.Harness) attempt {
		approval, _ := cancellationRequest(t, h)
		return attempt{method: http.MethodPost, path: "/v1/admin/approvals/" + approval.ID.String() + "/reject",
			body: map[string]any{"reason": reason}, success: http.StatusOK,
			allowed: h.Staff(t, authz.RoleCompliance), refusedRole: authz.RoleAuctionManager}
	},
	"withdrawAdminApproval": func(t *testing.T, h *testkit.Harness) attempt {
		approval, requester := cancellationRequest(t, h)
		// Compliance holds the deciding seat, which does not withdraw.
		return attempt{method: http.MethodPost, path: "/v1/admin/approvals/" + approval.ID.String() + "/withdraw",
			body: map[string]any{"reason": reason}, success: http.StatusOK,
			allowed: requester, refusedRole: authz.RoleCompliance}
	},
	"searchAdminRecords": func(t *testing.T, h *testkit.Harness) attempt {
		return attempt{method: http.MethodGet, path: "/v1/admin/search?q=civic", success: http.StatusOK,
			allowed: h.Staff(t, authz.RoleSupport), refusedRole: authz.RoleReviewer}
	},
	"listAdminAuditLog": func(t *testing.T, h *testkit.Harness) attempt {
		return attempt{method: http.MethodGet, path: "/v1/admin/audit-log", success: http.StatusOK,
			allowed: h.Staff(t, authz.RoleAdmin), refusedRole: authz.RoleCompliance}
	},
	"createSupportRequest": func(t *testing.T, h *testkit.Harness) attempt {
		return attempt{method: http.MethodPost, path: "/v1/support/requests", success: http.StatusCreated, public: true,
			body: map[string]any{
				"name": "Ayesha Khan", "email": "ayesha.khan@example.com", "topic": "buying",
				"message": "Can I arrange my own inspector to look at the car before the auction ends?",
			}}
	},
}

// TestEveryAdminOperationIsGuarded calls every operation of the admin tag as a
// visitor, as a member, as staff whose role does not grant the permission, as the
// right member of staff on a session without a second factor, and finally as the
// right member of staff. Only the last succeeds; the public support form is the one
// operation that succeeds for everybody.
func TestEveryAdminOperationIsGuarded(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	installExecutors(t, h)

	documented := operationsTagged(t, "admin")
	for _, id := range documented {
		if _, covered := adminOperations[id]; !covered {
			t.Errorf("the contract tags %s as admin, but the access table has no entry for it: add one that says who may call it", id)
		}
	}
	for id := range adminOperations {
		if !slices.Contains(documented, id) {
			t.Errorf("the access table has an entry for %s, which the contract does not tag as admin", id)
		}
	}

	for _, id := range documented {
		build, covered := adminOperations[id]
		if !covered {
			continue
		}
		t.Run(id, func(t *testing.T) {
			a := build(t, h)
			call := func(client *testkit.Client, opts ...testkit.RequestOption) *testkit.Response {
				return client.Do(t, a.method, a.path, a.body, opts...)
			}

			visitor := h.NewClient()
			asVisitor := call(visitor, visitorOptions(t, visitor)...)
			member := call(h.SignIn(t, h.VerifiedUser(t)))
			if a.public {
				asVisitor.RequireStatus(t, a.success)
				member.RequireStatus(t, a.success)
				call(h.SignIn(t, h.Staff(t, authz.RoleSupport))).RequireStatus(t, a.success)
				return
			}

			requireProblem(t, asVisitor, http.StatusUnauthorized, "unauthenticated")
			requireProblem(t, member, http.StatusForbidden, "forbidden")
			if a.refusedRole != "" {
				requireProblem(t, call(h.SignIn(t, h.Staff(t, a.refusedRole))), http.StatusForbidden, "forbidden")
			}
			// The right person on a session that has not passed a second factor.
			requireProblem(t, call(withoutSecondFactor(t, h, a.allowed)), http.StatusForbidden, "mfa_required")

			// Nothing so far was allowed, so nothing so far is on the record.
			written := func() int {
				// What an approved action does is recorded by the domain that does it,
				// here the cancellation of the auction, with the requester's reason.
				return scalar[int](t, h, `SELECT count(*) FROM audit_log WHERE actor_user_id = $1 AND action <> $2`,
					a.allowed.ID, audit.ActionAuctionCancelled)
			}
			if n := written(); n != 0 {
				t.Errorf("%d audit entries name the member of staff before the operation succeeded", n)
			}
			call(h.SignIn(t, a.allowed)).RequireStatus(t, a.success)

			// Whatever changes or reveals something leaves exactly one entry, with
			// the reason the request carried: for a note, the note itself.
			want, wantReason := 0, ""
			if body, sent := a.body.(map[string]any); sent {
				want = 1
				wantReason, _ = body["reason"].(string)
				if note, isNote := body["body"].(string); isNote {
					wantReason = note
				}
			}
			if id == "searchAdminRecords" || id == "listAdminAuditLog" {
				want = 1 // reading these is itself recorded, and needs no reason
			}
			if n := written(); n != want {
				t.Errorf("%d audit entries by the member of staff after the operation, want %d", n, want)
			}
			if want == 1 {
				got := scalar[string](t, h, `SELECT coalesce(reason, '') FROM audit_log WHERE actor_user_id = $1 AND action <> $2`,
					a.allowed.ID, audit.ActionAuctionCancelled)
				if got != wantReason {
					t.Errorf("the audit entry carries the reason %q, want %q", got, wantReason)
				}
			}
		})
	}
}

// operationsTagged lists the operation ids the contract gives a tag, sorted.
func operationsTagged(t *testing.T, tag string) []string {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile(filepath.Join(repositoryRoot(t), "api", "openapi.yaml"))
	if err != nil {
		t.Fatalf("loading the contract: %v", err)
	}
	var ids []string
	for _, item := range doc.Paths.Map() {
		for _, operation := range item.Operations() {
			if slices.Contains(operation.Tags, tag) {
				ids = append(ids, operation.OperationID)
			}
		}
	}
	sort.Strings(ids)
	if len(ids) == 0 {
		t.Fatalf("the contract has no operation tagged %q", tag)
	}
	return ids
}

// repositoryRoot is the directory that holds go.mod.
func repositoryRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the working directory")
		}
		dir = parent
	}
}

// TestAStaffRoleNeedsThePermissionOfTheRecord goes one step past the route: a role
// that may call an operation for some records is still refused for a record of a
// kind its permissions do not cover.
func TestAStaffRoleNeedsThePermissionOfTheRecord(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	installExecutors(t, h)

	dispute := openCase(t, h, casework.OpenInput{Type: casework.TypeDispute})
	support := h.SignIn(t, h.Staff(t, authz.RoleSupport))
	base := "/v1/admin/cases/" + dispute.ID.String()

	// Support handles reports and support requests, not disputes.
	requireProblem(t, support.GET(t, base), http.StatusForbidden, "forbidden")
	requireProblem(t, support.GET(t, "/v1/admin/cases?type=dispute"), http.StatusForbidden, "forbidden")
	requireProblem(t, support.POST(t, base+"/events", map[string]any{"body": "A note.", "visible_to_parties": false}),
		http.StatusForbidden, "forbidden")
	requireProblem(t, support.POST(t, base+"/assign", map[string]any{"assignee_id": nil, "reason": reason}),
		http.StatusForbidden, "forbidden")
	requireProblem(t, support.POST(t, base+"/status", map[string]any{"status": "in_review", "reason": reason}),
		http.StatusForbidden, "forbidden")
	requireProblem(t, support.POST(t, base+"/resolve", map[string]any{"dismiss": true, "reason": reason}),
		http.StatusForbidden, "forbidden")
	if got := scalar[string](t, h, `SELECT status FROM cases WHERE id = $1`, dispute.ID); got != "open" {
		t.Errorf("the dispute is %s after refused requests, want it untouched", got)
	}
	if n := scalar[int](t, h, `SELECT count(*) FROM case_events WHERE case_id = $1`, dispute.ID); n != 1 {
		t.Errorf("the dispute has %d events after refused requests, want only the opening", n)
	}

	// Finance may see payout destination requests, not live cancellations.
	cancellation, _ := cancellationRequest(t, h)
	finance := h.SignIn(t, h.Staff(t, authz.RoleFinance))
	requireProblem(t, finance.GET(t, "/v1/admin/approvals/"+cancellation.ID.String()), http.StatusForbidden, "forbidden")
	requireProblem(t, finance.GET(t, "/v1/admin/approvals?action=cancel_live_auction"), http.StatusForbidden, "forbidden")
	list := finance.GET(t, "/v1/admin/approvals").RequireStatus(t, http.StatusOK)
	if got := items(t, list); len(got) != 0 {
		t.Errorf("finance sees %d approval requests, want none of the cancellation: %s", len(got), list.Body)
	}

	// A compliance officer approves cancellations but cannot act on a payout
	// request in the requester's seat, and finance cannot approve its own kind.
	seller := h.VerifiedSeller(t)
	payout := requestApproval(t, h, dualcontrol.ActionChangePayoutDestination, pendingPayoutDestination(t, h, seller),
		h.Staff(t, authz.RoleFinance))
	requireProblem(t, finance.POST(t, "/v1/admin/approvals/"+payout.ID.String()+"/approve", map[string]any{"reason": reason}),
		http.StatusForbidden, "forbidden")
	manager := h.SignIn(t, h.Staff(t, authz.RoleAuctionManager))
	requireProblem(t, manager.POST(t, "/v1/admin/approvals/"+payout.ID.String()+"/withdraw", map[string]any{"reason": reason}),
		http.StatusForbidden, "forbidden")
	requireProblem(t, manager.GET(t, "/v1/admin/approvals/"+payout.ID.String()), http.StatusForbidden, "forbidden")
	if got := scalar[string](t, h, `SELECT status FROM dual_approvals WHERE id = $1`, payout.ID); got != "pending" {
		t.Errorf("the payout request is %s after refused requests, want it pending", got)
	}
}
