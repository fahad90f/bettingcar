package settlement

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/fees"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/settlement/store"
)

// ErrNotSold is returned by OpenForSoldAuction for an auction that has no recorded
// sale: nothing is settled without a winner the bid ledger names.
var ErrNotSold = errors.New("settlement: the auction has no recorded sale to settle")

// Where the two parties open their side of a sale in the web application.
const (
	buyerPagePath  = "/account/wins/"
	sellerPagePath = "/selling/sales/"
)

// OpenForSoldAuction opens the settlement of a lot that has just sold. The bidding
// domain calls it inside the closing transaction (bidding.SettlementOpener), after
// the outcome is recorded, so the sale and its settlement commit together and an
// error here leaves the auction open to be closed again.
//
// Everything is computed here, once: the statement by internal/fees from the fee
// schedule frozen on the auction, the buyer invoice and the seller statement with
// their numbers, the handover checklist of the market configuration and the
// payment deadline (closedAt plus the schedule's payment window). The database
// allows one settlement per auction and checks it against the recorded outcome.
// Calling this again for the same auction changes nothing.
func (m *Module) OpenForSoldAuction(ctx context.Context, tx pgx.Tx, auctionID uuid.UUID, closedAt time.Time) error {
	q := store.New(tx)
	sale, err := q.GetSaleForOpening(ctx, auctionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: auction %s has no outcome", ErrNotSold, auctionID)
	}
	if err != nil {
		return fmt.Errorf("settlement: reading the sale of auction %s: %w", auctionID, err)
	}
	if sale.Result != "sold" || sale.WinningBidID == nil || sale.WinnerUserID == nil || sale.FinalAmountMinor == nil {
		return fmt.Errorf("%w: auction %s closed as %s", ErrNotSold, auctionID, sale.Result)
	}
	if sale.FeeScheduleID == nil || sale.TermsVersionID == nil {
		return fmt.Errorf("settlement: auction %s was published without a fee schedule or terms", auctionID)
	}
	closedAt = closedAt.UTC()

	schedule, err := market.FeeScheduleByID(ctx, tx, *sale.FeeScheduleID)
	if err != nil {
		return fmt.Errorf("settlement: the fee schedule of auction %s: %w", auctionID, err)
	}
	hammer := *sale.FinalAmountMinor
	buyerSide, err := fees.Buyer(schedule, hammer)
	if err != nil {
		return fmt.Errorf("settlement: the buyer's statement for auction %s: %w", auctionID, err)
	}
	sellerSide, err := fees.Seller(schedule, hammer)
	if err != nil {
		return fmt.Errorf("settlement: the seller's statement for auction %s: %w", auctionID, err)
	}
	dueAt := closedAt.Add(time.Duration(schedule.PaymentWindowHours) * time.Hour)

	settlementID := uuid.New()
	inserted, err := q.InsertSettlement(ctx, store.InsertSettlementParams{
		ID:                    settlementID,
		AuctionID:             auctionID,
		ListingID:             sale.ListingID,
		BuyerUserID:           *sale.WinnerUserID,
		SellerUserID:          sale.SellerUserID,
		WinningBidID:          *sale.WinningBidID,
		FeeScheduleID:         schedule.ID,
		Currency:              sale.Currency,
		HammerMinor:           hammer,
		BuyerFeeMinor:         buyerSide.FeeMinor,
		BuyerTaxMinor:         buyerSide.TaxMinor,
		BuyerTotalMinor:       buyerSide.TotalMinor,
		SellerCommissionMinor: sellerSide.CommissionMinor,
		SellerFixedFeesMinor:  sellerSide.FixedFeesMinor,
		SellerTaxMinor:        sellerSide.TaxMinor,
		SellerNetMinor:        sellerSide.NetMinor,
		PaymentDueAt:          dueAt,
		CreatedAt:             closedAt,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // the auction already has its settlement
	}
	if err != nil {
		return fmt.Errorf("settlement: opening the settlement of auction %s: %w", auctionID, err)
	}
	settlementID = inserted

	for party, lines := range map[string][]fees.Line{roleBuyer: buyerSide.Lines, roleSeller: sellerSide.Lines} {
		for i, line := range lines {
			if err := q.InsertSettlementLine(ctx, store.InsertSettlementLineParams{
				SettlementID: settlementID, Party: party, Code: line.Code, Label: line.Label,
				Direction: line.Direction, AmountMinor: line.AmountMinor, Detail: nullIfBlank(line.Detail),
				SortOrder: int32(i + 1),
			}); err != nil {
				return fmt.Errorf("settlement: the statement lines of auction %s: %w", auctionID, err)
			}
		}
	}

	for i, step := range m.deps.Market.Settlement.HandoverSteps {
		var stepDue *time.Time
		if step.Code == stepPayment {
			stepDue = &dueAt
		}
		if err := q.InsertHandoverStep(ctx, store.InsertHandoverStepParams{
			SettlementID: settlementID, Code: step.Code, Responsible: step.Responsible,
			SortOrder: int32(i + 1), DueAt: stepDue,
		}); err != nil {
			return fmt.Errorf("settlement: the handover checklist of auction %s: %w", auctionID, err)
		}
	}

	lot, err := m.lots.Ref(ctx, tx, auctionID)
	if err != nil {
		return fmt.Errorf("settlement: the lot of auction %s: %w", auctionID, err)
	}
	if err := m.issueDocuments(ctx, tx, issue{
		settlementID: settlementID, sale: sale, lot: lot, closedAt: closedAt,
		buyer: buyerStatement(buyerSide, schedule), seller: sellerStatement(sellerSide, schedule),
	}); err != nil {
		return err
	}

	if err := audit.Record(ctx, tx, audit.Entry{
		ActorKind:  audit.ActorSystem,
		Action:     audit.ActionSettlementOpened,
		TargetType: audit.TargetSettlement,
		TargetID:   settlementID.String(),
		Metadata: map[string]any{
			"auction_id":        auctionID,
			"hammer_minor":      hammer,
			"buyer_total_minor": buyerSide.TotalMinor,
			"seller_net_minor":  sellerSide.NetMinor,
			"currency":          sale.Currency,
			"fee_schedule":      fmt.Sprintf("%s v%d", schedule.Code, schedule.Version),
			"payment_due_at":    dueAt,
		},
	}); err != nil {
		return err
	}

	// The winner is told what is owed and by when; the seller that the lot sold.
	// The auction names the occurrence, so a second close attempt notifies nobody
	// twice.
	if err := notify.Enqueue(ctx, tx, notify.Notice{
		UserID:    *sale.WinnerUserID,
		Type:      notify.AuctionWon,
		DedupeKey: auctionID.String(),
		Link:      buyerPagePath + settlementID.String(),
		Data: map[string]any{
			"auction_id":     auctionID,
			"settlement_id":  settlementID,
			"lot_number":     lot.LotNumber,
			"lot_title":      lot.Title,
			"amount_minor":   hammer,
			"total_minor":    buyerSide.TotalMinor,
			"currency":       sale.Currency,
			"payment_due_at": dueAt.Format(time.RFC3339),
		},
	}); err != nil {
		return err
	}
	return notify.Enqueue(ctx, tx, notify.Notice{
		UserID:    sale.SellerUserID,
		Type:      notify.AuctionSoldSeller,
		DedupeKey: auctionID.String(),
		Link:      sellerPagePath + settlementID.String(),
		Data: map[string]any{
			"auction_id":    auctionID,
			"settlement_id": settlementID,
			"lot_number":    lot.LotNumber,
			"lot_title":     lot.Title,
			"amount_minor":  hammer,
			"currency":      sale.Currency,
		},
	})
}

// issue is what the two documents of a sale are written from.
type issue struct {
	settlementID uuid.UUID
	sale         store.GetSaleForOpeningRow
	lot          lotview.LotRef
	closedAt     time.Time
	buyer        buyerCostBreakdown
	seller       sellerProceedsBreakdown
}

// issueDocuments writes the buyer invoice and the seller statement. Each is stored
// whole, as it will be shown for as long as it exists: later changes to accounts,
// fee schedules or the settlement do not reach it. A document names its recipient
// in full and the other party by first name only, which is all the recipient may
// know of them when it is issued.
func (m *Module) issueDocuments(ctx context.Context, tx pgx.Tx, in issue) error {
	q := store.New(tx)
	buyer, err := m.loadPerson(ctx, tx, *in.sale.WinnerUserID, roleBuyer)
	if err != nil {
		return err
	}
	seller, err := m.loadPerson(ctx, tx, in.sale.SellerUserID, roleSeller)
	if err != nil {
		return err
	}
	buyerTerms, err := market.TermsByID(ctx, tx, *in.sale.TermsVersionID)
	if err != nil {
		return fmt.Errorf("settlement: the buyer terms of auction %s: %w", in.sale.AuctionID, err)
	}
	var sellerTerms market.Terms
	if in.sale.SellerTermsVersionID != nil {
		sellerTerms, err = market.TermsByID(ctx, tx, *in.sale.SellerTermsVersionID)
	} else {
		// A listing made before seller terms were recorded: the terms in force.
		sellerTerms, err = market.CurrentTerms(ctx, tx, market.KindSellerTerms)
	}
	if err != nil {
		return fmt.Errorf("settlement: the seller terms of auction %s: %w", in.sale.AuctionID, err)
	}

	// One number for the sale, carried by both of its documents.
	number, err := q.NextInvoiceNumber(ctx)
	if err != nil {
		return fmt.Errorf("settlement: an invoice number: %w", err)
	}
	brand := m.deps.Market.Brand
	base := invoiceDocument{
		IssuedAt:     in.closedAt,
		SettlementID: in.settlementID,
		Issuer: invoiceIssuer{
			Name: brand.Name, LegalEntity: brand.LegalEntity, SupportEmail: brand.SupportEmail,
		},
		Lot:                 in.lot,
		ChassisNumberMasked: maskedChassis(in.sale.VINLast6),
		AuctionClosedAt:     in.closedAt,
		IsDemo:              in.sale.IsDemo,
	}

	invoice := base
	invoice.ID = uuid.New()
	invoice.Kind = kindBuyerInvoice
	invoice.Number = fmt.Sprintf("INV-%06d", number)
	invoice.Recipient = invoiceParty{Role: roleBuyer, Name: buyer.LegalName, City: buyer.City}
	invoice.Counterparty = invoiceParty{Role: roleSeller, Name: seller.FirstName, City: seller.City}
	invoice.BuyerCosts = &in.buyer
	invoice.Terms = lotview.TermsRef(buyerTerms)

	statement := base
	statement.ID = uuid.New()
	statement.Kind = kindSellerStatement
	statement.Number = fmt.Sprintf("STM-%06d", number)
	statement.Recipient = invoiceParty{Role: roleSeller, Name: seller.LegalName, City: seller.City}
	statement.Counterparty = invoiceParty{Role: roleBuyer, Name: buyer.FirstName, City: buyer.City}
	statement.SellerProceeds = &in.seller
	statement.Terms = lotview.TermsRef(sellerTerms)

	for _, document := range []invoiceDocument{invoice, statement} {
		snapshot, err := json.Marshal(document)
		if err != nil {
			return fmt.Errorf("settlement: encoding %s: %w", document.Number, err)
		}
		if err := q.InsertInvoice(ctx, store.InsertInvoiceParams{
			ID: document.ID, SettlementID: in.settlementID, Kind: document.Kind,
			Number: document.Number, IssuedAt: in.closedAt, Snapshot: snapshot,
		}); err != nil {
			return fmt.Errorf("settlement: issuing %s: %w", document.Number, err)
		}
	}
	return nil
}
