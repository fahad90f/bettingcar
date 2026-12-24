package bidding

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/bidding/store"
	"github.com/fahad90f/bettingcar/internal/fees"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/audit"
	"github.com/fahad90f/bettingcar/internal/platform/authn"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/jobs"
	"github.com/fahad90f/bettingcar/internal/platform/market"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/notify"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

const (
	// The NOTIFY payload of auction_events and the hub topic of one auction
	// (docs/ARCHITECTURE.md section 10, "Live channels").
	auctionTopicPrefix = "auction:"

	// Purposes of the keyed hashes stored with a bid. They are compared for abuse
	// review and never shown; a purpose of their own keeps them from matching any
	// other blind index.
	purposeBidAddress = "bid_address"
	purposeBidDevice  = "bid_device"

	// Standing values of the user stream's bid_standing event: the contract's
	// MyBidStanding.
	standingLeading      = "leading"
	standingOutbid       = "outbid"
	standingWon          = "won"
	standingLost         = "lost"
	standingClosedUnsold = "closed_unsold"
	standingCancelled    = "cancelled"

	commandAccepted = "accepted"
	commandRejected = "rejected"

	jobAnalyseBid = "bidding.analyse_bid"
)

// Auction event types, as stored in auction_events.type.
const (
	eventPublished   = "published"
	eventStarted     = "started"
	eventBidAccepted = "bid_accepted"
	eventClosed      = "closed"
	eventCancelled   = "cancelled"
)

// placeBidInput is the contract's PlaceBidInput.
type placeBidInput struct {
	QuoteID string `json:"quote_id"`
	Amount  string `json:"amount"`
}

// placeBidResult is the contract's PlaceBidResult.
type placeBidResult struct {
	Status         string               `json:"status"`
	Bid            lotview.PublicBid    `json:"bid"`
	State          lotview.AuctionState `json:"state"`
	Extended       bool                 `json:"extended"`
	PreviousEndsAt time.Time            `json:"previous_ends_at"`
}

// storedOutcome is the answer to a confirmed bid action as bid_commands holds it:
// the first response and every replay are written from it.
type storedOutcome struct {
	status int
	body   []byte
	// code is the rejection code, empty for an accepted bid.
	code string
}

// origin is where a request came from, for the audit entry and the keyed hashes
// kept for abuse review.
type origin struct {
	ip        netip.Addr
	userAgent string
	requestID string
}

func originOf(r *http.Request) origin {
	return origin{
		ip:        httpx.ClientIPFrom(r.Context()),
		userAgent: r.UserAgent(),
		requestID: httpx.RequestIDFrom(r.Context()),
	}
}

// placeBid handles POST /v1/auctions/{auction_id}/bids.
func (m *Module) placeBid(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	auctionID, err := httpx.PathUUID(r, "auction_id")
	if err != nil {
		return err
	}
	key, err := idempotencyKey(r)
	if err != nil {
		return err
	}
	var in placeBidInput
	if err := httpx.DecodeJSON(w, r, &in, maxBodyBytes); err != nil {
		return err
	}
	// The amount is parsed in the auction's own currency, and an auction that is
	// not public is not found, before anything is locked.
	currency, err := m.publicCurrency(r.Context(), auctionID)
	if err != nil {
		return err
	}
	var problems fieldErrors
	cmd := Command{
		UserID:      p.UserID,
		AuctionID:   auctionID,
		QuoteID:     problems.uuidField("quote_id", in.QuoteID),
		AmountMinor: problems.amount("amount", in.Amount, currency),
	}
	if err := problems.err(); err != nil {
		return err
	}

	outcome, err := m.decideBid(r, cmd, key)
	if err != nil {
		return err
	}
	return writeOutcome(w, outcome)
}

// writeOutcome sends a stored outcome exactly as it is stored.
func writeOutcome(w http.ResponseWriter, outcome storedOutcome) error {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Type", "application/json")
	if outcome.status >= http.StatusBadRequest {
		h.Set("Content-Type", "application/problem+json")
		h.Set("X-Content-Type-Options", "nosniff")
	}
	w.WriteHeader(outcome.status)
	_, _ = w.Write(append(outcome.body, '\n'))
	return nil
}

// publicCurrency returns the currency of a published auction, or the contract's
// 404 for one that does not exist or is still a draft.
func (m *Module) publicCurrency(ctx context.Context, auctionID uuid.UUID) (string, error) {
	row, err := store.New(m.deps.Pool).GetAuction(ctx, auctionID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !isPublic(row.Status, row.PublishedAt)) {
		return "", apperr.NotFound("auction")
	}
	if err != nil {
		return "", fmt.Errorf("bidding: reading auction %s: %w", auctionID, err)
	}
	return row.Currency, nil
}

// isPublic reports whether an auction has ever been published. A draft, and a
// draft that was cancelled, are not public: they answer "not found".
func isPublic(status string, publishedAt *time.Time) bool {
	return status != statusDraft && publishedAt != nil
}

// requestHash identifies what was confirmed under an idempotency key: the auction,
// the quote and the amount. Two spellings of one amount hash alike.
func requestHash(cmd Command) []byte {
	h := sha256.New()
	h.Write([]byte("alder bid command v1\x00"))
	h.Write(cmd.AuctionID[:])
	h.Write(cmd.QuoteID[:])
	var amount [8]byte
	binary.BigEndian.PutUint64(amount[:], uint64(cmd.AmountMinor))
	h.Write(amount[:])
	return h.Sum(nil)
}

// decideBid is the bid transaction of docs/ARCHITECTURE.md section 5.2. In one
// PostgreSQL transaction it
//
//  1. resolves the idempotency key: the same key with the same request returns the
//     stored outcome whatever has happened to the auction since, and the same key
//     with another request is refused, both before any state is looked at;
//  2. locks the auction row;
//  3. holds the bidder's account and approval, so that a suspension is either
//     seen by the decision or waits for it;
//  4. samples the database clock, which is the decision time;
//  5. decides (Decide), from rows read under the locks;
//  6. writes the bid, the auction row, the command outcome, the event, the jobs
//     and the notifications, or for a rejection the command outcome alone.
//
// Locks are taken in one order everywhere in this package: the auction, then
// accounts, by id when there are several. A transaction that locks accounts first
// must not touch an auction afterwards.
//
// It returns after the commit. The caller answers from what was stored.
func (m *Module) decideBid(r *http.Request, cmd Command, key string) (storedOutcome, error) {
	ctx := r.Context()
	from := originOf(r)
	hash := requestHash(cmd)

	var outcome storedOutcome
	err := pg.InTx(ctx, m.deps.Pool, func(tx pgx.Tx) error {
		q := store.New(tx)

		// Requests that carry the same key queue here, so the second one finds
		// what the first one stored.
		if err := q.LockIdempotencyKey(ctx, store.LockIdempotencyKeyParams{UserID: cmd.UserID, IdempotencyKey: key}); err != nil {
			return fmt.Errorf("bidding: serialising the idempotency key: %w", err)
		}
		prior, err := q.GetBidCommand(ctx, store.GetBidCommandParams{UserID: cmd.UserID, IdempotencyKey: key})
		switch {
		case err == nil:
			if string(prior.RequestHash) != string(hash) {
				return rejectionProblem(reject(RejectKeyReused), rejectionContext{})
			}
			outcome = storedOutcome{status: int(prior.HttpStatus), body: []byte(prior.Response)}
			if prior.RejectionCode != nil {
				outcome.code = *prior.RejectionCode
				noteProblemCode(r, outcome.code, outcome.status)
			}
			return nil
		case !errors.Is(err, pgx.ErrNoRows):
			return fmt.Errorf("bidding: reading the bid command: %w", err)
		}

		row, err := q.LockAuction(ctx, cmd.AuctionID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !isPublic(row.Status, row.PublishedAt)) {
			return apperr.NotFound("auction")
		}
		if err != nil {
			return fmt.Errorf("bidding: locking auction %s: %w", cmd.AuctionID, err)
		}
		if _, err := q.HoldBidder(ctx, cmd.UserID); err != nil {
			return fmt.Errorf("bidding: holding the bidder's account: %w", err)
		}
		at, err := pg.ClockNow(ctx, tx)
		if err != nil {
			return err
		}

		auction := auctionFromRow(row)
		bidder, limit, err := m.bidderFacts(ctx, q, auction, cmd.UserID)
		if err != nil {
			return err
		}
		quote, quoteMin, err := loadQuote(ctx, q, cmd.QuoteID)
		if err != nil {
			return err
		}
		schedule, err := m.feeSchedule(ctx, tx, row.FeeScheduleID)
		if err != nil {
			return err
		}

		decision := Decide(Input{Auction: auction, Bidder: bidder, Quote: quote, Command: cmd, Schedule: schedule, At: at})
		if decision.Accepted() {
			outcome, err = m.acceptBid(ctx, tx, row, cmd, key, hash, decision.Accept, from)
			return err
		}
		outcome, err = m.rejectBid(r, tx, row, cmd, key, hash, decision, at, from,
			rejectionContext{auction: auction, quoteMinMinor: quoteMin, bidLimitMinor: limit})
		return err
	})
	if err != nil {
		return storedOutcome{}, err
	}
	return outcome, nil
}

// auctionFromRow turns the locked row into the decision's view of it.
func auctionFromRow(row store.LockAuctionRow) Auction {
	return Auction{
		ID:              row.ID,
		Status:          row.Status,
		SellerUserID:    row.SellerUserID,
		Currency:        row.Currency,
		OpeningMinor:    row.OpeningMinor,
		IncrementMinor:  row.IncrementMinor,
		BidUnitMinor:    int64(row.BidUnitMinor),
		StartsAt:        row.StartsAt,
		EndsAt:          row.EndsAt,
		ExtensionWindow: time.Duration(row.ExtensionWindowSeconds) * time.Second,
		Extension:       time.Duration(row.ExtensionSeconds) * time.Second,
		ExtensionCount:  row.ExtensionCount,
		CurrentBidMinor: row.CurrentBidMinor,
		LeaderUserID:    row.LeaderUserID,
		BidCount:        row.BidCount,
		Version:         row.Version,
		FeeScheduleID:   row.FeeScheduleID,
		TermsVersionID:  row.TermsVersionID,
	}
}

// bidderFacts reads what decides the account's eligibility on this lot. An account
// that is no longer active has no valid session either, so it is answered as one
// that is not signed in, and nothing is stored for it.
func (m *Module) bidderFacts(ctx context.Context, q *store.Queries, a Auction, userID uuid.UUID) (Bidder, *int64, error) {
	facts, err := q.GetBidderFacts(ctx, store.GetBidderFactsParams{
		SellerUserID:   a.SellerUserID,
		TermsVersionID: a.TermsVersionID,
		UserID:         userID,
	})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && facts.Status != authn.StatusActive) {
		return Bidder{}, nil, apperr.Unauthenticated()
	}
	if err != nil {
		return Bidder{}, nil, fmt.Errorf("bidding: reading the bidder's standing: %w", err)
	}
	bidder := Bidder{
		UserID:        userID,
		EmailVerified: facts.EmailVerified,
		PhoneVerified: facts.PhoneVerified,
		IsStaff:       facts.IsStaff,
		OnSellerTeam:  facts.OnSellerTeam,
		TermsAccepted: facts.TermsAcceptedAt != nil,
		BidLimitMinor: facts.BidLimitMinor,
	}
	if facts.BidderStatus != nil {
		bidder.ApprovalStatus = *facts.BidderStatus
	}
	return bidder, facts.BidLimitMinor, nil
}

// loadQuote reads the quote a command names. An unknown id is not an error: the
// decision answers it with quote_mismatch.
func loadQuote(ctx context.Context, q *store.Queries, id uuid.UUID) (*Quote, *int64, error) {
	row, err := q.GetBidQuote(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("bidding: reading quote %s: %w", id, err)
	}
	quote := &Quote{
		ID:             row.ID,
		UserID:         row.UserID,
		AuctionID:      row.AuctionID,
		AmountMinor:    row.AmountMinor,
		Currency:       row.Currency,
		BuyerFeeMinor:  row.BuyerFeeMinor,
		BuyerTaxMinor:  row.BuyerTaxMinor,
		TotalMinor:     row.TotalMinor,
		FeeScheduleID:  row.FeeScheduleID,
		TermsVersionID: row.TermsVersionID,
		AuctionVersion: row.AuctionVersion,
		ExpiresAt:      row.ExpiresAt,
		Consumed:       row.ConsumedAt != nil,
	}
	minRequired := row.MinRequiredMinor
	return quote, &minRequired, nil
}

// feeSchedule returns the fee schedule an auction was published with. A published
// schedule never changes, so each is read once per process.
func (m *Module) feeSchedule(ctx context.Context, db pg.DBTX, id *uuid.UUID) (fees.Schedule, error) {
	if id == nil {
		return fees.Schedule{}, errors.New("bidding: a published auction has no fee schedule")
	}
	if cached, ok := m.schedules.Load(*id); ok {
		return cached.(fees.Schedule), nil
	}
	schedule, err := market.FeeScheduleByID(ctx, db, *id)
	if err != nil {
		return fees.Schedule{}, fmt.Errorf("bidding: %w", err)
	}
	m.schedules.Store(*id, schedule)
	return schedule, nil
}

// buyerTerms returns the buyer terms version an auction was published with, read
// once per process like the fee schedule.
func (m *Module) buyerTerms(ctx context.Context, db pg.DBTX, id *uuid.UUID) (market.Terms, error) {
	if id == nil {
		return market.Terms{}, errors.New("bidding: a published auction has no buyer terms")
	}
	if cached, ok := m.terms.Load(*id); ok {
		return cached.(market.Terms), nil
	}
	terms, err := market.TermsByID(ctx, db, *id)
	if err != nil {
		return market.Terms{}, fmt.Errorf("bidding: %w", err)
	}
	// The text is not needed to name a version, and a cache should not hold it.
	terms.BodyMarkdown = ""
	m.terms.Store(*id, terms)
	return terms, nil
}

// stateIn reads the public state inside a transaction, where it shows what the
// transaction has written. The view evaluates the phase at the transaction's
// start, which a wait for the row lock leaves behind; the phase is brought up to
// the state's own server_time, by the rule the contract gives clients.
func (m *Module) stateIn(ctx context.Context, tx pg.DBTX, auctionID uuid.UUID) (lotview.AuctionState, error) {
	state, err := m.lots.State(ctx, tx, auctionID)
	if err != nil {
		return lotview.AuctionState{}, err
	}
	if state.Phase == lotview.PhaseUpcoming && !state.ServerTime.Before(state.StartsAt) {
		state.Phase = lotview.PhaseLive
	}
	if state.Phase == lotview.PhaseLive && !state.ServerTime.Before(state.EndsAt) {
		state.Phase = lotview.PhaseConfirming
	}
	return state, nil
}

// acceptBid appends the bid and everything that follows from it. The order is the
// order of section 5.2: the bid, the auction row, the command outcome, the event,
// the jobs, the notifications.
func (m *Module) acceptBid(ctx context.Context, tx pgx.Tx, row store.LockAuctionRow, cmd Command, key string, hash []byte,
	acc *Acceptance, from origin) (storedOutcome, error) {
	q := store.New(tx)
	aliasNo, err := q.RegisterBidder(ctx, store.RegisterBidderParams{AuctionID: row.ID, UserID: cmd.UserID})
	if err != nil {
		return storedOutcome{}, fmt.Errorf("bidding: registering the bidder's alias: %w", err)
	}
	if row.TermsVersionID == nil {
		return storedOutcome{}, errors.New("bidding: a published auction has no buyer terms")
	}
	bidID, err := q.InsertBid(ctx, store.InsertBidParams{
		AuctionID:      row.ID,
		BidderUserID:   cmd.UserID,
		AliasNo:        aliasNo,
		Seq:            acc.Seq,
		AmountMinor:    cmd.AmountMinor,
		Currency:       row.Currency,
		AcceptedAt:     acc.AcceptedAt,
		EndsAtBefore:   acc.EndsAtBefore,
		EndsAtAfter:    acc.EndsAtAfter,
		TermsVersionID: *row.TermsVersionID,
		QuoteID:        &cmd.QuoteID,
		IPHash:         m.addressHash(from.ip),
		UserAgentHash:  m.deviceHash(from.userAgent),
	})
	if err != nil {
		// The ledger's own guard disagreed with the decision. That is a fault
		// here, not something to tell the bidder as a rejection.
		return storedOutcome{}, fmt.Errorf("bidding: appending the bid: %w", err)
	}
	leader := cmd.UserID
	err = q.ApplyBid(ctx, store.ApplyBidParams{
		ID:              row.ID,
		CurrentBidMinor: &acc.CurrentBidMinor,
		CurrentBidID:    &bidID,
		LeaderUserID:    &leader,
		BidCount:        acc.BidCount,
		Version:         acc.Version,
		EndsAt:          acc.EndsAtAfter,
		ExtensionCount:  acc.ExtensionCount,
	})
	if err != nil {
		return storedOutcome{}, fmt.Errorf("bidding: updating the auction: %w", err)
	}
	if err := q.ConsumeBidQuote(ctx, store.ConsumeBidQuoteParams{ID: cmd.QuoteID, ConsumedAt: &acc.AcceptedAt}); err != nil {
		return storedOutcome{}, fmt.Errorf("bidding: consuming the quote: %w", err)
	}

	state, err := m.stateIn(ctx, tx, row.ID)
	if err != nil {
		return storedOutcome{}, err
	}
	body, err := json.Marshal(placeBidResult{
		Status: commandAccepted,
		Bid: lotview.PublicBid{
			Seq:        int(acc.Seq),
			Alias:      lotview.Alias(int(aliasNo)),
			Amount:     money.FromMinor(cmd.AmountMinor, row.Currency),
			AcceptedAt: acc.AcceptedAt.UTC(),
			Extended:   acc.Extended,
		},
		State:          state,
		Extended:       acc.Extended,
		PreviousEndsAt: acc.EndsAtBefore.UTC(),
	})
	if err != nil {
		return storedOutcome{}, fmt.Errorf("bidding: encoding the bid result: %w", err)
	}
	stored, err := q.InsertBidCommand(ctx, store.InsertBidCommandParams{
		UserID:         cmd.UserID,
		IdempotencyKey: key,
		AuctionID:      row.ID,
		RequestHash:    hash,
		QuoteID:        &cmd.QuoteID,
		AmountMinor:    cmd.AmountMinor,
		Status:         commandAccepted,
		HttpStatus:     http.StatusCreated,
		Response:       body,
		BidID:          &bidID,
		DecidedAt:      acc.AcceptedAt,
		AuctionVersion: acc.Version,
	})
	if err != nil {
		return storedOutcome{}, fmt.Errorf("bidding: storing the bid command: %w", err)
	}
	if err := m.recordEvent(ctx, tx, row.ID, acc.Version, eventBidAccepted, state); err != nil {
		return storedOutcome{}, err
	}

	// The person who led until now is told, by notification and on their own
	// stream; the new leader's stream hears that they lead.
	lot := lotNaming{LotNumber: int(row.LotNumber), Slug: row.Slug}
	if row.LeaderUserID != nil {
		if lot, err = m.lotNaming(ctx, q, row.ID); err != nil {
			return storedOutcome{}, err
		}
		err = notify.Enqueue(ctx, tx, notify.Notice{
			UserID:    *row.LeaderUserID,
			Type:      notify.Outbid,
			DedupeKey: versionKey(row.ID, acc.Version),
			Link:      lot.path(),
			Data: map[string]any{
				"auction_id":        row.ID,
				"lot_number":        lot.LotNumber,
				"lot_title":         lot.Title,
				"current_bid_minor": cmd.AmountMinor,
				"currency":          row.Currency,
				"ends_at":           acc.EndsAtAfter.UTC().Format(time.RFC3339Nano),
			},
		})
		if err != nil {
			return storedOutcome{}, fmt.Errorf("bidding: %w", err)
		}
		if err := m.notifyStanding(ctx, q, *row.LeaderUserID, row.ID, lot.LotNumber, standingOutbid, acc.Version); err != nil {
			return storedOutcome{}, err
		}
	}
	if err := m.notifyStanding(ctx, q, cmd.UserID, row.ID, lot.LotNumber, standingLeading, acc.Version); err != nil {
		return storedOutcome{}, err
	}
	if _, err := jobs.Enqueue(ctx, tx, jobAnalyseBid, analyseBidJob{BidID: bidID},
		jobs.DedupeKey(jobAnalyseBid+":"+bidID.String())); err != nil {
		return storedOutcome{}, fmt.Errorf("bidding: %w", err)
	}
	err = audit.Record(ctx, tx, audit.Entry{
		ActorUserID: &cmd.UserID,
		ActorKind:   audit.ActorUser,
		Action:      audit.ActionBidAccepted,
		TargetType:  audit.TargetBid,
		TargetID:    bidID.String(),
		Metadata: map[string]any{
			"auction_id":      row.ID.String(),
			"seq":             acc.Seq,
			"amount_minor":    cmd.AmountMinor,
			"currency":        row.Currency,
			"extended":        acc.Extended,
			"auction_version": acc.Version,
		},
		RequestID: from.requestID,
		IP:        from.ip,
	})
	if err != nil {
		return storedOutcome{}, fmt.Errorf("bidding: %w", err)
	}
	return storedOutcome{status: http.StatusCreated, body: []byte(stored)}, nil
}

// rejectBid stores the outcome of a bid that was refused under the lock, so that a
// retry with the same key gets the same answer. It writes no bid and leaves the
// auction row exactly as it was: no extension, no new version, no event.
func (m *Module) rejectBid(r *http.Request, tx pgx.Tx, row store.LockAuctionRow, cmd Command, key string, hash []byte,
	decision Decision, at time.Time, from origin, c rejectionContext) (storedOutcome, error) {
	ctx := r.Context()
	q := store.New(tx)
	state, err := m.stateIn(ctx, tx, row.ID)
	if err != nil {
		return storedOutcome{}, err
	}
	c.state = &state
	problem := rejectionProblem(decision, c)
	code := string(decision.Rejection)

	stored, err := q.InsertBidCommand(ctx, store.InsertBidCommandParams{
		UserID:         cmd.UserID,
		IdempotencyKey: key,
		AuctionID:      row.ID,
		RequestHash:    hash,
		QuoteID:        &cmd.QuoteID,
		AmountMinor:    cmd.AmountMinor,
		Status:         commandRejected,
		RejectionCode:  &code,
		HttpStatus:     int32(problem.Status),
		Response:       renderProblem(r, problem),
		DecidedAt:      at,
		AuctionVersion: row.Version,
	})
	if err != nil {
		return storedOutcome{}, fmt.Errorf("bidding: storing the bid command: %w", err)
	}
	err = audit.Record(ctx, tx, audit.Entry{
		ActorUserID: &cmd.UserID,
		ActorKind:   audit.ActorUser,
		Action:      audit.ActionBidRejected,
		TargetType:  audit.TargetAuction,
		TargetID:    row.ID.String(),
		Metadata: map[string]any{
			"code":            code,
			"amount_minor":    cmd.AmountMinor,
			"currency":        row.Currency,
			"auction_version": row.Version,
		},
		RequestID: from.requestID,
		IP:        from.ip,
	})
	if err != nil {
		return storedOutcome{}, fmt.Errorf("bidding: %w", err)
	}
	return storedOutcome{status: problem.Status, body: []byte(stored), code: code}, nil
}

// auctionEventNote is the NOTIFY payload of the auction_events channel.
type auctionEventNote struct {
	AuctionID uuid.UUID `json:"auction_id"`
	Version   int64     `json:"version"`
}

// recordEvent writes the event row of a new auction version and announces it. The
// payload is the public state the change produced and nothing else; listeners
// hear the announcement when the transaction commits.
func (m *Module) recordEvent(ctx context.Context, tx pgx.Tx, auctionID uuid.UUID, version int64, eventType string,
	state lotview.AuctionState) error {
	payload, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("bidding: encoding the auction state: %w", err)
	}
	q := store.New(tx)
	err = q.InsertAuctionEvent(ctx, store.InsertAuctionEventParams{
		AuctionID: auctionID, Version: version, Type: eventType, Payload: payload,
	})
	if err != nil {
		return fmt.Errorf("bidding: recording the %s event: %w", eventType, err)
	}
	note, err := json.Marshal(auctionEventNote{AuctionID: auctionID, Version: version})
	if err != nil {
		return fmt.Errorf("bidding: encoding the event announcement: %w", err)
	}
	if err := q.NotifyAuctionEvent(ctx, string(note)); err != nil {
		return fmt.Errorf("bidding: announcing the %s event: %w", eventType, err)
	}
	return nil
}

// userEventNote is the NOTIFY payload of the user_events channel for a change in
// the caller's standing; data is the contract's UserStreamBidStanding.
type userEventNote struct {
	UserID uuid.UUID      `json:"user_id"`
	Event  string         `json:"event"`
	Data   standingChange `json:"data"`
}

type standingChange struct {
	AuctionID uuid.UUID `json:"auction_id"`
	LotNumber int       `json:"lot_number"`
	Standing  string    `json:"standing"`
	Version   int64     `json:"version"`
}

// notifyStanding tells one user's own stream where they now stand in an auction.
// It names nobody else and carries no price.
func (m *Module) notifyStanding(ctx context.Context, q *store.Queries, userID, auctionID uuid.UUID, lotNumber int,
	standing string, version int64) error {
	note, err := json.Marshal(userEventNote{
		UserID: userID,
		Event:  "bid_standing",
		Data:   standingChange{AuctionID: auctionID, LotNumber: lotNumber, Standing: standing, Version: version},
	})
	if err != nil {
		return fmt.Errorf("bidding: encoding the standing change: %w", err)
	}
	if err := q.NotifyUserEvent(ctx, string(note)); err != nil {
		return fmt.Errorf("bidding: announcing the standing change: %w", err)
	}
	return nil
}

// addressHash is the keyed hash of a client address, or nil when it is unknown.
func (m *Module) addressHash(ip netip.Addr) []byte {
	if !ip.IsValid() {
		return nil
	}
	return m.deps.Keyring.BlindIndex(purposeBidAddress, ip.Unmap().WithZone("").String())
}

// deviceHash is the keyed hash of what a client says it is, or nil when it says
// nothing. It is a description of a browser, not the identity of a device, and
// the checks that use it treat it so.
func (m *Module) deviceHash(userAgent string) []byte {
	if userAgent == "" {
		return nil
	}
	return m.deps.Keyring.BlindIndex(purposeBidDevice, cleanUserAgent(userAgent))
}

// lotNaming is what names a lot in a notification.
type lotNaming struct {
	LotNumber int
	Slug      string
	Title     string
	// unpublished marks a lot that never had a public page to link to.
	unpublished bool
}

func (l lotNaming) path() string { return lotview.CanonicalPath(l.LotNumber, l.Slug) }

func (m *Module) lotNaming(ctx context.Context, q *store.Queries, auctionID uuid.UUID) (lotNaming, error) {
	row, err := q.GetLotNaming(ctx, auctionID)
	if err != nil {
		return lotNaming{}, fmt.Errorf("bidding: reading the lot's name: %w", err)
	}
	year := 0
	if row.ModelYear != nil {
		year = int(*row.ModelYear)
	}
	return lotNaming{
		LotNumber: int(row.LotNumber),
		Slug:      row.Slug,
		Title:     lotview.Title(year, deref(row.Make), deref(row.Model), deref(row.Trim)),
	}, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
