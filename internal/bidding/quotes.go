package bidding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/bidding/store"
	"github.com/fahad90f/bettingcar/internal/fees"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// termsVersionPattern is the contract's TermsVersion.
var termsVersionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`)

// bidQuoteInput is the contract's BidQuoteInput.
type bidQuoteInput struct {
	Amount             string           `json:"amount"`
	AcceptTermsVersion optional[string] `json:"accept_terms_version"`
}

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

func feeScheduleRefOf(s fees.Schedule) feeScheduleRef {
	return feeScheduleRef{Code: s.Code, Version: s.Version, Label: s.Label, IsSample: s.IsSample}
}

// bidQuote is the contract's BidQuote: exactly what the buyer is asked to confirm.
type bidQuote struct {
	QuoteID        uuid.UUID                `json:"quote_id"`
	Lot            lotview.LotRef           `json:"lot"`
	Amount         money.Amount             `json:"amount"`
	BuyerFee       money.Amount             `json:"buyer_fee"`
	Taxes          money.Amount             `json:"taxes"`
	Total          money.Amount             `json:"total"`
	Lines          []costLine               `json:"lines"`
	ExcludedCosts  []string                 `json:"excluded_costs"`
	FeeSchedule    feeScheduleRef           `json:"fee_schedule"`
	Terms          lotview.TermsDocumentRef `json:"terms"`
	AuctionVersion int64                    `json:"auction_version"`
	MinRequired    money.Amount             `json:"min_required"`
	IssuedAt       time.Time                `json:"issued_at"`
	ExpiresAt      time.Time                `json:"expires_at"`
}

// createBidQuote handles POST /v1/auctions/{auction_id}/bid-quotes.
//
// A quote decides nothing, so the auction is read without its row lock: a bid
// accepted a moment later simply leaves the quote stale. Every rule that would
// make the bid fail is applied first, by the same functions the bid transaction
// uses, and the fees come from the calculator that produces the settlement
// statement, with the fee schedule frozen on the auction.
func (m *Module) createBidQuote(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	auctionID, err := httpx.PathUUID(r, "auction_id")
	if err != nil {
		return err
	}
	var in bidQuoteInput
	if err := httpx.DecodeJSON(w, r, &in, maxBodyBytes); err != nil {
		return err
	}
	accepting := in.AcceptTermsVersion.Set
	if accepting && !termsVersionPattern.MatchString(in.AcceptTermsVersion.Value) {
		return apperr.Validation(apperr.Field("accept_terms_version", "invalid_value", "This is not a terms version."))
	}
	ctx := r.Context()
	from := originOf(r)

	var quote bidQuote
	err = pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.GetAuction(ctx, auctionID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !isPublic(row.Status, row.PublishedAt)) {
			return apperr.NotFound("auction")
		}
		if err != nil {
			return fmt.Errorf("bidding: reading auction %s: %w", auctionID, err)
		}
		var problems fieldErrors
		amount := problems.amount("amount", in.Amount, row.Currency)
		if err := problems.err(); err != nil {
			return err
		}
		at, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}
		auction := auctionFromRow(store.LockAuctionRow(row))
		bidder, limit, err := m.bidderFacts(ctx, q, auction, p.UserID)
		if err != nil {
			return err
		}
		schedule, err := m.feeSchedule(ctx, tx, row.FeeScheduleID)
		if err != nil {
			return err
		}
		if decision := Quotable(auction, bidder, amount, schedule, at); decision.Rejection != "" {
			state, err := m.stateIn(ctx, tx, auctionID)
			if err != nil {
				return err
			}
			return rejectionProblem(decision, rejectionContext{auction: auction, state: &state, bidLimitMinor: limit})
		}

		terms, err := m.buyerTerms(ctx, tx, row.TermsVersionID)
		if err != nil {
			return err
		}
		switch {
		case accepting && in.AcceptTermsVersion.Value != terms.Version:
			return apperr.Unprocessable(codeTermsVersionMismatch,
				fmt.Sprintf("Bids on this lot are bound by %s version %s. Read and accept that version.", terms.Title, terms.Version))
		case !accepting && !bidder.TermsAccepted:
			return apperr.Unprocessable(codeTermsAcceptanceRequired,
				fmt.Sprintf("Bids on this lot are bound by %s version %s, which you have not accepted yet.", terms.Title, terms.Version))
		}

		// The last thing asked, so that nobody proves who they are for a bid that
		// would be refused anyway. The quote is the place for it: every bid needs
		// one, and the confirmation that follows is never held up near a deadline.
		if high := m.deps.Market.Bidding.HighBid; high.Applies(amount) && !p.FreshWithin(high.VerifiedWithin()) {
			return errHighBidNeedsVerification
		}

		breakdown, err := fees.Buyer(schedule, amount)
		if err != nil {
			return fmt.Errorf("bidding: pricing the bid: %w", err)
		}
		stored, err := json.Marshal(breakdown)
		if err != nil {
			return fmt.Errorf("bidding: encoding the fee breakdown: %w", err)
		}
		expiresAt := at.Add(m.deps.Market.Bidding.QuoteTTL())
		quoteID, err := q.InsertBidQuote(ctx, store.InsertBidQuoteParams{
			AuctionID:        auctionID,
			UserID:           p.UserID,
			AmountMinor:      amount,
			Currency:         row.Currency,
			BuyerFeeMinor:    breakdown.FeeMinor,
			BuyerTaxMinor:    breakdown.TaxMinor,
			TotalMinor:       breakdown.TotalMinor,
			Breakdown:        stored,
			FeeScheduleID:    schedule.ID,
			TermsVersionID:   terms.ID,
			AuctionVersion:   row.Version,
			MinRequiredMinor: auction.MinNextBid(),
			IssuedAt:         at,
			ExpiresAt:        expiresAt,
		})
		if err != nil {
			return fmt.Errorf("bidding: storing the quote: %w", err)
		}
		// After the quote, whose row refers to the auction: a lock on the account
		// is never followed by one on an auction.
		if accepting {
			if err := recordTermsAcceptance(ctx, q, p.UserID, terms.ID, at, from); err != nil {
				return err
			}
		}
		lot, err := m.lots.Ref(ctx, tx, auctionID)
		if err != nil {
			return err
		}
		quote = bidQuote{
			QuoteID:        quoteID,
			Lot:            lot,
			Amount:         money.FromMinor(amount, row.Currency),
			BuyerFee:       money.FromMinor(breakdown.FeeMinor, row.Currency),
			Taxes:          money.FromMinor(breakdown.TaxMinor, row.Currency),
			Total:          money.FromMinor(breakdown.TotalMinor, row.Currency),
			Lines:          costLines(breakdown.Lines, row.Currency),
			ExcludedCosts:  breakdown.ExcludedCosts,
			FeeSchedule:    feeScheduleRefOf(schedule),
			Terms:          lotview.TermsRef(terms),
			AuctionVersion: row.Version,
			MinRequired:    money.FromMinor(auction.MinNextBid(), row.Currency),
			IssuedAt:       at.UTC(),
			ExpiresAt:      expiresAt.UTC(),
		}
		return nil
	})
	if err != nil {
		return err
	}
	return writeNoStore(w, http.StatusCreated, quote)
}

// recordTermsAcceptance records who accepted which version, when and from where.
func recordTermsAcceptance(ctx context.Context, q *store.Queries, userID, termsID uuid.UUID, at time.Time, from origin) error {
	params := store.RecordTermsAcceptanceParams{UserID: userID, TermsVersionID: termsID, AcceptedAt: at}
	if from.userAgent != "" {
		agent := cleanUserAgent(from.userAgent)
		params.UserAgent = &agent
	}
	if from.ip.IsValid() {
		params.IP = &from.ip
	}
	if err := q.RecordTermsAcceptance(ctx, params); err != nil {
		return fmt.Errorf("bidding: recording the terms acceptance: %w", err)
	}
	return nil
}

// costLines turns the calculator's lines into the contract's.
func costLines(lines []fees.Line, currency string) []costLine {
	out := make([]costLine, 0, len(lines))
	for _, line := range lines {
		var detail *string
		if line.Detail != "" {
			text := line.Detail
			detail = &text
		}
		out = append(out, costLine{
			Code:      line.Code,
			Label:     line.Label,
			Direction: line.Direction,
			Amount:    money.FromMinor(line.AmountMinor, currency),
			Detail:    detail,
		})
	}
	return out
}

// maxUserAgentBytes is how much of a User-Agent header is kept or hashed: the
// length the session store keeps, so the two can be compared.
const maxUserAgentBytes = 512

// cleanUserAgent cuts s to maxUserAgentBytes without splitting a character, and
// replaces what is not UTF-8: a header may carry any byte, a text column may not.
func cleanUserAgent(s string) string {
	if len(s) > maxUserAgentBytes {
		n := maxUserAgentBytes
		for n > 0 && s[n]&0xC0 == 0x80 {
			n--
		}
		s = s[:n]
	}
	return strings.ToValidUTF8(s, "\uFFFD")
}

// termsStanding is the "terms" member of the contract's MyAuctionStatus.
type termsStanding struct {
	Kind       string     `json:"kind"`
	Version    string     `json:"version"`
	Accepted   bool       `json:"accepted"`
	AcceptedAt *time.Time `json:"accepted_at"`
}

// myAuctionStatus is the contract's MyAuctionStatus.
type myAuctionStatus struct {
	AuctionID    uuid.UUID     `json:"auction_id"`
	CanBid       bool          `json:"can_bid"`
	Blockers     []bidBlocker  `json:"blockers"`
	MyAlias      *string       `json:"my_alias"`
	IsLeading    bool          `json:"is_leading"`
	IsOutbid     bool          `json:"is_outbid"`
	MyHighestBid *money.Amount `json:"my_highest_bid"`
	MyBidCount   int64         `json:"my_bid_count"`
	Watching     bool          `json:"watching"`
	Terms        termsStanding `json:"terms"`
	BidLimit     *money.Amount `json:"bid_limit"`
}

// getMyAuctionStatus handles GET /v1/auctions/{auction_id}/me: whether the caller
// may bid and, if not, each thing that stands in the way.
func (m *Module) getMyAuctionStatus(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	auctionID, err := httpx.PathUUID(r, "auction_id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := store.New(m.deps.Pool)
	row, err := q.GetAuction(ctx, auctionID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !isPublic(row.Status, row.PublishedAt)) {
		return apperr.NotFound("auction")
	}
	if err != nil {
		return fmt.Errorf("bidding: reading auction %s: %w", auctionID, err)
	}
	at, err := pg.ClockNow(ctx, m.deps.Pool)
	if err != nil {
		return err
	}
	auction := auctionFromRow(store.LockAuctionRow(row))
	facts, err := q.GetBidderFacts(ctx, store.GetBidderFactsParams{
		SellerUserID: row.SellerUserID, TermsVersionID: row.TermsVersionID, UserID: p.UserID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.Unauthenticated()
	}
	if err != nil {
		return fmt.Errorf("bidding: reading the caller's standing: %w", err)
	}
	bidder := Bidder{
		UserID:        p.UserID,
		EmailVerified: facts.EmailVerified,
		PhoneVerified: facts.PhoneVerified,
		ApprovalStatus: func() string {
			if facts.BidderStatus == nil {
				return ""
			}
			return *facts.BidderStatus
		}(),
		IsStaff:      facts.IsStaff,
		OnSellerTeam: facts.OnSellerTeam,
	}
	schedule, err := m.feeSchedule(ctx, m.deps.Pool, row.FeeScheduleID)
	if err != nil {
		return err
	}
	terms, err := m.buyerTerms(ctx, m.deps.Pool, row.TermsVersionID)
	if err != nil {
		return err
	}
	standing, err := q.GetMyStanding(ctx, store.GetMyStandingParams{AuctionID: auctionID, UserID: p.UserID})
	if err != nil {
		return fmt.Errorf("bidding: reading the caller's bids: %w", err)
	}

	blockers := Blockers(auction, bidder)
	if _, open := checkWindow(auction, at); !open {
		blockers = append(blockers, BlockAuctionNotOpen)
	}
	if schedule.DepositEnabled {
		blockers = append(blockers, BlockDepositRequired)
	}
	leading := row.LeaderUserID != nil && *row.LeaderUserID == p.UserID
	status := myAuctionStatus{
		AuctionID:  auctionID,
		CanBid:     len(blockers) == 0,
		Blockers:   describeBlockers(blockers),
		IsLeading:  leading,
		IsOutbid:   standing.BidCount > 0 && !leading,
		MyBidCount: standing.BidCount,
		Watching:   standing.Watching,
		Terms: termsStanding{
			Kind:       market.KindBuyerTerms,
			Version:    terms.Version,
			Accepted:   facts.TermsAcceptedAt != nil,
			AcceptedAt: utcPtr(facts.TermsAcceptedAt),
		},
		BidLimit: money.FromMinorPtr(facts.BidLimitMinor, row.Currency),
	}
	if standing.AliasNo > 0 {
		alias := lotview.Alias(int(standing.AliasNo))
		status.MyAlias = &alias
	}
	if standing.BidCount > 0 {
		highest := money.FromMinor(standing.HighestMinor, row.Currency)
		status.MyHighestBid = &highest
	}
	return writeNoStore(w, http.StatusOK, status)
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	utc := t.UTC()
	return &utc
}

// bidCommandStatus is the contract's BidCommandStatus.
type bidCommandStatus struct {
	IdempotencyKey string          `json:"idempotency_key"`
	AuctionID      uuid.UUID       `json:"auction_id"`
	Status         string          `json:"status"`
	HTTPStatus     int             `json:"http_status"`
	RejectionCode  *string         `json:"rejection_code"`
	Amount         money.Amount    `json:"amount"`
	QuoteID        *uuid.UUID      `json:"quote_id"`
	DecidedAt      time.Time       `json:"decided_at"`
	AuctionVersion int64           `json:"auction_version"`
	Result         json.RawMessage `json:"result"`
	Rejection      json.RawMessage `json:"rejection"`
}

// getBidCommand handles GET /v1/me/bid-commands/{idempotency_key}: the stored
// outcome of a bid whose response was lost. The key is looked up for the caller's
// own account only, so another account's key is simply not found.
func (m *Module) getBidCommand(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	key := r.PathValue("idempotency_key")
	if err := validKey("idempotency_key", key); err != nil {
		return err
	}
	ctx := r.Context()
	q := store.New(m.deps.Pool)
	command, err := q.GetBidCommand(ctx, store.GetBidCommandParams{UserID: p.UserID, IdempotencyKey: key})
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound("bid command")
	}
	if err != nil {
		return fmt.Errorf("bidding: reading the bid command: %w", err)
	}
	auction, err := q.GetAuction(ctx, command.AuctionID)
	if err != nil {
		return fmt.Errorf("bidding: reading auction %s: %w", command.AuctionID, err)
	}
	status := bidCommandStatus{
		IdempotencyKey: key,
		AuctionID:      command.AuctionID,
		Status:         command.Status,
		HTTPStatus:     int(command.HttpStatus),
		RejectionCode:  command.RejectionCode,
		Amount:         money.FromMinor(command.AmountMinor, auction.Currency),
		QuoteID:        command.QuoteID,
		DecidedAt:      command.DecidedAt.UTC(),
		AuctionVersion: command.AuctionVersion,
		Result:         json.RawMessage("null"),
		Rejection:      json.RawMessage("null"),
	}
	if command.Status == commandAccepted {
		status.Result = json.RawMessage(command.Response)
	} else {
		status.Rejection = json.RawMessage(command.Response)
	}
	return writeNoStore(w, http.StatusOK, status)
}

// getAuctionState handles GET /v1/auctions/{auction_id}/state: the authoritative
// public snapshot, never cached.
func (m *Module) getAuctionState(w http.ResponseWriter, r *http.Request) error {
	auctionID, err := httpx.PathUUID(r, "auction_id")
	if err != nil {
		return err
	}
	state, err := m.lots.State(r.Context(), m.deps.Pool, auctionID)
	if err != nil {
		return err
	}
	return writeNoStore(w, http.StatusOK, state)
}

// listAuctionBids handles GET /v1/auctions/{auction_id}/bids: the public bid
// history, newest first, under aliases only.
func (m *Module) listAuctionBids(w http.ResponseWriter, r *http.Request) error {
	auctionID, err := httpx.PathUUID(r, "auction_id")
	if err != nil {
		return err
	}
	page, err := httpx.ParsePage(r, defaultPageSize, maxPageSize)
	if err != nil {
		return err
	}
	bids, total, err := m.lots.Bids(r.Context(), m.deps.Pool, auctionID, int(page.Limit()), int(page.Offset()))
	if err != nil {
		return err
	}
	return writeNoStore(w, http.StatusOK, httpx.NewList(bids, page.Info(int64(total))))
}
