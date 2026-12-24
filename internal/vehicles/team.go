package vehicles

import (
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/vehicles/store"
)

// A seller's team is a declaration, not a grant: linking an account gives it no
// access to the seller's listings, sales or payout details. What it does is close
// a door. From the moment an account is linked, the bid ledger's own trigger
// refuses any bid from it on that seller's lots.

// teamMember is the contract's SellerTeamMember. Nothing but the address is
// returned about the account, so linking cannot be used to learn who is behind
// an address.
type teamMember struct {
	Email   string    `json:"email"`
	Role    string    `json:"role"`
	AddedAt time.Time `json:"added_at"`
}

func (m *Module) listSellerTeam(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePage(r, defaultPageSize, maxPageSize)
	if err != nil {
		return err
	}
	queries := store.New(m.deps.Pool)
	total, err := queries.CountTeamMembers(r.Context(), who.UserID)
	if err != nil {
		return fmt.Errorf("vehicles: counting team members: %w", err)
	}
	rows, err := queries.ListTeamMembers(r.Context(), store.ListTeamMembersParams{
		SellerUserID: who.UserID, PageLimit: page.Limit(), PageOffset: page.Offset(),
	})
	if err != nil {
		return fmt.Errorf("vehicles: listing team members: %w", err)
	}
	members := make([]teamMember, 0, len(rows))
	for _, row := range rows {
		members = append(members, teamMember{Email: row.Email, Role: row.Role, AddedAt: row.AddedAt})
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(members, page.Info(total)))
}

type teamMemberInput struct {
	Email opt[string] `json:"email"`
	Role  opt[string] `json:"role"`
}

// emailAddress validates an address as the contract's EmailAddress and returns
// it trimmed. Addresses are compared without regard to case by the database.
func (p *problems) emailAddress(field string, o opt[string]) string {
	required(p, field, o)
	if !usable(p, field, o, false) {
		return ""
	}
	return p.emailValue(field, o.value)
}

func (p *problems) emailValue(field, raw string) string {
	address := strings.TrimSpace(raw)
	parsed, err := mail.ParseAddress(address)
	if err != nil || parsed.Address != address || len(address) < 3 || len(address) > 254 || strings.ContainsAny(address, " \t\r\n") {
		p.add(field, "invalid_email", "Must be an email address.")
		return ""
	}
	return address
}

func (m *Module) addSellerTeamMember(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	var in teamMemberInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	var p problems
	email := p.emailAddress("email", in.Email)
	required(&p, "role", in.Role)
	role := "agent"
	if usable(&p, "role", in.Role, false) {
		if chosen := p.choice("role", in.Role, "agent", "staff"); chosen != nil {
			role = *chosen
		}
	}
	if err := p.err(); err != nil {
		return err
	}

	var added teamMember
	err = m.inTx(r.Context(), func(tx pgx.Tx) error {
		ctx, queries := r.Context(), store.New(tx)
		// The limit is a count over rows that do not exist yet, so the account's
		// additions are taken one at a time.
		if err := queries.LockSellerScope(ctx, "team:"+who.UserID.String()); err != nil {
			return fmt.Errorf("vehicles: locking the team: %w", err)
		}
		account, err := queries.FindAccountByEmail(ctx, email)
		switch {
		case errors.Is(err, errNoRows):
			return errTeamMemberNotFound
		case err != nil:
			return fmt.Errorf("vehicles: looking up the account: %w", err)
		case account.ID == who.UserID:
			return errCannotAddSelf
		}
		already, err := queries.IsTeamMember(ctx, store.IsTeamMemberParams{SellerUserID: who.UserID, MemberUserID: account.ID})
		if err != nil {
			return fmt.Errorf("vehicles: reading the team: %w", err)
		}
		if already {
			return errTeamMemberExists
		}
		count, err := queries.CountTeamMembers(ctx, who.UserID)
		if err != nil {
			return fmt.Errorf("vehicles: counting team members: %w", err)
		}
		if count >= maxTeamMembers {
			return errTeamLimitReached
		}
		addedAt, err := queries.AddTeamMember(ctx, store.AddTeamMemberParams{
			SellerUserID: who.UserID, MemberUserID: account.ID, Role: role,
		})
		if errors.Is(err, errNoRows) {
			return errTeamMemberExists
		}
		if err != nil {
			return fmt.Errorf("vehicles: adding the team member: %w", err)
		}
		added = teamMember{Email: email, Role: role, AddedAt: addedAt}
		return who.audited(ctx, tx, actionTeamMemberAdded, audit.TargetUser, who.UserID.String(),
			map[string]any{"member_user_id": account.ID.String(), "role": role})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, added)
}

func (m *Module) removeSellerTeamMember(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	var p problems
	raw := httpx.QueryString(r, "email")
	if raw == "" {
		p.add("email", "required", "Is required.")
	}
	email := ""
	if raw != "" {
		email = p.emailValue("email", raw)
	}
	if err := p.err(); err != nil {
		return err
	}
	err = m.inTx(r.Context(), func(tx pgx.Tx) error {
		ctx := r.Context()
		memberID, err := store.New(tx).RemoveTeamMember(ctx, store.RemoveTeamMemberParams{SellerUserID: who.UserID, Email: email})
		if errors.Is(err, errNoRows) {
			return apperr.NotFound("team member")
		}
		if err != nil {
			return fmt.Errorf("vehicles: removing the team member: %w", err)
		}
		return who.audited(ctx, tx, actionTeamMemberRemoved, audit.TargetUser, who.UserID.String(),
			map[string]any{"member_user_id": memberID.String()})
	})
	if err != nil {
		return err
	}
	return httpx.OK(w)
}
