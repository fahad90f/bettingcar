package vehicles

import (
	"context"
	"net/http"
	"net/netip"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// caller is who is making a request, with what the audit log records about it.
type caller struct {
	authn.Principal
	requestID string
	ip        netip.Addr
	userAgent string
}

// callerOf returns the signed-in caller. Every route of this domain sits behind
// authn.RequireUser or a staff guard, so a request without one is a wiring
// mistake and is answered like any missing session.
func callerOf(r *http.Request) (caller, error) {
	principal, ok := authn.PrincipalFrom(r.Context())
	if !ok {
		return caller{}, apperr.Unauthenticated()
	}
	return caller{
		Principal: principal,
		requestID: httpx.RequestIDFrom(r.Context()),
		ip:        httpx.ClientIPFrom(r.Context()),
		userAgent: r.UserAgent(),
	}, nil
}

// requireStaffAny admits staff whose roles grant at least one of the permissions
// and whose session has passed a second factor. It answers as authn.RequireStaff
// does: 403 forbidden without a permission, which is also what an account that is
// not staff receives, and 403 mfa_required with one but without the factor.
func requireStaffAny(permissions ...authz.Permission) httpx.Middleware {
	return func(next httpx.HandlerFunc) httpx.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) error {
			principal, ok := authn.PrincipalFrom(r.Context())
			if !ok {
				return apperr.Unauthenticated()
			}
			granted := false
			for _, permission := range permissions {
				granted = granted || principal.Can(permission)
			}
			switch {
			case !granted:
				return errForbidden
			case !principal.MFAVerified():
				return apperr.Forbidden("mfa_required", "Verify your second factor to use the staff console.")
			}
			return next(w, r)
		}
	}
}

// audited records what a member of the public did to their own records.
func (c caller) audited(ctx context.Context, db audit.DB, action, targetType, targetID string, metadata map[string]any) error {
	return audit.Record(ctx, db, audit.Entry{
		ActorUserID: &c.UserID,
		ActorKind:   audit.ActorUser,
		Action:      action,
		TargetType:  targetType,
		TargetID:    targetID,
		Metadata:    metadata,
		RequestID:   c.requestID,
		IP:          c.ip,
	})
}

// auditedStaff records a staff action with the reason the request gave. Read-only
// actions (record.viewed) carry none.
func (c caller) auditedStaff(ctx context.Context, db audit.DB, action, targetType, targetID, reason string, metadata map[string]any) error {
	return audit.Record(ctx, db, audit.Entry{
		ActorUserID: &c.UserID,
		ActorKind:   audit.ActorStaff,
		ActorRoles:  c.Roles,
		Action:      action,
		TargetType:  targetType,
		TargetID:    targetID,
		Reason:      reason,
		Metadata:    metadata,
		RequestID:   c.requestID,
		IP:          c.ip,
	})
}

// Audit actions of this domain beyond the shared names of package audit.
const (
	actionListingCreated          = "listing.created"
	actionListingDeleted          = "listing.deleted"
	actionListingResubmitted      = "listing.resubmitted"
	actionListingWithdrawn        = "listing.withdrawn"
	actionListingRelisted         = "listing.relisted"
	actionListingInspectionAdded  = "listing.inspection_recorded"
	actionListingFindingsRecorded = "listing.findings_recorded"
	actionSellerProfileSubmitted  = "seller.profile_submitted"
	actionSellerReinstated        = "seller.reinstated"
	actionTeamMemberAdded         = "seller.team_member_added"
	actionTeamMemberRemoved       = "seller.team_member_removed"
)

// inTx runs fn in a transaction on the domain's pool.
func (m *Module) inTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	return pg.InTx(ctx, m.deps.Pool, fn)
}

// likePattern turns what a member of staff typed into a search box into a LIKE
// pattern that matches it anywhere, with the wildcards of LIKE itself taken
// literally. It returns nil for a blank search.
func likePattern(q string) *string {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil
	}
	escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
	pattern := "%" + escaped + "%"
	return &pattern
}
