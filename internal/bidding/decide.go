package bidding

import (
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/fees"
)

// This file is the whole rule book of a bid, as pure functions. Decide answers
// "is this bid accepted, and what does the auction look like afterwards" from
// values alone: the auction row as it was locked, what the database says about the
// bidder, the quote, the command and the decision time. It reads no clock, no
// database and no configuration, so every boundary can be tested to the
// microsecond, and nothing a client or an operator sends can move the time a
// decision is made at: the only caller passes clock_timestamp(), sampled after the
// row lock.

// RejectionCode says why a bid, or the quote for one, was refused. The values are
// the contract's BidRejectionCode.
type RejectionCode string

const (
	RejectNotStarted      RejectionCode = "auction_not_started"
	RejectClosed          RejectionCode = "auction_closed"
	RejectCancelled       RejectionCode = "auction_cancelled"
	RejectNotEligible     RejectionCode = "not_eligible"
	RejectAlreadyLeading  RejectionCode = "already_leading"
	RejectQuoteExpired    RejectionCode = "quote_expired"
	RejectQuoteStale      RejectionCode = "quote_stale"
	RejectQuoteMismatch   RejectionCode = "quote_mismatch"
	RejectBidTooLow       RejectionCode = "bid_too_low"
	RejectInvalidAmount   RejectionCode = "invalid_amount"
	RejectBidLimit        RejectionCode = "bid_limit_exceeded"
	RejectDepositRequired RejectionCode = "deposit_required"
	RejectKeyReused       RejectionCode = "idempotency_key_reused"
)

// BlockerCode says why an account may not bid on a lot. The values are the
// contract's BidBlockerCode.
type BlockerCode string

const (
	BlockEmailUnverified   BlockerCode = "email_unverified"
	BlockPhoneUnverified   BlockerCode = "phone_unverified"
	BlockApprovalRequired  BlockerCode = "bidder_approval_required"
	BlockApprovalPending   BlockerCode = "bidder_approval_pending"
	BlockApprovalRejected  BlockerCode = "bidder_approval_rejected"
	BlockApprovalSuspended BlockerCode = "bidder_approval_suspended"
	BlockOwnLot            BlockerCode = "own_lot"
	BlockSellerTeam        BlockerCode = "seller_team"
	BlockStaffAccount      BlockerCode = "staff_account"
	BlockAuctionNotOpen    BlockerCode = "auction_not_open"
	BlockDepositRequired   BlockerCode = "deposit_required"
)

// Auction statuses, as stored in auctions.status.
const (
	statusDraft     = "draft"
	statusScheduled = "scheduled"
	statusLive      = "live"
	statusClosed    = "closed"
	statusCancelled = "cancelled"
)

// Bidder approval statuses, as stored in bidder_profiles.status.
const (
	bidderDraft     = "draft"
	bidderPending   = "pending"
	bidderApproved  = "approved"
	bidderRejected  = "rejected"
	bidderSuspended = "suspended"
)

// Auction is the auction row a decision is made against: the columns that decide
// a bid, as they were read under the row lock. The reserve is not among them.
type Auction struct {
	ID              uuid.UUID
	Status          string
	SellerUserID    uuid.UUID
	Currency        string
	OpeningMinor    int64
	IncrementMinor  int64
	BidUnitMinor    int64
	StartsAt        time.Time
	EndsAt          time.Time
	ExtensionWindow time.Duration
	Extension       time.Duration
	ExtensionCount  int32
	CurrentBidMinor *int64
	LeaderUserID    *uuid.UUID
	BidCount        int32
	Version         int64
	FeeScheduleID   *uuid.UUID
	TermsVersionID  *uuid.UUID
}

// MinNextBid is the lowest amount the next bid may be: the opening bid before the
// first bid, and the current bid plus the increment after it.
func (a Auction) MinNextBid() int64 {
	if a.BidCount == 0 || a.CurrentBidMinor == nil {
		return a.OpeningMinor
	}
	return *a.CurrentBidMinor + a.IncrementMinor
}

// Bidder is what the database says about the account that wants to bid, on this
// lot, at decision time.
type Bidder struct {
	UserID        uuid.UUID
	EmailVerified bool
	PhoneVerified bool
	// ApprovalStatus is the status of the bidder profile; empty when the account
	// has never started one.
	ApprovalStatus string
	IsStaff        bool
	OnSellerTeam   bool
	// TermsAccepted says whether the account accepted the buyer terms version
	// the auction was published with.
	TermsAccepted bool
	// BidLimitMinor is the personal bid limit staff set, if any.
	BidLimitMinor *int64
}

// Quote is the stored review quote a command refers to.
type Quote struct {
	ID             uuid.UUID
	UserID         uuid.UUID
	AuctionID      uuid.UUID
	AmountMinor    int64
	Currency       string
	BuyerFeeMinor  int64
	BuyerTaxMinor  int64
	TotalMinor     int64
	FeeScheduleID  uuid.UUID
	TermsVersionID uuid.UUID
	AuctionVersion int64
	ExpiresAt      time.Time
	Consumed       bool
}

// Command is what the buyer confirmed: this amount, as priced by this quote.
type Command struct {
	UserID      uuid.UUID
	AuctionID   uuid.UUID
	QuoteID     uuid.UUID
	AmountMinor int64
}

// Input is everything a decision depends on.
type Input struct {
	Auction Auction
	Bidder  Bidder
	// Quote is nil when no quote has the id the command names.
	Quote   *Quote
	Command Command
	// Schedule is the fee schedule frozen on the auction, with which the quote's
	// figures are computed again.
	Schedule fees.Schedule
	// At is the decision time: the database clock, sampled after the row lock.
	At time.Time
}

// Acceptance is the bid to append and the auction row it produces.
type Acceptance struct {
	Seq          int32
	AcceptedAt   time.Time
	EndsAtBefore time.Time
	EndsAtAfter  time.Time
	// Extended is true exactly when the bid moved the deadline.
	Extended bool

	CurrentBidMinor int64
	BidCount        int32
	Version         int64
	ExtensionCount  int32
}

// Decision is the outcome of Decide: an acceptance, or a rejection code with the
// blockers that explain a not_eligible or deposit_required rejection.
type Decision struct {
	Accept    *Acceptance
	Rejection RejectionCode
	Blockers  []BlockerCode
}

// Accepted reports whether the bid is to be appended.
func (d Decision) Accepted() bool { return d.Accept != nil }

func reject(code RejectionCode, blockers ...BlockerCode) Decision {
	return Decision{Rejection: code, Blockers: blockers}
}

// Decide applies the rules of a bid in the order the engine documents them:
// the bidding window, who is bidding, the quote, the price. The first rule that
// fails names the rejection. Nothing is extended, counted or versioned for a
// rejection: only an Acceptance carries a new state.
func Decide(in Input) Decision {
	if d, ok := checkWindow(in.Auction, in.At); !ok {
		return d
	}
	if d, ok := checkBidder(in.Auction, in.Bidder, in.Command.AmountMinor, in.Schedule); !ok {
		return d
	}
	if d, ok := checkQuote(in); !ok {
		return d
	}
	if d, ok := checkPrice(in.Auction, in.Command.AmountMinor); !ok {
		return d
	}
	return Decision{Accept: accept(in.Auction, in.Command.AmountMinor, in.At)}
}

// Quotable applies every rule of Decide that does not need a quote. A quote is
// issued only when it says yes, so a buyer never reviews a quote they could not
// use. Terms are not checked here: the request for a quote is where they are
// accepted.
func Quotable(a Auction, bidder Bidder, amountMinor int64, schedule fees.Schedule, at time.Time) Decision {
	if d, ok := checkWindow(a, at); !ok {
		return d
	}
	if d, ok := checkBidder(a, bidder, amountMinor, schedule); !ok {
		return d
	}
	if d, ok := checkPrice(a, amountMinor); !ok {
		return d
	}
	return Decision{}
}

// checkWindow is the rule "starts_at <= decision time < ends_at" on an auction
// that is published and has no outcome. A bid at exactly the deadline is late.
func checkWindow(a Auction, at time.Time) (Decision, bool) {
	switch a.Status {
	case statusCancelled:
		return reject(RejectCancelled), false
	case statusClosed:
		return reject(RejectClosed), false
	case statusScheduled, statusLive:
	default:
		// A draft has no bidding window at all. The engine answers "not found"
		// for one before it gets here; this is the rule should it ever arrive.
		return reject(RejectNotStarted), false
	}
	if at.Before(a.StartsAt) {
		return reject(RejectNotStarted), false
	}
	if !at.Before(a.EndsAt) {
		return reject(RejectClosed), false
	}
	return Decision{}, true
}

// Blockers lists what stands between an account and bidding on this lot, in the
// order they are shown. An empty list means the account may bid.
func Blockers(a Auction, b Bidder) []BlockerCode {
	var blockers []BlockerCode
	if !b.EmailVerified {
		blockers = append(blockers, BlockEmailUnverified)
	}
	if !b.PhoneVerified {
		blockers = append(blockers, BlockPhoneUnverified)
	}
	// A staff account is never approved to bid, so telling it to apply would
	// send it nowhere: the staff blocker says all there is to say.
	if !b.IsStaff {
		switch b.ApprovalStatus {
		case bidderApproved:
		case bidderPending:
			blockers = append(blockers, BlockApprovalPending)
		case bidderRejected:
			blockers = append(blockers, BlockApprovalRejected)
		case bidderSuspended:
			blockers = append(blockers, BlockApprovalSuspended)
		default:
			blockers = append(blockers, BlockApprovalRequired)
		}
	}
	if b.UserID == a.SellerUserID {
		blockers = append(blockers, BlockOwnLot)
	}
	if b.OnSellerTeam {
		blockers = append(blockers, BlockSellerTeam)
	}
	if b.IsStaff {
		blockers = append(blockers, BlockStaffAccount)
	}
	return blockers
}

// checkBidder is the eligibility rule: an approved, verified account that is not
// staff, not the seller and not on the seller's team, that is not already leading,
// stays within its personal limit and holds a deposit when the schedule asks for
// one.
func checkBidder(a Auction, b Bidder, amountMinor int64, schedule fees.Schedule) (Decision, bool) {
	if blockers := Blockers(a, b); len(blockers) > 0 {
		return reject(RejectNotEligible, blockers...), false
	}
	if a.LeaderUserID != nil && *a.LeaderUserID == b.UserID {
		return reject(RejectAlreadyLeading), false
	}
	if b.BidLimitMinor != nil && amountMinor > *b.BidLimitMinor {
		return reject(RejectBidLimit), false
	}
	// Nothing in this version can hold a deposit, so a schedule that requires
	// one is a schedule nobody can bid under.
	if schedule.DepositEnabled {
		return reject(RejectDepositRequired, BlockDepositRequired), false
	}
	return Decision{}, true
}

// checkQuote verifies the quote again at confirmation: it must be the caller's
// own unused quote for this auction and amount, unexpired, priced as the frozen
// fee schedule prices the amount now, under the terms the auction was published
// with, and issued at the version the auction still has.
func checkQuote(in Input) (Decision, bool) {
	q, a, cmd := in.Quote, in.Auction, in.Command
	if q == nil || q.ID != cmd.QuoteID || q.UserID != cmd.UserID || q.AuctionID != cmd.AuctionID ||
		q.AuctionID != a.ID || q.AmountMinor != cmd.AmountMinor || q.Currency != a.Currency || q.Consumed {
		return reject(RejectQuoteMismatch), false
	}
	if !in.At.Before(q.ExpiresAt) {
		return reject(RejectQuoteExpired), false
	}
	if a.FeeScheduleID == nil || q.FeeScheduleID != *a.FeeScheduleID ||
		a.TermsVersionID == nil || q.TermsVersionID != *a.TermsVersionID || !in.Bidder.TermsAccepted {
		return reject(RejectQuoteMismatch), false
	}
	breakdown, err := fees.Buyer(in.Schedule, cmd.AmountMinor)
	if err != nil || in.Schedule.ID != q.FeeScheduleID ||
		breakdown.FeeMinor != q.BuyerFeeMinor || breakdown.TaxMinor != q.BuyerTaxMinor || breakdown.TotalMinor != q.TotalMinor {
		return reject(RejectQuoteMismatch), false
	}
	if q.AuctionVersion != a.Version {
		return reject(RejectQuoteStale), false
	}
	return Decision{}, true
}

// checkPrice is the ascending-bid rule: a whole number of bid units, at least the
// opening bid for the first bid and at least the current bid plus the increment
// for every later one.
func checkPrice(a Auction, amountMinor int64) (Decision, bool) {
	if amountMinor <= 0 || a.BidUnitMinor <= 0 || amountMinor%a.BidUnitMinor != 0 {
		return reject(RejectInvalidAmount), false
	}
	if amountMinor < a.MinNextBid() {
		return reject(RejectBidTooLow), false
	}
	return Decision{}, true
}

// accept builds the bid and the auction row after it. A bid accepted with the
// extension window or less remaining moves the deadline to the later of the
// existing deadline and the decision time plus the extension; any other bid leaves
// it where it was. The deadline never moves earlier.
func accept(a Auction, amountMinor int64, at time.Time) *Acceptance {
	acc := &Acceptance{
		Seq:             a.BidCount + 1,
		AcceptedAt:      at,
		EndsAtBefore:    a.EndsAt,
		EndsAtAfter:     a.EndsAt,
		CurrentBidMinor: amountMinor,
		BidCount:        a.BidCount + 1,
		Version:         a.Version + 1,
		ExtensionCount:  a.ExtensionCount,
	}
	if a.EndsAt.Sub(at) <= a.ExtensionWindow {
		if extended := at.Add(a.Extension); extended.After(a.EndsAt) {
			acc.EndsAtAfter = extended
			acc.Extended = true
			acc.ExtensionCount++
		}
	}
	return acc
}

// Outcome results, as stored in auction_outcomes.result.
const (
	resultSold                = "sold"
	resultUnsoldNoBids        = "unsold_no_bids"
	resultUnsoldReserveNotMet = "unsold_reserve_not_met"
	resultCancelled           = "cancelled"
)

// OutcomeOf derives the result of an auction whose deadline has passed from its
// ledger: no bids, a highest bid below the reserve, or a sale to the highest
// bid. Nobody chooses it, and the database checks the same derivation again.
func OutcomeOf(bidCount int32, currentBidMinor, reserveMinor *int64) string {
	switch {
	case bidCount == 0 || currentBidMinor == nil:
		return resultUnsoldNoBids
	case reserveMinor != nil && *currentBidMinor < *reserveMinor:
		return resultUnsoldReserveNotMet
	default:
		return resultSold
	}
}
