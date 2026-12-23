package identity

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/identity/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// Refusals of the staff operations.
var (
	errDecisionNotApplicable = apperr.Conflict("decision_not_applicable", "This does not apply to the record as it stands now.")
	errOwnAccount            = apperr.Unprocessable("cannot_act_on_own_account", "You cannot do this to your own account.")
	errStaffAccount          = apperr.Unprocessable("staff_account", "A staff account can never be approved to bid.")
	errDocumentMissing       = apperr.Unprocessable("identity_document_missing",
		"Approval needs an identity document on file that has passed the malware scan.")
	errLastAdmin = apperr.Conflict("last_admin", "This would leave no active account with the admin role.")
)

// adminUserRef is the contract's AdminUserRef.
type adminUserRef struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
	Email       string    `json:"email"`
}

// adminStaffRef is the contract's AdminStaffRef.
type adminStaffRef struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
}

// staffEntry starts the audit entry of a staff action on a record.
func staffEntry(r *http.Request, action, targetType string, targetID uuid.UUID, reason string, metadata map[string]any) audit.Entry {
	p := principal(r)
	return audit.Entry{
		ActorUserID: &p.UserID,
		ActorKind:   audit.ActorStaff,
		ActorRoles:  p.Roles,
		Action:      action,
		TargetType:  targetType,
		TargetID:    targetID.String(),
		Reason:      reason,
		Metadata:    metadata,
		RequestID:   httpx.RequestIDFrom(r.Context()),
		IP:          httpx.ClientIPFrom(r.Context()),
	}
}

// cleanReason trims a staff reason and checks the length the contract gives it.
func cleanReason(raw string) (string, bool) {
	reason := strings.TrimSpace(raw)
	n := utf8.RuneCountInString(reason)
	return reason, n >= 10 && n <= 1000 && utf8.ValidString(reason)
}

const reasonMessage = "Give a reason of 10 to 1000 characters."

// searchTerm reads the q parameter of a staff list.
func searchTerm(r *http.Request) (string, error) {
	q := httpx.QueryString(r, "q")
	if utf8.RuneCountInString(q) > 80 {
		return "", apperr.Validation(apperr.Field("q", "too_long", "Search for at most 80 characters."))
	}
	return q, nil
}

type adminBidderSummary struct {
	User        adminUserRef  `json:"user"`
	Status      string        `json:"status"`
	LegalName   *string       `json:"legal_name"`
	City        *string       `json:"city"`
	BidLimit    *money.Amount `json:"bid_limit"`
	SubmittedAt *time.Time    `json:"submitted_at"`
	DecidedAt   *time.Time    `json:"decided_at"`
}

var bidderStatuses = []string{bidderDraft, bidderPending, bidderApproved, bidderRejected, bidderSuspended}

func (m *Module) listAdminBidderProfiles(w http.ResponseWriter, r *http.Request) error {
	page, err := pageOf(r)
	if err != nil {
		return err
	}
	term, err := searchTerm(r)
	if err != nil {
		return err
	}
	status := httpx.QueryString(r, "status")
	if status != "" && !contains(bidderStatuses, status) {
		return apperr.Validation(apperr.Field("status", "invalid", "Must be one of draft, pending, approved, rejected, suspended."))
	}
	params := store.ListAdminBidderProfilesParams{Status: status, Q: term, PageLimit: page.Limit(), PageOffset: page.Offset()}
	rows, err := m.q.ListAdminBidderProfiles(r.Context(), params)
	if err != nil {
		return fmt.Errorf("identity: listing bidder profiles: %w", err)
	}
	var total int64
	if len(rows) > 0 {
		total = rows[0].Total
	} else if page.Number > 1 {
		// Beyond the last page the window count has no row to travel on.
		params.PageLimit, params.PageOffset = 1, 0
		if first, err := m.q.ListAdminBidderProfiles(r.Context(), params); err != nil {
			return fmt.Errorf("identity: counting bidder profiles: %w", err)
		} else if len(first) > 0 {
			total = first[0].Total
		}
	}
	currency := m.deps.Market.Market.Currency
	items := make([]adminBidderSummary, 0, len(rows))
	for _, row := range rows {
		items = append(items, adminBidderSummary{
			User:   adminUserRef{ID: row.UserID, DisplayName: row.DisplayName, Email: row.Email},
			Status: row.Status, LegalName: row.LegalName, City: row.City,
			BidLimit:    money.FromMinorPtr(row.BidLimitMinor, currency),
			SubmittedAt: row.SubmittedAt, DecidedAt: row.DecidedAt,
		})
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}

// adminDocumentRef is the contract's AdminDocumentRef: it names a private file
// and never carries it.
type adminDocumentRef struct {
	AssetID    uuid.UUID `json:"asset_id"`
	Purpose    string    `json:"purpose"`
	Status     string    `json:"status"`
	ScanStatus string    `json:"scan_status"`
	CreatedAt  time.Time `json:"created_at"`
}

// adminBidderProfile is the contract's AdminBidderProfile.
type adminBidderProfile struct {
	User                 adminUserRef      `json:"user"`
	AccountStatus        string            `json:"account_status"`
	EmailVerified        bool              `json:"email_verified"`
	PhoneVerified        bool              `json:"phone_verified"`
	IsStaffAccount       bool              `json:"is_staff_account"`
	Status               string            `json:"status"`
	LegalName            *string           `json:"legal_name"`
	NationalIDLast4      *string           `json:"national_id_last4"`
	AddressLine          *string           `json:"address_line"`
	City                 *string           `json:"city"`
	IdentityDocument     *adminDocumentRef `json:"identity_document"`
	SameIdentityAccounts []adminUserRef    `json:"same_identity_accounts"`
	BidLimit             *money.Amount     `json:"bid_limit"`
	SubmittedAt          *time.Time        `json:"submitted_at"`
	DecidedAt            *time.Time        `json:"decided_at"`
	DecidedBy            *adminStaffRef    `json:"decided_by"`
	DecisionReason       *string           `json:"decision_reason"`
	CreatedAt            time.Time         `json:"created_at"`
	UpdatedAt            time.Time         `json:"updated_at"`
}

// loadAdminBidderProfile reads a profile as a reviewer sees it. The identity
// number itself is not selected: the reviewer gets its last four characters and
// the accounts that share it, found through the blind index.
func (m *Module) loadAdminBidderProfile(ctx context.Context, q *store.Queries, userID uuid.UUID) (adminBidderProfile, error) {
	row, err := q.GetAdminBidderProfile(ctx, userID)
	if isNotFound(err) {
		return adminBidderProfile{}, apperr.NotFound("bidder profile")
	}
	if err != nil {
		return adminBidderProfile{}, fmt.Errorf("identity: reading a bidder profile: %w", err)
	}
	view := adminBidderProfile{
		User:           adminUserRef{ID: row.UserID, DisplayName: row.DisplayName, Email: row.Email},
		AccountStatus:  row.AccountStatus,
		EmailVerified:  row.EmailVerified,
		PhoneVerified:  row.PhoneVerified,
		IsStaffAccount: row.IsStaffAccount,
		Status:         row.Status, LegalName: row.LegalName, NationalIDLast4: row.NationalIDLast4,
		AddressLine: row.AddressLine, City: row.City,
		SameIdentityAccounts: []adminUserRef{},
		BidLimit:             money.FromMinorPtr(row.BidLimitMinor, m.deps.Market.Market.Currency),
		SubmittedAt:          row.SubmittedAt, DecidedAt: row.DecidedAt, DecisionReason: row.DecisionReason,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	if row.IDDocumentAssetID != nil && row.DocumentPurpose != nil {
		view.IdentityDocument = &adminDocumentRef{
			AssetID: *row.IDDocumentAssetID, Purpose: *row.DocumentPurpose, Status: deref(row.DocumentStatus),
			ScanStatus: deref(row.DocumentScanStatus), CreatedAt: *row.DocumentCreatedAt,
		}
	}
	if row.DecidedBy != nil {
		view.DecidedBy = &adminStaffRef{ID: *row.DecidedBy, DisplayName: deref(row.DecidedByName)}
	}
	if len(row.NationalIDHmac) > 0 {
		others, err := q.ListSameIdentityAccounts(ctx, store.ListSameIdentityAccountsParams{UserID: userID, NationalIDHmac: row.NationalIDHmac})
		if err != nil {
			return adminBidderProfile{}, fmt.Errorf("identity: looking for accounts with the same identity number: %w", err)
		}
		for _, other := range others {
			view.SameIdentityAccounts = append(view.SameIdentityAccounts, adminUserRef{ID: other.ID, DisplayName: other.DisplayName, Email: other.Email})
		}
	}
	return view, nil
}

// getAdminBidderProfile returns a profile for review and records that it was read.
func (m *Module) getAdminBidderProfile(w http.ResponseWriter, r *http.Request) error {
	userID, err := httpx.PathUUID(r, "user_id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	var view adminBidderProfile
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		var err error
		if view, err = m.loadAdminBidderProfile(ctx, m.q.WithTx(tx), userID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, staffEntry(r, audit.ActionRecordViewed, audit.TargetBidderProfile, userID, "", nil))
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, view)
}

type bidderDecisionInput struct {
	Decision string  `json:"decision"`
	Reason   string  `json:"reason"`
	BidLimit *string `json:"bid_limit"`
}

// bidderDecision describes one of the four decisions on a bidder profile.
type bidderDecision struct {
	from     []string
	to       string
	action   string
	limit    bool
	notice   notify.Type
	outcome  string
	tellWhy  bool
	document bool
}

var bidderDecisions = map[string]bidderDecision{
	"approve": {from: []string{bidderPending, bidderApproved}, to: bidderApproved, action: audit.ActionBidderApproved,
		limit: true, notice: notify.BidderApproved, outcome: "approved", document: true},
	"reject": {from: []string{bidderPending}, to: bidderRejected, action: audit.ActionBidderRejected,
		notice: notify.BidderRejected, outcome: "rejected", tellWhy: true},
	"suspend": {from: []string{bidderApproved}, to: bidderSuspended, action: audit.ActionBidderSuspended,
		notice: notify.BidderRejected, outcome: "suspended", tellWhy: true},
	"reinstate": {from: []string{bidderSuspended}, to: bidderApproved, action: "bidder.reinstated",
		limit: true, notice: notify.BidderApproved, outcome: "reinstated"},
}

// decideAdminBidderProfile approves, rejects, suspends or reinstates a bidder.
// The change, its audit entry and the notice to the applicant commit together.
func (m *Module) decideAdminBidderProfile(w http.ResponseWriter, r *http.Request) error {
	userID, err := httpx.PathUUID(r, "user_id")
	if err != nil {
		return err
	}
	var in bidderDecisionInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	var invalid problems
	decision, known := bidderDecisions[in.Decision]
	if !known {
		invalid.add("decision", "invalid", "Must be approve, reject, suspend or reinstate.")
	}
	reason, ok := cleanReason(in.Reason)
	if !ok {
		invalid.add("reason", "invalid", reasonMessage)
	}
	currency := m.deps.Market.Market.Currency
	var limit *int64
	if in.BidLimit != nil {
		minor, err := money.Parse(*in.BidLimit, currency)
		switch {
		case known && !decision.limit:
			invalid.add("bid_limit", "not_applicable", "A bid limit is set only when approving or reinstating.")
		case err != nil || minor <= 0:
			invalid.add("bid_limit", "invalid", "Enter an amount greater than zero.")
		default:
			limit = &minor
		}
	}
	if err := invalid.err(); err != nil {
		return err
	}
	p := principal(r)
	if userID == p.UserID {
		return errOwnAccount
	}

	ctx := r.Context()
	var view adminBidderProfile
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.q.WithTx(tx)
		current, err := q.LockAdminBidderProfile(ctx, userID)
		if isNotFound(err) {
			return apperr.NotFound("bidder profile")
		}
		if err != nil {
			return fmt.Errorf("identity: reading a bidder profile: %w", err)
		}
		if !contains(decision.from, current.Status) {
			return errDecisionNotApplicable
		}
		if decision.to == bidderApproved && current.IsStaffAccount {
			return errStaffAccount
		}
		if decision.document && !current.DocumentChecked {
			return errDocumentMissing
		}
		// A decision that carries no limit leaves none: rejecting or suspending
		// keeps the stored one for the record of what was approved.
		newLimit := limit
		if !decision.limit {
			newLimit = current.BidLimitMinor
		}
		decidedAt, err := q.DecideBidderProfile(ctx, store.DecideBidderProfileParams{
			UserID: userID, Status: decision.to, BidLimitMinor: newLimit, DecidedBy: &p.UserID, DecisionReason: &reason,
		})
		if err != nil {
			return fmt.Errorf("identity: deciding a bidder profile: %w", err)
		}
		metadata := map[string]any{"decision": in.Decision, "previous_status": current.Status, "status": decision.to}
		if decision.limit {
			metadata["bid_limit_minor"] = newLimit
			metadata["currency"] = currency
		}
		if err := audit.Record(ctx, tx, staffEntry(r, decision.action, audit.TargetBidderProfile, userID, reason, metadata)); err != nil {
			return err
		}
		data := map[string]any{"decision": decision.outcome}
		if decision.tellWhy {
			data["reason"] = reason
		}
		if decision.limit && newLimit != nil {
			data["bid_limit_minor"] = *newLimit
			data["currency"] = currency
		}
		err = notify.Enqueue(ctx, tx, notify.Notice{
			UserID: userID, Type: decision.notice, DedupeKey: decision.outcome + ":" + decidedAt.UTC().Format(time.RFC3339Nano),
			Link: "/account/bidder-approval", Data: data,
		})
		if err != nil {
			return err
		}
		view, err = m.loadAdminBidderProfile(ctx, q, userID)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, view)
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// requireOtherAccount refuses staff acting on their own account.
func requireOtherAccount(p authn.Principal, target uuid.UUID) error {
	if p.UserID == target {
		return errOwnAccount
	}
	return nil
}
