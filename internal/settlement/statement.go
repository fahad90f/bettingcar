package settlement

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/fees"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/settlement/store"
)

// The two sides of a sale, as stored in settlement_lines.party and as the
// contract's SettlementRole.
const (
	roleBuyer  = "buyer"
	roleSeller = "seller"
)

// Kinds of issued document (invoices.kind).
const (
	kindBuyerInvoice    = "buyer_invoice"
	kindSellerStatement = "seller_statement"
)

// costLine is the contract's CostLine.
type costLine struct {
	Code      string       `json:"code"`
	Label     string       `json:"label"`
	Direction string       `json:"direction"`
	Amount    money.Amount `json:"amount"`
	Detail    *string      `json:"detail"`
}

// feeScheduleRef is the contract's FeeScheduleRef.
type feeScheduleRef struct {
	Code     string `json:"code"`
	Version  int    `json:"version"`
	Label    string `json:"label"`
	IsSample bool   `json:"is_sample"`
}

// buyerCostBreakdown is the contract's BuyerCostBreakdown: the buyer's statement.
type buyerCostBreakdown struct {
	Amount        money.Amount   `json:"amount"`
	BuyerFee      money.Amount   `json:"buyer_fee"`
	Taxes         money.Amount   `json:"taxes"`
	Total         money.Amount   `json:"total"`
	Lines         []costLine     `json:"lines"`
	ExcludedCosts []string       `json:"excluded_costs"`
	FeeSchedule   feeScheduleRef `json:"fee_schedule"`
}

// sellerProceedsBreakdown is the contract's SellerProceedsBreakdown: the seller's
// statement.
type sellerProceedsBreakdown struct {
	SalePrice     money.Amount   `json:"sale_price"`
	Commission    money.Amount   `json:"commission"`
	FixedFees     money.Amount   `json:"fixed_fees"`
	Taxes         money.Amount   `json:"taxes"`
	NetProceeds   money.Amount   `json:"net_proceeds"`
	Lines         []costLine     `json:"lines"`
	ExcludedCosts []string       `json:"excluded_costs"`
	FeeSchedule   feeScheduleRef `json:"fee_schedule"`
}

func scheduleRef(s fees.Schedule) feeScheduleRef {
	return feeScheduleRef{Code: s.Code, Version: s.Version, Label: s.Label, IsSample: s.IsSample}
}

func excludedCosts(s fees.Schedule) []string {
	if s.ExcludedCosts == nil {
		return []string{}
	}
	return s.ExcludedCosts
}

func lineFromFee(l fees.Line, currency string) costLine {
	return costLine{
		Code: l.Code, Label: l.Label, Direction: l.Direction,
		Amount: money.FromMinor(l.AmountMinor, currency), Detail: nullIfBlank(l.Detail),
	}
}

func buyerStatement(b fees.BuyerBreakdown, schedule fees.Schedule) buyerCostBreakdown {
	currency := schedule.Currency
	lines := make([]costLine, 0, len(b.Lines))
	for _, l := range b.Lines {
		lines = append(lines, lineFromFee(l, currency))
	}
	return buyerCostBreakdown{
		Amount:        money.FromMinor(b.HammerMinor, currency),
		BuyerFee:      money.FromMinor(b.FeeMinor, currency),
		Taxes:         money.FromMinor(b.TaxMinor, currency),
		Total:         money.FromMinor(b.TotalMinor, currency),
		Lines:         lines,
		ExcludedCosts: excludedCosts(schedule),
		FeeSchedule:   scheduleRef(schedule),
	}
}

func sellerStatement(b fees.SellerBreakdown, schedule fees.Schedule) sellerProceedsBreakdown {
	currency := schedule.Currency
	lines := make([]costLine, 0, len(b.Lines))
	for _, l := range b.Lines {
		lines = append(lines, lineFromFee(l, currency))
	}
	return sellerProceedsBreakdown{
		SalePrice:     money.FromMinor(b.HammerMinor, currency),
		Commission:    money.FromMinor(b.CommissionMinor, currency),
		FixedFees:     money.FromMinor(b.FixedFeesMinor, currency),
		Taxes:         money.FromMinor(b.TaxMinor, currency),
		NetProceeds:   money.FromMinor(b.NetMinor, currency),
		Lines:         lines,
		ExcludedCosts: excludedCosts(schedule),
		FeeSchedule:   scheduleRef(schedule),
	}
}

// statements rebuilds both statements of a settlement from what was stored when
// it was opened: the frozen totals on the row and the append-only lines. Nothing
// is recalculated, so a statement reads the same for as long as it exists.
func (m *Module) statements(ctx context.Context, q pg.DBTX, st store.Settlement) (buyerCostBreakdown, sellerProceedsBreakdown, error) {
	schedule, err := market.FeeScheduleByID(ctx, q, st.FeeScheduleID)
	if err != nil {
		return buyerCostBreakdown{}, sellerProceedsBreakdown{}, fmt.Errorf("settlement: the fee schedule of settlement %s: %w", st.ID, err)
	}
	rows, err := store.New(q).ListSettlementLines(ctx, st.ID)
	if err != nil {
		return buyerCostBreakdown{}, sellerProceedsBreakdown{}, err
	}
	buyerLines, sellerLines := []costLine{}, []costLine{}
	for _, row := range rows {
		line := costLine{
			Code: row.Code, Label: row.Label, Direction: row.Direction,
			Amount: money.FromMinor(row.AmountMinor, st.Currency), Detail: row.Detail,
		}
		if row.Party == roleBuyer {
			buyerLines = append(buyerLines, line)
		} else {
			sellerLines = append(sellerLines, line)
		}
	}
	buyer := buyerCostBreakdown{
		Amount:        money.FromMinor(st.HammerMinor, st.Currency),
		BuyerFee:      money.FromMinor(st.BuyerFeeMinor, st.Currency),
		Taxes:         money.FromMinor(st.BuyerTaxMinor, st.Currency),
		Total:         money.FromMinor(st.BuyerTotalMinor, st.Currency),
		Lines:         buyerLines,
		ExcludedCosts: excludedCosts(schedule),
		FeeSchedule:   scheduleRef(schedule),
	}
	seller := sellerProceedsBreakdown{
		SalePrice:     money.FromMinor(st.HammerMinor, st.Currency),
		Commission:    money.FromMinor(st.SellerCommissionMinor, st.Currency),
		FixedFees:     money.FromMinor(st.SellerFixedFeesMinor, st.Currency),
		Taxes:         money.FromMinor(st.SellerTaxMinor, st.Currency),
		NetProceeds:   money.FromMinor(st.SellerNetMinor, st.Currency),
		Lines:         sellerLines,
		ExcludedCosts: excludedCosts(schedule),
		FeeSchedule:   scheduleRef(schedule),
	}
	return buyer, seller, nil
}

// invoiceParty is the contract's InvoiceParty.
type invoiceParty struct {
	Role string  `json:"role"`
	Name string  `json:"name"`
	City *string `json:"city"`
}

// invoiceIssuer is the marketplace as it named itself when a document was issued.
type invoiceIssuer struct {
	Name         string `json:"name"`
	LegalEntity  string `json:"legal_entity"`
	SupportEmail string `json:"support_email"`
}

// invoiceDocument is the contract's Invoice. It is stored whole in
// invoices.snapshot when it is issued and returned from there unchanged.
type invoiceDocument struct {
	ID                  uuid.UUID                `json:"id"`
	Kind                string                   `json:"kind"`
	Number              string                   `json:"number"`
	IssuedAt            time.Time                `json:"issued_at"`
	SettlementID        uuid.UUID                `json:"settlement_id"`
	Issuer              invoiceIssuer            `json:"issuer"`
	Recipient           invoiceParty             `json:"recipient"`
	Counterparty        invoiceParty             `json:"counterparty"`
	Lot                 lotview.LotRef           `json:"lot"`
	ChassisNumberMasked *string                  `json:"chassis_number_masked"`
	AuctionClosedAt     time.Time                `json:"auction_closed_at"`
	BuyerCosts          *buyerCostBreakdown      `json:"buyer_costs"`
	SellerProceeds      *sellerProceedsBreakdown `json:"seller_proceeds"`
	Terms               lotview.TermsDocumentRef `json:"terms"`
	IsDemo              bool                     `json:"is_demo"`
}

// person is one side of a sale as this domain needs to name them.
type person struct {
	ID          uuid.UUID
	DisplayName string
	Email       string
	Phone       *string
	// LegalName is the name needed for the transfer: the one on the reviewed
	// profile of the side they take, else the account's.
	LegalName string
	// FirstName is all the other party learns before payment is confirmed.
	FirstName string
	City      *string
	// BusinessName is the trading name of a dealer selling; nil for anyone else.
	BusinessName *string
}

func (m *Module) loadPerson(ctx context.Context, q pg.DBTX, userID uuid.UUID, role string) (person, error) {
	row, err := store.New(q).GetParty(ctx, userID)
	if err != nil {
		return person{}, fmt.Errorf("settlement: the %s of a sale: %w", role, err)
	}
	p := person{ID: row.ID, DisplayName: row.DisplayName, Email: row.Email, Phone: row.PhoneE164}
	profileName, profileCity := row.BidderLegalName, row.BidderCity
	if role == roleSeller {
		profileName, profileCity = row.SellerLegalName, row.SellerCity
		if row.SellerType != nil && *row.SellerType == "dealer" {
			p.BusinessName = nullIfBlankPtr(row.SellerBusinessName)
		}
	}
	p.LegalName = firstNonBlank(profileName, row.LegalName, &row.DisplayName)
	p.FirstName = firstWord(p.LegalName)
	p.City = nullIfBlankPtr(profileCity)
	if p.City == nil {
		p.City = nullIfBlankPtr(row.City)
	}
	return p, nil
}

// maskedChassis is the lot page's form of a chassis number: a fixed mask and the
// last six characters. Nil when the listing has none in a form the contract allows.
func maskedChassis(last6 *string) *string {
	if last6 == nil {
		return nil
	}
	suffix := strings.ToUpper(strings.TrimSpace(*last6))
	if suffix == "" || len(suffix) > 6 {
		return nil
	}
	for _, r := range suffix {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' {
			return nil
		}
	}
	masked := "******" + suffix
	return &masked
}

func firstWord(name string) string {
	fields := strings.Fields(name)
	if len(fields) == 0 {
		return name
	}
	return fields[0]
}

func firstNonBlank(values ...*string) string {
	for _, v := range values {
		if v != nil && strings.TrimSpace(*v) != "" {
			return strings.TrimSpace(*v)
		}
	}
	return ""
}

func nullIfBlank(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return &s
}

func nullIfBlankPtr(s *string) *string {
	if s == nil {
		return nil
	}
	return nullIfBlank(*s)
}
