package settlement

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/settlement/store"
)

// Disputes, defaults and the decisions staff take on them.
//
// A dispute and an overdue payment both put a settlement on hold and open a case.
// The resolvers below carry out what a decision means for the settlement, inside
// the transaction that closes the case. No decision moves money: a sale that is
// cancelled with a payment on it has a refund due, which only the refund
// operation issues, through the payment provider. A default charges nobody and
// offers the lot to nobody.

// disputeReasonLabels are the contract's DisputeReason values, in words.
var disputeReasonLabels = map[string]string{
	"not_as_described":       "the vehicle is not as described",
	"documents_problem":      "a problem with the documents",
	"not_handed_over":        "the vehicle was not handed over",
	"not_collected":          "the vehicle was not collected",
	"transfer_not_completed": "the transfer was not completed",
	"payment_problem":        "a problem with the payment or the proceeds",
	"other":                  "another problem with the sale",
}

func validDisputeReason(code string) bool {
	_, ok := disputeReasonLabels[code]
	return ok
}

// Outcomes of the three case types this domain owns (the contract's
// AdminCaseResolutionCode).
const (
	outcomeUpholdBuyerRefund    = "uphold_buyer_refund"
	outcomeUpholdSellerContinue = "uphold_seller_continue"
	outcomeMutualCancel         = "mutual_cancel"
	outcomeExtendDeadline       = "extend_deadline"
	outcomeCancelBuyerDefault   = "cancel_sale_buyer_default"
	outcomeRetry                = "retry"
	outcomeCancel               = "cancel"
	outcomeManualReconcile      = "manual_reconcile"
)

// disputeOutcomeText says what a closed dispute decided, in words for both
// parties. The member of staff's reason follows it. A dispute can be raised before
// anything was paid, and a sale can end by another way while its dispute is open:
// the words claim neither a payment nor a sale that is not there.
func disputeOutcomeText(status string, code *string, saleStatus string) string {
	continues := " and the sale continues"
	if closedForGood(saleStatus) {
		continues = ""
	}
	if status == string(casework.StatusDismissed) {
		return "The dispute was closed without a decision" + continues + "."
	}
	if code != nil {
		switch *code {
		case outcomeUpholdBuyerRefund:
			return "The buyer's complaint was upheld and the sale is cancelled. Any payment the buyer has made is to be refunded through the payment provider."
		case outcomeUpholdSellerContinue:
			return "The complaint was not upheld" + continues + "."
		case outcomeMutualCancel:
			return "The sale was cancelled by agreement of both parties. Any payment is to be refunded through the payment provider."
		}
	}
	return "The dispute was decided."
}

// reviewOverduePayments is the periodic task that turns an unpaid settlement past
// its deadline into a default review: the settlement goes on hold, a case is
// opened for staff and both parties are told. That is all it does. It charges
// nobody, creates no payment order and does not look at the other bidders.
func (m *Module) reviewOverduePayments(ctx context.Context) error {
	ids, err := store.New(m.deps.Pool).ListOverdueSettlementIDs(ctx, 100)
	if err != nil {
		return err
	}
	var failed error
	for _, id := range ids {
		if err := pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error { return m.openDefaultReview(ctx, tx, id) }); err != nil {
			m.deps.Logger.ErrorContext(ctx, "opening a default review failed", "settlement_id", id.String(), "error", err.Error())
			failed = errors.Join(failed, err)
		}
	}
	return failed
}

// inMarketTime writes a moment for people to read: "Thu 24 Dec 2026, 18:00 PKT".
func (m *Module) inMarketTime(at time.Time) string {
	const layout = "Mon 2 Jan 2006, 15:04"
	if m.deps.Market == nil {
		return at.UTC().Format(layout) + " UTC"
	}
	return at.In(m.deps.Market.Location()).Format(layout) + " " + m.deps.Market.Market.TimeZoneLabel
}

func (m *Module) openDefaultReview(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	q := store.New(tx)
	st, err := q.LockSettlement(ctx, id)
	if err != nil {
		return err
	}
	now, err := pg.ClockNow(ctx, tx)
	if err != nil {
		return err
	}
	// Decided again under the lock, by the database clock: a payment confirmed a
	// moment ago, or a deadline staff have just extended, is not a default.
	if !unpaid(st.Status) || st.PaymentDueAt.After(now) {
		return nil
	}
	earlier, err := q.CountCasesOfType(ctx, store.CountCasesOfTypeParams{SettlementID: &st.ID, Type: string(casework.TypeDefaultReview)})
	if err != nil {
		return err
	}
	title, lotTitle := "Payment overdue on a sale", ""
	if lot, err := m.lots.Ref(ctx, tx, st.AuctionID); err == nil {
		title, lotTitle = fmt.Sprintf("Payment overdue on Lot %03d", lot.LotNumber), lot.Title
	}
	opened, _, err := m.deps.Cases.Open(ctx, tx, casework.OpenInput{
		Type:  casework.TypeDefaultReview,
		Title: title,
		Summary: fmt.Sprintf("%s was due by %s and has not been confirmed by the payment provider.",
			money.Display(st.BuyerTotalMinor, st.Currency), m.inMarketTime(st.PaymentDueAt)),
		Details: map[string]any{
			"payment_due_at": st.PaymentDueAt, "buyer_total_minor": st.BuyerTotalMinor, "currency": st.Currency,
			"status_when_overdue": st.Status,
		},
		Priority:      casework.PriorityHigh,
		SubjectUserID: &st.BuyerUserID,
		AuctionID:     &st.AuctionID,
		SettlementID:  &st.ID,
		OpenedByKind:  casework.ActorSystem,
		// One review per time the sale falls overdue: after a review is closed
		// without the sale being paid, extended or cancelled, the next one is new.
		DedupeKey: fmt.Sprintf("default_review:%s:%d", st.ID, earlier+1),
	})
	if err != nil {
		return err
	}
	if err := q.PutSettlementOnHold(ctx, store.PutSettlementOnHoldParams{ID: st.ID, Hold: statusDefaultReview}); err != nil {
		return err
	}
	if err := q.SyncHandoverStepStatuses(ctx, st.ID); err != nil {
		return err
	}
	if err := audit.Record(ctx, tx, audit.Entry{
		ActorKind: audit.ActorSystem, Action: "settlement.default_review_opened",
		TargetType: audit.TargetSettlement, TargetID: st.ID.String(),
		Metadata: map[string]any{
			"case_id": opened.ID, "case_number": opened.Number, "payment_due_at": st.PaymentDueAt,
			"status_before_hold": st.Status, "charged": false,
		},
	}); err != nil {
		return err
	}
	occurrence := opened.ID.String()
	if err := notify.Enqueue(ctx, tx, notify.Notice{
		UserID: st.BuyerUserID, Type: notify.PaymentOverdue, DedupeKey: occurrence,
		Link: buyerPagePath + st.ID.String(),
		Data: map[string]any{
			"settlement_id": st.ID, "payment_due_at": st.PaymentDueAt.Format(time.RFC3339),
			"auction_id": st.AuctionID, "lot_title": lotTitle,
			"total_minor": st.BuyerTotalMinor, "currency": st.Currency,
		},
	}); err != nil {
		return err
	}
	return m.notifyHandover(ctx, tx, st, roleSeller, stepPayment, "blocked",
		"The buyer's payment was not confirmed by the deadline. Our team is reviewing the sale and will be in touch. Nobody is charged for this.",
		"overdue:"+occurrence)
}

// Reminder thresholds: how long before the deadline the buyer is reminded.
var paymentReminders = []struct {
	label  string
	before time.Duration
}{
	{"3h", 3 * time.Hour},
	{"24h", 24 * time.Hour},
}

// sendPaymentReminders is the periodic task that reminds the buyer before the
// payment deadline. Each reminder is named by the settlement, the threshold and
// the deadline, so it is sent once, and once more if the deadline moves.
func (m *Module) sendPaymentReminders(ctx context.Context) error {
	q := store.New(m.deps.Pool)
	now, err := pg.ClockNow(ctx, m.deps.Pool)
	if err != nil {
		return err
	}
	closer := time.Duration(0)
	for _, reminder := range paymentReminders {
		rows, err := q.ListSettlementsDueWithin(ctx, store.ListSettlementsDueWithinParams{
			WithinSeconds: reminder.before.Seconds(), MaxRows: 500,
		})
		if err != nil {
			return err
		}
		for _, row := range rows {
			// A deadline inside a nearer threshold has had that reminder instead.
			if row.PaymentDueAt.Sub(now) <= closer {
				continue
			}
			if err := notify.Enqueue(ctx, m.deps.Pool, notify.Notice{
				UserID: row.BuyerUserID, Type: notify.PaymentDue,
				DedupeKey: fmt.Sprintf("%s:%s:%d", row.ID, reminder.label, row.PaymentDueAt.Unix()),
				Link:      buyerPagePath + row.ID.String(),
				Data: map[string]any{
					"settlement_id": row.ID, "payment_due_at": row.PaymentDueAt.Format(time.RFC3339),
					"auction_id": row.AuctionID, "lot_title": m.lotTitle(ctx, m.deps.Pool, row.AuctionID),
					"total_minor": row.BuyerTotalMinor, "currency": row.Currency,
				},
			}); err != nil {
				return err
			}
		}
		closer = reminder.before
	}
	return nil
}

// decision is a resolution being applied to a settlement.
type decision struct {
	c  casework.Case
	in casework.ResolveInput
	st store.Settlement
	// roles are the staff roles of whoever decides, for the audit entry.
	roles []string
}

// begin locks the settlement a case is about and gathers what every outcome
// needs. The case row is already locked by casework.
func (m *Module) begin(ctx context.Context, tx pgx.Tx, c casework.Case, in casework.ResolveInput) (decision, error) {
	if c.SettlementID == nil {
		return decision{}, resolutionBlocked("This case names no sale, so the outcome has nothing to act on.")
	}
	q := store.New(tx)
	st, err := q.LockSettlement(ctx, *c.SettlementID)
	if err != nil {
		return decision{}, err
	}
	if err := refuseOwnSale(ctx, tx, st.ID, in.By); errors.Is(err, errOwnSale) {
		return decision{}, resolutionBlocked(errOwnSale.Message)
	} else if err != nil {
		return decision{}, err
	}
	roles, err := q.ListStaffRoles(ctx, in.By)
	if err != nil {
		return decision{}, err
	}
	return decision{c: c, in: in, st: st, roles: roles}, nil
}

// audit records the decision's effect on the settlement with the reason the
// member of staff gave.
func (d decision) audit(ctx context.Context, tx pgx.Tx, action string, metadata map[string]any) error {
	if metadata == nil {
		metadata = map[string]any{}
	}
	metadata["case_id"] = d.c.ID
	metadata["case_number"] = d.c.Number
	metadata["case_type"] = string(d.c.Type)
	metadata["resolution_code"] = d.in.Code
	metadata["dismissed"] = d.in.Dismiss
	entry := audit.Entry{
		ActorUserID: &d.in.By, ActorKind: audit.ActorStaff, ActorRoles: d.roles,
		Action: action, TargetType: audit.TargetSettlement, TargetID: d.st.ID.String(),
		Reason: d.in.Reason, Metadata: metadata,
	}
	if len(d.roles) == 0 {
		entry.ActorKind = audit.ActorUser
	}
	return audit.Record(ctx, tx, entry)
}

// releaseHold ends the hold this case kept on the settlement. When another case
// still holds it, the settlement stays on that hold; otherwise it returns to the
// status it had before, as payment events have moved it in the meantime.
func (m *Module) releaseHold(ctx context.Context, tx pgx.Tx, d decision) (string, error) {
	st := d.st
	if !onHold(st.Status) {
		return st.Status, nil
	}
	q := store.New(tx)
	count := func(t casework.Type) (int64, error) {
		return q.CountActiveCasesOfType(ctx, store.CountActiveCasesOfTypeParams{
			SettlementID: &st.ID, Type: string(t), ExceptID: d.c.ID,
		})
	}
	disputes, err := count(casework.TypeDispute)
	if err != nil {
		return "", err
	}
	reviews, err := count(casework.TypeDefaultReview)
	if err != nil {
		return "", err
	}
	release := store.ReleaseSettlementHoldParams{ID: st.ID, StatusBeforeHold: st.StatusBeforeHold}
	switch {
	case disputes > 0:
		release.Status = statusDisputed
	case reviews > 0:
		release.Status = statusDefaultReview
	default:
		release.Status, release.StatusBeforeHold = statusBefore(st), nil
	}
	if err := q.ReleaseSettlementHold(ctx, release); err != nil {
		return "", err
	}
	return release.Status, q.SyncHandoverStepStatuses(ctx, st.ID)
}

// statusBefore is where a held settlement returns to.
func statusBefore(st store.Settlement) string {
	if st.StatusBeforeHold != nil && !onHold(*st.StatusBeforeHold) {
		return *st.StatusBeforeHold
	}
	if st.PaidAt != nil {
		return statusPaid
	}
	return statusAwaitingPayment
}

// cancelSale cancels the settlement. An order nobody has paid can no longer be
// paid; a payment that was received is left exactly as it is, and the amount
// still held is recorded as a refund that is due. Issuing it is a separate act,
// by staff with the refund permission, through the payment provider.
func (m *Module) cancelSale(ctx context.Context, tx pgx.Tx, d decision, reasonForParties string) (refundDueMinor int64, err error) {
	st := d.st
	if st.PayoutStatus == payoutReleased {
		return 0, resolutionBlocked("The seller's proceeds have already been released, so the sale cannot be cancelled and refunded here.")
	}
	q := store.New(tx)
	if !closedForGood(st.Status) {
		if err := q.CancelSettlement(ctx, store.CancelSettlementParams{ID: st.ID, CancelReason: &reasonForParties}); err != nil {
			return 0, err
		}
	}
	if err := q.CancelUnsettledPaymentOrders(ctx, st.ID); err != nil {
		return 0, err
	}
	if err := q.SyncHandoverStepStatuses(ctx, st.ID); err != nil {
		return 0, err
	}
	paid, err := q.GetRefundablePaymentOrder(ctx, st.ID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return 0, err
	default:
		refundDueMinor = paid.AmountMinor - paid.RefundedMinor
	}
	metadata := map[string]any{"refund_due_minor": refundDueMinor, "currency": st.Currency, "money_moved": false}
	if err := d.audit(ctx, tx, audit.ActionSettlementCancelled, metadata); err != nil {
		return 0, err
	}
	if refundDueMinor > 0 {
		// Written into the case as well, where finance staff will look for it.
		if _, err := m.deps.Cases.AddEvent(ctx, tx, d.c.ID, casework.EventInput{
			ActorKind: casework.ActorSystem, Kind: casework.EventNote,
			Body: fmt.Sprintf("A refund of %s is due to the buyer. It has not been issued: issue it through the refund operation on the settlement.",
				money.Display(refundDueMinor, st.Currency)),
			Metadata: map[string]any{"refund_due_minor": refundDueMinor, "currency": st.Currency, "order_id": paid.ID},
		}); err != nil {
			return 0, err
		}
		if err := d.audit(ctx, tx, "settlement.refund_due", map[string]any{
			"refund_due_minor": refundDueMinor, "currency": st.Currency, "order_id": paid.ID,
		}); err != nil {
			return 0, err
		}
	}
	return refundDueMinor, nil
}

// tellBoth sends both parties the same handover notice about a decision.
func (m *Module) tellBoth(ctx context.Context, tx pgx.Tx, d decision, status, note string) error {
	for _, role := range []string{roleBuyer, roleSeller} {
		if err := m.notifyHandover(ctx, tx, d.st, role, stepPayment, status, note, "case:"+d.c.ID.String()); err != nil {
			return err
		}
	}
	return nil
}

// resolveDispute carries out the decision on a dispute.
func (m *Module) resolveDispute(ctx context.Context, tx pgx.Tx, c casework.Case, in casework.ResolveInput) error {
	d, err := m.begin(ctx, tx, c, in)
	if err != nil {
		return err
	}
	if in.PaymentDueAt != nil {
		return resolutionBlocked("A payment deadline can only be set when extending the deadline of a default review.")
	}
	saleStatus := statusCancelled
	switch {
	case in.Dismiss, in.Code == outcomeUpholdSellerContinue:
		status, err := m.releaseHold(ctx, tx, d)
		if err != nil {
			return err
		}
		saleStatus = status
		if err := d.audit(ctx, tx, "settlement.hold_released", map[string]any{"status": status}); err != nil {
			return err
		}
	case in.Code == outcomeUpholdBuyerRefund, in.Code == outcomeMutualCancel:
		reason := "The sale was cancelled after the dispute was decided in the buyer's favour."
		if in.Code == outcomeMutualCancel {
			reason = "The sale was cancelled by agreement of the buyer and the seller."
		}
		if _, err := m.cancelSale(ctx, tx, d, reason); err != nil {
			return err
		}
	default:
		return errResolutionNotApplicable
	}

	status := casework.StatusResolved
	var code *string
	if in.Dismiss {
		status = casework.StatusDismissed
	} else {
		code = &in.Code
	}
	outcome := disputeOutcomeText(string(status), code, saleStatus)
	title := m.lotTitle(ctx, tx, d.st.AuctionID)
	for _, to := range []struct {
		user uuid.UUID
		link string
	}{{d.st.BuyerUserID, buyerPagePath}, {d.st.SellerUserID, sellerPagePath}} {
		if err := notify.Enqueue(ctx, tx, notify.Notice{
			UserID: to.user, Type: notify.DisputeResolved, DedupeKey: c.ID.String(),
			Link: to.link + d.st.ID.String(),
			Data: map[string]any{
				"settlement_id": d.st.ID, "case_id": c.ID, "case_number": c.Number,
				"lot_title": title, "outcome": outcome,
			},
		}); err != nil {
			return err
		}
	}
	return nil
}

// resolveDefaultReview carries out the decision on an overdue payment. Whatever
// it is, nobody is charged: not the buyer, and not the next-highest bidder, who
// is never offered the lot either.
func (m *Module) resolveDefaultReview(ctx context.Context, tx pgx.Tx, c casework.Case, in casework.ResolveInput) error {
	d, err := m.begin(ctx, tx, c, in)
	if err != nil {
		return err
	}
	if in.PaymentDueAt != nil && (in.Dismiss || in.Code != outcomeExtendDeadline) {
		return resolutionBlocked("A payment deadline can only be set when extending the deadline.")
	}
	q := store.New(tx)
	switch {
	case in.Dismiss:
		status, err := m.releaseHold(ctx, tx, d)
		if err != nil {
			return err
		}
		if err := d.audit(ctx, tx, "settlement.hold_released", map[string]any{"status": status}); err != nil {
			return err
		}
		if closedForGood(status) {
			return m.tellBoth(ctx, tx, d, "blocked", "The review of the late payment has been closed. The sale stays "+status+".")
		}
		return m.tellBoth(ctx, tx, d, "pending", "The review of the late payment has been closed and the sale continues.")

	case in.Code == outcomeExtendDeadline:
		now, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}
		switch {
		case in.PaymentDueAt == nil || !in.PaymentDueAt.After(now):
			return resolutionBlocked("A new payment deadline in the future is required to extend the deadline.")
		case d.st.PaidAt != nil:
			return resolutionBlocked("The buyer's payment has been confirmed, so there is no deadline to extend. Dismiss the case instead.")
		case closedForGood(d.st.Status):
			return resolutionBlocked("The sale is already " + d.st.Status + ".")
		}
		due := in.PaymentDueAt.UTC()
		if err := q.SetSettlementPaymentDue(ctx, store.SetSettlementPaymentDueParams{ID: d.st.ID, PaymentDueAt: due}); err != nil {
			return err
		}
		if err := q.SetHandoverStepDue(ctx, store.SetHandoverStepDueParams{SettlementID: d.st.ID, DueAt: &due, Codes: []string{stepPayment}}); err != nil {
			return err
		}
		status, err := m.releaseHold(ctx, tx, d)
		if err != nil {
			return err
		}
		if err := d.audit(ctx, tx, "settlement.payment_deadline_extended", map[string]any{
			"payment_due_at": due, "previous_payment_due_at": d.st.PaymentDueAt, "status": status,
		}); err != nil {
			return err
		}
		if err := notify.Enqueue(ctx, tx, notify.Notice{
			UserID: d.st.BuyerUserID, Type: notify.PaymentDue, DedupeKey: "case:" + c.ID.String(),
			Link: buyerPagePath + d.st.ID.String(),
			Data: map[string]any{
				"settlement_id": d.st.ID, "payment_due_at": due.Format(time.RFC3339), "auction_id": d.st.AuctionID,
				"lot_title": m.lotTitle(ctx, tx, d.st.AuctionID), "total_minor": d.st.BuyerTotalMinor, "currency": d.st.Currency,
			},
		}); err != nil {
			return err
		}
		return m.notifyHandover(ctx, tx, d.st, roleSeller, stepPayment, "pending",
			"The buyer has been given more time to pay. The new deadline is shown on the sale.", "case:"+c.ID.String())

	case in.Code == outcomeCancelBuyerDefault:
		if d.st.PaidAt != nil {
			return resolutionBlocked("The buyer's payment has been confirmed, so the sale cannot be cancelled for non-payment. Dismiss the case instead.")
		}
		if closedForGood(d.st.Status) {
			return resolutionBlocked("The sale is already " + d.st.Status + ". Dismiss the case instead.")
		}
		if _, err := m.cancelSale(ctx, tx, d, "The sale was cancelled because payment was not received by the deadline."); err != nil {
			return err
		}
		return m.tellBoth(ctx, tx, d, "blocked",
			"The sale has been cancelled because payment was not received by the deadline. Nobody is charged for this.")
	}
	return errResolutionNotApplicable
}

// exceptionDetails is what a settlement_exception case about a payment order
// records when it is opened.
type exceptionDetails struct {
	OrderID *uuid.UUID `json:"order_id"`
}

// resolveSettlementException carries out the decision on a payment exception.
func (m *Module) resolveSettlementException(ctx context.Context, tx pgx.Tx, c casework.Case, in casework.ResolveInput) error {
	if c.SettlementID == nil {
		// Money the provider received for an order we do not have (see
		// openUnmatchedPayment). There is no sale to act on: finance staff settle it
		// with the provider and close the case.
		if in.PaymentDueAt == nil && (in.Dismiss || in.Code == outcomeManualReconcile) {
			return nil
		}
		return resolutionBlocked("This payment belongs to no sale on record, so there is nothing here to retry or to cancel. Settle it with the provider and close the case as reconciled.")
	}
	d, err := m.begin(ctx, tx, c, in)
	if err != nil {
		return err
	}
	if in.PaymentDueAt != nil {
		return resolutionBlocked("A payment deadline can only be set when extending the deadline of a default review.")
	}
	q := store.New(tx)
	var details exceptionDetails
	_ = json.Unmarshal(c.Details, &details)
	unchanged := "The payment record of this sale has been reviewed by our team. Nothing changes for you."

	switch {
	case in.Dismiss:
		// The case needed no decision. A finding behind it stays on the list, without
		// a new case, until the two records agree: clearing it here would only have
		// the next reconciliation find it again.
		if err := d.audit(ctx, tx, "settlement.exception_dismissed", nil); err != nil {
			return err
		}
		return m.tellBoth(ctx, tx, d, "pending", unchanged)

	case in.Code == outcomeRetry:
		// The provider is asked again after this transaction commits.
		orders, err := q.ListPaymentOrders(ctx, d.st.ID)
		if err != nil {
			return err
		}
		queued := 0
		for _, order := range orders {
			if details.OrderID != nil && order.ID != *details.OrderID {
				continue
			}
			if _, err := jobs.Enqueue(ctx, tx, kindReconcileOrder, reconcileOrderPayload{OrderID: order.ID},
				jobs.DedupeKey(fmt.Sprintf("%s:%s:%s", kindReconcileOrder, c.ID, order.ID))); err != nil {
				return err
			}
			queued++
		}
		// Should the two still disagree afterwards, the finding needs a case that is
		// open: this one closes now.
		if _, err := q.DetachPaymentDiscrepancies(ctx, &c.ID); err != nil {
			return err
		}
		if err := d.audit(ctx, tx, "settlement.reconciliation_queued", map[string]any{"orders": queued}); err != nil {
			return err
		}
		return m.tellBoth(ctx, tx, d, "pending", unchanged)

	case in.Code == outcomeManualReconcile:
		// The case closes only when the two records agree. Whether they do is what
		// the latest reconciliation found: reading the provider is not done inside
		// this transaction.
		open, err := q.CountOpenDiscrepanciesForCase(ctx, &c.ID)
		if err != nil {
			return err
		}
		if open > 0 {
			return resolutionBlocked("The provider's record still differs from ours. Run reconciliation on the settlement; the case can be closed once it finds the two records equal.")
		}
		if err := d.audit(ctx, tx, "settlement.exception_reconciled", nil); err != nil {
			return err
		}
		return m.tellBoth(ctx, tx, d, "pending", unchanged)

	case in.Code == outcomeCancel:
		if _, err := m.cancelSale(ctx, tx, d, "The sale was cancelled after a problem with its payment was reviewed."); err != nil {
			return err
		}
		return m.tellBoth(ctx, tx, d, "blocked",
			"The sale has been cancelled after a problem with its payment was reviewed. Any payment received is to be refunded through the payment provider.")
	}
	return errResolutionNotApplicable
}
