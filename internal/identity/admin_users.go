package identity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/identity/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

type adminUserSummary struct {
	ID            uuid.UUID  `json:"id"`
	Email         string     `json:"email"`
	DisplayName   string     `json:"display_name"`
	Status        string     `json:"status"`
	EmailVerified bool       `json:"email_verified"`
	PhoneVerified bool       `json:"phone_verified"`
	StaffRoles    []string   `json:"staff_roles"`
	BidderStatus  *string    `json:"bidder_status"`
	SellerStatus  *string    `json:"seller_status"`
	IsDemo        bool       `json:"is_demo"`
	LastLoginAt   *time.Time `json:"last_login_at"`
	CreatedAt     time.Time  `json:"created_at"`
}

func (m *Module) listAdminUsers(w http.ResponseWriter, r *http.Request) error {
	page, err := pageOf(r)
	if err != nil {
		return err
	}
	term, err := searchTerm(r)
	if err != nil {
		return err
	}
	params := store.ListAdminUsersParams{Q: term, PageLimit: page.Limit(), PageOffset: page.Offset()}
	rows, err := m.q.ListAdminUsers(r.Context(), params)
	if err != nil {
		return fmt.Errorf("identity: listing accounts: %w", err)
	}
	var total int64
	if len(rows) > 0 {
		total = rows[0].Total
	} else if page.Number > 1 {
		params.PageLimit, params.PageOffset = 1, 0
		if first, err := m.q.ListAdminUsers(r.Context(), params); err != nil {
			return fmt.Errorf("identity: counting accounts: %w", err)
		} else if len(first) > 0 {
			total = first[0].Total
		}
	}
	items := make([]adminUserSummary, 0, len(rows))
	for _, row := range rows {
		items = append(items, adminUserSummary{
			ID: row.ID, Email: row.Email, DisplayName: row.DisplayName, Status: row.Status,
			EmailVerified: row.EmailVerified, PhoneVerified: row.PhoneVerified, StaffRoles: row.StaffRoles,
			BidderStatus: row.BidderStatus, SellerStatus: row.SellerStatus, IsDemo: row.IsDemo,
			LastLoginAt: row.LastLoginAt, CreatedAt: row.CreatedAt,
		})
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}

type adminRoleGrant struct {
	Role      string         `json:"role"`
	GrantedBy *adminStaffRef `json:"granted_by"`
	GrantedAt time.Time      `json:"granted_at"`
}

type adminBidderStanding struct {
	Status    string        `json:"status"`
	BidLimit  *money.Amount `json:"bid_limit"`
	DecidedAt *time.Time    `json:"decided_at"`
}

type adminSellerStanding struct {
	Status     string     `json:"status"`
	SellerType string     `json:"seller_type"`
	DecidedAt  *time.Time `json:"decided_at"`
}

type adminTeamMembership struct {
	Seller adminUserRef `json:"seller"`
	Role   string       `json:"role"`
}

// adminUserSession describes a session without anything that could resume it.
type adminUserSession struct {
	ID                uuid.UUID  `json:"id"`
	AuthMethod        string     `json:"auth_method"`
	MFAMethod         *string    `json:"mfa_method"`
	MFAVerifiedAt     *time.Time `json:"mfa_verified_at"`
	IP                *string    `json:"ip"`
	UserAgent         *string    `json:"user_agent"`
	CreatedAt         time.Time  `json:"created_at"`
	LastSeenAt        time.Time  `json:"last_seen_at"`
	IdleExpiresAt     time.Time  `json:"idle_expires_at"`
	AbsoluteExpiresAt time.Time  `json:"absolute_expires_at"`
	RevokedAt         *time.Time `json:"revoked_at"`
	RevokedReason     *string    `json:"revoked_reason"`
}

// adminAuditEntry is the contract's AdminAuditEntry.
type adminAuditEntry struct {
	ID         int64           `json:"id"`
	OccurredAt time.Time       `json:"occurred_at"`
	Actor      *adminUserRef   `json:"actor"`
	ActorKind  string          `json:"actor_kind"`
	ActorRoles []string        `json:"actor_roles"`
	Action     string          `json:"action"`
	TargetType string          `json:"target_type"`
	TargetID   string          `json:"target_id"`
	Reason     *string         `json:"reason"`
	Metadata   json.RawMessage `json:"metadata"`
	RequestID  *string         `json:"request_id"`
	IP         *string         `json:"ip"`
}

// adminUser is the contract's AdminUser. It has no place for a password hash, a
// session token, an authenticator secret or a recovery code.
type adminUser struct {
	ID                uuid.UUID             `json:"id"`
	Email             string                `json:"email"`
	EmailVerifiedAt   *time.Time            `json:"email_verified_at"`
	Phone             *string               `json:"phone"`
	PhoneVerifiedAt   *time.Time            `json:"phone_verified_at"`
	DisplayName       string                `json:"display_name"`
	LegalName         *string               `json:"legal_name"`
	City              *string               `json:"city"`
	Status            string                `json:"status"`
	StatusReason      *string               `json:"status_reason"`
	StatusChangedAt   *time.Time            `json:"status_changed_at"`
	LockedUntil       *time.Time            `json:"locked_until"`
	FailedLoginCount  int32                 `json:"failed_login_count"`
	HasPassword       bool                  `json:"has_password"`
	PasswordChangedAt *time.Time            `json:"password_changed_at"`
	PasskeyCount      int64                 `json:"passkey_count"`
	TOTPEnabled       bool                  `json:"totp_enabled"`
	LastLoginAt       *time.Time            `json:"last_login_at"`
	IsDemo            bool                  `json:"is_demo"`
	RoleGrants        []adminRoleGrant      `json:"role_grants"`
	Bidder            *adminBidderStanding  `json:"bidder"`
	Seller            *adminSellerStanding  `json:"seller"`
	SellerTeams       []adminTeamMembership `json:"seller_teams"`
	RecentSessions    []adminUserSession    `json:"recent_sessions"`
	RecentAudit       []adminAuditEntry     `json:"recent_audit"`
	CreatedAt         time.Time             `json:"created_at"`
	UpdatedAt         time.Time             `json:"updated_at"`
}

// loadAdminUser reads an account as staff see it.
func (m *Module) loadAdminUser(ctx context.Context, q *store.Queries, id uuid.UUID) (adminUser, error) {
	row, err := q.GetAdminUser(ctx, id)
	if isNotFound(err) {
		return adminUser{}, apperr.NotFound("account")
	}
	if err != nil {
		return adminUser{}, fmt.Errorf("identity: reading an account: %w", err)
	}
	view := adminUser{
		ID: row.ID, Email: row.Email, EmailVerifiedAt: row.EmailVerifiedAt, Phone: row.PhoneE164,
		PhoneVerifiedAt: row.PhoneVerifiedAt, DisplayName: row.DisplayName, LegalName: row.LegalName, City: row.City,
		Status: row.Status, StatusChangedAt: row.StatusChangedAt, FailedLoginCount: row.FailedLoginCount,
		HasPassword: row.HasPassword, PasswordChangedAt: row.PasswordChangedAt, PasskeyCount: row.PasskeyCount,
		TOTPEnabled: row.TOTPEnabled, LastLoginAt: row.LastLoginAt, IsDemo: row.IsDemo,
		RoleGrants: []adminRoleGrant{}, SellerTeams: []adminTeamMembership{},
		RecentSessions: []adminUserSession{}, RecentAudit: []adminAuditEntry{},
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	// A lock that has run out is no lock.
	if row.LockedNow {
		view.LockedUntil = row.LockedUntil
	}
	// The reason belongs to a suspension or closure; an active account has none.
	if row.Status != statusActive {
		view.StatusReason = row.StatusReason
	}
	if row.BidderStatus != nil {
		view.Bidder = &adminBidderStanding{
			Status:    *row.BidderStatus,
			BidLimit:  money.FromMinorPtr(row.BidderBidLimitMinor, m.deps.Market.Market.Currency),
			DecidedAt: row.BidderDecidedAt,
		}
	}
	if row.SellerStatus != nil {
		view.Seller = &adminSellerStanding{Status: *row.SellerStatus, SellerType: deref(row.SellerType), DecidedAt: row.SellerDecidedAt}
	}

	grants, err := q.ListRoleGrants(ctx, id)
	if err != nil {
		return adminUser{}, fmt.Errorf("identity: reading staff roles: %w", err)
	}
	for _, grant := range grants {
		view.RoleGrants = append(view.RoleGrants, roleGrant(grant.Role, grant.GrantedBy, grant.GrantedByName, grant.GrantedAt))
	}
	teams, err := q.ListSellerTeams(ctx, id)
	if err != nil {
		return adminUser{}, fmt.Errorf("identity: reading seller teams: %w", err)
	}
	for _, team := range teams {
		view.SellerTeams = append(view.SellerTeams, adminTeamMembership{
			Seller: adminUserRef{ID: team.ID, DisplayName: team.DisplayName, Email: team.Email}, Role: team.Role,
		})
	}
	sessions, err := q.ListRecentSessions(ctx, id)
	if err != nil {
		return adminUser{}, fmt.Errorf("identity: reading sessions: %w", err)
	}
	for _, session := range sessions {
		item := adminUserSession{
			ID: session.ID, AuthMethod: session.AuthMethod, MFAMethod: session.MFAMethod, MFAVerifiedAt: session.MFAVerifiedAt,
			UserAgent: session.UserAgent, CreatedAt: session.CreatedAt, LastSeenAt: session.LastSeenAt,
			IdleExpiresAt: session.IdleExpiresAt, AbsoluteExpiresAt: session.AbsoluteExpiresAt,
			RevokedAt: session.RevokedAt, RevokedReason: session.RevokedReason,
		}
		if session.IP != nil {
			item.IP = ptrTo(session.IP.String())
		}
		view.RecentSessions = append(view.RecentSessions, item)
	}
	entries, err := q.ListRecentAudit(ctx, &id)
	if err != nil {
		return adminUser{}, fmt.Errorf("identity: reading the audit log: %w", err)
	}
	for _, entry := range entries {
		item := adminAuditEntry{
			ID: entry.ID, OccurredAt: entry.OccurredAt, ActorKind: entry.ActorKind, ActorRoles: entry.ActorRoles,
			Action: entry.Action, TargetType: entry.TargetType, TargetID: entry.TargetID, Reason: entry.Reason,
			Metadata: json.RawMessage(entry.Metadata), RequestID: entry.RequestID,
		}
		if entry.ActorUserID != nil && entry.ActorDisplayName != nil {
			item.Actor = &adminUserRef{ID: *entry.ActorUserID, DisplayName: *entry.ActorDisplayName, Email: deref(entry.ActorEmail)}
		}
		if entry.IP != "" {
			item.IP = &entry.IP
		}
		view.RecentAudit = append(view.RecentAudit, item)
	}
	return view, nil
}

func roleGrant(role string, grantedBy *uuid.UUID, grantedByName *string, grantedAt time.Time) adminRoleGrant {
	grant := adminRoleGrant{Role: role, GrantedAt: grantedAt}
	if grantedBy != nil {
		grant.GrantedBy = &adminStaffRef{ID: *grantedBy, DisplayName: deref(grantedByName)}
	}
	return grant
}

// getAdminUser returns an account and records that it was read.
func (m *Module) getAdminUser(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathUUID(r, "user_id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	var view adminUser
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		var err error
		if view, err = m.loadAdminUser(ctx, m.q.WithTx(tx), id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, staffEntry(r, audit.ActionRecordViewed, audit.TargetUser, id, "", nil))
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, view)
}

type reasonInput struct {
	Reason string `json:"reason"`
}

// suspendAdminUser suspends an account and ends its sessions.
func (m *Module) suspendAdminUser(w http.ResponseWriter, r *http.Request) error {
	return m.changeStanding(w, r, statusActive, statusSuspended, audit.ActionUserSuspended)
}

// reinstateAdminUser makes a suspended account active again.
func (m *Module) reinstateAdminUser(w http.ResponseWriter, r *http.Request) error {
	return m.changeStanding(w, r, statusSuspended, statusActive, audit.ActionUserReinstated)
}

// changeStanding moves an account between active and suspended. The change, its
// audit entry, the end of the account's sessions and the message to its holder
// commit together.
func (m *Module) changeStanding(w http.ResponseWriter, r *http.Request, from, to, action string) error {
	id, err := httpx.PathUUID(r, "user_id")
	if err != nil {
		return err
	}
	var in reasonInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	reason, ok := cleanReason(in.Reason)
	if !ok {
		return apperr.Validation(apperr.Field("reason", "invalid", reasonMessage))
	}
	ctx := r.Context()
	p := principal(r)

	var view adminUser
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		// Taken before the account, as a change of roles does, so that the two
		// cannot between them leave the platform without an admin.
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
		// Whoever may suspend members may not thereby remove staff: that needs the
		// permission to manage staff as well.
		if target.IsStaff && !p.Can(authz.ManageStaff) {
			return errForbidden
		}
		if err := requireOtherAccount(p, id); err != nil {
			return err
		}
		if target.Status != from {
			return errDecisionNotApplicable
		}
		var statusReason *string
		if to == statusSuspended {
			statusReason = &reason
		}
		if err := q.SetUserStatus(ctx, store.SetUserStatusParams{ID: id, Status: to, StatusReason: statusReason}); err != nil {
			return fmt.Errorf("identity: changing an account's status: %w", err)
		}
		metadata := map[string]any{"previous_status": from, "status": to}
		if to == statusSuspended && target.IsStaff {
			admins, err := q.CountActiveAdmins(ctx)
			if err != nil {
				return fmt.Errorf("identity: counting admins: %w", err)
			}
			if admins == 0 {
				return errLastAdmin
			}
		}
		if to == statusSuspended {
			revoked, err := m.deps.Auth.Sessions.RevokeAllForUser(ctx, tx, id, uuid.Nil, revokedSuspended)
			if err != nil {
				return err
			}
			metadata["sessions_revoked"] = revoked
			// Its links stop working with it: recovery, a pending sign-in, a
			// pending change of address.
			if err := withdrawTokens(ctx, q, id, purposePasswordReset, purposePendingSignIn, purposeEmailChange, purposeEmailVerify, purposePhoneCode); err != nil {
				return err
			}
		} else if err := q.ClearLoginFailures(ctx, id); err != nil {
			return fmt.Errorf("identity: clearing the sign-in throttle: %w", err)
		}
		if err := audit.Record(ctx, tx, staffEntry(r, action, audit.TargetUser, id, reason, metadata)); err != nil {
			return err
		}
		// A suspended account cannot read its notifications, so it is told by email.
		if m.emailDelivery() != deliveryUnavailable {
			message := m.reinstatedMessage(target.Email, target.DisplayName, id)
			if to == statusSuspended {
				message = m.suspendedMessage(target.Email, target.DisplayName, id, reason)
			}
			if err := m.queueEmail(ctx, tx, message); err != nil {
				return err
			}
		}
		view, err = m.loadAdminUser(ctx, q, id)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, view)
}
