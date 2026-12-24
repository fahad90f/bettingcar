package identity_test

import (
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// Roles are the way to every other permission. Only an administrator who has just
// proved who they are changes them, never their own, always with a reason, and each
// grant and each removal is on the record.
func TestStaffRolesAreChangedByAnotherAdministrator(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	admin, member := h.Staff(t, authz.RoleAdmin), h.VerifiedUser(t)
	console := h.SignIn(t, admin)
	path := func(id uuid.UUID) string { return "/v1/admin/staff/" + id.String() + "/roles" }
	change := func(roles ...string) map[string]any {
		return map[string]any{"roles": append([]string{}, roles...), "reason": "Joins the finance team."}
	}

	want(t, console.PUT(t, path(admin.ID), change(authz.RoleAdmin, authz.RoleFinance)),
		http.StatusUnprocessableEntity, "cannot_act_on_own_account")
	want(t, console.PUT(t, path(member.ID), map[string]any{"roles": []string{authz.RoleFinance}, "reason": " "}),
		http.StatusBadRequest, "validation_failed")
	for _, role := range []string{authz.RoleSupport, authz.RoleReviewer, authz.RoleAuctionManager, authz.RoleFinance, authz.RoleCompliance} {
		want(t, h.SignIn(t, h.Staff(t, role)).PUT(t, path(member.ID), change(authz.RoleFinance)), http.StatusForbidden, "forbidden")
	}
	if n := scalar[int](t, h, `SELECT count(*) FROM staff_roles WHERE user_id = $1`, member.ID); n != 0 {
		t.Fatalf("refused requests granted %d roles", n)
	}

	exec(t, h, `UPDATE sessions SET reauthenticated_at = now() - interval '11 minutes' WHERE user_id = $1`, admin.ID)
	want(t, console.PUT(t, path(member.ID), change(authz.RoleFinance)), http.StatusForbidden, "reauth_required")

	fresh := h.SignIn(t, admin)
	fresh.PUT(t, path(member.ID), change(authz.RoleFinance)).RequireStatus(t, http.StatusOK)
	fresh.PUT(t, path(member.ID), change()).RequireStatus(t, http.StatusOK)
	if got := joined(auditActions(t, h, "user", member.ID)); got != "staff.role_granted,staff.role_revoked" {
		t.Errorf("the record says %q", got)
	}
}

// Two administrators who remove each other at the same moment leave one of them.
func TestTheLastAdministratorStays(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	for range 5 {
		exec(t, h, `DELETE FROM staff_roles`)
		a, b := h.Staff(t, authz.RoleAdmin), h.Staff(t, authz.RoleAdmin)
		remove := func(by *testkit.Client, id uuid.UUID) {
			by.PUT(t, "/v1/admin/staff/"+id.String()+"/roles", map[string]any{"roles": []string{}, "reason": "Leaves the company."})
		}
		asA, asB := h.SignIn(t, a), h.SignIn(t, b)
		var both sync.WaitGroup
		both.Go(func() { remove(asA, b.ID) })
		both.Go(func() { remove(asB, a.ID) })
		both.Wait()
		if n := scalar[int](t, h, `SELECT count(*) FROM staff_roles WHERE role = 'admin'`); n != 1 {
			t.Fatalf("%d administrators are left, want 1", n)
		}
	}
}
