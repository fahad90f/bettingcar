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
	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/platform/secrets"
	"github.com/fahad90f/bettingcar/internal/vehicles/store"
)

// A payout destination is where a seller's proceeds are sent, which makes it the
// most valuable thing to change in an account that has been taken over. Three
// things stand in the way:
//
//   - the seller must have proved who they are in the last few minutes to ask;
//   - the request only creates a pending destination, and tells the account
//     holder through a notification they cannot switch off;
//   - it becomes active only when two different members of staff have agreed, one
//     requesting and one approving. The database refuses an activation without
//     that approval, whoever asks.
//
// The account number is encrypted on arrival and bound to its row. Nothing ever
// returns it: every view shows the last four characters.

// Payout destination statuses, as stored in payout_destinations.status.
const (
	destinationPending  = "pending_approval"
	destinationActive   = "active"
	destinationRejected = "rejected"

	// uniquePendingDestination is the index that allows one waiting request per
	// seller.
	uniquePendingDestination = "payout_destinations_one_pending"
)

// payoutDestination is the contract's PayoutDestination: as its owner sees it.
type payoutDestination struct {
	ID              uuid.UUID  `json:"id"`
	Method          string     `json:"method"`
	BankName        string     `json:"bank_name"`
	AccountTitle    string     `json:"account_title"`
	IBANLast4       string     `json:"iban_last4"`
	Status          string     `json:"status"`
	RequestedAt     time.Time  `json:"requested_at"`
	ActivatedAt     *time.Time `json:"activated_at"`
	RejectionReason *string    `json:"rejection_reason"`
}

// sellerPayoutDestinations is the contract's SellerPayoutDestination.
type sellerPayoutDestinations struct {
	Active       *payoutDestination `json:"active"`
	Pending      *payoutDestination `json:"pending"`
	LastRejected *payoutDestination `json:"last_rejected"`
}

func (m *Module) getPayoutDestination(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	// A request staff rejected a moment ago must read as rejected now.
	if err := m.syncRejectedDestinations(r.Context(), &who.UserID); err != nil {
		return err
	}
	rows, err := store.New(m.deps.Pool).ListSellerPayoutDestinations(r.Context(), who.UserID)
	if err != nil {
		return fmt.Errorf("vehicles: reading payout destinations: %w", err)
	}
	var out sellerPayoutDestinations
	for _, row := range rows { // newest request first
		destination := payoutDestination{
			ID: row.ID, Method: row.Method, BankName: row.BankName, AccountTitle: row.AccountTitle,
			IBANLast4: row.IBANLast4, Status: row.Status, RequestedAt: row.RequestedAt, ActivatedAt: row.ActivatedAt,
		}
		switch {
		case row.Status == destinationActive && out.Active == nil:
			out.Active = &destination
		case row.Status == destinationPending && out.Pending == nil:
			out.Pending = &destination
		case row.Status == destinationRejected && out.LastRejected == nil && out.Active == nil:
			// Rows come newest first, so a rejection seen before the active
			// destination is newer than it.
			destination.RejectionReason = row.RejectionReason
			out.LastRejected = &destination
		}
	}
	return httpx.JSON(w, http.StatusOK, out)
}

type payoutDestinationInput struct {
	BankName     opt[string] `json:"bank_name"`
	AccountTitle opt[string] `json:"account_title"`
	IBAN         opt[string] `json:"iban"`
}

func (m *Module) requestPayoutDestination(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	var in payoutDestinationInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	var p problems
	required(&p, "bank_name", in.BankName)
	required(&p, "account_title", in.AccountTitle)
	required(&p, "iban", in.IBAN)
	bankName, accountTitle, iban := "", "", ""
	if usable(&p, "bank_name", in.BankName, false) {
		bankName = deref(p.text("bank_name", in.BankName, 2, 120, false))
	}
	if usable(&p, "account_title", in.AccountTitle, false) {
		accountTitle = deref(p.text("account_title", in.AccountTitle, 2, 120, false))
	}
	if usable(&p, "iban", in.IBAN, false) {
		normalised, ok := normaliseIBAN(in.IBAN.value)
		if !ok {
			p.add("iban", "invalid_iban", "Is not a valid IBAN. Check it against your bank statement.")
		}
		iban = normalised
	}
	if err := p.err(); err != nil {
		return err
	}

	var created payoutDestination
	err = m.inTx(r.Context(), func(tx pgx.Tx) error {
		ctx, queries := r.Context(), store.New(tx)
		if err := m.markRejectedDestinations(ctx, tx, &who.UserID); err != nil {
			return err
		}
		if err := requireSubmittedProfile(ctx, tx, who.UserID); err != nil {
			return err
		}
		id := uuid.New()
		row, err := queries.InsertPayoutDestination(ctx, store.InsertPayoutDestinationParams{
			ID:            id,
			SellerUserID:  who.UserID,
			BankName:      bankName,
			AccountTitle:  accountTitle,
			IBANEncrypted: m.seal(iban, "payout_destinations", columnIBAN, id),
			IBANHmac:      m.deps.Keyring.BlindIndex(secrets.PurposeIBAN, iban),
			IBANLast4:     secrets.Last4(iban),
		})
		if pg.IsUniqueViolation(err, uniquePendingDestination) {
			return errPayoutChangePending
		}
		if err != nil {
			return fmt.Errorf("vehicles: storing the payout destination: %w", err)
		}
		created = payoutDestination{
			ID: row.ID, Method: row.Method, BankName: row.BankName, AccountTitle: row.AccountTitle,
			IBANLast4: row.IBANLast4, Status: row.Status, RequestedAt: row.RequestedAt, ActivatedAt: row.ActivatedAt,
		}
		err = who.audited(ctx, tx, audit.ActionPayoutDestinationRequested, audit.TargetPayoutDestination, id.String(),
			map[string]any{"bank_name": bankName, "iban_last4": row.IBANLast4})
		if err != nil {
			return err
		}
		// Told at once, by a notification the account holder cannot switch off:
		// if they did not ask for this, they know before staff act on it.
		data := map[string]any{
			"event":                 "payout_destination_requested",
			"occurred_at":           row.RequestedAt.UTC().Format(time.RFC3339),
			"payout_destination_id": id.String(),
		}
		if who.ip.IsValid() {
			data["ip"] = who.ip.Unmap().String()
		}
		return notify.Enqueue(ctx, tx, notify.Notice{
			UserID:    who.UserID,
			Type:      notify.AccountSecurity,
			DedupeKey: "payout_destination_requested:" + id.String(),
			Link:      "/selling/payout",
			Data:      data,
		})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, created)
}

// syncRejectedDestinations closes the destinations whose approval request was
// rejected, for one seller or for all, in a transaction of its own.
func (m *Module) syncRejectedDestinations(ctx context.Context, sellerID *uuid.UUID) error {
	return m.inTx(ctx, func(tx pgx.Tx) error { return m.markRejectedDestinations(ctx, tx, sellerID) })
}

// markRejectedDestinations does the work of syncRejectedDestinations inside the
// caller's transaction. A rejection is decided in the admin domain, through
// dualcontrol, which carries nothing out for a rejection; the destination, its
// audit entry and the seller's notification are this domain's to write. Marking a
// destination and telling the seller happen together, once.
func (m *Module) markRejectedDestinations(ctx context.Context, tx pgx.Tx, sellerID *uuid.UUID) error {
	rejected, err := store.New(tx).MarkRejectedPayoutDestinations(ctx, sellerID)
	if err != nil {
		return fmt.Errorf("vehicles: closing rejected payout destinations: %w", err)
	}
	for _, destination := range rejected {
		err := audit.Record(ctx, tx, audit.Entry{
			ActorKind:  audit.ActorSystem,
			Action:     audit.ActionPayoutDestinationRejected,
			TargetType: audit.TargetPayoutDestination,
			TargetID:   destination.ID.String(),
			Reason:     deref(destination.DecisionReason),
			Metadata: map[string]any{
				"approval_id":    destination.ApprovalID.String(),
				"seller_user_id": destination.SellerUserID.String(),
				"iban_last4":     destination.IBANLast4,
			},
		})
		if err != nil {
			return err
		}
		data := map[string]any{
			"payout_destination_id": destination.ID.String(),
			"decision":              "rejected",
			"iban_last4":            destination.IBANLast4,
			"bank_name":             destination.BankName,
		}
		if reason := deref(destination.DecisionReason); reason != "" {
			data["reason"] = reason
		}
		err = notify.Enqueue(ctx, tx, notify.Notice{
			UserID:    destination.SellerUserID,
			Type:      notify.PayoutDestinationDecided,
			DedupeKey: destination.ID.String() + ":rejected",
			Link:      "/selling/payout",
			Data:      data,
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// activatePayoutDestination is the executor of
// dualcontrol.ActionChangePayoutDestination. It runs inside the approver's
// transaction, after the approval has been marked approved: the destination
// becomes the one in force, the previous one is superseded, the seller is told
// and the change is recorded, or none of it happens and the request stays
// pending.
func (m *Module) activatePayoutDestination(ctx context.Context, tx pgx.Tx, approval dualcontrol.Approval) error {
	queries := store.New(tx)
	destination, err := queries.LockPayoutDestination(ctx, approval.TargetID)
	if errors.Is(err, errNoRows) {
		return errApprovalNotExecutable
	}
	if err != nil {
		return fmt.Errorf("vehicles: locking payout destination %s: %w", approval.TargetID, err)
	}
	if destination.Status != destinationPending {
		return errApprovalNotExecutable
	}
	if approval.DecidedBy == nil {
		return fmt.Errorf("vehicles: approval %s names nobody who approved it", approval.ID)
	}
	// Nobody takes a seat in the approval of their own bank account.
	if *approval.DecidedBy == destination.SellerUserID || approval.RequestedBy == destination.SellerUserID {
		return errOwnRecord
	}
	// One destination is in force at a time, so the old one steps down first.
	if err := queries.SupersedeActivePayoutDestination(ctx, destination.SellerUserID); err != nil {
		return fmt.Errorf("vehicles: superseding the previous payout destination: %w", err)
	}
	err = queries.ActivatePayoutDestination(ctx, store.ActivatePayoutDestinationParams{ID: destination.ID, ApprovalID: &approval.ID})
	if err != nil {
		return fmt.Errorf("vehicles: activating payout destination %s: %w", destination.ID, err)
	}

	roles, err := queries.ListStaffRoles(ctx, *approval.DecidedBy)
	if err != nil {
		return fmt.Errorf("vehicles: reading the approver's roles: %w", err)
	}
	err = audit.Record(ctx, tx, audit.Entry{
		ActorUserID: approval.DecidedBy,
		ActorKind:   audit.ActorStaff,
		ActorRoles:  roles,
		Action:      audit.ActionPayoutDestinationActivated,
		TargetType:  audit.TargetPayoutDestination,
		TargetID:    destination.ID.String(),
		Reason:      approval.DecisionReason,
		Metadata: map[string]any{
			"approval_id":    approval.ID.String(),
			"requested_by":   approval.RequestedBy.String(),
			"seller_user_id": destination.SellerUserID.String(),
			"iban_last4":     destination.IBANLast4,
		},
	})
	if err != nil {
		return err
	}
	return notify.Enqueue(ctx, tx, notify.Notice{
		UserID:    destination.SellerUserID,
		Type:      notify.PayoutDestinationDecided,
		DedupeKey: destination.ID.String() + ":activated",
		Link:      "/selling/payout",
		Data: map[string]any{
			"payout_destination_id": destination.ID.String(),
			"decision":              "activated",
			"iban_last4":            destination.IBANLast4,
			"bank_name":             destination.BankName,
		},
	})
}

// The staff side.

type adminApprovalRef struct {
	ID     uuid.UUID `json:"id"`
	Action string    `json:"action"`
	Status string    `json:"status"`
}

type adminPayoutDestinationRef struct {
	ID           uuid.UUID `json:"id"`
	BankName     string    `json:"bank_name"`
	AccountTitle string    `json:"account_title"`
	IBANLast4    string    `json:"iban_last4"`
	Status       string    `json:"status"`
}

// adminPayoutDestination is the contract's AdminPayoutDestination.
type adminPayoutDestination struct {
	ID                 uuid.UUID                  `json:"id"`
	Seller             adminUserRef               `json:"seller"`
	SellerLegalName    *string                    `json:"seller_legal_name"`
	SellerBusinessName *string                    `json:"seller_business_name"`
	Method             string                     `json:"method"`
	BankName           string                     `json:"bank_name"`
	AccountTitle       string                     `json:"account_title"`
	IBANLast4          string                     `json:"iban_last4"`
	Status             string                     `json:"status"`
	Approval           *adminApprovalRef          `json:"approval"`
	Replaces           *adminPayoutDestinationRef `json:"replaces"`
	RequestedAt        time.Time                  `json:"requested_at"`
	ActivatedAt        *time.Time                 `json:"activated_at"`
}

// adminApproval is the contract's AdminApproval for a payout destination.
type adminApproval struct {
	ID         uuid.UUID `json:"id"`
	Action     string    `json:"action"`
	TargetType string    `json:"target_type"`
	TargetID   uuid.UUID `json:"target_id"`
	// Auction is set for the other two-person action only.
	Auction           *struct{}               `json:"auction"`
	PayoutDestination *adminPayoutDestination `json:"payout_destination"`
	Reason            string                  `json:"reason"`
	RequestedBy       adminStaffRef           `json:"requested_by"`
	RequestedAt       time.Time               `json:"requested_at"`
	Status            string                  `json:"status"`
	DecidedBy         *adminStaffRef          `json:"decided_by"`
	DecidedAt         *time.Time              `json:"decided_at"`
	DecisionReason    *string                 `json:"decision_reason"`
	ExecutedAt        *time.Time              `json:"executed_at"`
	ExpiresAt         time.Time               `json:"expires_at"`
	CanDecide         bool                    `json:"can_decide"`
}

func adminPayoutDestinationOf(row store.ListAdminPayoutDestinationsRow) adminPayoutDestination {
	destination := adminPayoutDestination{
		ID:                 row.ID,
		Seller:             adminUserRef{ID: row.SellerUserID, DisplayName: row.SellerDisplayName, Email: row.SellerEmail},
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
	if row.ApprovalID != nil && row.ApprovalAction != nil && row.ApprovalStatus != nil {
		destination.Approval = &adminApprovalRef{ID: *row.ApprovalID, Action: *row.ApprovalAction, Status: *row.ApprovalStatus}
	}
	if row.ReplacesID != nil {
		destination.Replaces = &adminPayoutDestinationRef{
			ID: *row.ReplacesID, BankName: deref(row.ReplacesBankName), AccountTitle: deref(row.ReplacesAccountTitle),
			IBANLast4: deref(row.ReplacesIBANLast4), Status: deref(row.ReplacesStatus),
		}
	}
	return destination
}

var destinationStatuses = []string{destinationPending, destinationActive, "superseded", destinationRejected, "withdrawn"}

func (m *Module) listAdminPayoutDestinations(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r, defaultPageSize, maxPageSize)
	if err != nil {
		return err
	}
	var status *string
	if raw := httpx.QueryString(r, "status"); raw != "" {
		if !slices.Contains(destinationStatuses, raw) {
			return apperr.Validation(apperr.Field("status", "invalid_value", "Is not a payout destination status."))
		}
		status = &raw
	}
	if err := m.syncRejectedDestinations(r.Context(), nil); err != nil {
		return err
	}
	queries := store.New(m.deps.Pool)
	total, err := queries.CountAdminPayoutDestinations(r.Context(), status)
	if err != nil {
		return fmt.Errorf("vehicles: counting payout destinations: %w", err)
	}
	rows, err := queries.ListAdminPayoutDestinations(r.Context(), store.ListAdminPayoutDestinationsParams{
		Status: status, PageLimit: page.Limit(), PageOffset: page.Offset(),
	})
	if err != nil {
		return fmt.Errorf("vehicles: listing payout destinations: %w", err)
	}
	destinations := make([]adminPayoutDestination, 0, len(rows))
	for _, row := range rows {
		destinations = append(destinations, adminPayoutDestinationOf(row))
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(destinations, page.Info(total)))
}

type reasonInput struct {
	Reason opt[string] `json:"reason"`
}

// requestAdminPayoutDestinationApproval takes the first seat: finance has checked
// the destination and asks for it to become active. Nothing changes for the
// seller until a different member of staff approves the request.
func (m *Module) requestAdminPayoutDestinationApproval(w http.ResponseWriter, r *http.Request) error {
	who, err := callerOf(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in reasonInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	var p problems
	reason := p.reason(in.Reason)
	if err := p.err(); err != nil {
		return err
	}

	var out adminApproval
	err = m.inTx(r.Context(), func(tx pgx.Tx) error {
		ctx, queries := r.Context(), store.New(tx)
		// A destination whose earlier request was rejected is closed, and must not
		// be asked for again as if nothing had been decided.
		if err := m.markRejectedDestinations(ctx, tx, nil); err != nil {
			return err
		}
		destination, err := queries.LockPayoutDestination(ctx, id)
		if errors.Is(err, errNoRows) {
			return apperr.NotFound("payout destination")
		}
		if err != nil {
			return fmt.Errorf("vehicles: locking payout destination %s: %w", id, err)
		}
		if destination.Status != destinationPending {
			return errDecisionNotApplicable
		}
		// Nobody takes a seat in the approval of their own bank account.
		if destination.SellerUserID == who.UserID {
			return errOwnRecord
		}
		approval, err := m.deps.Approvals.Request(ctx, tx, dualcontrol.RequestInput{
			Action:      dualcontrol.ActionChangePayoutDestination,
			TargetType:  dualcontrol.TargetPayoutDestination,
			TargetID:    destination.ID,
			Payload:     map[string]any{"seller_user_id": destination.SellerUserID.String()},
			Reason:      reason,
			RequestedBy: who.UserID,
		})
		switch {
		case errors.Is(err, dualcontrol.ErrAlreadyPending):
			return errApprovalAlreadyPending
		case errors.Is(err, dualcontrol.ErrNotStaff):
			return errForbidden
		case errors.Is(err, dualcontrol.ErrInvalidRequest):
			return apperr.Validation(apperr.Field("reason", "invalid", "Give a reason of at least 10 characters."))
		case err != nil:
			return fmt.Errorf("vehicles: requesting approval of payout destination %s: %w", id, err)
		}
		if err := queries.SetPayoutDestinationApproval(ctx, store.SetPayoutDestinationApprovalParams{ID: destination.ID, ApprovalID: &approval.ID}); err != nil {
			return fmt.Errorf("vehicles: linking the approval request: %w", err)
		}
		err = who.auditedStaff(ctx, tx, audit.ActionApprovalRequested, audit.TargetApproval, approval.ID.String(), reason,
			map[string]any{
				"action":         string(approval.Action),
				"target_type":    approval.TargetType,
				"target_id":      approval.TargetID.String(),
				"seller_user_id": destination.SellerUserID.String(),
				"iban_last4":     destination.IBANLast4,
			})
		if err != nil {
			return err
		}
		rows, err := queries.ListAdminPayoutDestinations(ctx, store.ListAdminPayoutDestinationsParams{ID: &destination.ID, PageLimit: 1})
		if err != nil || len(rows) != 1 {
			return fmt.Errorf("vehicles: reading payout destination %s after the request: %w", id, err)
		}
		view := adminPayoutDestinationOf(rows[0])
		out = adminApproval{
			ID:                approval.ID,
			Action:            string(approval.Action),
			TargetType:        approval.TargetType,
			TargetID:          approval.TargetID,
			PayoutDestination: &view,
			Reason:            approval.Reason,
			RequestedBy:       adminStaffRef{ID: who.UserID, DisplayName: who.DisplayName},
			RequestedAt:       approval.RequestedAt,
			Status:            string(approval.Status),
			ExpiresAt:         approval.ExpiresAt,
			// The requester can never decide their own request, whatever
			// permissions they hold.
			CanDecide: false,
		}
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, out)
}
