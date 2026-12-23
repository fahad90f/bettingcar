package identity

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/identity/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// staffRolesLock is the advisory lock that serialises changes of staff roles.
const staffRolesLock int64 = 0x616c6465725f7372 // "alder_sr"

// adminStaffMember is the contract's AdminStaffMember.
type adminStaffMember struct {
	User          adminUserRef       `json:"user"`
	AccountStatus string             `json:"account_status"`
	RoleGrants    []adminRoleGrant   `json:"role_grants"`
	Permissions   []authz.Permission `json:"permissions"`
	MFAEnrolled   bool               `json:"mfa_enrolled"`
	LastLoginAt   *time.Time         `json:"last_login_at"`
}

func staffMember(id uuid.UUID, displayName, email, status string, mfaEnrolled bool, lastLoginAt *time.Time, grants []adminRoleGrant) adminStaffMember {
	roles := make([]string, len(grants))
	for i, grant := range grants {
		roles[i] = grant.Role
	}
	if grants == nil {
		grants = []adminRoleGrant{}
	}
	return adminStaffMember{
		User:          adminUserRef{ID: id, DisplayName: displayName, Email: email},
		AccountStatus: status,
		RoleGrants:    grants,
		Permissions:   authz.Permissions(roles),
		MFAEnrolled:   mfaEnrolled,
		LastLoginAt:   lastLoginAt,
	}
}

func (m *Module) listAdminStaff(w http.ResponseWriter, r *http.Request) error {
	page, err := pageOf(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	params := store.ListStaffParams{PageLimit: page.Limit(), PageOffset: page.Offset()}
	rows, err := m.q.ListStaff(ctx, params)
	if err != nil {
		return fmt.Errorf("identity: listing staff: %w", err)
	}
	var total int64
	if len(rows) > 0 {
		total = rows[0].Total
	} else if page.Number > 1 {
		params.PageLimit, params.PageOffset = 1, 0
		if first, err := m.q.ListStaff(ctx, params); err != nil {
			return fmt.Errorf("identity: counting staff: %w", err)
		} else if len(first) > 0 {
			total = first[0].Total
		}
	}
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	grants, err := m.q.ListRoleGrantsForUsers(ctx, ids)
	if err != nil {
		return fmt.Errorf("identity: reading staff roles: %w", err)
	}
	byUser := make(map[uuid.UUID][]adminRoleGrant, len(rows))
	for _, grant := range grants {
		byUser[grant.UserID] = append(byUser[grant.UserID], roleGrant(grant.Role, grant.GrantedBy, grant.GrantedByName, grant.GrantedAt))
	}
	items := make([]adminStaffMember, 0, len(rows))
	for _, row := range rows {
		items = append(items, staffMember(row.ID, row.DisplayName, row.Email, row.Status, row.MFAEnrolled, row.LastLoginAt, byUser[row.ID]))
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}

// loadStaffMember reads one account with its roles.
func (m *Module) loadStaffMember(ctx context.Context, q *store.Queries, id uuid.UUID) (adminStaffMember, error) {
	row, err := q.GetStaffMember(ctx, id)
	if err != nil {
		return adminStaffMember{}, fmt.Errorf("identity: reading a staff account: %w", err)
	}
	rows, err := q.ListRoleGrants(ctx, id)
	if err != nil {
		return adminStaffMember{}, fmt.Errorf("identity: reading staff roles: %w", err)
	}
	grants := make([]adminRoleGrant, 0, len(rows))
	for _, grant := range rows {
		grants = append(grants, roleGrant(grant.Role, grant.GrantedBy, grant.GrantedByName, grant.GrantedAt))
	}
	return staffMember(row.ID, row.DisplayName, row.Email, row.Status, row.MFAEnrolled, row.LastLoginAt, grants), nil
}

type staffRolesInput struct {
	Roles  []string `json:"roles"`
	Reason string   `json:"reason"`
}

// setAdminStaffRoles replaces an account's staff roles. Each grant and each
// revocation is its own audit entry, written with the change.
func (m *Module) setAdminStaffRoles(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathUUID(r, "user_id")
	if err != nil {
		return err
	}
	var in staffRolesInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	var invalid problems
	if in.Roles == nil {
		invalid.add("roles", "required", "Send the roles the account should hold; an empty list removes it from staff.")
	}
	wanted := slices.Clone(in.Roles)
	slices.Sort(wanted)
	if len(slices.Compact(slices.Clone(wanted))) != len(wanted) {
		invalid.add("roles", "duplicate", "List each role once.")
	}
	for _, role := range wanted {
		if !authz.IsRole(role) {
			invalid.add("roles", "invalid", "Each role must be one of support, reviewer, auction_manager, finance, compliance, admin.")
			break
		}
	}
	reason, ok := cleanReason(in.Reason)
	if !ok {
		invalid.add("reason", "invalid", reasonMessage)
	}
	if err := invalid.err(); err != nil {
		return err
	}
	ctx := r.Context()
	p := principal(r)

	var view adminStaffMember
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		// One change of roles at a time: the count of admins below must be the
		// count that this change leaves behind.
		if err := q.LockStaffRoles(ctx, staffRolesLock); err != nil {
			return fmt.Errorf("identity: locking staff roles: %w", err)
		}
		target, err := q.LockUserStanding(ctx, id)
		if isNotFound(err) {
			return apperr.NotFound("account")
		}
		if err != nil {
			return fmt.Errorf("identity: reading an account: %w", err)
		}
		if err := requireOtherAccount(p, id); err != nil {
			return err
		}
		if target.Status != statusActive {
			return errDecisionNotApplicable
		}
		held, err := q.ListRoles(ctx, id)
		if err != nil {
			return fmt.Errorf("identity: reading staff roles: %w", err)
		}
		for _, role := range wanted {
			if slices.Contains(held, role) {
				continue
			}
			if err := q.GrantRole(ctx, store.GrantRoleParams{UserID: id, Role: role, GrantedBy: &p.UserID}); err != nil {
				return fmt.Errorf("identity: granting a staff role: %w", err)
			}
			entry := staffEntry(r, audit.ActionStaffRoleGranted, audit.TargetUser, id, reason, map[string]any{"role": role})
			if err := audit.Record(ctx, tx, entry); err != nil {
				return err
			}
		}
		for _, role := range held {
			if slices.Contains(wanted, role) {
				continue
			}
			if err := q.RevokeRole(ctx, store.RevokeRoleParams{UserID: id, Role: role}); err != nil {
				return fmt.Errorf("identity: revoking a staff role: %w", err)
			}
			entry := staffEntry(r, audit.ActionStaffRoleRevoked, audit.TargetUser, id, reason, map[string]any{"role": role})
			if err := audit.Record(ctx, tx, entry); err != nil {
				return err
			}
		}
		// Counted after the change, under the lock: whatever else happened, the
		// platform keeps somebody who can manage its staff.
		admins, err := q.CountActiveAdmins(ctx)
		if err != nil {
			return fmt.Errorf("identity: counting admins: %w", err)
		}
		if admins == 0 {
			return errLastAdmin
		}
		if !slices.Equal(held, wanted) {
			if err := notifySecurity(ctx, tx, id, "staff_roles_changed", metaOf(r)); err != nil {
				return err
			}
		}
		view, err = m.loadStaffMember(ctx, q, id)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, view)
}
