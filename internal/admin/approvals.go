package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/admin/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

var (
	errApprovalNotFound = apperr.NotFound("approval request")
	errSamePerson       = apperr.Conflict("same_person_approval",
		"You made this request, so a different member of staff has to decide it.")
	errApprovalNotPending = apperr.Conflict("approval_not_pending", "This request has already been decided or withdrawn.")
	errApprovalExpired    = apperr.Conflict("approval_expired", "This request has expired. A new one is needed.")
	errNotRequester       = apperr.Forbidden(apperr.CodeForbidden, "Only the person who made a request can withdraw it.")
)

const codeApprovalNotExecutable = "approval_not_executable"

// notExecutable says why an approved action could not be carried out. The request
// stays pending either way.
func notExecutable(detail string) *apperr.Error {
	if detail == "" {
		detail = "This action can no longer be carried out."
	}
	return apperr.Conflict(codeApprovalNotExecutable, detail+" The request is still pending: reject it.")
}

// approvalResponse is the contract's AdminApproval.
type approvalResponse struct {
	ID                uuid.UUID          `json:"id"`
	Action            string             `json:"action"`
	TargetType        string             `json:"target_type"`
	TargetID          uuid.UUID          `json:"target_id"`
	Auction           *auctionRef        `json:"auction"`
	PayoutDestination *payoutDestination `json:"payout_destination"`
	Reason            string             `json:"reason"`
	RequestedBy       staffRef           `json:"requested_by"`
	RequestedAt       time.Time          `json:"requested_at"`
	Status            string             `json:"status"`
	DecidedBy         *staffRef          `json:"decided_by"`
	DecidedAt         *time.Time         `json:"decided_at"`
	DecisionReason    *string            `json:"decision_reason"`
	ExecutedAt        *time.Time         `json:"executed_at"`
	ExpiresAt         time.Time          `json:"expires_at"`
	CanDecide         bool               `json:"can_decide"`
}

// payoutDestination is AdminPayoutDestination: the bank account a request would
// make active. The account number is its last four characters and nothing more.
type payoutDestination struct {
	ID                 uuid.UUID             `json:"id"`
	Seller             userRef               `json:"seller"`
	SellerLegalName    *string               `json:"seller_legal_name"`
	SellerBusinessName *string               `json:"seller_business_name"`
	Method             string                `json:"method"`
	BankName           string                `json:"bank_name"`
	AccountTitle       string                `json:"account_title"`
	IBANLast4          string                `json:"iban_last4"`
	Status             string                `json:"status"`
	Approval           *approvalRef          `json:"approval"`
	Replaces           *payoutDestinationRef `json:"replaces"`
	RequestedAt        time.Time             `json:"requested_at"`
	ActivatedAt        *time.Time            `json:"activated_at"`
}

// approvalRef is AdminApprovalRef.
type approvalRef struct {
	ID     uuid.UUID `json:"id"`
	Action string    `json:"action"`
	Status string    `json:"status"`
}

// payoutDestinationRef is AdminPayoutDestinationRef.
type payoutDestinationRef struct {
	ID           uuid.UUID `json:"id"`
	BankName     string    `json:"bank_name"`
	AccountTitle string    `json:"account_title"`
	IBANLast4    string    `json:"iban_last4"`
	Status       string    `json:"status"`
}

func (m *Module) listApprovals(w http.ResponseWriter, r *http.Request) error {
	p, err := staff(r)
	if err != nil {
		return err
	}
	params := store.ListApprovalsParams{Actions: visibleApprovalActions(p)}
	var problems []apperr.FieldError
	if raw := httpx.QueryString(r, "action"); raw != "" {
		seats, known := approvalPermissions[dualcontrol.Action(raw)]
		switch {
		case !known:
			problems = append(problems, apperr.Field("action", "invalid_value", "Is not a two-person action."))
		case !p.Can(seats.request) && !p.Can(seats.approve):
			return errForbidden
		default:
			params.Actions = []string{raw}
		}
	}
	if raw := httpx.QueryString(r, "status"); raw != "" {
		if !validApprovalStatus(raw) {
			problems = append(problems, apperr.Field("status", "invalid_value", "Is not an approval status."))
		} else {
			params.Status = &raw
		}
	}
	if err := validation(problems); err != nil {
		return err
	}
	page, err := httpx.ParsePage(r, defaultPageSize, maxPageSize)
	if err != nil {
		return err
	}
	params.PageLimit, params.PageOffset = page.Limit(), page.Offset()

	ctx := r.Context()
	rows, err := m.queries.ListApprovals(ctx, params)
	if err != nil {
		return fmt.Errorf("admin: listing approvals: %w", err)
	}
	var total int64
	switch {
	case len(rows) > 0:
		total = rows[0].Total
	case page.Number > 1:
		// A page past the end has no row to carry the total.
		params.PageLimit, params.PageOffset = 1, 0
		first, err := m.queries.ListApprovals(ctx, params)
		if err != nil {
			return fmt.Errorf("admin: counting approvals: %w", err)
		}
		if len(first) > 0 {
			total = first[0].Total
		}
	}
	approvals := make([]store.GetApprovalRow, len(rows))
	for i, row := range rows {
		approvals[i] = store.GetApprovalRow{
			ID: row.ID, Action: row.Action, TargetType: row.TargetType, TargetID: row.TargetID,
			Reason: row.Reason, RequestedBy: row.RequestedBy, RequestedAt: row.RequestedAt, Status: row.Status,
			DecidedBy: row.DecidedBy, DecidedAt: row.DecidedAt, DecisionReason: row.DecisionReason,
			ExecutedAt: row.ExecutedAt, ExpiresAt: row.ExpiresAt,
		}
	}
	items, err := buildApprovals(ctx, m.queries, p, approvals)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}

func (m *Module) getApproval(w http.ResponseWriter, r *http.Request) error {
	p, err := staff(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	row, err := m.queries.GetApproval(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errApprovalNotFound
	}
	if err != nil {
		return fmt.Errorf("admin: reading approval %s: %w", id, err)
	}
	seats, known := approvalPermissions[dualcontrol.Action(row.Action)]
	if !known || (!p.Can(seats.request) && !p.Can(seats.approve)) {
		return errForbidden
	}
	items, err := buildApprovals(ctx, m.queries, p, []store.GetApprovalRow{row})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, items[0])
}

// buildApprovals renders requests with the lot or the payout destination each is
// about and the people involved.
func buildApprovals(ctx context.Context, q *store.Queries, p authn.Principal, rows []store.GetApprovalRow) ([]approvalResponse, error) {
	var (
		want         wanted
		destinations []uuid.UUID
	)
	for _, row := range rows {
		want.user(&row.RequestedBy, row.DecidedBy)
		switch row.TargetType {
		case dualcontrol.TargetAuction:
			want.auction(&row.TargetID)
		case dualcontrol.TargetPayoutDestination:
			destinations = append(destinations, row.TargetID)
		}
	}
	found, err := loadRefs(ctx, q, want)
	if err != nil {
		return nil, err
	}
	payouts, err := loadPayoutDestinations(ctx, q, distinct(destinations))
	if err != nil {
		return nil, err
	}

	items := make([]approvalResponse, len(rows))
	for i, row := range rows {
		seats := approvalPermissions[dualcontrol.Action(row.Action)]
		item := approvalResponse{
			ID:             row.ID,
			Action:         row.Action,
			TargetType:     row.TargetType,
			TargetID:       row.TargetID,
			Reason:         row.Reason,
			RequestedAt:    row.RequestedAt,
			Status:         row.Status,
			DecidedBy:      found.staff(row.DecidedBy),
			DecidedAt:      row.DecidedAt,
			DecisionReason: row.DecisionReason,
			ExecutedAt:     row.ExecutedAt,
			ExpiresAt:      row.ExpiresAt,
			// The second seat belongs to somebody else, whatever their role.
			CanDecide: row.Status == string(dualcontrol.StatusPending) && p.Can(seats.approve) && row.RequestedBy != p.UserID,
		}
		if by := found.staff(&row.RequestedBy); by != nil {
			item.RequestedBy = *by
		}
		switch row.TargetType {
		case dualcontrol.TargetAuction:
			item.Auction = found.auction(&row.TargetID)
		case dualcontrol.TargetPayoutDestination:
			if destination, ok := payouts[row.TargetID]; ok {
				item.PayoutDestination = &destination
			}
		}
		items[i] = item
	}
	return items, nil
}

func loadPayoutDestinations(ctx context.Context, q *store.Queries, ids []uuid.UUID) (map[uuid.UUID]payoutDestination, error) {
	found := make(map[uuid.UUID]payoutDestination, len(ids))
	if len(ids) == 0 {
		return found, nil
	}
	rows, err := q.ListPayoutDestinations(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("admin: reading payout destinations: %w", err)
	}
	latest, err := q.ListLatestPayoutApprovals(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("admin: reading the approvals of payout destinations: %w", err)
	}
	requests := make(map[uuid.UUID]approvalRef, len(latest))
	for _, request := range latest {
		requests[request.TargetID] = approvalRef{ID: request.ID, Action: request.Action, Status: request.Status}
	}
	for _, row := range rows {
		destination := payoutDestination{
			ID:                 row.ID,
			Seller:             userRef{ID: row.SellerUserID, DisplayName: row.SellerDisplayName, Email: row.SellerEmail},
			SellerLegalName:    row.SellerLegalName,
			SellerBusinessName: row.SellerBusinessName,
			Method:             row.Method,
			BankName:           row.BankName,
			AccountTitle:       row.AccountTitle,
			IBANLast4:          row.IBANLast4,
			Status:             row.Status,
			RequestedAt:        row.RequestedAt,
			ActivatedAt:        row.ActivatedAt,
		}
		if request, ok := requests[row.ID]; ok {
			destination.Approval = &request
		}
		if row.ReplacesID != nil {
			destination.Replaces = &payoutDestinationRef{
				ID:           *row.ReplacesID,
				BankName:     deref(row.ReplacesBankName),
				AccountTitle: deref(row.ReplacesAccountTitle),
				IBANLast4:    deref(row.ReplacesIBANLast4),
				Status:       deref(row.ReplacesStatus),
			}
		}
		found[row.ID] = destination
	}
	return found, nil
}

// decision is what a member of staff does with a pending request.
type decision int

const (
	decisionApprove decision = iota
	decisionReject
	decisionWithdraw
)

func (m *Module) approveApproval(w http.ResponseWriter, r *http.Request) error {
	return m.decideApproval(w, r, decisionApprove)
}

func (m *Module) rejectApproval(w http.ResponseWriter, r *http.Request) error {
	return m.decideApproval(w, r, decisionReject)
}

func (m *Module) withdrawApproval(w http.ResponseWriter, r *http.Request) error {
	return m.decideApproval(w, r, decisionWithdraw)
}

// decideApproval approves, rejects or withdraws a request in one transaction with
// its audit entry and, for an approval, with the action itself: dualcontrol runs the
// registered executor before the transaction commits, so there is never an approved
// request waiting to be carried out.
func (m *Module) decideApproval(w http.ResponseWriter, r *http.Request, what decision) error {
	p, err := staff(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Reason *string `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	reason, problems := checkReason(in.Reason)
	if err := validation(problems); err != nil {
		return err
	}

	ctx := r.Context()
	var (
		response approvalResponse
		// expired is set when the request ran out of time: marking it expired is
		// committed, and the caller is then told why nothing was decided.
		expired bool
	)
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.queries.WithTx(tx)
		locked, err := q.LockApproval(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errApprovalNotFound
		}
		if err != nil {
			return fmt.Errorf("admin: locking approval %s: %w", id, err)
		}
		seats, known := approvalPermissions[dualcontrol.Action(locked.Action)]
		if !known {
			return errForbidden
		}

		action := audit.ActionApprovalApproved
		switch what {
		case decisionApprove:
			if !p.Can(seats.approve) {
				return errForbidden
			}
			_, err = m.deps.Approvals.Approve(ctx, tx, id, p.UserID, reason)
		case decisionReject:
			action = audit.ActionApprovalRejected
			if !p.Can(seats.approve) {
				return errForbidden
			}
			_, err = m.deps.Approvals.Reject(ctx, tx, id, p.UserID, reason)
		case decisionWithdraw:
			action = audit.ActionApprovalWithdrawn
			if !p.Can(seats.request) {
				return errForbidden
			}
			// Taking a request back is for the person who made it, in any state.
			if locked.RequestedBy != p.UserID {
				return errNotRequester
			}
			_, err = m.deps.Approvals.Withdraw(ctx, tx, id, p.UserID, reason)
		}
		if errors.Is(err, dualcontrol.ErrExpired) {
			expired = true
			if locked.Status != string(dualcontrol.StatusPending) {
				return nil
			}
			// dualcontrol has just marked it; the sweeper will not see it again,
			// so its audit entry is written here, as the sweeper would have.
			return audit.Record(ctx, tx, audit.Entry{
				ActorKind:  audit.ActorSystem,
				Action:     audit.ActionApprovalExpired,
				TargetType: audit.TargetApproval,
				TargetID:   id.String(),
				Metadata:   approvalMetadata(locked),
				RequestID:  httpx.RequestIDFrom(ctx),
			})
		}
		if err != nil {
			return approvalError(err)
		}

		row, err := q.GetApproval(ctx, id)
		if err != nil {
			return fmt.Errorf("admin: reading approval %s: %w", id, err)
		}
		items, err := buildApprovals(ctx, q, p, []store.GetApprovalRow{row})
		if err != nil {
			return err
		}
		response = items[0]

		metadata := approvalMetadata(locked)
		if what != decisionWithdraw {
			// The person who asked is told how it ended; the one who withdraws knows.
			requesters, err := q.ListUserRefs(ctx, []uuid.UUID{locked.RequestedBy})
			if err != nil {
				return fmt.Errorf("admin: reading the requester of approval %s: %w", id, err)
			}
			metadata["requester_notice"] = deliveryUnavailable
			if len(requesters) == 1 && sendableAddress(requesters[0].Email) {
				requester := userRef{ID: requesters[0].ID, DisplayName: requesters[0].DisplayName, Email: requesters[0].Email}
				delivery, err := m.queueEmail(ctx, tx, m.approvalDecidedEmail(requester, p.DisplayName, response, reason))
				if err != nil {
					return err
				}
				metadata["requester_notice"] = delivery
			}
		}
		entry := staffEntry(ctx, p, action, audit.TargetApproval, id.String())
		entry.Reason, entry.Metadata = reason, metadata
		return audit.Record(ctx, tx, entry)
	})
	if err != nil {
		return err
	}
	if expired {
		return errApprovalExpired
	}
	return httpx.JSON(w, http.StatusOK, response)
}

// approvalMetadata is what every audit entry about a request says of it.
func approvalMetadata(locked store.LockApprovalRow) map[string]any {
	return map[string]any{
		"action":       locked.Action,
		"target_type":  locked.TargetType,
		"target_id":    locked.TargetID.String(),
		"requested_by": locked.RequestedBy.String(),
	}
}

// approvalError maps what dualcontrol refuses onto the contract's answers. The
// domain that owns an action declines to carry it out by returning an
// *apperr.Error from its executor, or by running into one of the schema's guards;
// either leaves the request pending and is reported as approval_not_executable.
// Anything else is a fault.
func approvalError(err error) error {
	switch {
	case errors.Is(err, dualcontrol.ErrNotFound):
		return errApprovalNotFound
	case errors.Is(err, dualcontrol.ErrSamePerson):
		return errSamePerson
	case errors.Is(err, dualcontrol.ErrNotPending):
		return errApprovalNotPending
	case errors.Is(err, dualcontrol.ErrExpired):
		return errApprovalExpired
	case errors.Is(err, dualcontrol.ErrNotRequester):
		return errNotRequester
	case errors.Is(err, dualcontrol.ErrNotStaff):
		return errForbidden
	case errors.Is(err, dualcontrol.ErrReasonRequired):
		return apperr.Validation(apperr.Field("reason", "required", "Give a reason."))
	case errors.Is(err, dualcontrol.ErrNoExecutor):
		return notExecutable("Nothing in this deployment can carry this action out.")
	}
	if known, ok := apperr.As(err); ok && known.Status >= http.StatusBadRequest && known.Status < http.StatusInternalServerError {
		return notExecutable(known.Message).Wrap(err)
	}
	if pg.IsCheckViolation(err) || pg.IsRestrictViolation(err) {
		return notExecutable("").Wrap(err)
	}
	return err
}

func validApprovalStatus(status string) bool {
	switch dualcontrol.Status(status) {
	case dualcontrol.StatusPending, dualcontrol.StatusApproved, dualcontrol.StatusRejected,
		dualcontrol.StatusWithdrawn, dualcontrol.StatusExpired:
		return true
	}
	return false
}
