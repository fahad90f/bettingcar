package settlement

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/settlement/store"
)

// Settlement statuses (settlements.status).
const (
	statusAwaitingPayment = "awaiting_payment"
	statusPaymentPending  = "payment_pending"
	statusPaid            = "paid"
	statusInHandover      = "in_handover"
	statusCompleted       = "completed"
	statusDefaultReview   = "default_review"
	statusDisputed        = "disputed"
	statusCancelled       = "cancelled"
	statusRefunded        = "refunded"
)

// Payment order statuses (payment_orders.status).
const (
	orderCreated           = "created"
	orderPending           = "pending"
	orderSucceeded         = "succeeded"
	orderFailed            = "failed"
	orderCancelled         = "cancelled"
	orderRefunded          = "refunded"
	orderPartiallyRefunded = "partially_refunded"
)

// Payout statuses (settlements.payout_status).
const (
	payoutNotDue   = "not_due"
	payoutDue      = "due"
	payoutHeld     = "held"
	payoutReleased = "released"
)

// Handover steps this domain treats specially, and step statuses.
const (
	stepPayment          = "payment"
	stepPickupArranged   = "pickup_arranged"
	stepVehicleCollected = "vehicle_collected"
	stepCompletion       = "completion_confirmed"
	stepPayoutReleased   = "payout_released"

	stepDone   = "done"
	stepWaived = "waived"

	responsibleBoth = "both"
)

func onHold(status string) bool { return status == statusDisputed || status == statusDefaultReview }

func closedForGood(status string) bool { return status == statusCancelled || status == statusRefunded }

func unpaid(status string) bool {
	return status == statusAwaitingPayment || status == statusPaymentPending
}

// inHandover reports whether the parties can work through the checklist now.
func inHandover(status string) bool { return status == statusPaid || status == statusInHandover }

// roleOf says which side of the sale a user is on. The caller has already been
// established as one of the two.
func roleOf(st store.Settlement, userID uuid.UUID) string {
	if st.BuyerUserID == userID {
		return roleBuyer
	}
	return roleSeller
}

func otherRole(role string) string {
	if role == roleBuyer {
		return roleSeller
	}
	return roleBuyer
}

// paymentOrderSummary is the contract's PaymentOrderSummary.
type paymentOrderSummary struct {
	ID            uuid.UUID    `json:"id"`
	Provider      string       `json:"provider"`
	Sandbox       bool         `json:"sandbox"`
	Status        string       `json:"status"`
	Amount        money.Amount `json:"amount"`
	Refunded      money.Amount `json:"refunded"`
	FailureReason *string      `json:"failure_reason"`
	CreatedAt     time.Time    `json:"created_at"`
	UpdatedAt     time.Time    `json:"updated_at"`
}

// settlementPayment is the contract's SettlementPayment.
type settlementPayment struct {
	Status            string               `json:"status"`
	DueAt             time.Time            `json:"due_at"`
	PaidAt            *time.Time           `json:"paid_at"`
	Overdue           bool                 `json:"overdue"`
	CanPay            bool                 `json:"can_pay"`
	UnavailableReason *string              `json:"unavailable_reason"`
	Order             *paymentOrderSummary `json:"order"`
}

// handoverStepView is the contract's HandoverStep.
type handoverStepView struct {
	Code              string     `json:"code"`
	Label             string     `json:"label"`
	Responsible       string     `json:"responsible"`
	Status            string     `json:"status"`
	DueAt             *time.Time `json:"due_at"`
	BuyerConfirmedAt  *time.Time `json:"buyer_confirmed_at"`
	SellerConfirmedAt *time.Time `json:"seller_confirmed_at"`
	CompletedAt       *time.Time `json:"completed_at"`
	Note              *string    `json:"note"`
	HasEvidence       bool       `json:"has_evidence"`
	EvidenceAssetID   *uuid.UUID `json:"evidence_asset_id"`
	CanAct            bool       `json:"can_act"`
}

// settlementPickup is the contract's SettlementPickup.
type settlementPickup struct {
	ListedAddress    *string    `json:"listed_address"`
	PickupAt         *time.Time `json:"pickup_at"`
	Location         *string    `json:"location"`
	ContactNote      *string    `json:"contact_note"`
	ProposedBy       *string    `json:"proposed_by"`
	ProposedAt       *time.Time `json:"proposed_at"`
	BuyerAcceptedAt  *time.Time `json:"buyer_accepted_at"`
	SellerAcceptedAt *time.Time `json:"seller_accepted_at"`
	Agreed           bool       `json:"agreed"`
	CanChange        bool       `json:"can_change"`
}

// settlementCounterparty is the contract's SettlementCounterparty. It has no
// member for an email address or a phone number, so neither can travel in it.
type settlementCounterparty struct {
	Role         string  `json:"role"`
	FirstName    string  `json:"first_name"`
	City         *string `json:"city"`
	FullName     *string `json:"full_name"`
	BusinessName *string `json:"business_name"`
}

// invoiceRef is the contract's InvoiceRef.
type invoiceRef struct {
	ID       uuid.UUID `json:"id"`
	Kind     string    `json:"kind"`
	Number   string    `json:"number"`
	IssuedAt time.Time `json:"issued_at"`
}

// mediaAsset is the contract's MediaAsset for a private file of a settlement.
type mediaAsset struct {
	ID              uuid.UUID  `json:"id"`
	Purpose         string     `json:"purpose"`
	Visibility      string     `json:"visibility"`
	ListingID       *uuid.UUID `json:"listing_id"`
	SettlementID    *uuid.UUID `json:"settlement_id"`
	Category        *string    `json:"category"`
	Slot            *string    `json:"slot"`
	Status          string     `json:"status"`
	RejectReason    *string    `json:"reject_reason"`
	RemovedReason   *string    `json:"removed_reason"`
	ScanStatus      string     `json:"scan_status"`
	RedactionStatus string     `json:"redaction_status"`
	// RedactionBoxes is always empty here: regions are marked on photographs of a
	// listing, never on a settlement's documents.
	RedactionBoxes   []struct{} `json:"redaction_boxes"`
	OriginalFilename *string    `json:"original_filename"`
	ContentType      *string    `json:"content_type"`
	ByteSize         *int64     `json:"byte_size"`
	Width            *int32     `json:"width"`
	Height           *int32     `json:"height"`
	AltText          *string    `json:"alt_text"`
	Caption          *string    `json:"caption"`
	SortOrder        int32      `json:"sort_order"`
	// Preview is always null here: a settlement's files are private documents,
	// opened one at a time through the media domain's audited access.
	Preview     *struct{}  `json:"preview"`
	Editable    bool       `json:"editable"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	PublishedAt *time.Time `json:"published_at"`
}

// settlementDispute is the contract's SettlementDispute.
type settlementDispute struct {
	CaseNumber int32      `json:"case_number"`
	Status     string     `json:"status"`
	ReasonCode string     `json:"reason_code"`
	OpenedBy   string     `json:"opened_by"`
	OpenedAt   time.Time  `json:"opened_at"`
	Details    *string    `json:"details"`
	ResolvedAt *time.Time `json:"resolved_at"`
	Resolution *string    `json:"resolution"`
}

// settlementMessage is the contract's SettlementMessage.
type settlementMessage struct {
	CaseNumber int32     `json:"case_number"`
	CaseType   string    `json:"case_type"`
	SentBy     string    `json:"sent_by"`
	Body       string    `json:"body"`
	SentAt     time.Time `json:"sent_at"`
}

// settlementPayout is the contract's SettlementPayout, shown to the seller.
type settlementPayout struct {
	Status           string     `json:"status"`
	ReleasedAt       *time.Time `json:"released_at"`
	Reference        *string    `json:"reference"`
	DestinationReady bool       `json:"destination_ready"`
	DestinationLast4 *string    `json:"destination_last4"`
}

// settlementDetail is the contract's SettlementDetail: one settlement from the
// caller's side of the sale.
type settlementDetail struct {
	ID             uuid.UUID                `json:"id"`
	Role           string                   `json:"role"`
	Lot            lotview.LotCard          `json:"lot"`
	Status         string                   `json:"status"`
	CreatedAt      time.Time                `json:"created_at"`
	CompletedAt    *time.Time               `json:"completed_at"`
	CancelReason   *string                  `json:"cancel_reason"`
	BuyerCosts     *buyerCostBreakdown      `json:"buyer_costs"`
	SellerProceeds *sellerProceedsBreakdown `json:"seller_proceeds"`
	Payment        settlementPayment        `json:"payment"`
	Checklist      []handoverStepView       `json:"checklist"`
	Pickup         *settlementPickup        `json:"pickup"`
	Counterparty   settlementCounterparty   `json:"counterparty"`
	Invoices       []invoiceRef             `json:"invoices"`
	Uploads        []mediaAsset             `json:"uploads"`
	Dispute        *settlementDispute       `json:"dispute"`
	CanOpenDispute bool                     `json:"can_open_dispute"`
	Messages       []settlementMessage      `json:"messages"`
	Payout         *settlementPayout        `json:"payout"`
	ServerTime     time.Time                `json:"server_time"`
}

// nextStepView is the contract's SettlementSummary.next_step.
type nextStepView struct {
	Code        string `json:"code"`
	Label       string `json:"label"`
	Responsible string `json:"responsible"`
}

// settlementSummary is the contract's SettlementSummary.
type settlementSummary struct {
	ID            uuid.UUID       `json:"id"`
	Role          string          `json:"role"`
	Lot           lotview.LotCard `json:"lot"`
	Status        string          `json:"status"`
	WinningBid    money.Amount    `json:"winning_bid"`
	Total         money.Amount    `json:"total"`
	PaymentStatus string          `json:"payment_status"`
	PaymentDueAt  time.Time       `json:"payment_due_at"`
	PaidAt        *time.Time      `json:"paid_at"`
	NextStep      *nextStepView   `json:"next_step"`
	NeedsAction   bool            `json:"needs_action"`
	CreatedAt     time.Time       `json:"created_at"`
	CompletedAt   *time.Time      `json:"completed_at"`
}

// paymentStatusOf is where the buyer's payment stands, judged from the newest
// order alone. Only an order the provider confirmed reads as received.
func paymentStatusOf(latest *store.PaymentOrder) string {
	if latest == nil {
		return "not_started"
	}
	switch latest.Status {
	case orderCreated, orderPending:
		return "pending"
	case orderSucceeded:
		return "received"
	case orderPartiallyRefunded:
		return "partially_refunded"
	case orderRefunded:
		return "refunded"
	default:
		return "failed"
	}
}

// Why a caller cannot start a payment (the contract's PaymentUnavailableReason).
const (
	reasonNotBuyer            = "not_buyer"
	reasonAlreadyPaid         = "already_paid"
	reasonPaymentsUnavailable = "payments_unavailable"
	reasonOnHold              = "on_hold"
	reasonSettlementClosed    = "settlement_closed"
)

// payability says whether the caller could open, or reopen, a checkout now, and
// why not. The checkout handler refuses for exactly these reasons.
func (m *Module) payability(st store.Settlement, role string) (bool, *string) {
	reason := ""
	switch {
	case role != roleBuyer:
		reason = reasonNotBuyer
	case closedForGood(st.Status):
		reason = reasonSettlementClosed
	case st.PaidAt != nil:
		reason = reasonAlreadyPaid
	case onHold(st.Status):
		reason = reasonOnHold
	case !unpaid(st.Status):
		reason = reasonAlreadyPaid
	case !m.paymentsUsable():
		reason = reasonPaymentsUnavailable
	}
	if reason == "" {
		return true, nil
	}
	return false, &reason
}

func orderSummary(o store.PaymentOrder) paymentOrderSummary {
	return paymentOrderSummary{
		ID: o.ID, Provider: o.Provider, Sandbox: o.Provider == config.PaymentsSandbox, Status: o.Status,
		Amount:        money.FromMinor(o.AmountMinor, o.Currency),
		Refunded:      money.FromMinor(o.RefundedMinor, o.Currency),
		FailureReason: o.FailureReason, CreatedAt: o.CreatedAt, UpdatedAt: o.UpdatedAt,
	}
}

func (m *Module) paymentView(st store.Settlement, latest *store.PaymentOrder, role string, now time.Time) settlementPayment {
	view := settlementPayment{
		Status:  paymentStatusOf(latest),
		DueAt:   st.PaymentDueAt,
		PaidAt:  st.PaidAt,
		Overdue: st.PaidAt == nil && now.After(st.PaymentDueAt),
	}
	if latest != nil && (latest.Status == orderSucceeded || latest.Status == orderPartiallyRefunded || latest.Status == orderRefunded) {
		// Received for a sale that had already been cancelled: the sale never became
		// paid, but nobody is behind with a payment that arrived.
		view.Overdue = false
	}
	view.CanPay, view.UnavailableReason = m.payability(st, role)
	// The order is the buyer's business. The seller learns the status and no more.
	if role == roleBuyer && latest != nil {
		summary := orderSummary(*latest)
		view.Order = &summary
	}
	return view
}

// currentStep is the first step that is neither done nor waived: the one the
// handover is waiting for.
func currentStep(steps []store.HandoverStep) *store.HandoverStep {
	for i := range steps {
		if steps[i].CompletedAt == nil && steps[i].Status != stepWaived {
			return &steps[i]
		}
	}
	return nil
}

func findStep(steps []store.HandoverStep, code string) *store.HandoverStep {
	for i := range steps {
		if steps[i].Code == code {
			return &steps[i]
		}
	}
	return nil
}

// partyConfirms reports whether a step is confirmed by the buyer or the seller
// through confirmSettlementStep. The payment follows the provider, the pickup
// follows its arrangement and the payout is recorded by staff.
func partyConfirms(step store.HandoverStep) bool {
	switch step.Code {
	case stepPayment, stepPickupArranged, stepPayoutReleased:
		return false
	}
	return step.Responsible == roleBuyer || step.Responsible == roleSeller || step.Responsible == responsibleBoth
}

func responsibleFor(step store.HandoverStep, role string) bool {
	return step.Responsible == role || step.Responsible == responsibleBoth
}

func confirmedBy(step store.HandoverStep, role string) bool {
	if role == roleBuyer {
		return step.BuyerConfirmedAt != nil
	}
	return step.SellerConfirmedAt != nil
}

// canConfirm reports whether role can confirm the step now. The checklist is
// worked through in order: only the step the handover is waiting for can move.
func canConfirm(st store.Settlement, steps []store.HandoverStep, step store.HandoverStep, role string) bool {
	if !inHandover(st.Status) || !partyConfirms(step) || !responsibleFor(step, role) || confirmedBy(step, role) {
		return false
	}
	current := currentStep(steps)
	return current != nil && current.Code == step.Code
}

// pickupChangeable reports whether the pickup can be proposed or changed: once
// payment is confirmed, until the vehicle has been collected, and not on hold.
func pickupChangeable(st store.Settlement, steps []store.HandoverStep) bool {
	if !inHandover(st.Status) {
		return false
	}
	collected := findStep(steps, stepVehicleCollected)
	return collected == nil || collected.CompletedAt == nil
}

func (m *Module) stepLabel(code string) string {
	if step, ok := m.deps.Market.HandoverStep(code); ok {
		return step.Label
	}
	return code
}

func (m *Module) checklistView(st store.Settlement, steps []store.HandoverStep, role string) []handoverStepView {
	views := make([]handoverStepView, 0, len(steps))
	for _, step := range steps {
		views = append(views, handoverStepView{
			Code: step.Code, Label: m.stepLabel(step.Code), Responsible: step.Responsible, Status: step.Status,
			DueAt: step.DueAt, BuyerConfirmedAt: step.BuyerConfirmedAt, SellerConfirmedAt: step.SellerConfirmedAt,
			CompletedAt: step.CompletedAt, Note: step.Note,
			// Evidence attached to a step is for both parties to open.
			HasEvidence: step.EvidenceAssetID != nil, EvidenceAssetID: step.EvidenceAssetID,
			CanAct: canConfirm(st, steps, step, role),
		})
	}
	return views
}

// needsAction reports whether something is waiting for the caller.
func needsAction(st store.Settlement, steps []store.HandoverStep, role string) bool {
	if unpaid(st.Status) {
		return role == roleBuyer
	}
	if !inHandover(st.Status) {
		return false
	}
	current := currentStep(steps)
	if current == nil {
		return false
	}
	if current.Code == stepPickupArranged {
		return !confirmedBy(*current, role)
	}
	return canConfirm(st, steps, *current, role)
}

// loadSettlementForParty returns the settlement only to its buyer or seller.
// Anyone else is told it does not exist, whether or not it does.
func (m *Module) loadSettlementForParty(ctx context.Context, q pg.DBTX, id, userID uuid.UUID) (store.Settlement, error) {
	st, err := store.New(q).GetSettlementForParty(ctx, store.GetSettlementForPartyParams{ID: id, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Settlement{}, errNotFound
	}
	return st, err
}

func latestOrder(ctx context.Context, q pg.DBTX, settlementID uuid.UUID) (*store.PaymentOrder, error) {
	order, err := store.New(q).GetLatestPaymentOrder(ctx, settlementID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &order, nil
}

// detail builds the settlement as the caller's side of the sale may see it.
func (m *Module) detail(ctx context.Context, q pg.DBTX, st store.Settlement, userID uuid.UUID) (settlementDetail, error) {
	role := roleOf(st, userID)
	queries := store.New(q)
	now, err := pg.ClockNow(ctx, q)
	if err != nil {
		return settlementDetail{}, err
	}
	lot, err := m.lots.Card(ctx, q, st.AuctionID, lotview.CardOptions{WatcherID: &userID})
	if err != nil {
		return settlementDetail{}, fmt.Errorf("settlement: the lot of settlement %s: %w", st.ID, internal(err))
	}
	steps, err := queries.ListHandoverSteps(ctx, st.ID)
	if err != nil {
		return settlementDetail{}, err
	}
	latest, err := latestOrder(ctx, q, st.ID)
	if err != nil {
		return settlementDetail{}, err
	}

	view := settlementDetail{
		ID: st.ID, Role: role, Lot: lot, Status: st.Status, CreatedAt: st.CreatedAt,
		CompletedAt: st.CompletedAt, CancelReason: st.CancelReason,
		Payment:    m.paymentView(st, latest, role, now),
		Checklist:  m.checklistView(st, steps, role),
		ServerTime: now,
	}

	buyerSide, sellerSide, err := m.statements(ctx, q, st)
	if err != nil {
		return settlementDetail{}, err
	}
	// Each party reads its own statement and never the other side's fees.
	if role == roleBuyer {
		view.BuyerCosts = &buyerSide
	} else {
		view.SellerProceeds = &sellerSide
	}

	if view.Pickup, err = m.pickupView(ctx, q, st, steps); err != nil {
		return settlementDetail{}, err
	}
	if view.Counterparty, err = m.counterpartyView(ctx, q, st, role); err != nil {
		return settlementDetail{}, err
	}
	if view.Invoices, err = invoiceRefs(ctx, q, st.ID, role); err != nil {
		return settlementDetail{}, err
	}
	if view.Uploads, err = uploadsOf(ctx, q, st.ID, userID); err != nil {
		return settlementDetail{}, err
	}

	cases, err := queries.ListCasesForSettlement(ctx, &st.ID)
	if err != nil {
		return settlementDetail{}, err
	}
	view.Dispute = disputeView(st, cases, userID)
	view.CanOpenDispute = canOpenDispute(st, cases)

	if view.Messages, err = messagesOf(ctx, q, st.ID, userID, role); err != nil {
		return settlementDetail{}, err
	}
	if role == roleSeller {
		if view.Payout, err = payoutView(ctx, q, st); err != nil {
			return settlementDetail{}, err
		}
	}
	return view, nil
}

// pickupView is the arrangement both parties share. It is nil until payment is
// confirmed: the seller's address is not for a buyer who has not paid.
func (m *Module) pickupView(ctx context.Context, q pg.DBTX, st store.Settlement, steps []store.HandoverStep) (*settlementPickup, error) {
	if st.PaidAt == nil {
		return nil, nil
	}
	queries := store.New(q)
	listed, err := queries.GetListingPickupAddress(ctx, st.ListingID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	view := &settlementPickup{ListedAddress: nullIfBlankPtr(listed), CanChange: pickupChangeable(st, steps)}
	arrangement, err := queries.GetHandoverArrangement(ctx, st.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return view, nil
	}
	if err != nil {
		return nil, err
	}
	view.PickupAt, view.Location, view.ContactNote = arrangement.PickupAt, arrangement.PickupLocation, arrangement.ContactNote
	view.ProposedAt = arrangement.ProposedAt
	view.BuyerAcceptedAt, view.SellerAcceptedAt = arrangement.BuyerAcceptedAt, arrangement.SellerAcceptedAt
	view.Agreed = arrangement.BuyerAcceptedAt != nil && arrangement.SellerAcceptedAt != nil
	if arrangement.ProposedBy != nil {
		proposer := roleOf(st, *arrangement.ProposedBy)
		view.ProposedBy = &proposer
	}
	return view, nil
}

// counterpartyView names the other side: a first name and a city until payment is
// confirmed, the full name after that, and never a way to contact them.
func (m *Module) counterpartyView(ctx context.Context, q pg.DBTX, st store.Settlement, role string) (settlementCounterparty, error) {
	otherID, other := st.SellerUserID, roleSeller
	if role == roleSeller {
		otherID, other = st.BuyerUserID, roleBuyer
	}
	p, err := m.loadPerson(ctx, q, otherID, other)
	if err != nil {
		return settlementCounterparty{}, err
	}
	view := settlementCounterparty{Role: other, FirstName: p.FirstName, City: p.City}
	if st.PaidAt != nil {
		view.FullName = &p.LegalName
		view.BusinessName = p.BusinessName
	}
	return view, nil
}

// invoiceRefs lists the caller's own documents: the invoice for the buyer, the
// statement for the seller.
func invoiceRefs(ctx context.Context, q pg.DBTX, settlementID uuid.UUID, role string) ([]invoiceRef, error) {
	rows, err := store.New(q).ListInvoiceRefs(ctx, settlementID)
	if err != nil {
		return nil, err
	}
	own := kindBuyerInvoice
	if role == roleSeller {
		own = kindSellerStatement
	}
	refs := []invoiceRef{}
	for _, row := range rows {
		if row.Kind == own {
			refs = append(refs, invoiceRef{ID: row.ID, Kind: row.Kind, Number: row.Number, IssuedAt: row.IssuedAt})
		}
	}
	return refs, nil
}

var uploadContentTypes = map[string]bool{
	"image/jpeg": true, "image/png": true, "image/webp": true, "application/pdf": true,
}

func uploadsOf(ctx context.Context, q pg.DBTX, settlementID, ownerID uuid.UUID) ([]mediaAsset, error) {
	rows, err := store.New(q).ListSettlementUploads(ctx, store.ListSettlementUploadsParams{
		SettlementID: &settlementID, OwnerUserID: ownerID,
	})
	if err != nil {
		return nil, err
	}
	assets := make([]mediaAsset, 0, len(rows))
	for _, row := range rows {
		asset := mediaAsset{
			ID: row.ID, Purpose: row.Purpose, Visibility: row.Visibility, ListingID: row.ListingID,
			SettlementID: row.SettlementID, Category: row.Category, Slot: row.Slot, Status: row.Status,
			RejectReason: row.RejectReason, RemovedReason: row.RemovedReason, ScanStatus: row.ScanStatus,
			RedactionStatus: row.RedactionStatus, RedactionBoxes: []struct{}{}, OriginalFilename: row.OriginalFilename, ByteSize: row.ByteSize,
			AltText: row.AltText, Caption: row.Caption, SortOrder: max(row.SortOrder, 0),
			Editable:  row.Status != "removed",
			CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, PublishedAt: row.PublishedAt,
		}
		if row.DetectedContentType != nil && uploadContentTypes[*row.DetectedContentType] {
			asset.ContentType = row.DetectedContentType
		}
		if row.Width != nil && *row.Width > 0 && row.Height != nil && *row.Height > 0 {
			asset.Width, asset.Height = row.Width, row.Height
		}
		assets = append(assets, asset)
	}
	return assets, nil
}

// disputeDetails is what a dispute case records when it is opened (cases.details).
type disputeDetails struct {
	ReasonCode string `json:"reason_code"`
	Details    string `json:"details"`
	OpenedBy   string `json:"opened_by"`
}

func activeCase(status string) bool {
	return status == string(casework.StatusOpen) || status == string(casework.StatusInReview) ||
		status == string(casework.StatusAwaitingApproval)
}

// disputeView is the most recent dispute about the sale. Both parties learn that
// it exists, its reason code and its outcome; only the party who raised it reads
// back what they wrote.
func disputeView(st store.Settlement, cases []store.ListCasesForSettlementRow, userID uuid.UUID) *settlementDispute {
	for _, c := range cases {
		if c.Type != string(casework.TypeDispute) {
			continue
		}
		var details disputeDetails
		_ = json.Unmarshal(c.Details, &details)
		view := &settlementDispute{
			CaseNumber: c.CaseNumber, Status: c.Status, ReasonCode: details.ReasonCode,
			OpenedAt: c.CreatedAt, ResolvedAt: c.ResolvedAt,
		}
		if !validDisputeReason(view.ReasonCode) {
			view.ReasonCode = "other"
		}
		opener := uuid.Nil
		if c.OpenedByUserID != nil {
			opener = *c.OpenedByUserID
		}
		switch opener {
		case st.BuyerUserID:
			view.OpenedBy = roleBuyer
		case st.SellerUserID:
			view.OpenedBy = roleSeller
		default:
			view.OpenedBy = "staff"
		}
		if opener == userID && details.Details != "" {
			view.Details = &details.Details
		}
		if !activeCase(c.Status) {
			resolution := disputeOutcomeText(c.Status, c.ResolutionCode, st.Status)
			if c.ResolutionReason != nil && *c.ResolutionReason != "" {
				resolution += " " + *c.ResolutionReason
			}
			view.Resolution = &resolution
		}
		return view
	}
	return nil
}

// canOpenDispute reports whether openSettlementDispute would be accepted now.
func canOpenDispute(st store.Settlement, cases []store.ListCasesForSettlementRow) bool {
	if st.Status == statusCompleted || closedForGood(st.Status) {
		return false
	}
	for _, c := range cases {
		if c.Type == string(casework.TypeDispute) && activeCase(c.Status) {
			return false
		}
	}
	return true
}

func messagesOf(ctx context.Context, q pg.DBTX, settlementID, userID uuid.UUID, role string) ([]settlementMessage, error) {
	rows, err := store.New(q).ListPartyMessages(ctx, store.ListPartyMessagesParams{SettlementID: &settlementID, UserID: &userID})
	if err != nil {
		return nil, err
	}
	messages := make([]settlementMessage, 0, len(rows))
	for _, row := range rows {
		sentBy := "staff"
		if row.ActorUserID != nil && *row.ActorUserID == userID && row.ActorKind == string(casework.ActorUser) {
			sentBy = role
		}
		body := ""
		if row.Body != nil {
			body = *row.Body
		}
		messages = append(messages, settlementMessage{
			CaseNumber: row.CaseNumber, CaseType: row.Type, SentBy: sentBy, Body: body, SentAt: row.CreatedAt,
		})
	}
	return messages, nil
}

// payoutView is the release of the proceeds as the seller sees it: where it
// stands and the last four characters of the account, never the account itself.
func payoutView(ctx context.Context, q pg.DBTX, st store.Settlement) (*settlementPayout, error) {
	queries := store.New(q)
	view := &settlementPayout{Status: st.PayoutStatus, ReleasedAt: st.PayoutReleasedAt, Reference: st.PayoutReference}
	active, err := queries.GetActivePayoutDestination(ctx, st.SellerUserID)
	switch {
	case err == nil:
		view.DestinationReady = true
		view.DestinationLast4 = last4(active.IBANLast4)
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, err
	}
	// Once released, the account shown is the one the proceeds went to.
	if st.PayoutDestinationID != nil {
		used, err := queries.GetPayoutDestination(ctx, *st.PayoutDestinationID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if err == nil {
			view.DestinationLast4 = last4(used.IBANLast4)
		}
	}
	return view, nil
}

// last4 passes on a display suffix only in the form the contract allows.
func last4(suffix string) *string {
	if len(suffix) != 4 {
		return nil
	}
	for _, r := range suffix {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return nil
		}
	}
	return &suffix
}

// internal keeps an error of another package from being mistaken for an answer:
// a lot that cannot be read for a settlement that exists is a fault, not a 404.
func internal(err error) error {
	return errors.New(err.Error())
}

func principal(r *http.Request) (authn.Principal, error) {
	p, ok := authn.PrincipalFrom(r.Context())
	if !ok {
		return authn.Principal{}, errors.New("settlement: the route is missing its session guard")
	}
	return p, nil
}

// getSettlement answers GET /v1/me/settlements/{id}.
func (m *Module) getSettlement(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	st, err := m.loadSettlementForParty(r.Context(), m.deps.Pool, id, p.UserID)
	if err != nil {
		return err
	}
	view, err := m.detail(r.Context(), m.deps.Pool, st, p.UserID)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, view)
}

// getSettlementPayment answers GET /v1/me/settlements/{id}/payment. It reports
// what the server knows. It is what the page a buyer returns to reads, and nothing
// about arriving there changes the answer.
func (m *Module) getSettlementPayment(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	st, err := m.loadSettlementForParty(ctx, m.deps.Pool, id, p.UserID)
	if err != nil {
		return err
	}
	latest, err := latestOrder(ctx, m.deps.Pool, st.ID)
	if err != nil {
		return err
	}
	now, err := pg.ClockNow(ctx, m.deps.Pool)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, m.paymentView(st, latest, roleOf(st, p.UserID), now))
}

// getInvoice answers GET /v1/me/invoices/{id} with the document as it was issued.
func (m *Module) getInvoice(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	snapshot, err := store.New(m.deps.Pool).GetInvoiceForParty(r.Context(), store.GetInvoiceForPartyParams{ID: id, UserID: p.UserID})
	if errors.Is(err, pgx.ErrNoRows) {
		return errInvoiceNotFound
	}
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, json.RawMessage(snapshot))
}

// listMyWins answers GET /v1/me/wins.
func (m *Module) listMyWins(w http.ResponseWriter, r *http.Request) error {
	return m.listSettlements(w, r, roleBuyer)
}

// listSellerSales answers GET /v1/seller/sales.
func (m *Module) listSellerSales(w http.ResponseWriter, r *http.Request) error {
	return m.listSettlements(w, r, roleSeller)
}

func (m *Module) listSettlements(w http.ResponseWriter, r *http.Request, role string) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePage(r, 24, 60)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := store.New(m.deps.Pool)

	var (
		rows  []store.Settlement
		total int64
	)
	if role == roleBuyer {
		if total, err = q.CountSettlementsForBuyer(ctx, p.UserID); err != nil {
			return err
		}
		rows, err = q.ListSettlementsForBuyer(ctx, store.ListSettlementsForBuyerParams{
			BuyerUserID: p.UserID, Limit: page.Limit(), Offset: page.Offset(),
		})
	} else {
		if total, err = q.CountSettlementsForSeller(ctx, p.UserID); err != nil {
			return err
		}
		rows, err = q.ListSettlementsForSeller(ctx, store.ListSettlementsForSellerParams{
			SellerUserID: p.UserID, Limit: page.Limit(), Offset: page.Offset(),
		})
	}
	if err != nil {
		return err
	}

	ids := make([]uuid.UUID, len(rows))
	auctionIDs := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i], auctionIDs[i] = row.ID, row.AuctionID
	}
	cards, err := m.lots.Cards(ctx, m.deps.Pool, auctionIDs, lotview.CardOptions{WatcherID: &p.UserID})
	if err != nil {
		return err
	}
	cardOf := make(map[uuid.UUID]lotview.LotCard, len(cards))
	for _, card := range cards {
		cardOf[card.AuctionID] = card
	}
	allSteps, err := q.ListHandoverStepsForSettlements(ctx, ids)
	if err != nil {
		return err
	}
	stepsOf := make(map[uuid.UUID][]store.HandoverStep, len(rows))
	for _, step := range allSteps {
		stepsOf[step.SettlementID] = append(stepsOf[step.SettlementID], step)
	}
	orders, err := q.ListLatestPaymentOrders(ctx, ids)
	if err != nil {
		return err
	}
	orderOf := make(map[uuid.UUID]*store.PaymentOrder, len(orders))
	for i := range orders {
		orderOf[orders[i].SettlementID] = &orders[i]
	}

	items := make([]settlementSummary, 0, len(rows))
	for _, st := range rows {
		card, ok := cardOf[st.AuctionID]
		if !ok {
			return fmt.Errorf("settlement: settlement %s has no readable lot", st.ID)
		}
		steps := stepsOf[st.ID]
		item := settlementSummary{
			ID: st.ID, Role: role, Lot: card, Status: st.Status,
			WinningBid:    money.FromMinor(st.HammerMinor, st.Currency),
			Total:         money.FromMinor(st.BuyerTotalMinor, st.Currency),
			PaymentStatus: paymentStatusOf(orderOf[st.ID]),
			PaymentDueAt:  st.PaymentDueAt, PaidAt: st.PaidAt,
			NeedsAction: needsAction(st, steps, role),
			CreatedAt:   st.CreatedAt, CompletedAt: st.CompletedAt,
		}
		if role == roleSeller {
			item.Total = money.FromMinor(st.SellerNetMinor, st.Currency)
		}
		if next := currentStep(steps); next != nil {
			item.NextStep = &nextStepView{Code: next.Code, Label: m.stepLabel(next.Code), Responsible: next.Responsible}
		}
		items = append(items, item)
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}
