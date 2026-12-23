package vehicles

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/vehicles/store"
)

var sellerStatuses = []string{sellerDraft, sellerPending, sellerVerified, sellerRejected, sellerSuspended}

// adminSellerSummary is the contract's AdminSellerProfileSummary.
type adminSellerSummary struct {
	User         adminUserRef `json:"user"`
	SellerType   string       `json:"seller_type"`
	Status       string       `json:"status"`
	LegalName    *string      `json:"legal_name"`
	BusinessName *string      `json:"business_name"`
	City         *string      `json:"city"`
	SubmittedAt  *time.Time   `json:"submitted_at"`
	DecidedAt    *time.Time   `json:"decided_at"`
}

func (m *Module) listAdminSellerProfiles(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r, defaultPageSize, maxPageSize)
	if err != nil {
		return err
	}
	var p problems
	var status *string
	if raw := httpx.QueryString(r, "status"); raw != "" {
		if !slices.Contains(sellerStatuses, raw) {
			p.add("status", "invalid_value", "Is not a seller status.")
		}
		status = &raw
	}
	q := httpx.QueryString(r, "q")
	if len(q) > 80 {
		p.add("q", "too_long", "Must be at most 80 characters.")
	}
	if err := p.err(); err != nil {
		return err
	}
	ctx, queries := r.Context(), store.New(m.deps.Pool)
	pattern := likePattern(q)
	total, err := queries.CountAdminSellerProfiles(ctx, store.CountAdminSellerProfilesParams{Status: status, Pattern: pattern})
	if err != nil {
		return fmt.Errorf("vehicles: counting seller profiles: %w", err)
	}
	rows, err := queries.ListAdminSellerProfiles(ctx, store.ListAdminSellerProfilesParams{
		Status: status, Pattern: pattern, PageLimit: page.Limit(), PageOffset: page.Offset(),
	})
	if err != nil {
		return fmt.Errorf("vehicles: listing seller profiles: %w", err)
	}
	summaries := make([]adminSellerSummary, 0, len(rows))
	for _, row := range rows {
		summaries = append(summaries, adminSellerSummary{
			User:       adminUserRef{ID: row.UserID, DisplayName: row.DisplayName, Email: row.Email},
			SellerType: row.SellerType, Status: row.Status,
			LegalName: row.LegalName, BusinessName: row.BusinessName, City: row.City,
			SubmittedAt: row.SubmittedAt, DecidedAt: row.DecidedAt,
		})
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(summaries, page.Info(total)))
}

// adminDocumentRef points at a private file without embedding it. The file is
// fetched through the media domain, which records who asked.
type adminDocumentRef struct {
	AssetID    uuid.UUID `json:"asset_id"`
	Purpose    string    `json:"purpose"`
	Status     string    `json:"status"`
	ScanStatus string    `json:"scan_status"`
	CreatedAt  time.Time `json:"created_at"`
}

type adminTeamMember struct {
	User    adminUserRef `json:"user"`
	Role    string       `json:"role"`
	AddedAt time.Time    `json:"added_at"`
}

// adminSellerProfile is the contract's AdminSellerProfile. The identity number
// appears as its last four characters; the full number is never returned.
type adminSellerProfile struct {
	User                 adminUserRef      `json:"user"`
	AccountStatus        string            `json:"account_status"`
	EmailVerified        bool              `json:"email_verified"`
	PhoneVerified        bool              `json:"phone_verified"`
	SellerType           string            `json:"seller_type"`
	Status               string            `json:"status"`
	LegalName            *string           `json:"legal_name"`
	BusinessName         *string           `json:"business_name"`
	NationalIDLast4      *string           `json:"national_id_last4"`
	AddressLine          *string           `json:"address_line"`
	City                 *string           `json:"city"`
	IdentityDocument     *adminDocumentRef `json:"identity_document"`
	SameIdentityAccounts []adminUserRef    `json:"same_identity_accounts"`
	Team                 []adminTeamMember `json:"team"`
	SubmittedAt          *time.Time        `json:"submitted_at"`
	DecidedAt            *time.Time        `json:"decided_at"`
	DecidedBy            *adminStaffRef    `json:"decided_by"`
	DecisionReason       *string           `json:"decision_reason"`
	CreatedAt            time.Time         `json:"created_at"`
	UpdatedAt            time.Time         `json:"updated_at"`
}

// adminSellerProfileOf builds the reviewer's view of a seller profile.
func (m *Module) adminSellerProfileOf(ctx context.Context, q pg.DBTX, profile store.SellerProfile) (adminSellerProfile, error) {
	queries := store.New(q)
	user, err := queries.GetUserRef(ctx, profile.UserID)
	if err != nil {
		return adminSellerProfile{}, fmt.Errorf("vehicles: reading the account of seller %s: %w", profile.UserID, err)
	}
	doc := adminSellerProfile{
		User:          adminUserRef{ID: user.ID, DisplayName: user.DisplayName, Email: user.Email},
		AccountStatus: user.Status, EmailVerified: user.EmailVerified, PhoneVerified: user.PhoneVerified,
		SellerType: profile.SellerType, Status: profile.Status,
		LegalName: profile.LegalName, BusinessName: profile.BusinessName, NationalIDLast4: profile.NationalIDLast4,
		AddressLine: profile.AddressLine, City: profile.City,
		SameIdentityAccounts: []adminUserRef{},
		Team:                 []adminTeamMember{},
		SubmittedAt:          profile.SubmittedAt, DecidedAt: profile.DecidedAt, DecisionReason: profile.DecisionReason,
		CreatedAt: profile.CreatedAt, UpdatedAt: profile.UpdatedAt,
	}
	if profile.IDDocumentAssetID != nil {
		document, err := queries.GetAssetRef(ctx, *profile.IDDocumentAssetID)
		switch {
		case err == nil:
			doc.IdentityDocument = &adminDocumentRef{
				AssetID: document.ID, Purpose: document.Purpose, Status: document.Status,
				ScanStatus: document.ScanStatus, CreatedAt: document.CreatedAt,
			}
		case !errors.Is(err, errNoRows):
			return adminSellerProfile{}, fmt.Errorf("vehicles: reading the identity document: %w", err)
		}
	}
	if profile.NationalIDHmac != nil {
		others, err := queries.ListSameIdentityAccounts(ctx, store.ListSameIdentityAccountsParams{
			UserID: profile.UserID, NationalIDHmac: profile.NationalIDHmac,
		})
		if err != nil {
			return adminSellerProfile{}, fmt.Errorf("vehicles: looking for accounts with the same identity number: %w", err)
		}
		for _, other := range others {
			doc.SameIdentityAccounts = append(doc.SameIdentityAccounts, adminUserRef{ID: other.ID, DisplayName: other.DisplayName, Email: other.Email})
		}
	}
	team, err := queries.ListAdminTeamMembers(ctx, profile.UserID)
	if err != nil {
		return adminSellerProfile{}, fmt.Errorf("vehicles: reading the seller's team: %w", err)
	}
	for _, member := range team {
		doc.Team = append(doc.Team, adminTeamMember{
			User: adminUserRef{ID: member.ID, DisplayName: member.DisplayName, Email: member.Email},
			Role: member.Role, AddedAt: member.AddedAt,
		})
	}
	if profile.DecidedBy != nil {
		decider, err := queries.GetUserRef(ctx, *profile.DecidedBy)
		if err != nil {
			return adminSellerProfile{}, fmt.Errorf("vehicles: reading who decided the seller profile: %w", err)
		}
		doc.DecidedBy = &adminStaffRef{ID: decider.ID, DisplayName: decider.DisplayName}
	}
	return doc, nil
}

func (m *Module) getAdminSellerProfile(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	userID, err := httpx.PathUUID(r, "user_id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	profile, err := store.New(m.deps.Pool).GetSellerProfile(ctx, userID)
	if errors.Is(err, errNoRows) {
		return notFound("seller profile")
	}
	if err != nil {
		return fmt.Errorf("vehicles: reading seller profile %s: %w", userID, err)
	}
	doc, err := m.adminSellerProfileOf(ctx, m.deps.Pool, profile)
	if err != nil {
		return err
	}
	// Identity details are private: who read them is recorded before they are
	// sent.
	if err := who.auditedStaff(ctx, m.deps.Pool, audit.ActionRecordViewed, audit.TargetSellerProfile, userID.String(), "", nil); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, doc)
}

type sellerDecisionInput struct {
	Decision opt[string] `json:"decision"`
	Reason   opt[string] `json:"reason"`
}

// sellerDecisions maps a decision to the status it applies to, the status it
// produces and how it is recorded.
var sellerDecisions = map[string]struct {
	from, to string
	action   string
}{
	"verify":    {sellerPending, sellerVerified, audit.ActionSellerVerified},
	"reject":    {sellerPending, sellerRejected, audit.ActionSellerRejected},
	"suspend":   {sellerVerified, sellerSuspended, audit.ActionSellerSuspended},
	"reinstate": {sellerSuspended, sellerVerified, actionSellerReinstated},
}

func (m *Module) decideAdminSellerProfile(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	userID, err := httpx.PathUUID(r, "user_id")
	if err != nil {
		return err
	}
	var in sellerDecisionInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	var p problems
	required(&p, "decision", in.Decision)
	decision := ""
	if usable(&p, "decision", in.Decision, false) {
		decision = deref(p.choice("decision", in.Decision, "verify", "reject", "suspend", "reinstate"))
	}
	reason := p.reason(in.Reason)
	if err := p.err(); err != nil {
		return err
	}
	rule := sellerDecisions[decision]

	var doc adminSellerProfile
	err = m.inTx(r.Context(), func(tx pgx.Tx) error {
		ctx, queries := r.Context(), store.New(tx)
		profile, err := queries.LockSellerProfile(ctx, userID)
		if errors.Is(err, errNoRows) {
			return notFound("seller profile")
		}
		if err != nil {
			return fmt.Errorf("vehicles: locking seller profile %s: %w", userID, err)
		}
		// Nobody decides on their own profile, or on that of a seller they act for.
		if userID == who.UserID {
			return errOwnRecord
		}
		onTeam, err := queries.IsTeamMember(ctx, store.IsTeamMemberParams{SellerUserID: userID, MemberUserID: who.UserID})
		if err != nil {
			return fmt.Errorf("vehicles: reading the seller's team: %w", err)
		}
		if onTeam {
			return errOwnRecord
		}
		if profile.Status != rule.from {
			return errDecisionNotApplicable
		}
		if decision == "verify" {
			// The label "seller identity checked" rests on this decision, and the
			// decision rests on a document that is really on file.
			if profile.IDDocumentAssetID == nil {
				return errIdentityDocumentMissing
			}
			err := m.checkIdentityDocument(ctx, queries, *profile.IDDocumentAssetID, userID, true)
			if _, refused := apperr.As(err); refused || errors.Is(err, errIdentityDocumentNotReady) {
				return errIdentityDocumentMissing
			}
			if err != nil {
				return err
			}
		}
		decided, err := queries.DecideSellerProfile(ctx, store.DecideSellerProfileParams{
			UserID: userID, Status: rule.to, DecidedBy: &who.UserID, DecisionReason: &reason,
		})
		if err != nil {
			return fmt.Errorf("vehicles: deciding seller profile %s: %w", userID, err)
		}
		err = who.auditedStaff(ctx, tx, rule.action, audit.TargetSellerProfile, userID.String(), reason,
			map[string]any{"decision": decision, "from_status": rule.from, "to_status": rule.to})
		if err != nil {
			return err
		}
		if err := notify.Enqueue(ctx, tx, sellerDecisionNotice(userID, decision, reason, decided.DecidedAt)); err != nil {
			return err
		}
		doc, err = m.adminSellerProfileOf(ctx, tx, decided)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, doc)
}

// sellerDecisionNotice tells the seller what was decided. A rejection and a
// suspension carry the reason, which staff write for the seller to read. The
// catalogue has no type of its own for a suspension: it is an event that changes
// what the account can do, so it travels as an account notice, which cannot be
// switched off.
func sellerDecisionNotice(userID uuid.UUID, decision, reason string, decidedAt *time.Time) notify.Notice {
	occurrence := decision
	if decidedAt != nil {
		occurrence += ":" + decidedAt.UTC().Format(time.RFC3339Nano)
	}
	notice := notify.Notice{UserID: userID, DedupeKey: occurrence, Link: "/selling/profile"}
	switch decision {
	case "verify", "reinstate":
		notice.Type = notify.SellerVerified
	case "reject":
		notice.Type = notify.SellerRejected
		notice.Data = map[string]any{"reason": reason}
	default:
		notice.Type = notify.AccountSecurity
		notice.Data = map[string]any{"event": "seller_profile_suspended", "reason": reason}
		if decidedAt != nil {
			notice.Data["occurred_at"] = decidedAt.UTC().Format(time.RFC3339)
		}
	}
	return notice
}
