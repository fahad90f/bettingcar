package identity_test

import (
	"context"
	"testing"

	"github.com/fahad90f/bettingcar/internal/identity/store"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// The starting point for this domain's tests: the application on a database of
// the test's own, a fixture, and a generated query.
func TestGetUser(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	user := h.VerifiedUser(t)

	got, err := store.New(h.Pool).GetUser(context.Background(), user.ID)
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if got.Email != user.Email || got.DisplayName != user.DisplayName || got.Status != "active" {
		t.Errorf("GetUser = %+v, want the fixture's account", got)
	}
	if got.EmailVerifiedAt == nil || got.PhoneE164 == nil || *got.PhoneE164 != user.Phone || got.LastLoginAt != nil {
		t.Errorf("verification state = %+v, want a verified email and phone and no sign-in yet", got)
	}
}
