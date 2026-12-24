package settlement

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/settlement/payments"
	"github.com/fahad90f/bettingcar/internal/settlement/store"
)

// What was done with a provider event (payment_events.outcome).
const (
	outcomeApplied      = "applied"
	outcomeStale        = "stale"
	outcomeMismatch     = "mismatch"
	outcomeUnknownOrder = "unknown_order"
	outcomeIgnored      = "ignored"
)

// maxWebhookBody bounds what is read from a caller that has not yet proved who it
// is. An event is a few hundred bytes.
const maxWebhookBody = 64 << 10

// webhookReceipt is the contract's WebhookReceipt.
type webhookReceipt struct {
	Received  bool   `json:"received"`
	Duplicate bool   `json:"duplicate"`
	Outcome   string `json:"outcome"`
}

// receivePaymentWebhook answers POST /v1/webhooks/payments/{provider}.
//
// The order of the checks is the order of the contract: the provider must be the
// configured one; the signature is verified over the raw bytes before anything is
// parsed; the timestamp must be fresh; then the event is stored once and applied.
// Everything up to and including the freshness check stores nothing.
func (m *Module) receivePaymentWebhook(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	if !m.paymentsUsable() || r.PathValue("provider") != m.provider.Key() {
		return apperr.NotFound("payment provider")
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBody))
	if err != nil {
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
			return errPayloadTooLarge
		}
		return errWebhookNotJSON.Wrap(err)
	}
	now, err := pg.ClockNow(ctx, m.deps.Pool)
	if err != nil {
		return err
	}
	event, err := m.provider.ParseWebhook(ctx, payments.WebhookRequest{Header: r.Header, Body: body, Now: now})
	if err != nil {
		var malformed *payments.MalformedEventError
		switch {
		case errors.Is(err, payments.ErrSignatureInvalid):
			return errWebhookSignature
		case errors.Is(err, payments.ErrTimestampStale):
			return errWebhookStale
		case errors.As(err, &malformed) && malformed.NotJSON:
			return errWebhookNotJSON
		case errors.As(err, &malformed):
			fields := make([]apperr.FieldError, 0, len(malformed.Fields))
			for _, f := range malformed.Fields {
				fields = append(fields, apperr.Field(f.Field, f.Code, f.Message))
			}
			return apperr.Validation(fields...)
		}
		return err
	}
	receipt, err := m.receiveEvent(ctx, event, httpx.RequestIDFrom(ctx))
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, receipt)
}

// verdict is what an event amounts to once it has been compared with its order.
type verdict struct {
	outcome string
	note    string
	// apply names the change to make when outcome is applied.
	apply applyKind
	// discrepancy is the kind of disagreement behind a mismatch.
	discrepancy string
}

type applyKind int

const (
	applyNothing applyKind = iota
	applyPending
	applyFailed
	applySucceeded
	applyRefunded
	// applySucceededThenRefunded is a refund reported for a payment whose success
	// never reached us: both facts are applied, in their order.
	applySucceededThenRefunded
)

// Kinds of disagreement between the provider's record and ours
// (payment_discrepancies.kind).
const (
	discrepancyStatus   = "status_mismatch"
	discrepancyAmount   = "amount_mismatch"
	discrepancyCurrency = "currency_mismatch"
	discrepancyNotFound = "not_found_at_provider"
	discrepancyNoAnswer = "no_answer"
)

// judgeEvent compares a verified event with the order it names. record is the
// provider's own record of the payment, read from the provider's API for the
// events that would mark the order paid or refunded; nil when the provider has no
// such payment or the event needs no confirmation.
//
// The rules, in order: the event must agree with the order on reference, currency
// and amount; it must be newer than the newest event already applied; and it must
// describe a step forward from where the order stands. An event that would take an
// order backwards is stale, and one that claims what the provider's own record
// does not confirm is a mismatch.
func judgeEvent(order store.PaymentOrder, event payments.Event, record *payments.Payment) verdict {
	mismatch := func(kind, note string) verdict {
		return verdict{outcome: outcomeMismatch, note: note, discrepancy: kind}
	}
	if order.ProviderRef != nil && *order.ProviderRef != event.PaymentRef {
		return mismatch(discrepancyStatus, "The event names a payment reference that is not this order's.")
	}
	if event.Currency != order.Currency {
		return mismatch(discrepancyCurrency, fmt.Sprintf("The event is in %s; the order is in %s.", event.Currency, order.Currency))
	}
	if !event.AmountsKnown || event.AmountMinor != order.AmountMinor {
		return mismatch(discrepancyAmount, fmt.Sprintf("The event is for %s %s; the order asks for %s.",
			event.Amount, event.Currency, money.Format(order.AmountMinor, order.Currency)))
	}
	if event.RefundedMinor < 0 || event.RefundedMinor > order.AmountMinor {
		return mismatch(discrepancyAmount, "The event reports more refunded than the order was for.")
	}
	if order.LastProviderEventAt != nil && !event.Created.After(*order.LastProviderEventAt) {
		return verdict{outcome: outcomeStale, note: "An event created later has already been applied."}
	}

	stale := verdict{outcome: outcomeStale, note: "The order has already moved past what this event reports."}
	ignored := verdict{outcome: outcomeIgnored, note: "The order already stands as this event reports."}
	cannotMove := func() verdict {
		return mismatch(discrepancyStatus, fmt.Sprintf("The event reports %s for an order that is %s.", event.Type, order.Status))
	}
	// confirmed reports whether the provider's own record backs an event that says
	// money was received.
	confirmed := func() (verdict, bool) {
		switch {
		case record == nil:
			return mismatch(discrepancyNotFound, "The provider's own record has no such payment."), false
		case record.MerchantOrder != order.ID:
			return mismatch(discrepancyStatus, "The provider's record of this payment belongs to another order."), false
		case record.Currency != order.Currency:
			return mismatch(discrepancyCurrency, fmt.Sprintf("The provider's record is in %s; the order is in %s.", record.Currency, order.Currency)), false
		case record.AmountMinor != order.AmountMinor:
			return mismatch(discrepancyAmount, fmt.Sprintf("The provider's record is for %s; the order asks for %s.",
				money.Format(record.AmountMinor, record.Currency), money.Format(order.AmountMinor, order.Currency))), false
		case !record.Status.Received():
			return mismatch(discrepancyStatus, fmt.Sprintf("The provider's own record says %s, not paid.", record.ProviderStatus)), false
		}
		return verdict{}, true
	}

	switch event.Type {
	case payments.EventPaymentPending:
		switch order.Status {
		case orderCreated:
			return verdict{outcome: outcomeApplied, apply: applyPending}
		case orderPending:
			return ignored
		}
		return stale

	case payments.EventPaymentFailed:
		switch order.Status {
		case orderCreated, orderPending:
			return verdict{outcome: outcomeApplied, apply: applyFailed}
		case orderFailed, orderCancelled:
			return ignored
		}
		return cannotMove()

	case payments.EventPaymentSucceeded:
		switch order.Status {
		case orderSucceeded:
			return ignored
		case orderPartiallyRefunded, orderRefunded:
			return stale
		case orderFailed:
			return cannotMove()
		}
		if refusal, ok := confirmed(); !ok {
			return refusal
		}
		return verdict{outcome: outcomeApplied, apply: applySucceeded}

	case payments.EventPaymentRefunded:
		if order.Status == orderFailed {
			return cannotMove()
		}
		if event.RefundedMinor == 0 {
			return ignored
		}
		if refusal, ok := confirmed(); !ok {
			return refusal
		}
		if record.RefundedMinor < event.RefundedMinor {
			return mismatch(discrepancyAmount, fmt.Sprintf("The event reports %s refunded; the provider's own record says %s.",
				money.Format(event.RefundedMinor, order.Currency), money.Format(record.RefundedMinor, order.Currency)))
		}
		switch order.Status {
		case orderCreated, orderPending, orderCancelled:
			return verdict{outcome: outcomeApplied, apply: applySucceededThenRefunded}
		}
		switch {
		case event.RefundedMinor > order.RefundedMinor:
			return verdict{outcome: outcomeApplied, apply: applyRefunded}
		case event.RefundedMinor == order.RefundedMinor:
			return ignored
		}
		return stale
	}
	return verdict{outcome: outcomeIgnored, note: "The event type is not one that changes a payment order."}
}

// receiveEvent stores a verified event once and applies it. A second delivery of
// the same event changes nothing and is answered with the outcome recorded the
// first time.
func (m *Module) receiveEvent(ctx context.Context, event payments.Event, requestID string) (webhookReceipt, error) {
	pool := store.New(m.deps.Pool)
	provider := m.provider.Key()
	eventKey := store.GetPaymentEventOutcomeParams{Provider: provider, ProviderEventID: event.ID}

	if recorded, err := pool.GetPaymentEventOutcome(ctx, eventKey); err == nil {
		return webhookReceipt{Received: true, Duplicate: true, Outcome: recorded}, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return webhookReceipt{}, err
	}

	order, err := pool.GetPaymentOrder(ctx, event.MerchantOrder)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && order.Provider != provider) {
		// An order of another provider is no more this provider's business than
		// one that does not exist.
		return m.storeUnmatched(ctx, event, requestID)
	}
	if err != nil {
		return webhookReceipt{}, err
	}

	// Before an event marks an order as paid or refunded, the provider's own record
	// is read, outside any transaction, and only what it confirms is applied.
	record, err := m.confirmingRecord(ctx, event)
	if err != nil {
		return webhookReceipt{}, err
	}

	receipt := webhookReceipt{Received: true}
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
		// A delivery of the same event that ran while this one waited for the lock
		// has committed by now.
		if recorded, err := q.GetPaymentEventOutcome(ctx, eventKey); err == nil {
			receipt.Duplicate, receipt.Outcome = true, recorded
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		v := judgeEvent(locked, event, record)
		if _, err := q.InsertPaymentEvent(ctx, eventRow(provider, event, &locked.ID, v)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				// Stored by another delivery after all; the unique key decided.
				recorded, err := q.GetPaymentEventOutcome(ctx, eventKey)
				receipt.Duplicate, receipt.Outcome = true, recorded
				return err
			}
			return err
		}
		receipt.Outcome = v.outcome

		// The time of an event orders later events; the provider's own record,
		// when it was read, counts as a reconciliation of the order.
		from := origin{
			source: sourceProviderEvent, actorKind: audit.ActorProvider, requestID: requestID,
			providerStatus: string(event.Type), providerTime: &event.Created,
		}
		providerStatus := ""
		if record != nil {
			now, err := pg.ClockNow(ctx, tx)
			if err != nil {
				return err
			}
			from.providerStatus, from.reconciledAt = record.ProviderStatus, &now
			providerStatus = record.ProviderStatus
		}
		switch v.outcome {
		case outcomeApplied:
			if err := m.applyVerdict(ctx, tx, st, locked, v.apply, event.RefundedMinor, from); err != nil {
				return err
			}
			// The two records agree again, whatever was open about this order.
			_, err := q.ClearPaymentDiscrepancy(ctx, locked.ID)
			return err
		case outcomeMismatch:
			return m.recordDiscrepancy(ctx, tx, st, locked, discrepancy{
				kind: v.discrepancy, detail: v.note, providerStatus: providerStatus, source: sourceProviderEvent,
			}, from)
		}
		return nil
	})
	if err != nil {
		return webhookReceipt{}, err
	}
	return receipt, nil
}

// applyVerdict carries out the change an applied event or a reconciliation calls
// for.
func (m *Module) applyVerdict(ctx context.Context, tx pgx.Tx, st store.Settlement, order store.PaymentOrder, kind applyKind, refundedMinor int64, from origin) error {
	switch kind {
	case applyPending:
		return m.markOrderPending(ctx, tx, st, order, from)
	case applyFailed:
		return m.markOrderFailed(ctx, tx, st, order, from)
	case applySucceeded:
		return m.markOrderSucceeded(ctx, tx, st, order, from)
	case applyRefunded:
		return m.markOrderRefunded(ctx, tx, st, order, refundedMinor, from)
	case applySucceededThenRefunded:
		if err := m.markOrderSucceeded(ctx, tx, st, order, from); err != nil {
			return err
		}
		q := store.New(tx)
		paid, err := q.GetSettlementByID(ctx, st.ID)
		if err != nil {
			return err
		}
		received, err := q.GetPaymentOrder(ctx, order.ID)
		if err != nil {
			return err
		}
		return m.markOrderRefunded(ctx, tx, paid, received, refundedMinor, from)
	}
	return nil
}

// confirmingRecord reads the provider's own record of the payment for an event that
// says money was received or returned. It is nil when the provider has no such
// payment, and for the events that need no confirmation. When the provider does not
// answer nothing is known, so nothing may be stored: the error makes the provider
// send the event again.
func (m *Module) confirmingRecord(ctx context.Context, event payments.Event) (*payments.Payment, error) {
	if event.Type != payments.EventPaymentSucceeded && event.Type != payments.EventPaymentRefunded {
		return nil, nil
	}
	record, err := m.provider.FetchPayment(ctx, event.PaymentRef)
	switch {
	case err == nil:
		return &record, nil
	case errors.Is(err, payments.ErrPaymentNotFound):
		return nil, nil
	}
	return nil, fmt.Errorf("settlement: confirming event %s with the provider: %w", event.ID, err)
}

// storeUnmatched records an event that names no payment order of this provider.
// It changes nothing: there is no sale to change. But when the provider's own
// record says that it holds somebody's money for that order, finance staff get a
// case, because nothing else in the system would ever mention it.
func (m *Module) storeUnmatched(ctx context.Context, event payments.Event, requestID string) (webhookReceipt, error) {
	record, err := m.confirmingRecord(ctx, event)
	if err != nil {
		return webhookReceipt{}, err
	}
	provider := m.provider.Key()
	receipt := webhookReceipt{Received: true, Outcome: outcomeUnknownOrder}
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		v := verdict{outcome: outcomeUnknownOrder, note: "No payment order has this reference."}
		_, err := q.InsertPaymentEvent(ctx, eventRow(provider, event, nil, v))
		if errors.Is(err, pgx.ErrNoRows) {
			receipt.Duplicate = true
			receipt.Outcome, err = q.GetPaymentEventOutcome(ctx, store.GetPaymentEventOutcomeParams{Provider: provider, ProviderEventID: event.ID})
			return err
		}
		if err != nil {
			return err
		}
		held := record != nil && record.MerchantOrder == event.MerchantOrder && record.Status.Received() && record.RefundedMinor < record.AmountMinor
		if !held {
			return nil
		}
		return m.openUnmatchedPayment(ctx, tx, *record, event, requestID)
	})
	if err != nil {
		return webhookReceipt{}, err
	}
	return receipt, nil
}

// openUnmatchedPayment opens the one case about a payment the provider holds for an
// order that is not on record.
func (m *Module) openUnmatchedPayment(ctx context.Context, tx pgx.Tx, record payments.Payment, event payments.Event, requestID string) error {
	provider := m.provider.Key()
	amount := record.Currency
	if money.Known(record.Currency) {
		amount = money.Display(record.AmountMinor-record.RefundedMinor, record.Currency)
	}
	opened, created, err := m.deps.Cases.Open(ctx, tx, casework.OpenInput{
		Type:  casework.TypeSettlementException,
		Title: "The provider holds a payment for an order that is not on record",
		Summary: fmt.Sprintf("The provider reports %s received under its reference %s for the order %s, which does not exist here. No sale was changed.",
			amount, record.Ref, record.MerchantOrder),
		Details: map[string]any{
			"provider": provider, "payment_ref": record.Ref, "merchant_order": record.MerchantOrder,
			"amount_minor": record.AmountMinor, "refunded_minor": record.RefundedMinor, "currency": record.Currency,
			"provider_status": record.ProviderStatus, "provider_event_id": event.ID,
		},
		Priority:     casework.PriorityHigh,
		OpenedByKind: casework.ActorSystem,
		DedupeKey:    "unmatched_payment:" + provider + ":" + record.Ref,
	})
	if err != nil || !created {
		return err
	}
	return audit.Record(ctx, tx, audit.Entry{
		ActorKind: audit.ActorProvider, Action: audit.ActionCaseOpened, TargetType: audit.TargetCase, TargetID: opened.ID.String(),
		Metadata: map[string]any{
			"case_type": string(casework.TypeSettlementException), "case_number": opened.Number, "provider": provider,
			"payment_ref": record.Ref, "provider_event_id": event.ID, "amount_minor": record.AmountMinor, "currency": record.Currency,
		},
		RequestID: requestID,
	})
}

// eventRow is the stored form of an event. The payload keeps what the event said
// in the provider's own terms; an event has no member that could hold a card
// number, and nothing else is copied.
func eventRow(provider string, event payments.Event, orderID *uuid.UUID, v verdict) store.InsertPaymentEventParams {
	payload, _ := json.Marshal(map[string]any{
		"id": event.ID, "type": event.Type, "created": event.Created,
		"data": map[string]any{
			"payment_ref": event.PaymentRef, "merchant_order": event.MerchantOrder,
			"amount": event.Amount, "currency": event.Currency,
		},
	})
	row := store.InsertPaymentEventParams{
		Provider: provider, ProviderEventID: event.ID, EventType: string(event.Type),
		ProviderRef: &event.PaymentRef, OrderID: orderID, ProviderCreatedAt: &event.Created,
		Currency: &event.Currency, Outcome: v.outcome, Note: nullIfBlank(v.note), Payload: payload,
	}
	if event.AmountsKnown {
		row.AmountMinor = &event.AmountMinor
	}
	return row
}
