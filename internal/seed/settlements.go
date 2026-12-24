package seed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/media"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/settlement/payments"
	"github.com/fahad90f/bettingcar/internal/settlement/store"
)

// sale is a settlement while the seed moves it on. Each step below writes what the
// settlement domain writes for the same step, with the domain's own queries, at the
// time it happened.
type sale struct {
	*seeder
	a      *auction
	row    store.Settlement
	buyer  *account
	seller *account
}

const (
	stepPickup    = "pickup_arranged"
	stepDocuments = "documents_ready"
	stepCollected = "vehicle_collected"
	stepSubmitted = "transfer_submitted"
	stepTransfer  = "transfer_completed"
	stepConfirmed = "completion_confirmed"
	stepPayout    = "payout_released"

	payoutReason = "Both parties have confirmed the handover. The transfer was made to the seller's active payout destination."
)

// settle takes the settlement that closing the lot opened to the stage the inventory
// names. A sale awaiting payment stays as it was opened; the one under default
// review was never paid, and the worker finds it overdue at the end of the seed; the
// dispute is raised at the end as well.
func (s *seeder) settle(ctx context.Context, a *auction) error {
	steps, known := map[string]func(context.Context, *sale) error{
		settlementAwaiting:    nil,
		settlementDefaultOpen: nil,
		settlementInHandover:  s.handOver,
		settlementCompleted:   s.complete,
		settlementDisputed:    s.collectOnly,
	}[a.spec.Settlement]
	if !known {
		return fmt.Errorf("the inventory gives it the stage %q, which the seed does not know", a.spec.Settlement)
	}
	var id uuid.UUID
	if err := s.deps.Pool.QueryRow(ctx, `SELECT id FROM settlements WHERE auction_id = $1`, a.id).Scan(&id); err != nil {
		return err
	}
	row, err := store.New(s.deps.Pool).GetSettlementByID(ctx, id)
	if err != nil {
		return err
	}
	if steps == nil {
		return nil
	}
	return steps(ctx, &sale{seeder: s, a: a, row: row, buyer: s.accountByID(row.BuyerUserID), seller: s.accountByID(row.SellerUserID)})
}

func (s *seeder) accountByID(id uuid.UUID) *account {
	for _, who := range s.accounts {
		if who.id == id {
			return who
		}
	}
	return nil
}

// handOver: paid the same evening, the pickup agreed for tomorrow, the seller's
// papers ready.
func (s *seeder) handOver(ctx context.Context, sale *sale) error {
	return sale.write(ctx, func(tx pgx.Tx) error {
		return sale.each(ctx, tx,
			sale.pay(5*time.Hour),
			sale.agreePickup(8*time.Hour, 19*time.Hour, s.atEleven(s.now.Add(26*time.Hour))),
			sale.confirm(stepDocuments, 27*time.Hour, "The registration book, the transfer form and both keys are ready."),
		)
	})
}

// complete: paid, collected, transferred, confirmed by both, and the proceeds
// released.
func (s *seeder) complete(ctx context.Context, sale *sale) error {
	page := demoPDF("DEMO DOCUMENT - not a real transfer receipt",
		"Stands in for the excise office's receipt for the change of ownership.",
		"Vehicle: "+sale.a.title(), "New owner: "+sale.buyer.name)
	evidence, err := s.media[0].ImportTrustedDocument(ctx, bytes.NewReader(page), media.TrustedDocument{
		Purpose: media.PurposeTransferEvidence, OwnerID: sale.buyer.id, SettlementID: &sale.row.ID, Filename: "demo-transfer-receipt.pdf",
	})
	if err != nil {
		return err
	}
	pickupAt := s.atEleven(sale.at(46 * time.Hour))
	return sale.write(ctx, func(tx pgx.Tx) error {
		if err := dateAssets(ctx, tx, []uuid.UUID{evidence}, sale.at(98*time.Hour), nil); err != nil {
			return err
		}
		return sale.each(ctx, tx,
			sale.pay(3*time.Hour),
			sale.agreePickup(6*time.Hour, 9*time.Hour, pickupAt),
			sale.confirm(stepDocuments, 25*time.Hour, "Registration book and transfer form are ready."),
			sale.confirm(stepCollected, pickupAt.Sub(sale.a.closedAt)+25*time.Minute, "Collected in Multan. The odometer matched the listing."),
			sale.confirm(stepSubmitted, 72*time.Hour, "Submitted at the excise office in Multan."),
			sale.confirmWith(stepTransfer, 98*time.Hour, "The new registration book has been issued.", &evidence),
			sale.confirm(stepConfirmed, 101*time.Hour, ""),
			sale.releasePayout(118*time.Hour, fmt.Sprintf("DEMO-TRF-%04d", sale.a.spec.Lot)),
		)
	})
}

// collectOnly: paid and collected, with the transfer still ahead.
func (s *seeder) collectOnly(ctx context.Context, sale *sale) error {
	pickupAt := s.atEleven(sale.at(71 * time.Hour))
	return sale.write(ctx, func(tx pgx.Tx) error {
		return sale.each(ctx, tx,
			sale.pay(7*time.Hour),
			sale.agreePickup(20*time.Hour, 26*time.Hour, pickupAt),
			sale.confirm(stepDocuments, 50*time.Hour, "Registration book and transfer form are ready."),
			sale.confirm(stepCollected, pickupAt.Sub(sale.a.closedAt)+25*time.Minute, "Collected from the dealer's yard in Rawalpindi."),
		)
	})
}

// atEleven is eleven in the morning, in the market's time zone, of the day t falls
// on: a time at which people do hand over a car.
func (s *seeder) atEleven(t time.Time) time.Time {
	local := t.In(s.location())
	return time.Date(local.Year(), local.Month(), local.Day(), 11, 0, 0, 0, local.Location()).UTC()
}

type saleStep func(ctx context.Context, tx pgx.Tx, q *store.Queries) error

// at is a moment after the lot closed.
func (s *sale) at(after time.Duration) time.Time { return s.a.closedAt.Add(after) }

func (s *sale) write(ctx context.Context, fn func(pgx.Tx) error) error {
	return pg.InTx(ctx, s.deps.Pool, fn)
}

// each runs the steps in order and brings the status of the checklist up to date.
func (s *sale) each(ctx context.Context, tx pgx.Tx, steps ...saleStep) error {
	q := store.New(tx)
	for _, step := range steps {
		if err := step(ctx, tx, q); err != nil {
			return err
		}
	}
	return q.SyncHandoverStepStatuses(ctx, s.row.ID)
}

// tell sends one party a handover notice, with their own side of the sale to open.
func (s *sale) tell(at time.Time, to *account, kind notify.Type, occurrence string, data map[string]any) {
	link := "/account/wins/"
	if to == s.seller {
		link = "/selling/sales/"
	}
	data["settlement_id"], data["lot_title"] = s.row.ID.String(), s.a.title()
	s.notice(at, notify.Notice{UserID: to.id, Type: kind, DedupeKey: occurrence, Link: link + s.row.ID.String(), Data: data})
}

// pay records the buyer's payment: the order, the provider's own record of it, the
// provider's event that confirmed it, and what the confirmation set in motion.
func (s *sale) pay(after time.Duration) saleStep {
	return func(ctx context.Context, tx pgx.Tx, q *store.Queries) error {
		paidAt := s.at(after)
		orderedAt := paidAt.Add(-4 * time.Minute)
		orderID := uuid.New()
		cfg := s.deps.Config
		// The sandbox keeps a ledger of its own, which reconciliation compares ours
		// with. It is written by the sandbox itself, outside this transaction, as an
		// external provider would.
		sandbox := payments.NewSandbox(s.deps.Pool, payments.SandboxConfig{
			WebhookSecret: cfg.SandboxWebhookSecret, HostedPageURL: cfg.PublicWebOrigin + "/dev/sandbox-payments",
			MerchantName: s.deps.Market.Brand.Name, Logger: s.deps.Logger,
		})
		checkout, err := sandbox.CreateCheckout(ctx, payments.CheckoutRequest{
			MerchantOrder: orderID, AmountMinor: s.row.BuyerTotalMinor, Currency: s.row.Currency,
			Description: fmt.Sprintf("Lot %03d, %s", s.a.spec.Lot, s.a.title()),
			ReturnURL:   cfg.PublicWebOrigin + "/account/wins/" + s.row.ID.String(),
		})
		if err != nil {
			return err
		}
		_, err = store.New(s.deps.Pool).SandboxSetPaymentState(ctx, store.SandboxSetPaymentStateParams{
			Ref: checkout.ProviderRef, Status: "succeeded", UpdatedAt: paidAt,
		})
		if err != nil {
			return err
		}

		_, err = tx.Exec(ctx, `
			INSERT INTO payment_orders (id, settlement_id, provider, provider_ref, amount_minor, currency, status, hosted_url,
			                            last_provider_status, last_provider_event_at, last_reconciled_at, created_by, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, 'succeeded', $7, 'succeeded', $8, $8, $9, $10, $8)`,
			orderID, s.row.ID, config.PaymentsSandbox, checkout.ProviderRef, s.row.BuyerTotalMinor, s.row.Currency,
			checkout.RedirectURL, paidAt, s.buyer.id, orderedAt)
		if err != nil {
			return fmt.Errorf("the payment order: %w", err)
		}
		eventID := "evt_sbx_demo_" + orderID.String()
		payload, err := json.Marshal(map[string]any{
			"id": eventID, "type": payments.EventPaymentSucceeded, "created": paidAt,
			"data": map[string]any{
				"payment_ref": checkout.ProviderRef, "merchant_order": orderID,
				"amount": money.Format(s.row.BuyerTotalMinor, s.row.Currency), "currency": s.row.Currency,
			},
		})
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO payment_events (provider, provider_event_id, event_type, provider_ref, order_id, provider_created_at,
			                            amount_minor, currency, outcome, payload, received_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'applied', $9, $6::timestamptz + interval '2 seconds')`,
			config.PaymentsSandbox, eventID, string(payments.EventPaymentSucceeded), checkout.ProviderRef, orderID, paidAt,
			s.row.BuyerTotalMinor, s.row.Currency, payload)
		if err != nil {
			return fmt.Errorf("the payment event: %w", err)
		}

		if err := q.MarkSettlementPaid(ctx, store.MarkSettlementPaidParams{ID: s.row.ID, PaidAt: &paidAt}); err != nil {
			return err
		}
		if err := q.CompletePaymentStep(ctx, store.CompletePaymentStepParams{SettlementID: s.row.ID, CompletedAt: &paidAt}); err != nil {
			return err
		}
		windows := s.deps.Market.Settlement
		for _, due := range []struct {
			at    time.Time
			codes []string
		}{
			{paidAt.AddDate(0, 0, windows.PickupWindowDays), []string{stepCollected}},
			{paidAt.AddDate(0, 0, windows.TransferWindowDays), []string{stepSubmitted, stepTransfer}},
		} {
			if err := q.SetHandoverStepDue(ctx, store.SetHandoverStepDueParams{SettlementID: s.row.ID, DueAt: &due.at, Codes: due.codes}); err != nil {
				return err
			}
		}
		if err := q.EnsureHandoverArrangement(ctx, s.row.ID); err != nil {
			return err
		}

		facts := func(more map[string]any) map[string]any {
			more["settlement_id"], more["provider"] = s.row.ID.String(), config.PaymentsSandbox
			more["amount_minor"], more["currency"] = s.row.BuyerTotalMinor, s.row.Currency
			return more
		}
		s.audit(orderedAt, byUser(s.buyer, audit.ActionPaymentOrderCreated, audit.TargetPaymentOrder, orderID.String(), facts(map[string]any{})))
		s.audit(paidAt, audit.Entry{
			ActorKind: audit.ActorProvider, Action: audit.ActionPaymentSucceeded, TargetType: audit.TargetPaymentOrder, TargetID: orderID.String(),
			Metadata: facts(map[string]any{"source": "provider_event", "provider_status": "succeeded", "settlement_status": "payment_pending"}),
		})
		for _, party := range []*account{s.buyer, s.seller} {
			s.tell(paidAt, party, notify.PaymentReceived, orderID.String(), map[string]any{
				"auction_id": s.a.id.String(), "amount_minor": s.row.BuyerTotalMinor, "currency": s.row.Currency,
				"paid_at": paidAt.Format(time.RFC3339),
			})
		}
		return nil
	}
}

// agreePickup: the buyer proposes a time and place, the seller accepts it.
func (s *sale) agreePickup(proposed, accepted time.Duration, pickupAt time.Time) saleStep {
	return func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		proposedAt, acceptedAt := s.at(proposed), s.at(accepted)
		location, err := q.GetListingPickupAddress(ctx, s.a.listing.id)
		if err != nil {
			return err
		}
		err = q.ProposePickup(ctx, store.ProposePickupParams{
			SettlementID: s.row.ID, PickupAt: &pickupAt, PickupLocation: location, ProposedBy: &s.buyer.id, At: &proposedAt,
			ContactNote: ptr("I will come with a driver and bring my identity card."), ProposerIsBuyer: true,
		})
		if err != nil {
			return err
		}
		if err := q.AcceptPickup(ctx, store.AcceptPickupParams{SettlementID: s.row.ID, AccepterIsBuyer: false, At: acceptedAt}); err != nil {
			return err
		}
		if err := q.MirrorPickupOnStep(ctx, store.MirrorPickupOnStepParams{
			SettlementID: s.row.ID, BuyerAcceptedAt: &proposedAt, SellerAcceptedAt: &acceptedAt,
			CompletedAt: &acceptedAt, CompletedBy: &s.seller.id,
		}); err != nil {
			return err
		}
		if err := q.SetSettlementStatus(ctx, store.SetSettlementStatusParams{ID: s.row.ID, Status: settlementInHandover}); err != nil {
			return err
		}
		s.tell(proposedAt, s.seller, notify.HandoverUpdate, fmt.Sprintf("pickup:%s:%d:false", s.row.ID, proposedAt.UnixNano()),
			map[string]any{"step": stepPickup, "status": "in_progress"})
		s.tell(acceptedAt, s.buyer, notify.HandoverUpdate, fmt.Sprintf("pickup:%s:%d:true", s.row.ID, acceptedAt.UnixNano()),
			map[string]any{"step": stepPickup, "status": "done"})
		return nil
	}
}

func (s *sale) confirm(code string, after time.Duration, note string) saleStep {
	return s.confirmWith(code, after, note, nil)
}

// confirmWith records the confirmations that complete a step: of the one party
// responsible for it, or of both, the seller first and the buyer ten minutes later.
func (s *sale) confirmWith(code string, after time.Duration, note string, evidence *uuid.UUID) saleStep {
	return func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		step, ok := s.deps.Market.HandoverStep(code)
		if !ok {
			return fmt.Errorf("the market configuration has no handover step %q", code)
		}
		confirmations := []struct {
			by   *account
			role string
			at   time.Time
		}{{s.seller, "seller", s.at(after)}, {s.buyer, "buyer", s.at(after + 10*time.Minute)}}
		switch step.Responsible {
		case "seller":
			confirmations = confirmations[:1]
		case "buyer":
			confirmations = confirmations[1:]
		}
		for i, confirmation := range confirmations {
			last := i == len(confirmations)-1
			params := store.ConfirmHandoverStepParams{SettlementID: s.row.ID, Code: code, EvidenceAssetID: evidence}
			if confirmation.role == "buyer" {
				params.BuyerConfirmedAt = &confirmation.at
			} else {
				params.SellerConfirmedAt = &confirmation.at
			}
			status := "in_progress"
			if last {
				params.CompletedAt, params.CompletedBy, params.Note = &confirmation.at, &confirmation.by.id, orNil(note)
				status = "done"
			}
			if err := q.ConfirmHandoverStep(ctx, params); err != nil {
				return err
			}
			if code == stepConfirmed {
				if err := q.RecordHandoverConfirmation(ctx, store.RecordHandoverConfirmationParams{
					ID: s.row.ID, BuyerConfirmedAt: params.BuyerConfirmedAt, SellerConfirmedAt: params.SellerConfirmedAt,
				}); err != nil {
					return err
				}
				if last {
					if err := q.CompleteSettlement(ctx, store.CompleteSettlementParams{ID: s.row.ID, CompletedAt: &confirmation.at}); err != nil {
						return err
					}
					s.audit(confirmation.at, byUser(confirmation.by, audit.ActionSettlementCompleted, audit.TargetSettlement, s.row.ID.String(),
						map[string]any{"confirmed_last_by": confirmation.role}))
				}
			}
			other := s.buyer
			if confirmation.by == s.buyer {
				other = s.seller
			}
			s.tell(confirmation.at, other, notify.HandoverUpdate, fmt.Sprintf("step:%s:%s:%s", s.row.ID, code, confirmation.role),
				map[string]any{"step": code, "status": status})
		}
		return nil
	}
}

// releasePayout records the transfer of the proceeds finance has made.
func (s *sale) releasePayout(after time.Duration, reference string) saleStep {
	return func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		at, finance := s.at(after), s.accounts["finance"]
		if err := q.ReleaseSettlementPayout(ctx, store.ReleaseSettlementPayoutParams{
			ID: s.row.ID, DestinationID: &s.seller.destination, Reference: &reference, ReleasedAt: &at, ReleasedBy: &finance.id,
		}); err != nil {
			return err
		}
		if err := q.CompleteStaffStep(ctx, store.CompleteStaffStepParams{
			SettlementID: s.row.ID, Code: stepPayout, CompletedAt: &at, CompletedBy: &finance.id,
		}); err != nil {
			return err
		}
		s.audit(at, byStaff(finance, audit.ActionPayoutReleased, audit.TargetSettlement, s.row.ID.String(), payoutReason, map[string]any{
			"amount_minor": s.row.SellerNetMinor, "currency": s.row.Currency, "payout_destination_id": s.seller.destination.String(),
			"destination_last4": s.seller.destinationLast4, "payout_reference": reference,
		}))
		s.notice(at, notify.Notice{
			UserID: s.seller.id, Type: notify.PayoutReleased, DedupeKey: s.row.ID.String(), Link: "/selling/sales/" + s.row.ID.String(),
			Data: map[string]any{
				"settlement_id": s.row.ID.String(), "amount_minor": s.row.SellerNetMinor, "currency": s.row.Currency,
				"iban_last4": s.seller.destinationLast4, "payout_reference": reference,
			},
		})
		return nil
	}
}
