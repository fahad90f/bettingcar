package identity_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/identity"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// A case can end in suspensions. They take effect at once, each is on the record
// under the name of whoever decided, and a case never suspends staff.
func TestSuspendAccountsFromACase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h := testkit.NewApp(t)
	m := identity.New(h.Deps)
	decider := h.Staff(t, authz.RoleCompliance)
	first, second := h.VerifiedUser(t), h.VerifiedUser(t)
	session := h.SignIn(t, first)
	session.GET(t, "/v1/me").RequireStatus(t, http.StatusOK)

	suspend := func(ids ...uuid.UUID) error {
		return pg.InTx(ctx, h.Pool, func(tx pgx.Tx) error {
			return m.SuspendAccounts(ctx, tx, ids, decider.ID, "Two accounts bidding for one person.")
		})
	}
	count := func(sql string, args ...any) (n int) {
		t.Helper()
		if err := h.Pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// With a staff account among the subjects nothing happens to anybody.
	other := h.Staff(t, authz.RoleSupport)
	var refused *apperr.Error
	if err := suspend(first.ID, other.ID); !errors.As(err, &refused) || refused.Code != "resolution_blocked" {
		t.Fatalf("suspending a staff account from a case: %v", err)
	}
	if n := count(`SELECT count(*) FROM users WHERE status = 'suspended'`); n != 0 {
		t.Fatalf("%d accounts were suspended by a refused decision", n)
	}

	if err := suspend(first.ID, second.ID); err != nil {
		t.Fatal(err)
	}
	session.GET(t, "/v1/me").RequireStatus(t, http.StatusUnauthorized)
	if n := count(`SELECT count(*) FROM users WHERE status = 'suspended' AND id = ANY($1)`, []uuid.UUID{first.ID, second.ID}); n != 2 {
		t.Errorf("%d of 2 accounts are suspended", n)
	}
	const entries = `SELECT count(*) FROM audit_log WHERE action = 'user.suspended' AND actor_user_id = $1 AND reason <> ''`
	if n := count(entries, decider.ID); n != 2 {
		t.Errorf("%d audit entries, want one for each account", n)
	}
	if n := count(`SELECT count(*) FROM email_messages WHERE to_address = ANY($1)`, []string{first.Email, second.Email}); n != 2 {
		t.Errorf("%d emails tell the holders, want 2", n)
	}

	// Deciding again changes nothing and records nothing.
	if err := suspend(first.ID, second.ID); err != nil {
		t.Fatal(err)
	}
	if n := count(entries, decider.ID); n != 2 {
		t.Errorf("%d audit entries after a repeated decision, want 2", n)
	}
}
