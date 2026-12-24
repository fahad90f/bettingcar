package settlement

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/settlement/payments"
	"github.com/fahad90f/bettingcar/internal/settlement/store"
)

// Reconciliation reads a payment order's record from the provider and brings ours
// into line with it, under the rules a signed event is applied by. It is the
// remedy when an event never arrived, and the only other way an order can become
// paid. What cannot be brought into line is a discrepancy: it changes nothing, is
// listed for finance staff and gets a settlement_exception case.

// How the scheduled reconciliation paces itself.
const (
	// reconcileGrace leaves a new or freshly changed order to its webhook events
	// before the schedule looks at it.
	reconcileGrace = 2 * time.Minute
	// reconcileOpenEvery is how often an order that is still open, or has an open
	// finding, is read again.
	reconcileOpenEvery = 5 * time.Minute
	// reconcileRecent and reconcileSettledEvery: an order that was paid, or that the
	// provider sent an event about, in the last day is read again every hour, which
	// is how a refund made at the provider is noticed when its event is lost.
	reconcileRecent       = 24 * time.Hour
	reconcileSettledEvery = time.Hour
	// reconcileCancelledFor is how long the unpaid order of a cancelled sale is
	// still looked at, as often as a settled one: the provider's page was open when
	// the sale ended, and a buyer who finished paying on it is owed a refund.
	reconcileCancelledFor = 7 * 24 * time.Hour
	reconcileBatch        = 50

	// reconcileAttempts is how often one reconciliation reads the provider again
	// because the order changed while the answer was on its way.
	reconcileAttempts = 3

	// noAnswerAfter is how long the provider may report a payment as still
	// processing before the order counts as unanswered.
	noAnswerAfter = 2 * time.Hour
)

// Outcomes of reconciling one order (the contract's AdminReconciledOrder.outcome).
const (
	reconcileUpdated     = "updated"
	reconcileUnchanged   = "unchanged"
	reconcileMismatch    = "mismatch"
	reconcileUnavailable = "provider_unavailable"
)

// reconciledOrder is the contract's AdminReconciledOrder.
type reconciledOrder struct {
	OrderID        uuid.UUID `json:"order_id"`
	Outcome        string    `json:"outcome"`
	ProviderStatus *string   `json:"provider_status"`
	Note           *string   `json:"note"`
}

// discrepancy is a finding that the provider's record and ours disagree.
type discrepancy struct {
	kind           string
	detail         string
	providerStatus string
	source         string
}

// recordVerdict is what the provider's record of a payment means for our order.
type recordVerdict struct {
	outcome       string
	apply         applyKind
	refundedMinor int64
	// finding is set when the two records disagree, or when the provider has left
	// the order unanswered for too long.
	finding *discrepancy
}

// judgeRecord compares the provider's own record of a payment with our order.
// Like an event, the record must be for this order, its amount and its currency,
// and it is applied only as a step forward: an order never goes back to an earlier
// state, and a state the order cannot reach from where it stands is a discrepancy.
func judgeRecord(order store.PaymentOrder, record payments.Payment, now time.Time) recordVerdict {
	disagree := func(kind, detail string) recordVerdict {
		return recordVerdict{outcome: reconcileMismatch, finding: &discrepancy{
			kind: kind, detail: detail, providerStatus: record.ProviderStatus, source: sourceReconciliation,
		}}
	}
	unchanged := recordVerdict{outcome: reconcileUnchanged}
	update := func(kind applyKind) recordVerdict {
		return recordVerdict{outcome: reconcileUpdated, apply: kind, refundedMinor: record.RefundedMinor}
	}
	cannotMove := func() recordVerdict {
		return disagree(discrepancyStatus, fmt.Sprintf("The provider reports the payment as %s; the order is %s.",
			record.ProviderStatus, order.Status))
	}

	switch {
	case record.MerchantOrder != order.ID:
		return disagree(discrepancyStatus, "The provider's payment under this reference belongs to another order.")
	case record.Currency != order.Currency:
		return disagree(discrepancyCurrency, fmt.Sprintf("The provider's payment is in %s; the order is in %s.", record.Currency, order.Currency))
	case record.AmountMinor != order.AmountMinor:
		return disagree(discrepancyAmount, fmt.Sprintf("The provider's payment is for %s; the order asks for %s.",
			money.Display(record.AmountMinor, record.Currency), money.Display(order.AmountMinor, order.Currency)))
	case record.RefundedMinor < 0 || record.RefundedMinor > record.AmountMinor:
		return disagree(discrepancyAmount, "The provider reports more refunded than the payment was for.")
	}

	held := order.Status == orderSucceeded || order.Status == orderPartiallyRefunded || order.Status == orderRefunded
	switch record.Status {
	case payments.StatusCreated:
		if held {
			return cannotMove()
		}
		return unchanged

	case payments.StatusPending:
		switch order.Status {
		case orderCreated:
			return update(applyPending)
		case orderPending:
			if waited := now.Sub(order.CreatedAt); waited > noAnswerAfter {
				v := unchanged
				v.finding = &discrepancy{
					kind: discrepancyNoAnswer, providerStatus: record.ProviderStatus, source: sourceReconciliation,
					detail: fmt.Sprintf("The order has been pending for %s and the provider still reports the payment as %s.",
						roundedWait(waited), record.ProviderStatus),
				}
				return v
			}
			return unchanged
		case orderCancelled:
			return unchanged
		}
		return cannotMove()

	case payments.StatusSucceeded:
		switch order.Status {
		case orderCreated, orderPending, orderCancelled:
			return update(applySucceeded)
		case orderSucceeded:
			return unchanged
		}
		return cannotMove()

	case payments.StatusFailed:
		switch order.Status {
		case orderCreated, orderPending:
			return update(applyFailed)
		case orderFailed, orderCancelled:
			return unchanged
		}
		return cannotMove()

	case payments.StatusPartiallyRefunded, payments.StatusRefunded:
		switch order.Status {
		case orderCreated, orderPending, orderCancelled:
			return update(applySucceededThenRefunded)
		case orderSucceeded, orderPartiallyRefunded, orderRefunded:
			switch {
			case record.RefundedMinor > order.RefundedMinor:
				return update(applyRefunded)
			case record.RefundedMinor == order.RefundedMinor:
				return unchanged
			}
			return disagree(discrepancyAmount, fmt.Sprintf("The provider reports %s refunded; the order records %s.",
				money.Display(record.RefundedMinor, order.Currency), money.Display(order.RefundedMinor, order.Currency)))
		}
		return cannotMove()
	}
	return cannotMove()
}

func roundedWait(d time.Duration) string {
	if d < time.Hour {
		return fmt.Sprintf("%d minutes", int(d.Minutes()))
	}
	hours := int(d.Hours())
	if hours == 1 {
		return "1 hour"
	}
	return fmt.Sprintf("%d hours", hours)
}

// reconcileOrder reads one order from the provider and applies what it reports.
// The provider is asked outside any transaction; the comparison and the change
// happen afterwards under the settlement and order locks. An event can change the
// order in between, and then the answer may be older than what we know: it is not
// compared, and the provider is asked again.
func (m *Module) reconcileOrder(ctx context.Context, orderID uuid.UUID, from origin) (reconciledOrder, error) {
	for attempt := 1; ; attempt++ {
		result, overtaken, err := m.reconcileOnce(ctx, orderID, from)
		if err != nil || !overtaken || attempt == reconcileAttempts {
			return result, err
		}
	}
}

// reconcileOnce is one attempt of reconcileOrder. overtaken is true when the order
// changed while the provider was being read, in which case nothing was done.
func (m *Module) reconcileOnce(ctx context.Context, orderID uuid.UUID, from origin) (result reconciledOrder, overtaken bool, err error) {
	result = reconciledOrder{OrderID: orderID, Outcome: reconcileUnavailable}
	order, err := store.New(m.deps.Pool).GetPaymentOrder(ctx, orderID)
	if err != nil {
		return result, false, err
	}
	if !m.paymentsUsable() || order.Provider != m.provider.Key() {
		return result, false, nil
	}
	if order.ProviderRef == nil {
		// The checkout never reached the provider, so there is nothing to compare.
		// The buyer's next attempt completes it.
		result.Outcome = reconcileUnchanged
		return result, false, nil
	}

	record, err := m.provider.FetchPayment(ctx, *order.ProviderRef)
	notFound := errors.Is(err, payments.ErrPaymentNotFound)
	if err != nil && !notFound {
		m.deps.Logger.WarnContext(ctx, "the payment provider did not answer a reconciliation",
			"order_id", orderID.String(), "error", err.Error())
		return result, false, nil
	}

	from.source = sourceReconciliation
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		st, err := q.LockSettlement(ctx, order.SettlementID)
		if err != nil {
			return err
		}
		locked, err := q.LockPaymentOrder(ctx, order.ID)
		if err != nil {
			return err
		}
		if locked.Status != order.Status || locked.RefundedMinor != order.RefundedMinor {
			overtaken, result.Outcome = true, reconcileUnchanged
			return nil
		}
		now, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}
		from.reconciledAt = &now

		var v recordVerdict
		if notFound {
			v = recordVerdict{outcome: reconcileMismatch, finding: &discrepancy{
				kind: discrepancyNotFound, source: sourceReconciliation,
				detail: "The provider has no payment under this order's reference.",
			}}
		} else {
			from.providerStatus = record.ProviderStatus
			result.ProviderStatus = &record.ProviderStatus
			v = judgeRecord(locked, record, now)
		}
		result.Outcome = v.outcome

		if v.outcome == reconcileUpdated {
			if err := m.applyVerdict(ctx, tx, st, locked, v.apply, v.refundedMinor, from); err != nil {
				return err
			}
		} else {
			touch := store.TouchPaymentOrderReconciledParams{ID: locked.ID, ReconciledAt: &now}
			if !notFound {
				touch.LastProviderStatus = &record.ProviderStatus
			}
			if err := q.TouchPaymentOrderReconciled(ctx, touch); err != nil {
				return err
			}
		}
		if from.actorKind == audit.ActorStaff {
			// Written with the effect, so that no change made on a request of staff
			// is on the record without them, whatever happens to the request next.
			if err := audit.Record(ctx, tx, from.audit("payment.reconciled", locked, map[string]any{"outcome": v.outcome})); err != nil {
				return err
			}
		}
		if v.finding != nil {
			result.Note = &v.finding.detail
			return m.recordDiscrepancy(ctx, tx, st, locked, *v.finding, from)
		}
		// The two records are equal: whatever was open about this order is over.
		_, err = q.ClearPaymentDiscrepancy(ctx, locked.ID)
		return err
	})
	if err != nil {
		return reconciledOrder{OrderID: orderID, Outcome: reconcileUnavailable}, false, err
	}
	return result, overtaken, nil
}

// recordDiscrepancy lists an order as disagreeing with the provider. There is one
// open finding per order: a new one replaces what the open one says. The first
// finding opens a settlement_exception case and is audited, and so does one whose
// case was closed to try again; nothing else changes, and in particular nothing is
// marked paid.
func (m *Module) recordDiscrepancy(ctx context.Context, tx pgx.Tx, st store.Settlement, order store.PaymentOrder, d discrepancy, from origin) error {
	q := store.New(tx)
	var providerStatus *string
	if d.providerStatus != "" {
		providerStatus = &d.providerStatus
	}
	finding, err := q.LockOpenPaymentDiscrepancy(ctx, order.ID)
	switch {
	case err == nil:
		if err := q.UpdatePaymentDiscrepancy(ctx, store.UpdatePaymentDiscrepancyParams{
			ID: finding.ID, Kind: d.kind, Detail: d.detail, ProviderStatus: providerStatus,
		}); err != nil {
			return err
		}
		if finding.CaseID != nil {
			return nil
		}
	case errors.Is(err, pgx.ErrNoRows):
		finding, err = q.InsertPaymentDiscrepancy(ctx, store.InsertPaymentDiscrepancyParams{
			ID: uuid.New(), OrderID: order.ID, Kind: d.kind, Detail: d.detail,
			ProviderStatus: providerStatus, Source: d.source,
		})
		if err != nil {
			return err
		}
	default:
		return err
	}
	earlier, err := q.CountCasesOfType(ctx, store.CountCasesOfTypeParams{SettlementID: &st.ID, Type: string(casework.TypeSettlementException)})
	if err != nil {
		return err
	}
	title := "A payment order disagrees with the provider's record"
	if lot, err := m.lots.Ref(ctx, tx, st.AuctionID); err == nil {
		title = fmt.Sprintf("Payment for Lot %03d disagrees with the provider's record", lot.LotNumber)
	}
	opened, _, err := m.deps.Cases.Open(ctx, tx, casework.OpenInput{
		Type:    casework.TypeSettlementException,
		Title:   title,
		Summary: d.detail,
		Details: map[string]any{
			"order_id": order.ID, "discrepancy_id": finding.ID, "kind": d.kind,
			"provider_status": d.providerStatus, "source": d.source,
		},
		Priority:      casework.PriorityHigh,
		SubjectUserID: &st.BuyerUserID,
		AuctionID:     &st.AuctionID,
		SettlementID:  &st.ID,
		OpenedByKind:  casework.ActorSystem,
		// The finding names the occurrence, and the cases the sale has had tell one
		// attempt to settle it from the next.
		DedupeKey: fmt.Sprintf("payment_discrepancy:%s:%d", finding.ID, earlier+1),
	})
	if err != nil {
		return err
	}
	if err := q.SetPaymentDiscrepancyCase(ctx, store.SetPaymentDiscrepancyCaseParams{ID: finding.ID, CaseID: &opened.ID}); err != nil {
		return err
	}
	// The finding is the system's or the provider's, whoever asked for the
	// comparison; a member of staff who ran it is recorded by their own entry.
	entry := from.audit(audit.ActionPaymentMismatch, order, map[string]any{
		"kind": d.kind, "detail": d.detail, "case_number": opened.Number,
	})
	if entry.ActorKind == audit.ActorStaff {
		entry.ActorKind, entry.ActorUserID, entry.ActorRoles, entry.Reason = audit.ActorSystem, nil, nil, ""
	}
	return audit.Record(ctx, tx, entry)
}

// reconcileDueOrders is the scheduled reconciliation.
func (m *Module) reconcileDueOrders(ctx context.Context) error {
	if !m.paymentsUsable() {
		return nil
	}
	ids, err := store.New(m.deps.Pool).ListPaymentOrdersToReconcile(ctx, store.ListPaymentOrdersToReconcileParams{
		Provider:               m.provider.Key(),
		GraceSeconds:           reconcileGrace.Seconds(),
		OpenIntervalSeconds:    reconcileOpenEvery.Seconds(),
		RecentSeconds:          reconcileRecent.Seconds(),
		CancelledSeconds:       reconcileCancelledFor.Seconds(),
		SettledIntervalSeconds: reconcileSettledEvery.Seconds(),
		MaxRows:                reconcileBatch,
	})
	if err != nil {
		return err
	}
	var failed error
	for _, id := range ids {
		if _, err := m.reconcileOrder(ctx, id, origin{actorKind: audit.ActorSystem}); err != nil {
			// One order that cannot be reconciled does not hold up the others.
			m.deps.Logger.ErrorContext(ctx, "reconciling a payment order failed", "order_id", id.String(), "error", err.Error())
			failed = errors.Join(failed, err)
		}
	}
	return failed
}

type reconcileOrderPayload struct {
	OrderID uuid.UUID `json:"order_id"`
}

// reconcileOrderJob reconciles one order on request (the "retry" outcome of a
// settlement exception queues it).
func (m *Module) reconcileOrderJob(ctx context.Context, job jobs.Job) error {
	var payload reconcileOrderPayload
	if err := job.Decode(&payload); err != nil {
		return err
	}
	result, err := m.reconcileOrder(ctx, payload.OrderID, origin{actorKind: audit.ActorSystem})
	if errors.Is(err, pgx.ErrNoRows) {
		return jobs.Permanent(fmt.Errorf("settlement: payment order %s does not exist", payload.OrderID))
	}
	if err != nil {
		return err
	}
	if result.Outcome == reconcileUnavailable && m.paymentsUsable() {
		return fmt.Errorf("settlement: the provider did not answer for payment order %s", payload.OrderID)
	}
	return nil
}
