package bidding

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

	"github.com/fahad90f/bettingcar/internal/bidding/store"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/authz"
	"github.com/fahad90f/bettingcar/internal/platform/dualcontrol"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// Staff views of auctions. These are private shapes, built here from the tables;
// the one public shape among them, the auction's state, still comes from
// internal/lotview. What a session may not see is left out and named in
// "withheld": the reserve without auctions.manage, the accounts behind the aliases
// and the flags without bidding.review_suspicious.

// Names of withheld parts, as the contract lists them.
const (
	withheldReserve        = "reserve"
	withheldBidderAccounts = "bidder_accounts"
	withheldFlags          = "flags"
)

const maxSearchLength = 80

// adminUserRef, adminStaffRef, adminApprovalRef, adminAuctionRef and adminCaseRef
// are the contract's reference schemas of the same names.
type adminUserRef struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
	Email       string    `json:"email"`
}

type adminStaffRef struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
}

type adminApprovalRef struct {
	ID     uuid.UUID `json:"id"`
	Action string    `json:"action"`
	Status string    `json:"status"`
}

type adminAuctionRef struct {
	AuctionID uuid.UUID `json:"auction_id"`
	LotNumber int       `json:"lot_number"`
	Slug      string    `json:"slug"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
}

type adminCaseRef struct {
	ID         uuid.UUID `json:"id"`
	CaseNumber int       `json:"case_number"`
	Type       string    `json:"type"`
	Status     string    `json:"status"`
}

// adminAuctionSummary is the contract's AdminAuctionSummary.
type adminAuctionSummary struct {
	AuctionID           uuid.UUID         `json:"auction_id"`
	LotNumber           int               `json:"lot_number"`
	Slug                string            `json:"slug"`
	Title               string            `json:"title"`
	ListingID           uuid.UUID         `json:"listing_id"`
	Seller              adminUserRef      `json:"seller"`
	Status              string            `json:"status"`
	Phase               *string           `json:"phase"`
	OpeningBid          money.Amount      `json:"opening_bid"`
	Increment           money.Amount      `json:"increment"`
	Reserve             *money.Amount     `json:"reserve"`
	ReserveStatus       string            `json:"reserve_status"`
	CurrentBid          *money.Amount     `json:"current_bid"`
	BidCount            int               `json:"bid_count"`
	StartsAt            time.Time         `json:"starts_at"`
	EndsAt              time.Time         `json:"ends_at"`
	ScheduledEndsAt     time.Time         `json:"scheduled_ends_at"`
	ExtensionCount      int               `json:"extension_count"`
	Result              *string           `json:"result"`
	FeaturedRank        *int32            `json:"featured_rank"`
	OpenFlags           int64             `json:"open_flags"`
	PendingCancellation *adminApprovalRef `json:"pending_cancellation"`
	IsDemo              bool              `json:"is_demo"`
	Withheld            []string          `json:"withheld"`
	PublishedAt         *time.Time        `json:"published_at"`
	ClosedAt            *time.Time        `json:"closed_at"`
	CancelledAt         *time.Time        `json:"cancelled_at"`
	CreatedAt           time.Time         `json:"created_at"`
}

// adminAuctionTerms is the contract's AdminAuctionTerms.
type adminAuctionTerms struct {
	Currency               string                    `json:"currency"`
	OpeningBid             money.Amount              `json:"opening_bid"`
	Increment              money.Amount              `json:"increment"`
	BidUnit                money.Amount              `json:"bid_unit"`
	Reserve                *money.Amount             `json:"reserve"`
	ReserveStatus          string                    `json:"reserve_status"`
	StartsAt               time.Time                 `json:"starts_at"`
	ScheduledEndsAt        time.Time                 `json:"scheduled_ends_at"`
	ExtensionWindowSeconds int                       `json:"extension_window_seconds"`
	ExtensionSeconds       int                       `json:"extension_seconds"`
	FeeSchedule            *feeScheduleRef           `json:"fee_schedule"`
	BuyerTerms             *lotview.TermsDocumentRef `json:"buyer_terms"`
}

type adminAuctionBidder struct {
	Alias      string        `json:"alias"`
	User       *adminUserRef `json:"user"`
	BidCount   int64         `json:"bid_count"`
	HighestBid money.Amount  `json:"highest_bid"`
}

type adminBid struct {
	ID           uuid.UUID    `json:"id"`
	Seq          int          `json:"seq"`
	Alias        string       `json:"alias"`
	Amount       money.Amount `json:"amount"`
	AcceptedAt   time.Time    `json:"accepted_at"`
	Extended     bool         `json:"extended"`
	EndsAtBefore time.Time    `json:"ends_at_before"`
	EndsAtAfter  time.Time    `json:"ends_at_after"`
}

type adminAuctionEvent struct {
	Version    int64     `json:"version"`
	Type       string    `json:"type"`
	OccurredAt time.Time `json:"occurred_at"`
}

type adminAuctionOutcome struct {
	Result       string        `json:"result"`
	FinalAmount  *money.Amount `json:"final_amount"`
	WinningBidID *uuid.UUID    `json:"winning_bid_id"`
	WinnerAlias  *string       `json:"winner_alias"`
	DecidedAt    time.Time     `json:"decided_at"`
	DecidedBy    string        `json:"decided_by"`
}

type adminAuctionCancellation struct {
	CancelledAt time.Time  `json:"cancelled_at"`
	Reason      string     `json:"reason"`
	ApprovalID  *uuid.UUID `json:"approval_id"`
}

// adminBlocker is the contract's AdminBlocker.
type adminBlocker struct {
	Code    string     `json:"code"`
	Message string     `json:"message"`
	AssetID *uuid.UUID `json:"asset_id"`
}

// adminAuction is the contract's AdminAuction.
type adminAuction struct {
	AuctionID           uuid.UUID                 `json:"auction_id"`
	LotNumber           int                       `json:"lot_number"`
	Slug                string                    `json:"slug"`
	Title               string                    `json:"title"`
	IsDemo              bool                      `json:"is_demo"`
	Status              string                    `json:"status"`
	Phase               *string                   `json:"phase"`
	ListingID           uuid.UUID                 `json:"listing_id"`
	Seller              adminUserRef              `json:"seller"`
	Terms               adminAuctionTerms         `json:"terms"`
	State               *lotview.AuctionState     `json:"state"`
	Bidders             []adminAuctionBidder      `json:"bidders"`
	Bids                []adminBid                `json:"bids"`
	Events              []adminAuctionEvent       `json:"events"`
	Outcome             *adminAuctionOutcome      `json:"outcome"`
	SettlementID        *uuid.UUID                `json:"settlement_id"`
	Cancellation        *adminAuctionCancellation `json:"cancellation"`
	PendingCancellation *adminApprovalRef         `json:"pending_cancellation"`
	Flags               []adminBiddingFlag        `json:"flags"`
	PublishBlockers     []adminBlocker            `json:"publish_blockers"`
	FeaturedRank        *int32                    `json:"featured_rank"`
	Withheld            []string                  `json:"withheld"`
	PublishedAt         *time.Time                `json:"published_at"`
	PublishedBy         *adminStaffRef            `json:"published_by"`
	CreatedBy           *adminStaffRef            `json:"created_by"`
	CreatedAt           time.Time                 `json:"created_at"`
	UpdatedAt           time.Time                 `json:"updated_at"`
}

// adminApproval is the contract's AdminApproval, for the answer to a request to
// cancel a lot that has opened.
type adminApproval struct {
	ID                uuid.UUID        `json:"id"`
	Action            string           `json:"action"`
	TargetType        string           `json:"target_type"`
	TargetID          uuid.UUID        `json:"target_id"`
	Auction           *adminAuctionRef `json:"auction"`
	PayoutDestination *struct{}        `json:"payout_destination"`
	Reason            string           `json:"reason"`
	RequestedBy       adminStaffRef    `json:"requested_by"`
	RequestedAt       time.Time        `json:"requested_at"`
	Status            string           `json:"status"`
	DecidedBy         *adminStaffRef   `json:"decided_by"`
	DecidedAt         *time.Time       `json:"decided_at"`
	DecisionReason    *string          `json:"decision_reason"`
	ExecutedAt        *time.Time       `json:"executed_at"`
	ExpiresAt         time.Time        `json:"expires_at"`
	CanDecide         bool             `json:"can_decide"`
}

func titleOfRow(year *int32, makeName, model, trim *string) string {
	y := 0
	if year != nil {
		y = int(*year)
	}
	return lotview.Title(y, deref(makeName), deref(model), deref(trim))
}

// phaseOf is what the public sees of an auction, as the view public_auctions
// derives it, evaluated at the given database time. It is nil for an auction that
// was never published.
func phaseOf(status string, publishedAt *time.Time, startsAt, endsAt, now time.Time) *string {
	if !isPublic(status, publishedAt) {
		return nil
	}
	phase := string(lotview.PhaseConfirming)
	switch {
	case status == statusCancelled:
		phase = string(lotview.PhaseCancelled)
	case status == statusClosed:
		phase = string(lotview.PhaseClosed)
	case now.Before(startsAt):
		phase = string(lotview.PhaseUpcoming)
	case now.Before(endsAt):
		phase = string(lotview.PhaseLive)
	}
	return &phase
}

// reserveStatusOf says whether there is a reserve and whether it has been met,
// which is all anybody without auctions.manage ever learns about it.
func reserveStatusOf(reserveMinor, currentBidMinor *int64) string {
	switch {
	case reserveMinor == nil:
		return string(lotview.ReserveNone)
	case currentBidMinor != nil && *currentBidMinor >= *reserveMinor:
		return string(lotview.ReserveMet)
	default:
		return string(lotview.ReserveNotMet)
	}
}

func pendingRef(id *uuid.UUID) *adminApprovalRef {
	if id == nil {
		return nil
	}
	return &adminApprovalRef{ID: *id, Action: string(dualcontrol.ActionCancelLiveAuction), Status: string(dualcontrol.StatusPending)}
}

func utc(t time.Time) time.Time { return t.UTC() }

// summaryOf builds the list entry of one auction for a session.
func summaryOf(row store.ListAdminAuctionRowsRow, p authn.Principal) adminAuctionSummary {
	summary := adminAuctionSummary{
		AuctionID:           row.ID,
		LotNumber:           int(row.LotNumber),
		Slug:                row.Slug,
		Title:               titleOfRow(row.ModelYear, row.Make, row.Model, row.Trim),
		ListingID:           row.ListingID,
		Seller:              adminUserRef{ID: row.SellerUserID, DisplayName: row.SellerDisplayName, Email: row.SellerEmail},
		Status:              row.Status,
		Phase:               phaseOf(row.Status, row.PublishedAt, row.StartsAt, row.EndsAt, row.ServerTime),
		OpeningBid:          money.FromMinor(row.OpeningMinor, row.Currency),
		Increment:           money.FromMinor(row.IncrementMinor, row.Currency),
		ReserveStatus:       reserveStatusOf(row.ReserveMinor, row.CurrentBidMinor),
		CurrentBid:          money.FromMinorPtr(row.CurrentBidMinor, row.Currency),
		BidCount:            int(row.BidCount),
		StartsAt:            utc(row.StartsAt),
		EndsAt:              utc(row.EndsAt),
		ScheduledEndsAt:     utc(row.ScheduledEndsAt),
		ExtensionCount:      int(row.ExtensionCount),
		Result:              row.Result,
		FeaturedRank:        row.FeaturedRank,
		OpenFlags:           row.OpenFlags,
		PendingCancellation: pendingRef(row.PendingApprovalID),
		IsDemo:              row.IsDemo,
		Withheld:            []string{},
		PublishedAt:         utcPtr(row.PublishedAt),
		ClosedAt:            utcPtr(row.ClosedAt),
		CancelledAt:         utcPtr(row.CancelledAt),
		CreatedAt:           utc(row.CreatedAt),
	}
	if p.Can(authz.ManageAuctions) {
		summary.Reserve = money.FromMinorPtr(row.ReserveMinor, row.Currency)
	} else {
		summary.Withheld = append(summary.Withheld, withheldReserve)
	}
	return summary
}

// adminRows reads the staff rows of the given auctions, in the order of ids.
func adminRows(ctx context.Context, db pg.DBTX, ids []uuid.UUID) ([]store.ListAdminAuctionRowsRow, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := store.New(db).ListAdminAuctionRows(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("bidding: reading auctions: %w", err)
	}
	byID := make(map[uuid.UUID]store.ListAdminAuctionRowsRow, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	ordered := make([]store.ListAdminAuctionRowsRow, 0, len(ids))
	for _, id := range ids {
		if row, ok := byID[id]; ok {
			ordered = append(ordered, row)
		}
	}
	return ordered, nil
}

// lotQuery reads a search text as a lot number when it names one: "24", "024" or
// "Lot 24".
func lotQuery(text string) *int32 {
	candidate := strings.TrimSpace(strings.ToLower(text))
	candidate = strings.TrimSpace(strings.TrimPrefix(candidate, "lot"))
	candidate = strings.TrimLeft(candidate, "0")
	if candidate == "" || len(candidate) > 9 {
		return nil
	}
	n, err := strconv.ParseInt(candidate, 10, 32)
	if err != nil || n < 1 {
		return nil
	}
	lot := int32(n)
	return &lot
}

// likePattern turns a search text into a LIKE pattern that matches it anywhere,
// taking the text literally.
func likePattern(text string) string {
	escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(text))
	return "%" + escaped + "%"
}

// listAdminAuctions handles GET /v1/admin/auctions.
func (m *Module) listAdminAuctions(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	status, err := enumQuery(r, "status", statusDraft, statusScheduled, statusLive, statusClosed, statusCancelled)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePage(r, defaultPageSize, maxPageSize)
	if err != nil {
		return err
	}
	text := httpx.QueryString(r, "q")
	if utf8.RuneCountInString(text) > maxSearchLength {
		return apperr.Validation(apperr.Field("q", "too_long", "Search for at most 80 characters."))
	}
	if !storable(text) {
		return apperr.Validation(apperr.Field("q", "invalid_characters", "Search for letters, digits and punctuation."))
	}
	var (
		search *string
		lot    *int32
	)
	if text != "" {
		pattern := likePattern(text)
		search, lot = &pattern, lotQuery(text)
	}

	ctx := r.Context()
	q := store.New(m.deps.Pool)
	total, err := q.CountAdminAuctions(ctx, store.CountAdminAuctionsParams{Status: status, Search: search, LotNumber: lot})
	if err != nil {
		return fmt.Errorf("bidding: counting auctions: %w", err)
	}
	ids, err := q.SearchAdminAuctionIDs(ctx, store.SearchAdminAuctionIDsParams{
		Status: status, Search: search, LotNumber: lot, PageLimit: page.Limit(), PageOffset: page.Offset(),
	})
	if err != nil {
		return fmt.Errorf("bidding: searching auctions: %w", err)
	}
	rows, err := adminRows(ctx, m.deps.Pool, ids)
	if err != nil {
		return err
	}
	items := make([]adminAuctionSummary, 0, len(rows))
	for _, row := range rows {
		items = append(items, summaryOf(row, p))
	}
	return writeNoStore(w, http.StatusOK, httpx.NewList(items, page.Info(total)))
}

// getAdminAuction handles GET /v1/admin/auctions/{auction_id}.
func (m *Module) getAdminAuction(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	auctionID, err := httpx.PathUUID(r, "auction_id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	auction, confidential, err := m.adminAuction(ctx, m.deps.Pool, p, auctionID)
	if err != nil {
		return err
	}
	// Seeing a reserve or the accounts behind the aliases is itself recorded.
	if len(confidential) > 0 {
		from := originOf(r)
		err := audit.Record(ctx, m.deps.Pool, audit.Entry{
			ActorUserID: &p.UserID,
			ActorKind:   audit.ActorStaff,
			ActorRoles:  p.Roles,
			Action:      audit.ActionRecordViewed,
			TargetType:  audit.TargetAuction,
			TargetID:    auctionID.String(),
			Metadata:    map[string]any{"included": confidential},
			RequestID:   from.requestID,
			IP:          from.ip,
		})
		if err != nil {
			return fmt.Errorf("bidding: %w", err)
		}
	}
	return writeNoStore(w, http.StatusOK, auction)
}

// adminAuction builds everything staff can know about one auction, for the
// session p. confidential names the confidential parts the result really
// contains ("reserve", "bidder_accounts"), for the audit entry of a read.
func (m *Module) adminAuction(ctx context.Context, db pg.DBTX, p authn.Principal, auctionID uuid.UUID) (adminAuction, []string, error) {
	rows, err := adminRows(ctx, db, []uuid.UUID{auctionID})
	if err != nil {
		return adminAuction{}, nil, err
	}
	if len(rows) == 0 {
		return adminAuction{}, nil, apperr.NotFound("auction")
	}
	row := rows[0]
	q := store.New(db)
	canManage, canReview := p.Can(authz.ManageAuctions), p.Can(authz.ReviewSuspiciousBidding)
	var confidential []string

	auction := adminAuction{
		AuctionID: row.ID,
		LotNumber: int(row.LotNumber),
		Slug:      row.Slug,
		Title:     titleOfRow(row.ModelYear, row.Make, row.Model, row.Trim),
		IsDemo:    row.IsDemo,
		Status:    row.Status,
		Phase:     phaseOf(row.Status, row.PublishedAt, row.StartsAt, row.EndsAt, row.ServerTime),
		ListingID: row.ListingID,
		Seller:    adminUserRef{ID: row.SellerUserID, DisplayName: row.SellerDisplayName, Email: row.SellerEmail},
		Terms: adminAuctionTerms{
			Currency:               row.Currency,
			OpeningBid:             money.FromMinor(row.OpeningMinor, row.Currency),
			Increment:              money.FromMinor(row.IncrementMinor, row.Currency),
			BidUnit:                money.FromMinor(int64(row.BidUnitMinor), row.Currency),
			ReserveStatus:          reserveStatusOf(row.ReserveMinor, row.CurrentBidMinor),
			StartsAt:               utc(row.StartsAt),
			ScheduledEndsAt:        utc(row.ScheduledEndsAt),
			ExtensionWindowSeconds: int(row.ExtensionWindowSeconds),
			ExtensionSeconds:       int(row.ExtensionSeconds),
		},
		Bidders:             []adminAuctionBidder{},
		Bids:                []adminBid{},
		Events:              []adminAuctionEvent{},
		SettlementID:        row.SettlementID,
		PendingCancellation: pendingRef(row.PendingApprovalID),
		Flags:               []adminBiddingFlag{},
		PublishBlockers:     []adminBlocker{},
		FeaturedRank:        row.FeaturedRank,
		Withheld:            []string{},
		PublishedAt:         utcPtr(row.PublishedAt),
		CreatedAt:           utc(row.CreatedAt),
		UpdatedAt:           utc(row.UpdatedAt),
	}
	if canManage {
		auction.Terms.Reserve = money.FromMinorPtr(row.ReserveMinor, row.Currency)
		if row.ReserveMinor != nil {
			confidential = append(confidential, withheldReserve)
		}
	} else {
		auction.Withheld = append(auction.Withheld, withheldReserve)
	}
	if row.FeeScheduleID != nil {
		schedule, err := m.feeSchedule(ctx, db, row.FeeScheduleID)
		if err != nil {
			return adminAuction{}, nil, err
		}
		ref := feeScheduleRefOf(schedule)
		auction.Terms.FeeSchedule = &ref
	}
	if row.TermsVersionID != nil {
		terms, err := m.buyerTerms(ctx, db, row.TermsVersionID)
		if err != nil {
			return adminAuction{}, nil, err
		}
		ref := lotview.TermsRef(terms)
		auction.Terms.BuyerTerms = &ref
	}

	if isPublic(row.Status, row.PublishedAt) {
		state, err := m.lots.State(ctx, db, auctionID)
		if err != nil {
			return adminAuction{}, nil, err
		}
		auction.State = &state
	}

	bidders, err := q.ListAdminBidders(ctx, auctionID)
	if err != nil {
		return adminAuction{}, nil, fmt.Errorf("bidding: reading the bidders: %w", err)
	}
	for _, bidder := range bidders {
		entry := adminAuctionBidder{
			Alias:      lotview.Alias(int(bidder.AliasNo)),
			BidCount:   bidder.BidCount,
			HighestBid: money.FromMinor(bidder.HighestMinor, row.Currency),
		}
		if canReview {
			entry.User = &adminUserRef{ID: bidder.UserID, DisplayName: bidder.DisplayName, Email: bidder.Email}
		}
		auction.Bidders = append(auction.Bidders, entry)
	}
	switch {
	case !canReview:
		auction.Withheld = append(auction.Withheld, withheldBidderAccounts)
	case len(bidders) > 0:
		confidential = append(confidential, withheldBidderAccounts)
	}

	bids, err := q.ListAdminBids(ctx, auctionID)
	if err != nil {
		return adminAuction{}, nil, fmt.Errorf("bidding: reading the ledger: %w", err)
	}
	for _, bid := range bids {
		auction.Bids = append(auction.Bids, adminBid{
			ID:           bid.ID,
			Seq:          int(bid.Seq),
			Alias:        lotview.Alias(int(bid.AliasNo)),
			Amount:       money.FromMinor(bid.AmountMinor, row.Currency),
			AcceptedAt:   utc(bid.AcceptedAt),
			Extended:     bid.Extended,
			EndsAtBefore: utc(bid.EndsAtBefore),
			EndsAtAfter:  utc(bid.EndsAtAfter),
		})
	}
	events, err := q.ListAdminAuctionEvents(ctx, auctionID)
	if err != nil {
		return adminAuction{}, nil, fmt.Errorf("bidding: reading the events: %w", err)
	}
	for _, event := range events {
		auction.Events = append(auction.Events, adminAuctionEvent{Version: event.Version, Type: event.Type, OccurredAt: utc(event.OccurredAt)})
	}

	if row.Result != nil && row.OutcomeDecidedAt != nil {
		outcome := &adminAuctionOutcome{
			Result:       *row.Result,
			FinalAmount:  money.FromMinorPtr(row.FinalAmountMinor, row.Currency),
			WinningBidID: row.WinningBidID,
			DecidedAt:    utc(*row.OutcomeDecidedAt),
			DecidedBy:    deref(row.OutcomeDecidedBy),
		}
		if row.WinnerAliasNo != nil {
			alias := lotview.Alias(int(*row.WinnerAliasNo))
			outcome.WinnerAlias = &alias
		}
		auction.Outcome = outcome
	}
	if row.Status == statusCancelled && row.CancelledAt != nil {
		auction.Cancellation = &adminAuctionCancellation{
			CancelledAt: utc(*row.CancelledAt),
			Reason:      deref(row.CancelReason),
			ApprovalID:  row.CancelApprovalID,
		}
	}

	if canReview {
		flags, err := m.flagsOfAuction(ctx, db, auctionID)
		if err != nil {
			return adminAuction{}, nil, err
		}
		auction.Flags = flags
	} else {
		auction.Withheld = append(auction.Withheld, withheldFlags)
	}

	if row.Status == statusDraft {
		blockers, err := m.publishBlockers(ctx, db, draftTerms{
			listingID: row.ListingID, currency: row.Currency, reserveMinor: row.ReserveMinor, startsAt: row.StartsAt,
		}, row.ServerTime)
		if err != nil {
			return adminAuction{}, nil, err
		}
		auction.PublishBlockers = blockers.list
	}

	staff, err := staffRefs(ctx, q, row.PublishedBy, row.CreatedBy)
	if err != nil {
		return adminAuction{}, nil, err
	}
	auction.PublishedBy, auction.CreatedBy = staff(row.PublishedBy), staff(row.CreatedBy)
	return auction, confidential, nil
}

// staffRefs loads the names of the given members of staff and returns a lookup.
func staffRefs(ctx context.Context, q *store.Queries, ids ...*uuid.UUID) (func(*uuid.UUID) *adminStaffRef, error) {
	var wanted []uuid.UUID
	for _, id := range ids {
		if id != nil {
			wanted = append(wanted, *id)
		}
	}
	names := make(map[uuid.UUID]string, len(wanted))
	if len(wanted) > 0 {
		rows, err := q.ListUserRefs(ctx, wanted)
		if err != nil {
			return nil, fmt.Errorf("bidding: reading staff names: %w", err)
		}
		for _, row := range rows {
			names[row.ID] = row.DisplayName
		}
	}
	return func(id *uuid.UUID) *adminStaffRef {
		if id == nil {
			return nil
		}
		name, known := names[*id]
		if !known {
			return nil
		}
		return &adminStaffRef{ID: *id, DisplayName: name}
	}, nil
}

// draftTerms is what the publication checks need to know about a draft.
type draftTerms struct {
	listingID    uuid.UUID
	currency     string
	reserveMinor *int64
	startsAt     time.Time
}

// publication is the result of the publication checks: every blocker at once, and
// the fee schedule and buyer terms the auction would be bound to.
type publication struct {
	list     []adminBlocker
	schedule uuid.UUID
	terms    uuid.UUID
}

// publishBlockers lists everything that stands in the way of publishing a draft
// now. The same list is shown on a draft before anyone tries and checked again,
// under the locks, when somebody does.
func (m *Module) publishBlockers(ctx context.Context, db pg.DBTX, draft draftTerms, now time.Time) (publication, error) {
	result := publication{list: []adminBlocker{}}
	add := func(code, message string, asset *uuid.UUID) {
		result.list = append(result.list, adminBlocker{Code: code, Message: message, AssetID: asset})
	}
	q := store.New(db)

	facts, err := q.GetPublicationFacts(ctx, draft.listingID)
	if err != nil {
		return publication{}, fmt.Errorf("bidding: reading the listing: %w", err)
	}
	if facts.ListingStatus != "approved" {
		add("listing_not_approved", "The listing is no longer approved.", nil)
	}
	if facts.SellerStatus == nil || *facts.SellerStatus != "verified" {
		add("seller_not_verified", "The seller's profile is not verified.", nil)
	}

	photos, err := q.ListListingPhotos(ctx, &draft.listingID)
	if err != nil {
		return publication{}, fmt.Errorf("bidding: reading the listing's photographs: %w", err)
	}
	usable, underway := map[string]bool{}, map[string]bool{}
	for _, photo := range photos {
		id := photo.ID
		slot := deref(photo.Slot)
		switch {
		case photo.Status == "published":
			usable[slot] = true
			continue
		case photo.Status != "ready":
			add("media_not_ready", "A photograph has not finished processing.", &id)
		case photo.RedactionStatus == "not_reviewed":
			add("media_redaction_unreviewed", "A photograph has not been reviewed for redaction.", &id)
		case photo.RedactionStatus == "required":
			add("media_redaction_pending", "A photograph is marked as needing redaction and has not been redacted.", &id)
		default:
			// Reviewed, and waiting for the media domain to publish it. A frozen
			// listing's photographs can no longer change, so it must happen first.
			add("media_not_ready", "A reviewed photograph has not been published yet.", &id)
		}
		underway[slot] = true
	}
	for _, slot := range m.deps.Market.RequiredPhotoSlots() {
		if !usable[slot.Code] && !underway[slot.Code] {
			add("required_photo_missing", "The required photograph \""+slot.Label+"\" is missing.", nil)
		}
	}

	if !sameAmount(draft.reserveMinor, facts.ListingReserveMinor) {
		add("reserve_mismatch", "The draft's reserve is not the reserve recorded on the listing.", nil)
	}
	if !draft.startsAt.After(now) {
		add("start_time_passed", "The start time is in the past.", nil)
	}

	schedule, err := market.CurrentFeeSchedule(ctx, db, draft.currency)
	switch {
	case errors.Is(err, market.ErrFeeScheduleNotFound):
		add("fee_schedule_unavailable", "No fee schedule is published for "+draft.currency+".", nil)
	case err != nil:
		return publication{}, fmt.Errorf("bidding: %w", err)
	case schedule.DepositEnabled:
		// Nothing in this version can take a deposit, so nobody could bid.
		add("fee_schedule_unavailable", "The current fee schedule requires a deposit, which cannot be taken yet.", nil)
	default:
		result.schedule = schedule.ID
	}
	terms, err := market.CurrentTerms(ctx, db, market.KindBuyerTerms)
	switch {
	case errors.Is(err, market.ErrTermsNotFound):
		add("buyer_terms_unavailable", "No buyer terms are published.", nil)
	case err != nil:
		return publication{}, fmt.Errorf("bidding: %w", err)
	default:
		result.terms = terms.ID
	}
	return result, nil
}

func sameAmount(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// approvalView builds the contract's AdminApproval for a request this session
// has just made. The requester can never decide their own request.
func (m *Module) approvalView(ctx context.Context, db pg.DBTX, approval dualcontrol.Approval) (adminApproval, error) {
	q := store.New(db)
	refs, err := q.ListAuctionRefs(ctx, []uuid.UUID{approval.TargetID})
	if err != nil {
		return adminApproval{}, fmt.Errorf("bidding: reading the auction: %w", err)
	}
	staff, err := staffRefs(ctx, q, &approval.RequestedBy, approval.DecidedBy)
	if err != nil {
		return adminApproval{}, err
	}
	requester := staff(&approval.RequestedBy)
	if requester == nil {
		return adminApproval{}, errors.New("bidding: the requester of an approval has no account")
	}
	view := adminApproval{
		ID:          approval.ID,
		Action:      string(approval.Action),
		TargetType:  approval.TargetType,
		TargetID:    approval.TargetID,
		Reason:      approval.Reason,
		RequestedBy: *requester,
		RequestedAt: utc(approval.RequestedAt),
		Status:      string(approval.Status),
		DecidedBy:   staff(approval.DecidedBy),
		DecidedAt:   utcPtr(approval.DecidedAt),
		ExecutedAt:  utcPtr(approval.ExecutedAt),
		ExpiresAt:   utc(approval.ExpiresAt),
	}
	if approval.DecisionReason != "" {
		view.DecisionReason = &approval.DecisionReason
	}
	if len(refs) == 1 {
		ref := auctionRefOf(refs[0])
		view.Auction = &ref
	}
	return view, nil
}

func auctionRefOf(row store.ListAuctionRefsRow) adminAuctionRef {
	return adminAuctionRef{
		AuctionID: row.ID,
		LotNumber: int(row.LotNumber),
		Slug:      row.Slug,
		Title:     titleOfRow(row.ModelYear, row.Make, row.Model, row.Trim),
		Status:    row.Status,
	}
}

// notFoundOr maps a missing row to the contract's 404.
func notFoundOr(err error, what string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound(what)
	}
	return err
}
