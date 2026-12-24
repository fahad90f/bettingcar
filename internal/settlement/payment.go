package settlement

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/settlement/store"
)

// This file is the one place where a payment order, and through it a settlement,
// changes state. Its functions are called with what the payment provider has said,
// by a verified event or by a read of the provider's own record, and from nowhere
// else: there is no path from a browser or a staff request to "paid".
//
// Every function here runs inside a transaction in which the settlement row and
// then the order row are already locked, in that order.

// origin says on whose word a payment order changes, for the record.
type origin struct {
	// source is "provider_event", "reconciliation" or "refund".
	source string
	// actor is who caused the provider to be heard: the provider itself for an
	// event, the system for scheduled reconciliation, a member of staff for a
	// reconciliation or refund they asked for.
	actorKind  audit.ActorKind
	actorID    *uuid.UUID
	actorRoles []string
	reason     string
	requestID  string
	// providerStatus is the provider's own word for the payment.
	providerStatus string
	// providerTime is the provider's time of what is applied: an event's creation
	// time, or the time the provider last changed its record.
	providerTime *time.Time
	// reconciledAt is set when the provider's own record was read.
	reconciledAt *time.Time
}

const (
	sourceProviderEvent  = "provider_event"
	sourceReconciliation = "reconciliation"
	sourceRefund         = "refund"
)

func (o origin) audit(action string, order store.PaymentOrder, metadata map[string]any) audit.Entry {
	if metadata == nil {
		metadata = map[string]any{}
	}
	metadata["settlement_id"] = order.SettlementID
	metadata["source"] = o.source
	metadata["provider"] = order.Provider
	if o.providerStatus != "" {
		metadata["provider_status"] = o.providerStatus
	}
	return audit.Entry{
		ActorUserID: o.actorID, ActorKind: o.actorKind, ActorRoles: o.actorRoles,
		Action: action, TargetType: audit.TargetPaymentOrder, TargetID: order.ID.String(),
		Reason: o.reason, Metadata: metadata, RequestID: o.requestID,
	}
}

func (o origin) orderState(order store.PaymentOrder, status string) store.UpdatePaymentOrderStateParams {
	params := store.UpdatePaymentOrderStateParams{
		ID: order.ID, Status: status, RefundedMinor: order.RefundedMinor,
		LastProviderEventAt: o.providerTime, LastReconciledAt: o.reconciledAt,
	}
	if o.providerStatus != "" {
		params.LastProviderStatus = &o.providerStatus
	}
	return params
}

func (m *Module) lotTitle(ctx context.Context, q pg.DBTX, auctionID uuid.UUID) string {
	lot, err := m.lots.Ref(ctx, q, auctionID)
	if err != nil {
		return ""
	}
	return lot.Title
}

// markOrderPending records that the buyer has started paying. Nothing is paid.
func (m *Module) markOrderPending(ctx context.Context, tx pgx.Tx, st store.Settlement, order store.PaymentOrder, from origin) error {
	q := store.New(tx)
	if err := q.UpdatePaymentOrderState(ctx, from.orderState(order, orderPending)); err != nil {
		return err
	}
	if st.Status == statusAwaitingPayment {
		if err := q.SetSettlementPaymentPending(ctx, st.ID); err != nil {
			return err
		}
	}
	if err := q.SyncHandoverStepStatuses(ctx, st.ID); err != nil {
		return err
	}
	return audit.Record(ctx, tx, from.audit("payment.pending", order, map[string]any{
		"amount_minor": order.AmountMinor, "currency": order.Currency,
	}))
}

// markOrderFailed records an attempt that ended without payment. The amount is
// still owed, and the buyer may open another order.
func (m *Module) markOrderFailed(ctx context.Context, tx pgx.Tx, st store.Settlement, order store.PaymentOrder, from origin) error {
	q := store.New(tx)
	reason := "The payment attempt did not go through. Nothing was charged for it here."
	params := from.orderState(order, orderFailed)
	params.FailureReason = &reason
	if err := q.UpdatePaymentOrderState(ctx, params); err != nil {
		return err
	}
	switch {
	case st.Status == statusPaymentPending:
		if err := q.SetSettlementStatus(ctx, store.SetSettlementStatusParams{ID: st.ID, Status: statusAwaitingPayment}); err != nil {
			return err
		}
	case onHold(st.Status) && st.StatusBeforeHold != nil && *st.StatusBeforeHold == statusPaymentPending:
		back := statusAwaitingPayment
		if err := q.SetSettlementHoldReturn(ctx, store.SetSettlementHoldReturnParams{ID: st.ID, StatusBeforeHold: &back}); err != nil {
			return err
		}
	}
	if err := q.SyncHandoverStepStatuses(ctx, st.ID); err != nil {
		return err
	}
	if err := audit.Record(ctx, tx, from.audit(audit.ActionPaymentFailed, order, map[string]any{
		"amount_minor": order.AmountMinor, "currency": order.Currency,
	})); err != nil {
		return err
	}
	return notify.Enqueue(ctx, tx, notify.Notice{
		UserID:    st.BuyerUserID,
		Type:      notify.PaymentFailed,
		DedupeKey: order.ID.String(),
		Link:      buyerPagePath + st.ID.String(),
		Data: map[string]any{
			"settlement_id":  st.ID,
			"auction_id":     st.AuctionID,
			"lot_title":      m.lotTitle(ctx, tx, st.AuctionID),
			"total_minor":    st.BuyerTotalMinor,
			"currency":       st.Currency,
			"payment_due_at": st.PaymentDueAt.Format(time.RFC3339),
			"failure_reason": reason,
		},
	})
}

// markOrderSucceeded records that the provider received the buyer's total. For a
// settlement that is waiting for payment this is the moment it becomes paid: the
// payment step is done, the handover deadlines start and both parties are told.
//
// A payment can also arrive for a sale that is on hold or already cancelled. The
// money is a fact either way, so the order is marked; a held settlement keeps its
// hold and returns to "paid" when the hold ends, and a cancelled one stays
// cancelled and gets a case, because a refund is then due.
func (m *Module) markOrderSucceeded(ctx context.Context, tx pgx.Tx, st store.Settlement, order store.PaymentOrder, from origin) error {
	q := store.New(tx)
	params := from.orderState(order, orderSucceeded)
	if err := q.UpdatePaymentOrderState(ctx, params); err != nil {
		return err
	}
	paidAt, err := pg.ClockNow(ctx, tx)
	if err != nil {
		return err
	}
	if err := audit.Record(ctx, tx, from.audit(audit.ActionPaymentSucceeded, order, map[string]any{
		"amount_minor": order.AmountMinor, "currency": order.Currency, "settlement_status": st.Status,
	})); err != nil {
		return err
	}

	if closedForGood(st.Status) {
		detail := fmt.Sprintf("The provider reports a payment of %s for a sale that is %s. A refund is due.",
			money.Display(order.AmountMinor, order.Currency), st.Status)
		_, _, err := m.deps.Cases.Open(ctx, tx, casework.OpenInput{
			Type:          casework.TypeSettlementException,
			Title:         "Payment received for a sale that is closed",
			Summary:       detail,
			Details:       map[string]any{"order_id": order.ID, "refund_due_minor": order.AmountMinor, "currency": order.Currency},
			Priority:      casework.PriorityHigh,
			SubjectUserID: &st.BuyerUserID,
			AuctionID:     &st.AuctionID,
			SettlementID:  &st.ID,
			OpenedByKind:  casework.ActorSystem,
			DedupeKey:     "payment_after_close:" + order.ID.String(),
		})
		return err
	}

	if err := q.MarkSettlementPaid(ctx, store.MarkSettlementPaidParams{ID: st.ID, PaidAt: &paidAt}); err != nil {
		return err
	}
	if err := q.CompletePaymentStep(ctx, store.CompletePaymentStepParams{SettlementID: st.ID, CompletedAt: &paidAt}); err != nil {
		return err
	}
	// The windows of the market configuration run from the confirmed payment.
	terms := m.deps.Market.Settlement
	collectBy := paidAt.AddDate(0, 0, terms.PickupWindowDays)
	if err := q.SetHandoverStepDue(ctx, store.SetHandoverStepDueParams{
		SettlementID: st.ID, DueAt: &collectBy, Codes: []string{stepVehicleCollected},
	}); err != nil {
		return err
	}
	transferBy := paidAt.AddDate(0, 0, terms.TransferWindowDays)
	if err := q.SetHandoverStepDue(ctx, store.SetHandoverStepDueParams{
		SettlementID: st.ID, DueAt: &transferBy, Codes: []string{"transfer_submitted", "transfer_completed"},
	}); err != nil {
		return err
	}
	if err := q.EnsureHandoverArrangement(ctx, st.ID); err != nil {
		return err
	}
	if err := q.SyncHandoverStepStatuses(ctx, st.ID); err != nil {
		return err
	}

	title := m.lotTitle(ctx, tx, st.AuctionID)
	for _, to := range []struct {
		user uuid.UUID
		link string
	}{{st.BuyerUserID, buyerPagePath}, {st.SellerUserID, sellerPagePath}} {
		if err := notify.Enqueue(ctx, tx, notify.Notice{
			UserID:    to.user,
			Type:      notify.PaymentReceived,
			DedupeKey: order.ID.String(),
			Link:      to.link + st.ID.String(),
			Data: map[string]any{
				"settlement_id": st.ID,
				"auction_id":    st.AuctionID,
				"lot_title":     title,
				"amount_minor":  order.AmountMinor,
				"currency":      order.Currency,
				"paid_at":       paidAt.Format(time.RFC3339),
			},
		}); err != nil {
			return err
		}
	}
	return nil
}

// markOrderRefunded records what the provider has returned so far. When all of it
// is back the settlement is refunded, unless the seller's proceeds have already
// been released: then the books no longer balance and staff get a case.
func (m *Module) markOrderRefunded(ctx context.Context, tx pgx.Tx, st store.Settlement, order store.PaymentOrder, refundedMinor int64, from origin) error {
	q := store.New(tx)
	status := orderPartiallyRefunded
	if refundedMinor >= order.AmountMinor {
		refundedMinor, status = order.AmountMinor, orderRefunded
	}
	before := order.RefundedMinor
	params := from.orderState(order, status)
	params.RefundedMinor = refundedMinor
	if err := q.UpdatePaymentOrderState(ctx, params); err != nil {
		return err
	}
	if err := audit.Record(ctx, tx, from.audit(audit.ActionPaymentRefunded, order, map[string]any{
		"refunded_minor": refundedMinor, "refunded_before_minor": before,
		"amount_minor": order.AmountMinor, "currency": order.Currency,
	})); err != nil {
		return err
	}

	full := status == orderRefunded
	if full && st.PayoutStatus == payoutReleased {
		_, _, err := m.deps.Cases.Open(ctx, tx, casework.OpenInput{
			Type:  casework.TypeSettlementException,
			Title: "Payment refunded after the proceeds were released",
			Summary: fmt.Sprintf("The provider reports %s refunded on a sale whose proceeds have been released to the seller.",
				money.Display(refundedMinor, order.Currency)),
			Details:       map[string]any{"order_id": order.ID, "refunded_minor": refundedMinor, "currency": order.Currency},
			Priority:      casework.PriorityUrgent,
			SubjectUserID: &st.SellerUserID,
			AuctionID:     &st.AuctionID,
			SettlementID:  &st.ID,
			OpenedByKind:  casework.ActorSystem,
			DedupeKey:     "refund_after_payout:" + order.ID.String(),
		})
		return err
	}
	if full {
		if err := q.MarkSettlementRefunded(ctx, st.ID); err != nil {
			return err
		}
		if err := q.SyncHandoverStepStatuses(ctx, st.ID); err != nil {
			return err
		}
	}

	title := m.lotTitle(ctx, tx, st.AuctionID)
	note := fmt.Sprintf("%s of the payment has been returned through the payment provider.", money.Display(refundedMinor, order.Currency))
	if full {
		note = "The payment has been returned in full through the payment provider."
	}
	for _, to := range []struct {
		user uuid.UUID
		link string
	}{{st.BuyerUserID, buyerPagePath}, {st.SellerUserID, sellerPagePath}} {
		if err := notify.Enqueue(ctx, tx, notify.Notice{
			UserID:    to.user,
			Type:      notify.HandoverUpdate,
			DedupeKey: fmt.Sprintf("refund:%s:%d", order.ID, refundedMinor),
			Link:      to.link + st.ID.String(),
			Data: map[string]any{
				"settlement_id": st.ID, "step": stepPayment, "status": status, "lot_title": title, "note": note,
			},
		}); err != nil {
			return err
		}
	}
	return nil
}
