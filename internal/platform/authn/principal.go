package authn

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/platform/authz"
)

// User account statuses, as stored in users.status.
const (
	StatusActive    = "active"
	StatusSuspended = "suspended"
	StatusClosed    = "closed"
)

// Principal is the signed-in user behind a request, as the database described them
// when the request arrived.
type Principal struct {
	UserID      uuid.UUID
	SessionID   uuid.UUID
	Email       string
	DisplayName string
	UserStatus  string
	// Roles are the staff roles the account holds; empty for members.
	Roles         []string
	IsStaff       bool
	EmailVerified bool
	PhoneVerified bool
	// AuthMethod is how the session was established (password, passkey, ...).
	AuthMethod string
	// MFAVerifiedAt is when a second factor was last confirmed in this session.
	MFAVerifiedAt *time.Time
	// ReauthenticatedAt is when the user last proved who they are in this session.
	ReauthenticatedAt *time.Time
	// CSRFToken must accompany state-changing requests in the X-CSRF-Token header.
	// Return it only in the JSON of the session endpoint.
	CSRFToken string
	// AsOf is the database time at which the session was read.
	AsOf time.Time

	lastSeenAt time.Time
}

// Can reports whether the principal's staff roles grant the permission. It says
// nothing about MFA; RequireStaff checks both.
func (p Principal) Can(permission authz.Permission) bool {
	return authz.Can(p.Roles, permission)
}

// MFAVerified reports whether the session has passed a second factor.
func (p Principal) MFAVerified() bool { return p.MFAVerifiedAt != nil }

// FreshWithin reports whether the user proved who they are within the last maxAge,
// by the database clock.
func (p Principal) FreshWithin(maxAge time.Duration) bool {
	return p.ReauthenticatedAt != nil && p.AsOf.Sub(*p.ReauthenticatedAt) <= maxAge
}

// touchDue reports whether the session's last-seen time is old enough to update.
func (p Principal) touchDue() bool {
	return p.AsOf.Sub(p.lastSeenAt) >= touchInterval
}

// LogValue keeps the CSRF token and personal details out of logs: a principal is
// logged as its ids.
func (p Principal) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("user_id", p.UserID.String()),
		slog.String("session_id", p.SessionID.String()),
		slog.Bool("staff", p.IsStaff),
	)
}

type principalKey struct{}

// WithPrincipal returns a context that carries p. Authenticate does this for
// requests; tests and background jobs acting for a user can do the same.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom returns the signed-in user for the request, if there is one.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}
