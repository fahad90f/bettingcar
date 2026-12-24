package settlement

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/casework"
	"github.com/fahad90f/bettingcar/internal/platform/config"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
	"github.com/fahad90f/bettingcar/internal/settlement/payments"
	"github.com/fahad90f/bettingcar/internal/settlement/store"
)

// requireAnyPermission admits staff whose roles grant at least one of the
// permissions and whose session has passed a second factor, with the answers
// authn.RequireStaff gives.
func requireAnyPermission(permissions ...authz.Permission) httpx.Middleware {
	return func(next httpx.HandlerFunc) httpx.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) error {
			p, ok := authn.PrincipalFrom(r.Context())
			if !ok {
				return apperr.Unauthenticated()
			}
			granted := false
			for _, permission := range permissions {
				granted = granted || p.Can(permission)
			}
			switch {
			case !granted:
				return errForbidden
			case !p.MFAVerified():
				return apperr.Forbidden("mfa_required", "Verify your second factor to use the staff console.")
			}
			return next(w, r)
		}
	}
}

// What a staff record may leave out for a session (AdminSettlement.withheld).
const (
	withheldPayoutDestination = "payout_destination"
	withheldPickupAddress     = "pickup_address"
)

type adminUserRef struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
	Email       string    `json:"email"`
}

type adminStaffRef struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
}

type adminAuctionRef struct {
	AuctionID uuid.UUID `json:"auction_id"`
	LotNumber int32     `json:"lot_number"`
	Slug      string    `json:"slug"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
}

type adminSettlementRef struct {
	ID           uuid.UUID `json:"id"`
	Status       string    `json:"status"`
	PayoutStatus string    `json:"payout_status"`
}

type adminSettlementSummary struct {
	ID                uuid.UUID       `json:"id"`
	Auction           adminAuctionRef `json:"auction"`
	Buyer             adminUserRef    `json:"buyer"`
	Seller            adminUserRef    `json:"seller"`
	Status            string          `json:"status"`
	PayoutStatus      string          `json:"payout_status"`
	WinningBid        money.Amount    `json:"winning_bid"`
	BuyerTotal        money.Amount    `json:"buyer_total"`
	SellerNetProceeds money.Amount    `json:"seller_net_proceeds"`
	PaymentDueAt      time.Time       `json:"payment_due_at"`
	PaidAt            *time.Time      `json:"paid_at"`
	CompletedAt       *time.Time      `json:"completed_at"`
	OpenCases         int64           `json:"open_cases"`
	CreatedAt         time.Time       `json:"created_at"`
}

type adminSettlementParty struct {
	User      adminUserRef `json:"user"`
	LegalName *string      `json:"legal_name"`
	Phone     *string      `json:"phone"`
	City      *string      `json:"city"`
}

type adminPayoutDestinationRef struct {
	ID           uuid.UUID `json:"id"`
	BankName     string    `json:"bank_name"`
	AccountTitle string    `json:"account_title"`
	IBANLast4    string    `json:"iban_last4"`
	Status       string    `json:"status"`
}

type adminSettlementPayout struct {
	Status      string                     `json:"status"`
	Amount      money.Amount               `json:"amount"`
	Destination *adminPayoutDestinationRef `json:"destination"`
	Reference   *string                    `json:"reference"`
	ReleasedAt  *time.Time                 `json:"released_at"`
	ReleasedBy  *adminStaffRef             `json:"released_by"`
}

type adminPaymentOrder struct {
	ID                  uuid.UUID    `json:"id"`
	SettlementID        uuid.UUID    `json:"settlement_id"`
	Kind                string       `json:"kind"`
	Provider            string       `json:"provider"`
	Sandbox             bool         `json:"sandbox"`
	ProviderRef         *string      `json:"provider_ref"`
	Amount              money.Amount `json:"amount"`
	Status              string       `json:"status"`
	Refunded            money.Amount `json:"refunded"`
	FailureReason       *string      `json:"failure_reason"`
	LastProviderStatus  *string      `json:"last_provider_status"`
	LastProviderEventAt *time.Time   `json:"last_provider_event_at"`
	LastReconciledAt    *time.Time   `json:"last_reconciled_at"`
	CreatedAt           time.Time    `json:"created_at"`
	UpdatedAt           time.Time    `json:"updated_at"`
}

type adminPaymentEvent struct {
	Provider          string        `json:"provider"`
	ProviderEventID   string        `json:"provider_event_id"`
	EventType         string        `json:"event_type"`
	ProviderRef       *string       `json:"provider_ref"`
	OrderID           *uuid.UUID    `json:"order_id"`
	ProviderCreatedAt *time.Time    `json:"provider_created_at"`
	Amount            *money.Amount `json:"amount"`
	Outcome           string        `json:"outcome"`
	Note              *string       `json:"note"`
	ReceivedAt        time.Time     `json:"received_at"`
}

type adminHandoverStep struct {
	Code              string        `json:"code"`
	Label             string        `json:"label"`
	Responsible       string        `json:"responsible"`
	SortOrder         int32         `json:"sort_order"`
	Status            string        `json:"status"`
	DueAt             *time.Time    `json:"due_at"`
	BuyerConfirmedAt  *time.Time    `json:"buyer_confirmed_at"`
	SellerConfirmedAt *time.Time    `json:"seller_confirmed_at"`
	CompletedAt       *time.Time    `json:"completed_at"`
	CompletedBy       *adminUserRef `json:"completed_by"`
	Note              *string       `json:"note"`
	EvidenceAssetID   *uuid.UUID    `json:"evidence_asset_id"`
}

type adminSettlementPickup struct {
	ListedAddress    *string    `json:"listed_address"`
	PickupAt         *time.Time `json:"pickup_at"`
	Location         *string    `json:"location"`
	ContactNote      *string    `json:"contact_note"`
	ProposedBy       *string    `json:"proposed_by"`
	ProposedAt       *time.Time `json:"proposed_at"`
	BuyerAcceptedAt  *time.Time `json:"buyer_accepted_at"`
	SellerAcceptedAt *time.Time `json:"seller_accepted_at"`
	Agreed           bool       `json:"agreed"`
}

type adminDocumentRef struct {
	AssetID    uuid.UUID `json:"asset_id"`
	Purpose    string    `json:"purpose"`
	Status     string    `json:"status"`
	ScanStatus string    `json:"scan_status"`
	CreatedAt  time.Time `json:"created_at"`
}

type adminCaseSummary struct {
	ID             uuid.UUID           `json:"id"`
	CaseNumber     int                 `json:"case_number"`
	Type           string              `json:"type"`
	Status         string              `json:"status"`
	Priority       string              `json:"priority"`
	Title          string              `json:"title"`
	Summary        *string             `json:"summary"`
	SubjectUser    *adminUserRef       `json:"subject_user"`
	Auction        *adminAuctionRef    `json:"auction"`
	ListingID      *uuid.UUID          `json:"listing_id"`
	Settlement     *adminSettlementRef `json:"settlement"`
	AssignedTo     *adminStaffRef      `json:"assigned_to"`
	OpenedByKind   string              `json:"opened_by_kind"`
	CreatedAt      time.Time           `json:"created_at"`
	UpdatedAt      time.Time           `json:"updated_at"`
	ResolvedAt     *time.Time          `json:"resolved_at"`
	ResolutionCode *string             `json:"resolution_code"`
}

// adminSettlement is the contract's AdminSettlement: both sides at once.
type adminSettlement struct {
	ID               uuid.UUID               `json:"id"`
	Auction          adminAuctionRef         `json:"auction"`
	ListingID        uuid.UUID               `json:"listing_id"`
	WinningBidID     uuid.UUID               `json:"winning_bid_id"`
	Buyer            adminSettlementParty    `json:"buyer"`
	Seller           adminSettlementParty    `json:"seller"`
	Status           string                  `json:"status"`
	StatusBeforeHold *string                 `json:"status_before_hold"`
	Currency         string                  `json:"currency"`
	BuyerStatement   buyerCostBreakdown      `json:"buyer_statement"`
	SellerStatement  sellerProceedsBreakdown `json:"seller_statement"`
	PaymentDueAt     time.Time               `json:"payment_due_at"`
	PaidAt           *time.Time              `json:"paid_at"`
	BuyerConfirmedAt *time.Time              `json:"buyer_confirmed_at"`
	SellerConfirmed  *time.Time              `json:"seller_confirmed_at"`
	CompletedAt      *time.Time              `json:"completed_at"`
	CancelReason     *string                 `json:"cancel_reason"`
	Invoices         []invoiceRef            `json:"invoices"`
	Payout           adminSettlementPayout   `json:"payout"`
	PaymentOrders    []adminPaymentOrder     `json:"payment_orders"`
	ProviderEvents   []adminPaymentEvent     `json:"provider_events"`
	Checklist        []adminHandoverStep     `json:"checklist"`
	Pickup           adminSettlementPickup   `json:"pickup"`
	Evidence         []adminDocumentRef      `json:"evidence"`
	Cases            []adminCaseSummary      `json:"cases"`
	Withheld         []string                `json:"withheld"`
	CreatedAt        time.Time               `json:"created_at"`
	UpdatedAt        time.Time               `json:"updated_at"`
}

func auctionRef(row store.ListAuctionRefsRow) adminAuctionRef {
	return adminAuctionRef{
		AuctionID: row.AuctionID, LotNumber: row.LotNumber, Slug: row.Slug, Status: row.Status,
		Title: vehicleTitle(row.ModelYear, row.Make, row.Model, row.Trim),
	}
}

func vehicleTitle(year *int32, makeName, model, trim *string) string {
	y := 0
	if year != nil {
		y = int(*year)
	}
	return lotview.Title(y, deref(makeName), deref(model), deref(trim))
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (m *Module) auctionRefOf(ctx context.Context, q pg.DBTX, auctionID uuid.UUID) (adminAuctionRef, error) {
	rows, err := store.New(q).ListAuctionRefs(ctx, []uuid.UUID{auctionID})
	if err != nil {
		return adminAuctionRef{}, err
	}
	if len(rows) == 0 {
		return adminAuctionRef{}, fmt.Errorf("settlement: auction %s has no listing", auctionID)
	}
	return auctionRef(rows[0]), nil
}

func adminOrder(o store.PaymentOrder) adminPaymentOrder {
	return adminPaymentOrder{
		ID: o.ID, SettlementID: o.SettlementID, Kind: o.Kind, Provider: o.Provider,
		Sandbox: o.Provider == config.PaymentsSandbox, ProviderRef: o.ProviderRef,
		Amount: money.FromMinor(o.AmountMinor, o.Currency), Status: o.Status,
		Refunded: money.FromMinor(o.RefundedMinor, o.Currency), FailureReason: o.FailureReason,
		LastProviderStatus: o.LastProviderStatus, LastProviderEventAt: o.LastProviderEventAt,
		LastReconciledAt: o.LastReconciledAt, CreatedAt: o.CreatedAt, UpdatedAt: o.UpdatedAt,
	}
}

// staffOrigin is a change made on the word of the provider because a member of
// staff asked for the provider to be heard.
func staffOrigin(ctx context.Context, p authn.Principal, reason string) origin {
	return origin{
		actorKind: audit.ActorStaff, actorID: &p.UserID, actorRoles: p.Roles, reason: reason,
		requestID: httpx.RequestIDFrom(ctx),
	}
}

func staffEntry(ctx context.Context, p authn.Principal, action, targetType, targetID, reason string, metadata map[string]any) audit.Entry {
	return audit.Entry{
		ActorUserID: &p.UserID, ActorKind: audit.ActorStaff, ActorRoles: p.Roles,
		Action: action, TargetType: targetType, TargetID: targetID, Reason: reason, Metadata: metadata,
		RequestID: httpx.RequestIDFrom(ctx), IP: httpx.ClientIPFrom(ctx),
	}
}

// adminReason validates the contract's AdminReason: 10 to 1000 characters once
// surrounding space is removed.
func adminReason(reason *string) (string, error) {
	if reason == nil {
		return "", invalidField("reason", "required", "Give the reason for this action.")
	}
	trimmed := strings.TrimSpace(*reason)
	if n := utf8.RuneCountInString(trimmed); n < 10 || n > 1000 {
		return "", invalidField("reason", "invalid", "The reason must be between 10 and 1000 characters.")
	}
	if !storable(trimmed) {
		return "", unstorable("reason")
	}
	return trimmed, nil
}

var (
	settlementStatuses = map[string]bool{
		statusAwaitingPayment: true, statusPaymentPending: true, statusPaid: true, statusInHandover: true,
		statusCompleted: true, statusDefaultReview: true, statusDisputed: true, statusCancelled: true, statusRefunded: true,
	}
	payoutStatuses = map[string]bool{payoutNotDue: true, payoutDue: true, payoutHeld: true, payoutReleased: true}
)

// listAdminSettlements answers GET /v1/admin/settlements.
func (m *Module) listAdminSettlements(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r, 24, 60)
	if err != nil {
		return err
	}
	var params store.ListAdminSettlementsParams
	if status := httpx.QueryString(r, "status"); status != "" {
		if !settlementStatuses[status] {
			return invalidField("status", "invalid", "Is not a settlement status.")
		}
		params.Status = &status
	}
	if payout := httpx.QueryString(r, "payout_status"); payout != "" {
		if !payoutStatuses[payout] {
			return invalidField("payout_status", "invalid", "Is not a payout status.")
		}
		params.PayoutStatus = &payout
	}
	if q := httpx.QueryString(r, "q"); q != "" {
		if utf8.RuneCountInString(q) > 80 {
			return invalidField("q", "invalid", "Search for at most 80 characters.")
		}
		if !storable(q) {
			return unstorable("q")
		}
		pattern := "%" + escapeLike(q) + "%"
		params.Pattern = &pattern
		// "24", "024" and "Lot 24" all name the lot.
		digits := strings.TrimLeft(strings.TrimSpace(strings.TrimPrefix(strings.ToLower(q), "lot")), "#0 ")
		if n, err := strconv.ParseInt(digits, 10, 32); err == nil && n > 0 {
			lot := int32(n)
			params.LotNumber = &lot
		}
	}
	params.PageLimit, params.PageOffset = page.Limit(), page.Offset()

	ctx := r.Context()
	q := store.New(m.deps.Pool)
	total, err := q.CountAdminSettlements(ctx, store.CountAdminSettlementsParams{
		Status: params.Status, PayoutStatus: params.PayoutStatus, Pattern: params.Pattern, LotNumber: params.LotNumber,
	})
	if err != nil {
		return err
	}
	rows, err := q.ListAdminSettlements(ctx, params)
	if err != nil {
		return err
	}
	items := make([]adminSettlementSummary, 0, len(rows))
	for _, row := range rows {
		st := row.Settlement
		items = append(items, adminSettlementSummary{
			ID: st.ID,
			Auction: adminAuctionRef{
				AuctionID: st.AuctionID, LotNumber: row.LotNumber, Slug: row.Slug, Status: row.AuctionStatus,
				Title: vehicleTitle(row.ModelYear, row.Make, row.Model, row.Trim),
			},
			Buyer:             adminUserRef{ID: st.BuyerUserID, DisplayName: row.BuyerDisplayName, Email: row.BuyerEmail},
			Seller:            adminUserRef{ID: st.SellerUserID, DisplayName: row.SellerDisplayName, Email: row.SellerEmail},
			Status:            st.Status,
			PayoutStatus:      st.PayoutStatus,
			WinningBid:        money.FromMinor(st.HammerMinor, st.Currency),
			BuyerTotal:        money.FromMinor(st.BuyerTotalMinor, st.Currency),
			SellerNetProceeds: money.FromMinor(st.SellerNetMinor, st.Currency),
			PaymentDueAt:      st.PaymentDueAt, PaidAt: st.PaidAt, CompletedAt: st.CompletedAt,
			OpenCases: row.OpenCases, CreatedAt: st.CreatedAt,
		})
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}

// escapeLike makes a search term literal inside a LIKE pattern.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// getAdminSettlement answers GET /v1/admin/settlements/{id}. The read is audited.
func (m *Module) getAdminSettlement(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	view, err := m.adminDetail(ctx, id, p)
	if err != nil {
		return err
	}
	if err := audit.Record(ctx, m.deps.Pool, staffEntry(ctx, p, audit.ActionRecordViewed, audit.TargetSettlement, id.String(), "",
		map[string]any{"withheld": view.Withheld})); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, view)
}

// adminDetail builds the staff view of a settlement for the session p. A session
// that may only view records does not receive the payout destination or the
// pickup addresses: they are null and named in withheld.
func (m *Module) adminDetail(ctx context.Context, id uuid.UUID, p authn.Principal) (adminSettlement, error) {
	pool := m.deps.Pool
	q := store.New(pool)
	st, err := q.GetSettlementByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return adminSettlement{}, errNotFound
	}
	if err != nil {
		return adminSettlement{}, err
	}
	private := p.Can(authz.ManageSettlements) || p.Can(authz.HandleDisputes)

	view := adminSettlement{
		ID: st.ID, ListingID: st.ListingID, WinningBidID: st.WinningBidID, Status: st.Status,
		StatusBeforeHold: st.StatusBeforeHold, Currency: st.Currency, PaymentDueAt: st.PaymentDueAt,
		PaidAt: st.PaidAt, BuyerConfirmedAt: st.BuyerConfirmedAt, SellerConfirmed: st.SellerConfirmedAt,
		CompletedAt: st.CompletedAt, CancelReason: st.CancelReason, Withheld: []string{},
		CreatedAt: st.CreatedAt, UpdatedAt: st.UpdatedAt,
	}
	if !private {
		view.Withheld = []string{withheldPayoutDestination, withheldPickupAddress}
	}
	if view.Auction, err = m.auctionRefOf(ctx, pool, st.AuctionID); err != nil {
		return adminSettlement{}, err
	}
	if view.BuyerStatement, view.SellerStatement, err = m.statements(ctx, pool, st); err != nil {
		return adminSettlement{}, err
	}
	for role, target := range map[string]*adminSettlementParty{roleBuyer: &view.Buyer, roleSeller: &view.Seller} {
		userID := st.BuyerUserID
		if role == roleSeller {
			userID = st.SellerUserID
		}
		person, err := m.loadPerson(ctx, pool, userID, role)
		if err != nil {
			return adminSettlement{}, err
		}
		*target = adminSettlementParty{
			User:      adminUserRef{ID: person.ID, DisplayName: person.DisplayName, Email: person.Email},
			LegalName: nullIfBlank(person.LegalName), Phone: person.Phone, City: person.City,
		}
	}

	invoices, err := q.ListInvoiceRefs(ctx, st.ID)
	if err != nil {
		return adminSettlement{}, err
	}
	view.Invoices = make([]invoiceRef, 0, len(invoices))
	for _, row := range invoices {
		view.Invoices = append(view.Invoices, invoiceRef{ID: row.ID, Kind: row.Kind, Number: row.Number, IssuedAt: row.IssuedAt})
	}

	if view.Payout, err = m.adminPayout(ctx, st, private); err != nil {
		return adminSettlement{}, err
	}

	orders, err := q.ListPaymentOrders(ctx, st.ID)
	if err != nil {
		return adminSettlement{}, err
	}
	view.PaymentOrders = make([]adminPaymentOrder, 0, len(orders))
	for _, order := range orders {
		view.PaymentOrders = append(view.PaymentOrders, adminOrder(order))
	}
	events, err := q.ListPaymentEventsForSettlement(ctx, st.ID)
	if err != nil {
		return adminSettlement{}, err
	}
	view.ProviderEvents = make([]adminPaymentEvent, 0, len(events))
	for _, e := range events {
		event := adminPaymentEvent{
			Provider: e.Provider, ProviderEventID: e.ProviderEventID, EventType: e.EventType, ProviderRef: e.ProviderRef,
			OrderID: e.OrderID, ProviderCreatedAt: e.ProviderCreatedAt, Outcome: e.Outcome, Note: e.Note, ReceivedAt: e.ReceivedAt,
		}
		if e.AmountMinor != nil && e.Currency != nil && money.Known(*e.Currency) && *e.AmountMinor >= 0 {
			amount := money.FromMinor(*e.AmountMinor, *e.Currency)
			event.Amount = &amount
		}
		view.ProviderEvents = append(view.ProviderEvents, event)
	}

	steps, err := q.ListHandoverSteps(ctx, st.ID)
	if err != nil {
		return adminSettlement{}, err
	}
	people := map[uuid.UUID]adminUserRef{}
	var wanted []uuid.UUID
	for _, step := range steps {
		if step.CompletedBy != nil {
			wanted = append(wanted, *step.CompletedBy)
		}
	}

	cases, _, err := m.deps.Cases.List(ctx, pool, casework.Filter{
		SettlementID: &st.ID, Sort: casework.SortNewest, PageSize: casework.MaxPageSize,
	})
	if err != nil {
		return adminSettlement{}, err
	}
	for _, c := range cases {
		for _, id := range []*uuid.UUID{c.SubjectUserID, c.AssignedTo} {
			if id != nil {
				wanted = append(wanted, *id)
			}
		}
	}
	if len(wanted) > 0 {
		refs, err := q.ListUserRefs(ctx, wanted)
		if err != nil {
			return adminSettlement{}, err
		}
		for _, ref := range refs {
			people[ref.ID] = adminUserRef{ID: ref.ID, DisplayName: ref.DisplayName, Email: ref.Email}
		}
	}

	view.Checklist = make([]adminHandoverStep, 0, len(steps))
	for _, step := range steps {
		item := adminHandoverStep{
			Code: step.Code, Label: m.stepLabel(step.Code), Responsible: step.Responsible, SortOrder: step.SortOrder,
			Status: step.Status, DueAt: step.DueAt, BuyerConfirmedAt: step.BuyerConfirmedAt,
			SellerConfirmedAt: step.SellerConfirmedAt, CompletedAt: step.CompletedAt, Note: step.Note,
			EvidenceAssetID: step.EvidenceAssetID,
		}
		if step.CompletedBy != nil {
			if ref, ok := people[*step.CompletedBy]; ok {
				item.CompletedBy = &ref
			}
		}
		view.Checklist = append(view.Checklist, item)
	}

	if view.Pickup, err = adminPickup(ctx, pool, st, private); err != nil {
		return adminSettlement{}, err
	}

	evidence, err := q.ListSettlementEvidence(ctx, &st.ID)
	if err != nil {
		return adminSettlement{}, err
	}
	view.Evidence = make([]adminDocumentRef, 0, len(evidence))
	for _, e := range evidence {
		view.Evidence = append(view.Evidence, adminDocumentRef{
			AssetID: e.ID, Purpose: e.Purpose, Status: e.Status, ScanStatus: e.ScanStatus, CreatedAt: e.CreatedAt,
		})
	}

	view.Cases = make([]adminCaseSummary, 0, len(cases))
	for _, c := range cases {
		item := adminCaseSummary{
			ID: c.ID, CaseNumber: c.Number, Type: string(c.Type), Status: string(c.Status), Priority: string(c.Priority),
			Title: c.Title, Summary: nullIfBlank(c.Summary), ListingID: c.ListingID, OpenedByKind: string(c.OpenedByKind),
			CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt, ResolvedAt: c.ResolvedAt,
			Auction:    &view.Auction,
			Settlement: &adminSettlementRef{ID: st.ID, Status: st.Status, PayoutStatus: st.PayoutStatus},
		}
		if c.SubjectUserID != nil {
			if ref, ok := people[*c.SubjectUserID]; ok {
				item.SubjectUser = &ref
			}
		}
		if c.AssignedTo != nil {
			if ref, ok := people[*c.AssignedTo]; ok {
				item.AssignedTo = &adminStaffRef{ID: ref.ID, DisplayName: ref.DisplayName}
			}
		}
		if resolutionCodes[c.ResolutionCode] {
			code := c.ResolutionCode
			item.ResolutionCode = &code
		}
		view.Cases = append(view.Cases, item)
	}
	return view, nil
}

// resolutionCodes are the contract's AdminCaseResolutionCode values.
var resolutionCodes = map[string]bool{
	outcomeUpholdBuyerRefund: true, outcomeUpholdSellerContinue: true, outcomeMutualCancel: true,
	outcomeExtendDeadline: true, outcomeCancelBuyerDefault: true, outcomeRetry: true, outcomeCancel: true,
	outcomeManualReconcile: true, "no_action": true, "warn": true, "suspend_accounts": true,
	"listing_corrected": true, "auction_cancellation_requested": true, "answered": true,
}

func (m *Module) adminPayout(ctx context.Context, st store.Settlement, private bool) (adminSettlementPayout, error) {
	q := store.New(m.deps.Pool)
	view := adminSettlementPayout{
		Status: st.PayoutStatus, Amount: money.FromMinor(st.SellerNetMinor, st.Currency),
		Reference: st.PayoutReference, ReleasedAt: st.PayoutReleasedAt,
	}
	if st.PayoutReleasedBy != nil {
		staff, err := q.GetStaffRef(ctx, *st.PayoutReleasedBy)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return adminSettlementPayout{}, err
		}
		if err == nil {
			view.ReleasedBy = &adminStaffRef{ID: staff.ID, DisplayName: staff.DisplayName}
		}
	}
	if !private {
		return view, nil
	}
	// The account the proceeds went to or, before release, the seller's active one.
	if st.PayoutDestinationID != nil {
		used, err := q.GetPayoutDestination(ctx, *st.PayoutDestinationID)
		if err == nil {
			view.Destination = &adminPayoutDestinationRef{
				ID: used.ID, BankName: used.BankName, AccountTitle: used.AccountTitle, IBANLast4: used.IBANLast4, Status: used.Status,
			}
			return view, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return adminSettlementPayout{}, err
		}
	}
	active, err := q.GetActivePayoutDestination(ctx, st.SellerUserID)
	switch {
	case err == nil:
		view.Destination = &adminPayoutDestinationRef{
			ID: active.ID, BankName: active.BankName, AccountTitle: active.AccountTitle, IBANLast4: active.IBANLast4, Status: active.Status,
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return adminSettlementPayout{}, err
	}
	return view, nil
}

func adminPickup(ctx context.Context, db pg.DBTX, st store.Settlement, private bool) (adminSettlementPickup, error) {
	q := store.New(db)
	var view adminSettlementPickup
	if private {
		listed, err := q.GetListingPickupAddress(ctx, st.ListingID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return adminSettlementPickup{}, err
		}
		view.ListedAddress = nullIfBlankPtr(listed)
	}
	arrangement, err := q.GetHandoverArrangement(ctx, st.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return view, nil
	}
	if err != nil {
		return adminSettlementPickup{}, err
	}
	view.PickupAt, view.ContactNote, view.ProposedAt = arrangement.PickupAt, arrangement.ContactNote, arrangement.ProposedAt
	view.BuyerAcceptedAt, view.SellerAcceptedAt = arrangement.BuyerAcceptedAt, arrangement.SellerAcceptedAt
	view.Agreed = arrangement.BuyerAcceptedAt != nil && arrangement.SellerAcceptedAt != nil
	if private {
		view.Location = arrangement.PickupLocation
	}
	if arrangement.ProposedBy != nil {
		proposer := roleOf(st, *arrangement.ProposedBy)
		view.ProposedBy = &proposer
	}
	return view, nil
}

// refuseOwnSale keeps a member of staff from deciding about the money of a sale they
// are a party to.
func refuseOwnSale(ctx context.Context, tx pgx.Tx, settlementID, userID uuid.UUID) error {
	own, err := store.New(tx).HasStakeInSale(ctx, store.HasStakeInSaleParams{SettlementID: settlementID, UserID: userID})
	if err != nil {
		return err
	}
	if own {
		return errOwnSale
	}
	return nil
}

type payoutInput struct {
	Action    *string `json:"action"`
	Reference *string `json:"reference"`
	Reason    *string `json:"reason"`
}

// decideAdminSettlementPayout answers POST /v1/admin/settlements/{id}/payout. It
// moves no money: "release" records a bank transfer finance staff have already
// made to the seller's active payout destination, and "hold" keeps the proceeds
// back. The database checks the destination and the payment again.
func (m *Module) decideAdminSettlementPayout(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in payoutInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	if in.Action == nil || (*in.Action != "release" && *in.Action != "hold") {
		return invalidField("action", "invalid", "The action is release or hold.")
	}
	reason, err := adminReason(in.Reason)
	if err != nil {
		return err
	}
	release := *in.Action == "release"
	reference := ""
	switch {
	case release && in.Reference == nil:
		return invalidField("reference", "required", "Give the bank's reference for the transfer.")
	case release:
		reference = strings.TrimSpace(*in.Reference)
		if n := utf8.RuneCountInString(reference); n < 3 || n > 80 {
			return invalidField("reference", "invalid", "The reference must be between 3 and 80 characters.")
		}
		if !storable(reference) {
			return unstorable("reference")
		}
	case in.Reference != nil:
		return invalidField("reference", "invalid", "A hold takes no reference.")
	}

	ctx := r.Context()
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		if release {
			// The buyer's money cannot go back to the buyer and out to the seller: a
			// refund the provider is carrying out right now is waited for, and what
			// is read below already knows of it.
			if err := q.AwaitRefundsInFlight(ctx, id); err != nil {
				return err
			}
		}
		st, err := q.LockSettlement(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if err := refuseOwnSale(ctx, tx, st.ID, p.UserID); err != nil {
			return err
		}
		if st.PayoutStatus == payoutReleased {
			return errPayoutAlreadyReleased
		}
		if !release {
			if closedForGood(st.Status) {
				return errPayoutNotDue // a sale that was undone has no proceeds to hold
			}
			if err := q.HoldSettlementPayout(ctx, st.ID); err != nil {
				return err
			}
			return audit.Record(ctx, tx, staffEntry(ctx, p, audit.ActionPayoutHeld, audit.TargetSettlement, st.ID.String(), reason,
				map[string]any{"payout_status_before": st.PayoutStatus}))
		}

		if onHold(st.Status) {
			return errSettlementOnHold
		}
		if st.PaidAt == nil {
			return errPaymentNotConfirmed
		}
		destination, err := q.GetActivePayoutDestination(ctx, st.SellerUserID)
		if errors.Is(err, pgx.ErrNoRows) {
			return errPayoutDestinationMissing
		}
		if err != nil {
			return err
		}
		// Proceeds are due once both parties have confirmed the handover. A hold by
		// staff does not shorten that: releasing a held payout needs it too.
		if st.Status != statusCompleted || st.SellerNetMinor <= 0 || st.PayoutStatus == payoutNotDue {
			return errPayoutNotDue
		}
		now, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}
		if err := q.ReleaseSettlementPayout(ctx, store.ReleaseSettlementPayoutParams{
			ID: st.ID, DestinationID: &destination.ID, Reference: &reference, ReleasedAt: &now, ReleasedBy: &p.UserID,
		}); err != nil {
			// The schema makes the same two checks; its refusal is the same answer.
			if pg.IsCheckViolation(err) {
				return errPayoutDestinationMissing.Wrap(err)
			}
			return err
		}
		if err := q.CompleteStaffStep(ctx, store.CompleteStaffStepParams{
			SettlementID: st.ID, Code: stepPayoutReleased, CompletedAt: &now, CompletedBy: &p.UserID,
		}); err != nil {
			return err
		}
		if err := q.SyncHandoverStepStatuses(ctx, st.ID); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, staffEntry(ctx, p, audit.ActionPayoutReleased, audit.TargetSettlement, st.ID.String(), reason,
			map[string]any{
				"amount_minor": st.SellerNetMinor, "currency": st.Currency, "payout_destination_id": destination.ID,
				"destination_last4": destination.IBANLast4, "payout_reference": reference,
			})); err != nil {
			return err
		}
		return notify.Enqueue(ctx, tx, notify.Notice{
			UserID: st.SellerUserID, Type: notify.PayoutReleased, DedupeKey: st.ID.String(),
			Link: sellerPagePath + st.ID.String(),
			Data: map[string]any{
				"settlement_id": st.ID, "amount_minor": st.SellerNetMinor, "currency": st.Currency,
				"iban_last4": destination.IBANLast4, "payout_reference": reference,
			},
		})
	})
	if err != nil {
		return err
	}
	view, err := m.adminDetail(ctx, id, p)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, view)
}

type refundInput struct {
	Amount *string `json:"amount"`
	Reason *string `json:"reason"`
}

// refundTimeout is how long the provider has to answer a refund, and
// refundRecordTimeout how long recording what it answered, or that it did not, may
// take after that.
const (
	refundTimeout       = 30 * time.Second
	refundRecordTimeout = 10 * time.Second
)

// refundFollowUp is how long after a refund was asked for the order is read back
// from the provider, whatever became of the request.
const refundFollowUp = 2 * time.Minute

// refundAdminSettlement answers POST /v1/admin/settlements/{id}/refund. This is
// the only place a refund is issued, and it is issued by the payment provider:
// the order's refunded amount grows by what the provider confirms and by nothing
// else.
//
// It works in three steps, because the provider is never called while a
// transaction is open. First, under the settlement's lock, everything that could
// refuse the refund is checked and the request is written to the audit log with
// who asked and why: no money is sent back that the log does not know of. Then the
// provider is asked. Then its answer is recorded. Once the first step is committed
// the rest no longer depends on the browser that asked: a connection that breaks
// half way must not leave us ignorant of money that has gone. Should the process
// itself die, the order is read back from the provider shortly afterwards.
func (m *Module) refundAdminSettlement(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in refundInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	if in.Amount == nil {
		return invalidField("amount", "required", "Say how much to refund.")
	}
	reason, err := adminReason(in.Reason)
	if err != nil {
		return err
	}

	ctx := r.Context()
	q := store.New(m.deps.Pool)
	st, err := q.GetSettlementByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	amount, err := money.Parse(strings.TrimSpace(*in.Amount), st.Currency)
	if err != nil || amount <= 0 {
		return invalidField("amount", "invalid", "The amount must be a decimal number greater than zero, in "+st.Currency+".")
	}
	asked, err := q.GetRefundablePaymentOrder(ctx, st.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNoRefundablePayment
	}
	if err != nil {
		return err
	}
	// The request is named by the order, what had been refunded when it was made and
	// the amount: sent twice, it is one refund; a second refund of the same amount
	// afterwards is another.
	key := fmt.Sprintf("%s:%d:%d", asked.ID, asked.RefundedMinor, amount)

	done, err := m.blockReleaseDuringRefund(ctx, st.ID)
	if err != nil {
		return err
	}
	defer done()

	order, err := m.requestRefund(ctx, p, st.ID, asked.ID, amount, reason)
	if err != nil {
		return err
	}

	sending, answered := context.WithTimeout(context.WithoutCancel(ctx), refundTimeout)
	defer answered()
	record, err := m.provider.Refund(sending, payments.RefundRequest{
		ProviderRef: *order.ProviderRef, AmountMinor: amount, Currency: order.Currency, IdempotencyKey: key,
	})
	recording, recorded := context.WithTimeout(context.WithoutCancel(ctx), refundRecordTimeout)
	defer recorded()
	if err != nil {
		return m.refundNotCarriedOut(recording, p, order, amount, reason, err)
	}
	if err := m.recordRefundAnswer(recording, p, order, record, reason); err != nil {
		return err
	}
	view, err := m.adminDetail(ctx, id, p)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, view)
}

// blockReleaseDuringRefund keeps the settlement's proceeds from being released
// until the returned function is called. The lock is held by a connection of its
// own, because it outlives the transactions of the refund and must not be handed
// to another request with a pooled connection; it ends with the connection even
// when the process does.
func (m *Module) blockReleaseDuringRefund(ctx context.Context, settlementID uuid.UUID) (func(), error) {
	conn, err := pgx.ConnectConfig(ctx, m.deps.Pool.Config().ConnConfig)
	if err != nil {
		return nil, fmt.Errorf("settlement: a connection for the refund of settlement %s: %w", settlementID, err)
	}
	done := func() {
		closing, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = conn.Close(closing)
	}
	if err := store.New(conn).HoldReleaseDuringRefund(ctx, settlementID); err != nil {
		done()
		return nil, fmt.Errorf("settlement: the refund lock of settlement %s: %w", settlementID, err)
	}
	return done, nil
}

// requestRefund decides under the settlement's lock whether the refund may be
// asked for and records that it was. It returns the order as it stood then.
func (m *Module) requestRefund(ctx context.Context, p authn.Principal, settlementID, orderID uuid.UUID, amount int64, reason string) (store.PaymentOrder, error) {
	var order store.PaymentOrder
	err := pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		st, err := q.LockSettlement(ctx, settlementID)
		if err != nil {
			return err
		}
		if order, err = q.LockPaymentOrder(ctx, orderID); err != nil {
			return err
		}
		if err := refuseOwnSale(ctx, tx, st.ID, p.UserID); err != nil {
			return err
		}
		switch {
		case order.Status != orderSucceeded && order.Status != orderPartiallyRefunded:
			return errNoRefundablePayment
		case st.PayoutStatus == payoutReleased:
			return errPayoutAlreadyReleased
		case !m.paymentsUsable() || order.Provider != m.provider.Key() || order.ProviderRef == nil:
			return errPaymentsUnavailable
		case onHold(st.Status):
			// Money does not move while a case about the sale is undecided.
			return errSettlementOnHold
		case amount > order.AmountMinor-order.RefundedMinor:
			return errRefundExceedsPayment
		}
		now, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := jobs.Enqueue(ctx, tx, kindReconcileOrder, reconcileOrderPayload{OrderID: order.ID}, jobs.RunAt(now.Add(refundFollowUp))); err != nil {
			return err
		}
		return audit.Record(ctx, tx, staffEntry(ctx, p, "payment.refund_requested", audit.TargetPaymentOrder, order.ID.String(), reason,
			map[string]any{
				"settlement_id": st.ID, "amount_minor": amount, "currency": order.Currency,
				"provider": order.Provider, "refunded_before_minor": order.RefundedMinor,
			}))
	})
	return order, err
}

// refundNotCarriedOut records that the provider refused a refund, or did not
// answer, beside the request for it, and says which to the caller.
func (m *Module) refundNotCarriedOut(ctx context.Context, p authn.Principal, order store.PaymentOrder, amount int64, reason string, cause error) error {
	action, answer := "payment.refund_unanswered", fmt.Errorf("settlement: refunding order %s: %w", order.ID, cause)
	switch {
	case errors.Is(cause, payments.ErrUnavailable):
		action, answer = "payment.refund_refused", errPaymentsUnavailable
	case errors.Is(cause, payments.ErrPaymentNotFound):
		action, answer = "payment.refund_refused", errNoRefundablePayment.Wrap(cause)
	case errors.Is(cause, payments.ErrRefundRefused):
		action, answer = "payment.refund_refused", errRefundExceedsPayment.Wrap(cause)
	}
	if err := audit.Record(ctx, m.deps.Pool, staffEntry(ctx, p, action, audit.TargetPaymentOrder, order.ID.String(), reason,
		map[string]any{"settlement_id": order.SettlementID, "amount_minor": amount, "currency": order.Currency, "provider": order.Provider})); err != nil {
		return errors.Join(answer, err)
	}
	return answer
}

// recordRefundAnswer applies what the provider's answer confirms. A refund it is
// still processing arrives later, by its event or by reconciliation.
func (m *Module) recordRefundAnswer(ctx context.Context, p authn.Principal, order store.PaymentOrder, record payments.Payment, reason string) error {
	return pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		st, err := q.LockSettlement(ctx, order.SettlementID)
		if err != nil {
			return err
		}
		locked, err := q.LockPaymentOrder(ctx, order.ID)
		if err != nil {
			return err
		}
		if record.MerchantOrder != locked.ID || record.RefundedMinor <= locked.RefundedMinor {
			return nil
		}
		now, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}
		from := staffOrigin(ctx, p, reason)
		from.source, from.providerStatus, from.reconciledAt = sourceRefund, record.ProviderStatus, &now
		return m.markOrderRefunded(ctx, tx, st, locked, record.RefundedMinor, from)
	})
}

type reasonInput struct {
	Reason *string `json:"reason"`
}

// reconciliationResult is the contract's AdminReconciliationResult.
type reconciliationResult struct {
	Orders     []reconciledOrder `json:"orders"`
	Settlement adminSettlement   `json:"settlement"`
}

// reconcileAdminSettlement answers POST /v1/admin/settlements/{id}/reconcile. It
// reads every order of the settlement from the provider and applies what the
// provider reports. The member of staff asks for the provider to be heard; they
// do not, and cannot, say what the answer is.
func (m *Module) reconcileAdminSettlement(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var in reasonInput
	if err := httpx.DecodeJSON(w, r, &in, httpx.DefaultJSONLimit); err != nil {
		return err
	}
	reason, err := adminReason(in.Reason)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := store.New(m.deps.Pool)
	if _, err := q.GetSettlementByID(ctx, id); errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	} else if err != nil {
		return err
	}
	if !m.paymentsUsable() {
		return errPaymentsUnavailable
	}
	orders, err := q.ListPaymentOrders(ctx, id)
	if err != nil {
		return err
	}
	result := reconciliationResult{Orders: make([]reconciledOrder, 0, len(orders))}
	outcomes := make(map[string]any, len(orders))
	for _, order := range orders {
		reconciled, err := m.reconcileOrder(ctx, order.ID, staffOrigin(ctx, p, reason))
		if err != nil {
			return err
		}
		result.Orders = append(result.Orders, reconciled)
		outcomes[order.ID.String()] = reconciled.Outcome
	}
	if err := audit.Record(ctx, m.deps.Pool, staffEntry(ctx, p, "settlement.reconciled", audit.TargetSettlement, id.String(), reason,
		map[string]any{"orders": outcomes})); err != nil {
		return err
	}
	if result.Settlement, err = m.adminDetail(ctx, id, p); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, result)
}

// adminPaymentDiscrepancy is the contract's AdminPaymentDiscrepancy.
type adminPaymentDiscrepancy struct {
	Order          adminPaymentOrder `json:"order"`
	Auction        adminAuctionRef   `json:"auction"`
	Kind           string            `json:"kind"`
	Detail         string            `json:"detail"`
	ProviderStatus *string           `json:"provider_status"`
	DetectedAt     time.Time         `json:"detected_at"`
}

// listAdminPaymentDiscrepancies answers GET /v1/admin/payments/reconciliation.
func (m *Module) listAdminPaymentDiscrepancies(w http.ResponseWriter, r *http.Request) error {
	page, err := httpx.ParsePage(r, 24, 60)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := store.New(m.deps.Pool)
	total, err := q.CountOpenPaymentDiscrepancies(ctx)
	if err != nil {
		return err
	}
	rows, err := q.ListOpenPaymentDiscrepancies(ctx, store.ListOpenPaymentDiscrepanciesParams{Limit: page.Limit(), Offset: page.Offset()})
	if err != nil {
		return err
	}
	auctionIDs := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		auctionIDs = append(auctionIDs, row.AuctionID)
	}
	refs, err := q.ListAuctionRefs(ctx, auctionIDs)
	if err != nil {
		return err
	}
	refOf := make(map[uuid.UUID]adminAuctionRef, len(refs))
	for _, ref := range refs {
		refOf[ref.AuctionID] = auctionRef(ref)
	}
	items := make([]adminPaymentDiscrepancy, 0, len(rows))
	for _, row := range rows {
		items = append(items, adminPaymentDiscrepancy{
			Order: adminOrder(row.PaymentOrder), Auction: refOf[row.AuctionID],
			Kind: row.Kind, Detail: row.Detail, ProviderStatus: row.ProviderStatus, DetectedAt: row.DetectedAt,
		})
	}
	return httpx.JSON(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}
