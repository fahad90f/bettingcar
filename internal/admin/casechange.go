package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/admin/store"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// Audit actions of this package that package audit does not already name.
const (
	actionCaseStatusChanged = "case.status_changed"
	actionCaseNoteAdded     = "case.note_added"
	actionCaseMessageSent   = "case.message_sent"
)

// maxEventBody is the longest note or message, in characters.
const maxEventBody = 4000

const (
	codeExtendDeadline  = "extend_deadline"
	codeSuspendAccounts = "suspend_accounts"
)

// caseOutcomes lists the resolution codes of each case type, as the contract's
// resolveAdminCase sets them out. A code is an outcome of a case only when it is
// listed for the case's type.
var caseOutcomes = map[casework.Type][]string{
	casework.TypeDispute:             {"uphold_buyer_refund", "uphold_seller_continue", "mutual_cancel"},
	casework.TypeDefaultReview:       {codeExtendDeadline, "cancel_sale_buyer_default"},
	casework.TypeSettlementException: {"retry", "cancel", "manual_reconcile"},
	casework.TypeSuspiciousBidding:   {"no_action", "warn", codeSuspendAccounts},
	casework.TypeReport:              {"no_action", "listing_corrected", "auction_cancellation_requested"},
	casework.TypeSupportRequest:      {"answered"},
}

// Problem codes of the case operations, from the contract.
const (
	codeResolutionBlocked       = "resolution_blocked"
	codeResolutionNotApplicable = "resolution_not_applicable"
	codeMessageNotAllowed       = "message_not_allowed"
)

var (
	errCaseClosed              = apperr.Conflict("case_closed", "This case is closed and can no longer change.")
	errResolutionNotApplicable = apperr.Unprocessable(codeResolutionNotApplicable, "That is not an outcome of this type of case.")
	errAssigneeNotEligible     = apperr.Unprocessable("assignee_not_eligible",
		"Choose an active member of staff whose role covers this type of case.")
)

// resolutionBlocked says in the owner's words, or in general ones, why an outcome
// cannot take effect.
func resolutionBlocked(detail string) *apperr.Error {
	if detail == "" {
		detail = "This outcome cannot take effect as things stand."
	}
	return apperr.Unprocessable(codeResolutionBlocked, detail)
}

// presence records whether a property was sent at all, which a pointer cannot say
// of a property that may also be null.
type presence struct {
	set bool
	raw json.RawMessage
}

func (p *presence) UnmarshalJSON(raw []byte) error {
	p.set = true
	p.raw = append(p.raw[:0], raw...)
	return nil
}

// lockCase locks the case and checks that the session may work its type. Every
// change starts here, so that what is checked is what is changed.
func (m *Module) lockCase(ctx context.Context, q *store.Queries, p authn.Principal, id uuid.UUID) (store.LockCaseRow, error) {
	locked, err := q.LockCase(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.LockCaseRow{}, errCaseNotFound
	}
	if err != nil {
		return store.LockCaseRow{}, fmt.Errorf("admin: locking case %s: %w", id, err)
	}
	if !canWorkCase(p, casework.Type(locked.Type)) {
		return store.LockCaseRow{}, errForbidden
	}
	return locked, nil
}

func closedCase(status string) bool {
	return status == string(casework.StatusResolved) || status == string(casework.StatusDismissed)
}

// caseError maps what casework refuses onto the contract's answers.
func caseError(err error) error {
	switch {
	case errors.Is(err, casework.ErrNotFound):
		return errCaseNotFound
	case errors.Is(err, casework.ErrClosed):
		return errCaseClosed
	case errors.Is(err, casework.ErrNotStaff):
		return errAssigneeNotEligible
	}
	return err
}

func (m *Module) addCaseEvent(w http.ResponseWriter, r *http.Request) error {
	p, err := staff(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Body             *string `json:"body"`
		VisibleToParties *bool   `json:"visible_to_parties"`
	}
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	var problems []apperr.FieldError
	body := ""
	switch {
	case in.Body == nil || strings.TrimSpace(*in.Body) == "":
		problems = append(problems, apperr.Field("body", "required", "Write the note or the message."))
	case utf8.RuneCountInString(*in.Body) > maxEventBody:
		problems = append(problems, apperr.Field("body", "too_long", "Keep it to 4000 characters."))
	case !storable(*in.Body):
		problems = append(problems, apperr.Field("body", "invalid_value", "The text contains a character that cannot be stored."))
	default:
		body = strings.TrimSpace(*in.Body)
	}
	if in.VisibleToParties == nil {
		problems = append(problems, apperr.Field("visible_to_parties", "required",
			"Say whether this is an internal note (false) or a message to the people involved (true)."))
	}
	if err := validation(problems); err != nil {
		return err
	}
	visible := *in.VisibleToParties

	ctx := r.Context()
	var response caseEvent
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.queries.WithTx(tx)
		locked, err := m.lockCase(ctx, q, p, id)
		if err != nil {
			return err
		}
		kind, action := casework.EventNote, actionCaseNoteAdded
		var to *recipient
		if visible {
			kind, action = casework.EventMessage, actionCaseMessageSent
			if to, err = m.messageRecipient(ctx, q, locked); err != nil {
				return err
			}
		}
		event, err := m.deps.Cases.AddEvent(ctx, tx, id, casework.EventInput{
			ActorUserID:      &p.UserID,
			ActorKind:        casework.ActorStaff,
			Kind:             kind,
			Body:             body,
			VisibleToParties: visible,
		})
		if err != nil {
			return caseError(err)
		}

		metadata := map[string]any{
			"case_number":        locked.CaseNumber,
			"case_type":          locked.Type,
			"event_id":           event.ID.String(),
			"visible_to_parties": visible,
		}
		if to != nil {
			delivery, err := m.queueEmail(ctx, tx, m.caseMessageEmail(to.email, to.userID, event.ID, int(locked.CaseNumber), body))
			if err != nil {
				return err
			}
			metadata["delivery"] = delivery
		}
		// The text is the reason: the contract asks for no other.
		entry := staffEntry(ctx, p, action, audit.TargetCase, id.String())
		entry.Reason, entry.Metadata = clip(body, maxReasonLength), metadata
		if err := audit.Record(ctx, tx, entry); err != nil {
			return err
		}

		var want wanted
		want.user(event.ActorUserID)
		found, err := loadRefs(ctx, q, want)
		if err != nil {
			return err
		}
		response = renderEvent(event, found)
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, response)
}

// recipient is where a staff message is emailed to.
type recipient struct {
	email  string
	userID *uuid.UUID
}

// messageRecipient decides how a message on the case reaches the people involved.
// The buyer and seller of a settlement read it on the settlement's page, so there
// is nobody to email (nil). Whoever sent a report or a support request has no such
// page and is emailed. A case with nobody to reach refuses the message: storing it
// as sent would claim a delivery that cannot happen.
func (m *Module) messageRecipient(ctx context.Context, q *store.Queries, c store.LockCaseRow) (*recipient, error) {
	refuse := func(detail string) error { return apperr.Unprocessable(codeMessageNotAllowed, detail) }
	var to recipient
	switch casework.Type(c.Type) {
	case casework.TypeSuspiciousBidding:
		return nil, refuse("A suspicious-bidding case has no parties to write to. Add a note instead.")
	case casework.TypeDispute, casework.TypeDefaultReview, casework.TypeSettlementException:
		return nil, nil
	case casework.TypeReport:
		report, err := q.GetCaseReport(ctx, &c.ID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("admin: reading the report of case %d: %w", c.CaseNumber, err)
		}
		if err == nil {
			to.userID = report.ReporterUserID
			to.email = deref(report.ReporterEmail)
			if report.ReporterUserID != nil {
				accounts, err := q.ListUserRefs(ctx, []uuid.UUID{*report.ReporterUserID})
				if err != nil {
					return nil, fmt.Errorf("admin: reading the reporter of case %d: %w", c.CaseNumber, err)
				}
				if len(accounts) == 1 {
					to.email = accounts[0].Email
				}
			}
		}
	case casework.TypeSupportRequest:
		request, err := q.GetCaseSupportRequest(ctx, &c.ID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("admin: reading the support request of case %d: %w", c.CaseNumber, err)
		}
		if err == nil {
			to.userID, to.email = request.UserID, request.Email
		}
	}
	if to.email == "" {
		return nil, refuse("This case was opened without an address to write to. Add a note instead.")
	}
	if m.emailDelivery() == deliveryUnavailable {
		return nil, refuse("This deployment has no email sender, so the message could not reach the person. Add a note instead.")
	}
	// An address the outbox would refuse must not fail the request half way.
	if !sendableAddress(to.email) {
		return nil, refuse("The address this case was opened from cannot be written to. Add a note instead.")
	}
	return &to, nil
}

func (m *Module) assignCase(w http.ResponseWriter, r *http.Request) error {
	p, err := staff(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		AssigneeID presence `json:"assignee_id"`
		Reason     *string  `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	reason, problems := checkReason(in.Reason)
	assignee, problem := parseAssignee(in.AssigneeID)
	if problem != nil {
		problems = append(problems, *problem)
	}
	if err := validation(problems); err != nil {
		return err
	}

	ctx := r.Context()
	var response caseResponse
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.queries.WithTx(tx)
		locked, err := m.lockCase(ctx, q, p, id)
		if err != nil {
			return err
		}
		if closedCase(locked.Status) {
			return errCaseClosed
		}
		if assignee != nil {
			// Being staff is not enough: the assignee must be able to work the case.
			roles, err := q.ListStaffRoles(ctx, *assignee)
			if err != nil {
				return fmt.Errorf("admin: reading the roles of the assignee: %w", err)
			}
			if !authz.Can(roles, casePermissions[casework.Type(locked.Type)]) {
				return errAssigneeNotEligible
			}
		}
		if _, err := m.deps.Cases.Assign(ctx, tx, id, casework.AssignInput{
			Assignee:    assignee,
			ActorUserID: &p.UserID,
			ActorKind:   casework.ActorStaff,
			Note:        reason,
		}); err != nil {
			return caseError(err)
		}
		if !sameID(locked.AssignedTo, assignee) {
			entry := staffEntry(ctx, p, audit.ActionCaseAssigned, audit.TargetCase, id.String())
			entry.Reason = reason
			entry.Metadata = map[string]any{
				"case_number": locked.CaseNumber,
				"case_type":   locked.Type,
				"from":        idText(locked.AssignedTo),
				"to":          idText(assignee),
			}
			if err := audit.Record(ctx, tx, entry); err != nil {
				return err
			}
		}
		response, err = m.readCase(ctx, tx, id)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, response)
}

// parseAssignee reads assignee_id, which must be sent and is either a UUID or null.
func parseAssignee(sent presence) (*uuid.UUID, *apperr.FieldError) {
	if !sent.set {
		problem := apperr.Field("assignee_id", "required", "Name the member of staff, or send null to leave the case unassigned.")
		return nil, &problem
	}
	if string(sent.raw) == "null" {
		return nil, nil
	}
	var text string
	if err := json.Unmarshal(sent.raw, &text); err == nil && len(text) == 36 {
		if id, err := uuid.Parse(text); err == nil {
			return &id, nil
		}
	}
	problem := apperr.Field("assignee_id", "invalid_uuid", "Must be a UUID or null.")
	return nil, &problem
}

func (m *Module) setCaseStatus(w http.ResponseWriter, r *http.Request) error {
	p, err := staff(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Status *string `json:"status"`
		Reason *string `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	reason, problems := checkReason(in.Reason)
	var status casework.Status
	switch {
	case in.Status == nil:
		problems = append(problems, apperr.Field("status", "required", "Choose open, in_review or awaiting_approval."))
	case *in.Status != string(casework.StatusOpen) && *in.Status != string(casework.StatusInReview) &&
		*in.Status != string(casework.StatusAwaitingApproval):
		// Closing is a decision with an outcome, which only resolveAdminCase records.
		problems = append(problems, apperr.Field("status", "invalid_value", "Choose open, in_review or awaiting_approval."))
	default:
		status = casework.Status(*in.Status)
	}
	if err := validation(problems); err != nil {
		return err
	}

	ctx := r.Context()
	var response caseResponse
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.queries.WithTx(tx)
		locked, err := m.lockCase(ctx, q, p, id)
		if err != nil {
			return err
		}
		if closedCase(locked.Status) {
			return errCaseClosed
		}
		if _, err := m.deps.Cases.SetStatus(ctx, tx, id, casework.StatusInput{
			Status:      status,
			ActorUserID: &p.UserID,
			ActorKind:   casework.ActorStaff,
			Note:        reason,
		}); err != nil {
			return caseError(err)
		}
		if locked.Status != string(status) {
			entry := staffEntry(ctx, p, actionCaseStatusChanged, audit.TargetCase, id.String())
			entry.Reason = reason
			entry.Metadata = map[string]any{
				"case_number": locked.CaseNumber,
				"case_type":   locked.Type,
				"from":        locked.Status,
				"to":          string(status),
			}
			if err := audit.Record(ctx, tx, entry); err != nil {
				return err
			}
		}
		response, err = m.readCase(ctx, tx, id)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, response)
}

// resolution is a validated request to close a case.
type resolution struct {
	dismiss      bool
	code         string
	reason       string
	paymentDueAt *time.Time
}

func (m *Module) resolveCase(w http.ResponseWriter, r *http.Request) error {
	p, err := staff(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		ResolutionCode *string `json:"resolution_code"`
		Dismiss        *bool   `json:"dismiss"`
		Reason         *string `json:"reason"`
		PaymentDueAt   *string `json:"payment_due_at"`
	}
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	decision, err := parseResolution(in.ResolutionCode, in.Dismiss, in.Reason, in.PaymentDueAt)
	if err != nil {
		return err
	}

	ctx := r.Context()
	var response caseResponse
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := m.queries.WithTx(tx)
		locked, err := m.lockCase(ctx, q, p, id)
		if err != nil {
			return err
		}
		if closedCase(locked.Status) {
			return errCaseClosed
		}
		own, err := q.HasStakeInCase(ctx, store.HasStakeInCaseParams{CaseID: id, Staff: p.UserID})
		if err != nil {
			return fmt.Errorf("admin: reading whom case %s is about: %w", id, err)
		}
		if own {
			return resolutionBlocked("This case is about you or a lot you have a part in, so another member of staff has to decide it.")
		}
		caseType := casework.Type(locked.Type)
		if !decision.dismiss {
			if !contains(caseOutcomes[caseType], decision.code) {
				return errResolutionNotApplicable
			}
			// Suspending accounts is a power of its own, beyond reviewing bidding.
			if decision.code == codeSuspendAccounts && !p.Can(authz.SuspendUsers) {
				return errForbidden
			}
		}
		if decision.paymentDueAt != nil {
			now, err := pg.ClockNow(ctx, tx)
			if err != nil {
				return err
			}
			if !decision.paymentDueAt.After(now) {
				return apperr.Validation(apperr.Field("payment_due_at", "not_in_future", "Choose a deadline that is still ahead."))
			}
		}

		if _, err := m.deps.Cases.Resolve(ctx, tx, id, casework.ResolveInput{
			By:           p.UserID,
			Code:         decision.code,
			Reason:       decision.reason,
			Dismiss:      decision.dismiss,
			PaymentDueAt: decision.paymentDueAt,
		}); err != nil {
			return resolveError(caseType, err)
		}

		action := audit.ActionCaseResolved
		metadata := map[string]any{"case_number": locked.CaseNumber, "case_type": locked.Type}
		if decision.dismiss {
			action = audit.ActionCaseDismissed
		} else {
			metadata["resolution_code"] = decision.code
		}
		if decision.paymentDueAt != nil {
			metadata["payment_due_at"] = decision.paymentDueAt.UTC().Format(time.RFC3339)
		}
		entry := staffEntry(ctx, p, action, audit.TargetCase, id.String())
		entry.Reason, entry.Metadata = decision.reason, metadata
		if err := audit.Record(ctx, tx, entry); err != nil {
			return err
		}
		response, err = m.readCase(ctx, tx, id)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, response)
}

// parseResolution checks the parts of a resolution that do not depend on the case.
func parseResolution(code *string, dismiss *bool, reason, paymentDueAt *string) (resolution, error) {
	decision := resolution{dismiss: dismiss != nil && *dismiss}
	var problems []apperr.FieldError
	decision.reason, problems = checkReason(reason)

	switch {
	case decision.dismiss && code != nil:
		problems = append(problems, apperr.Field("resolution_code", "not_allowed", "Leave the outcome out when dismissing a case."))
	case decision.dismiss:
	case code == nil:
		problems = append(problems, apperr.Field("resolution_code", "required", "Choose an outcome, or dismiss the case."))
	case !knownOutcome(*code):
		problems = append(problems, apperr.Field("resolution_code", "invalid_value", "Is not a resolution code."))
	default:
		decision.code = *code
	}

	extending := decision.code == codeExtendDeadline
	switch {
	case paymentDueAt == nil && extending:
		problems = append(problems, apperr.Field("payment_due_at", "required", "Give the buyer's new payment deadline."))
	case paymentDueAt == nil:
	case !extending:
		problems = append(problems, apperr.Field("payment_due_at", "not_allowed", "A new deadline goes with extend_deadline only."))
	default:
		due, err := time.Parse(time.RFC3339, *paymentDueAt)
		if err != nil {
			problems = append(problems, apperr.Field("payment_due_at", "invalid_datetime", "Must be a date and time, such as 2026-12-29T13:00:00Z."))
		} else {
			decision.paymentDueAt = &due
		}
	}
	return decision, validation(problems)
}

func knownOutcome(code string) bool {
	for _, outcomes := range caseOutcomes {
		if contains(outcomes, code) {
			return true
		}
	}
	return false
}

// resolveError maps a failed resolution onto the contract's answers. The domain
// that owns the case type declines an outcome by returning an *apperr.Error, or by
// running into one of the schema's guards; that is a decision, reported as
// resolution_blocked with the owner's words. Anything else is a fault.
func resolveError(caseType casework.Type, err error) error {
	switch {
	case errors.Is(err, casework.ErrNoResolver):
		return resolutionBlocked(fmt.Sprintf(
			"Nothing in this deployment can carry out the outcome of a %s case, so it cannot be closed here.",
			strings.ReplaceAll(string(caseType), "_", " ")))
	case errors.Is(err, casework.ErrNotFound), errors.Is(err, casework.ErrClosed):
		return caseError(err)
	case errors.Is(err, casework.ErrReasonRequired), errors.Is(err, casework.ErrInvalid):
		return apperr.Validation(apperr.Field("reason", "invalid_value", "The decision could not be recorded as given."))
	}
	if known, ok := apperr.As(err); ok && known.Status >= http.StatusBadRequest && known.Status < http.StatusInternalServerError {
		if known.Code == codeResolutionBlocked || known.Code == codeResolutionNotApplicable {
			return known
		}
		return resolutionBlocked(known.Message).Wrap(err)
	}
	if pg.IsCheckViolation(err) || pg.IsRestrictViolation(err) {
		return resolutionBlocked("").Wrap(err)
	}
	return err
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func sameID(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// idText renders an optional identifier for audit metadata: the id, or nil.
func idText(id *uuid.UUID) any {
	if id == nil {
		return nil
	}
	return id.String()
}

// clip shortens text to at most n characters, marking the cut.
func clip(text string, n int) string {
	if utf8.RuneCountInString(text) <= n {
		return text
	}
	runes := []rune(text)
	return string(runes[:n-1]) + "…"
}
