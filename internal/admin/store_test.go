package admin_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/admin/store"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// The starting point for this domain's tests: the application on a database of
// the test's own, a fixture, and a generated query.
func TestGetSupportRequest(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	ctx := context.Background()
	user := h.VerifiedUser(t)

	var id uuid.UUID
	err := h.Pool.QueryRow(ctx, `
		INSERT INTO support_requests (user_id, name, email, topic, message)
		VALUES ($1, $2, $3, 'payments', 'My transfer has not been matched to the invoice yet.')
		RETURNING id`, user.ID, user.DisplayName, user.Email).Scan(&id)
	if err != nil {
		t.Fatalf("inserting a support request: %v", err)
	}

	request, err := store.New(h.Pool).GetSupportRequest(ctx, id)
	if err != nil {
		t.Fatalf("GetSupportRequest: %v", err)
	}
	if request.UserID == nil || *request.UserID != user.ID || request.Email != user.Email || request.Topic != "payments" || request.CaseID != nil {
		t.Errorf("GetSupportRequest = %+v, want the user's request, not yet a case", request)
	}
}
