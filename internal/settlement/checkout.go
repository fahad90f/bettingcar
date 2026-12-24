package settlement

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/settlement/payments"
	"github.com/fahad90f/bettingcar/internal/settlement/store"
)

// checkoutSession is the contract's CheckoutSession. It says where to send the
// buyer and nothing about whether they have paid.
type checkoutSession struct {
	OrderID     uuid.UUID    `json:"order_id"`
	Provider    string       `json:"provider"`
	Sandbox     bool         `json:"sandbox"`
	Status      string       `json:"status"`
	Amount      money.Amount `json:"amount"`
	RedirectURL string       `json:"redirect_url"`
	CreatedAt   time.Time    `json:"created_at"`
}

// createSettlementCheckout answers POST /v1/me/settlements/{id}/checkout.
//
// It works in three steps so that the provider is never called while a
// transaction is open: the order is recorded and committed, the provider is asked
// for its hosted page, and the page is recorded on the order. The settlement row
// is locked while the order is found or made, so two requests cannot make two
// orders, and the database refuses a second open order in any case. A request
// that arrives between the steps of another finds the order without its page and
// asks the provider itself, which answers the same for the same order.
func (m *Module) createSettlementCheckout(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()

	var (
		order store.PaymentOrder
		st    store.Settlement
	)
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		locked, err := q.LockSettlementForParty(ctx, store.LockSettlementForPartyParams{ID: id, UserID: p.UserID})
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		st = locked
		// Only the recorded winner pays. The seller is told so; nobody else can
		// even see the settlement.
		if _, reason := m.payability(st, roleOf(st, p.UserID)); reason != nil {
			switch *reason {
			case reasonNotBuyer:
				return errForbidden
			case reasonAlreadyPaid:
				return errAlreadyPaid
			case reasonPaymentsUnavailable:
				return errPaymentsUnavailable
			default:
				return errSettlementNotPayable
			}
		}

		open, err := q.GetUnsettledPaymentOrder(ctx, st.ID)
		if err == nil {
			if open.Provider != m.provider.Key() {
				// An order left by a provider this deployment no longer uses cannot
				// be paid here.
				return errPaymentsUnavailable
			}
			order = open
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		created, err := q.InsertPaymentOrder(ctx, store.InsertPaymentOrderParams{
			ID: uuid.New(), SettlementID: st.ID, Provider: m.provider.Key(),
			AmountMinor: st.BuyerTotalMinor, Currency: st.Currency, CreatedBy: &p.UserID,
		})
		if err != nil {
			return fmt.Errorf("settlement: creating the payment order of settlement %s: %w", st.ID, err)
		}
		order = created
		if err := q.SetSettlementPaymentPending(ctx, st.ID); err != nil {
			return err
		}
		if err := q.SyncHandoverStepStatuses(ctx, st.ID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{
			ActorUserID: &p.UserID,
			ActorKind:   audit.ActorUser,
			Action:      audit.ActionPaymentOrderCreated,
			TargetType:  audit.TargetPaymentOrder,
			TargetID:    order.ID.String(),
			Metadata: map[string]any{
				"settlement_id": st.ID, "provider": order.Provider,
				"amount_minor": order.AmountMinor, "currency": order.Currency,
			},
			RequestID: httpx.RequestIDFrom(ctx),
			IP:        httpx.ClientIPFrom(ctx),
		})
	})
	if err != nil {
		return err
	}

	if order.HostedURL == nil || order.ProviderRef == nil {
		checkout, err := m.provider.CreateCheckout(ctx, payments.CheckoutRequest{
			MerchantOrder: order.ID,
			AmountMinor:   order.AmountMinor,
			Currency:      order.Currency,
			Description:   m.checkoutDescription(ctx, st),
			ReturnURL:     trimSlash(m.deps.Config.PublicWebOrigin) + buyerPagePath + st.ID.String(),
		})
		if errors.Is(err, payments.ErrUnavailable) {
			return errPaymentsUnavailable
		}
		if err != nil {
			// The order stays open without a page; the next attempt asks again.
			return fmt.Errorf("settlement: opening the checkout of order %s: %w", order.ID, err)
		}
		q := store.New(m.deps.Pool)
		if err := q.SetPaymentOrderCheckout(ctx, store.SetPaymentOrderCheckoutParams{
			ID: order.ID, ProviderRef: &checkout.ProviderRef, HostedURL: &checkout.RedirectURL,
		}); err != nil {
			return fmt.Errorf("settlement: recording the checkout of order %s: %w", order.ID, err)
		}
		// The sale may have been cancelled while the provider opened the page. The
		// buyer is not sent there to pay for it.
		if order, err = q.GetPaymentOrder(ctx, order.ID); err != nil {
			return fmt.Errorf("settlement: reading order %s back: %w", order.ID, err)
		}
		if order.Status != orderCreated && order.Status != orderPending {
			return errSettlementNotPayable
		}
		order.HostedURL = &checkout.RedirectURL
	}

	return httpx.JSON(w, http.StatusOK, checkoutSession{
		OrderID: order.ID, Provider: order.Provider, Sandbox: order.Provider == config.PaymentsSandbox,
		Status: order.Status, Amount: money.FromMinor(order.AmountMinor, order.Currency),
		RedirectURL: *order.HostedURL, CreatedAt: order.CreatedAt,
	})
}

// checkoutDescription is the line the provider's page shows the buyer.
func (m *Module) checkoutDescription(ctx context.Context, st store.Settlement) string {
	lot, err := m.lots.Ref(ctx, m.deps.Pool, st.AuctionID)
	if err != nil {
		return "Vehicle purchase"
	}
	return fmt.Sprintf("Lot %03d, %s", lot.LotNumber, lot.Title)
}
