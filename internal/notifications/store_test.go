package notifications_test

import (
	"context"
	"testing"

	"github.com/fahad90f/bettingcar/internal/notifications/store"
	"github.com/fahad90f/bettingcar/internal/platform/testkit"
)

// The starting point for this domain's tests: the application on a database of
// the test's own, a fixture, and a generated query.
func TestCountUnreadNotifications(t *testing.T) {
	t.Parallel()
	h := testkit.NewApp(t)
	ctx := context.Background()
	user, other := h.VerifiedUser(t), h.VerifiedUser(t)

	_, err := h.Pool.Exec(ctx, `
		INSERT INTO notifications (user_id, type, title, body, dedupe_key, read_at)
		VALUES ($1, 'outbid', 'You were outbid', 'Lot 024', 'outbid:1', NULL),
		       ($1, 'outbid', 'You were outbid', 'Lot 024', 'outbid:2', NULL),
		       ($1, 'auction_won', 'You won', 'Lot 019', 'won:1', now()),
		       ($2, 'outbid', 'You were outbid', 'Lot 024', 'outbid:1', NULL)`, user.ID, other.ID)
	if err != nil {
		t.Fatalf("inserting notifications: %v", err)
	}

	unread, err := store.New(h.Pool).CountUnreadNotifications(ctx, user.ID)
	if err != nil {
		t.Fatalf("CountUnreadNotifications: %v", err)
	}
	if unread != 2 {
		t.Errorf("unread = %d, want the user's own 2 unread notifications", unread)
	}
}
