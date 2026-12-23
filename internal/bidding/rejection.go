package bidding

import (
	"bytes"
	"net/http"
	"strings"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/apperr"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/money"
)

// Problem codes of this domain that are not bid rejections.
const (
	codeTermsAcceptanceRequired = "terms_acceptance_required"
	codeTermsVersionMismatch    = "terms_version_mismatch"
	codeAuctionExists           = "auction_exists"
	codeListingNotApproved      = "listing_not_approved"
	codeReserveMismatch         = "reserve_mismatch"
	codeAuctionNotDraft         = "auction_not_draft"
	codePublicationBlocked      = "publication_blocked"
	codeAuctionNotCancellable   = "auction_not_cancellable"
	codeApprovalAlreadyPending  = "approval_already_pending"
	codeResolutionNotApplicable = "resolution_not_applicable"
	codeResolutionBlocked       = "resolution_blocked"
)

// Extra members of a BidRejection problem document.
const (
	extraState      = "state"
	extraMinNextBid = "min_next_bid"
	extraBlockers   = "blockers"
)

// rejectionStatus is the status each rejection code travels under, as the contract
// tabulates them for placeBid.
func rejectionStatus(code RejectionCode) int {
	switch code {
	case RejectNotEligible, RejectDepositRequired, RejectBidLimit:
		return http.StatusForbidden
	case RejectQuoteMismatch, RejectInvalidAmount, RejectKeyReused:
		return http.StatusUnprocessableEntity
	default:
		return http.StatusConflict
	}
}

// bidBlocker is the contract's BidBlocker.
type bidBlocker struct {
	Code       BlockerCode `json:"code"`
	Message    string      `json:"message"`
	ActionPath *string     `json:"action_path"`
}

// Where in the web application a caller resolves a blocker they can resolve.
const (
	pathVerifyEmail    = "/verify/email"
	pathVerifyContact  = "/verify/contact"
	pathBidderApproval = "/account/bidder-approval"
)

// describeBlocker puts a blocker into words and says where, if anywhere, the
// caller can do something about it.
func describeBlocker(code BlockerCode) bidBlocker {
	blocker := bidBlocker{Code: code}
	at := func(path string) *string { return &path }
	switch code {
	case BlockEmailUnverified:
		blocker.Message, blocker.ActionPath = "Verify your email address.", at(pathVerifyEmail)
	case BlockPhoneUnverified:
		blocker.Message, blocker.ActionPath = "Verify your mobile number.", at(pathVerifyContact)
	case BlockApprovalRequired:
		blocker.Message, blocker.ActionPath = "Complete bidder approval.", at(pathBidderApproval)
	case BlockApprovalPending:
		blocker.Message = "Your bidder approval is being reviewed."
	case BlockApprovalRejected:
		blocker.Message, blocker.ActionPath = "Your bidder approval was not accepted. Correct it and submit it again.", at(pathBidderApproval)
	case BlockApprovalSuspended:
		blocker.Message = "Your bidder approval has been suspended."
	case BlockOwnLot:
		blocker.Message = "You cannot bid on your own lot."
	case BlockSellerTeam:
		blocker.Message = "Accounts associated with the seller cannot bid on this lot."
	case BlockStaffAccount:
		blocker.Message = "Staff accounts cannot bid."
	case BlockAuctionNotOpen:
		blocker.Message = "Bidding is not open on this lot."
	case BlockDepositRequired:
		blocker.Message = "This lot requires a refundable deposit, which cannot be paid yet."
	default:
		blocker.Message = "This account cannot bid on this lot."
	}
	return blocker
}

func describeBlockers(codes []BlockerCode) []bidBlocker {
	blockers := make([]bidBlocker, 0, len(codes))
	for _, code := range codes {
		blockers = append(blockers, describeBlocker(code))
	}
	return blockers
}

// rejectionContext is what the wording of a rejection may draw on.
type rejectionContext struct {
	state *lotview.AuctionState
	// quoteMinMinor is the minimum the quote was issued against, when there is a
	// quote: it tells "another bid arrived" from any other change.
	quoteMinMinor *int64
	bidLimitMinor *int64
	auction       Auction
}

// rejectionProblem builds the BidRejection problem for a decision: the code under
// its status, a sentence a person can act on, and the extensions that let a client
// explain what happened without a second request. Nothing in it is private: the
// state is the public state, and the amounts are the public minimum.
func rejectionProblem(d Decision, c rejectionContext) *apperr.Error {
	currency := c.auction.Currency
	minNext := c.auction.MinNextBid()
	// Evaluated only for the codes that name an amount: a refusal made before
	// the auction was read has no currency to format one in.
	minimum := func() string {
		return "The minimum bid is now " + money.Display(minNext, currency) + "."
	}

	var detail string
	switch d.Rejection {
	case RejectNotStarted:
		detail = "Bidding on this lot has not opened yet."
	case RejectClosed:
		detail = "Bidding on this lot has ended."
	case RejectCancelled:
		detail = "This auction was cancelled."
	case RejectNotEligible:
		messages := make([]string, 0, len(d.Blockers))
		for _, blocker := range describeBlockers(d.Blockers) {
			messages = append(messages, blocker.Message)
		}
		detail = "You cannot bid on this lot. " + strings.Join(messages, " ")
	case RejectAlreadyLeading:
		detail = "You already hold the highest bid on this lot."
	case RejectQuoteExpired:
		detail = "The time to confirm this bid has run out. " + minimum()
	case RejectQuoteStale:
		detail = "The auction changed after your quote was issued. " + minimum()
		if c.quoteMinMinor != nil && minNext > *c.quoteMinMinor {
			detail = "Another bid was accepted after your quote was issued. " + minimum()
		}
	case RejectQuoteMismatch:
		detail = "This bid does not match a quote you can use. Review the bid again before confirming."
	case RejectBidTooLow:
		detail = "That amount is too low. " + minimum()
	case RejectInvalidAmount:
		detail = "Bids on this lot are whole multiples of " + money.Display(c.auction.BidUnitMinor, currency) + "."
	case RejectBidLimit:
		detail = "That amount is above your bid limit."
		if c.bidLimitMinor != nil {
			detail = "That amount is above your bid limit of " + money.Display(*c.bidLimitMinor, currency) + "."
		}
	case RejectDepositRequired:
		detail = "This lot requires a refundable deposit, which cannot be paid yet."
	case RejectKeyReused:
		detail = "The idempotency key was first used with a different quote or amount."
	}

	problem := apperr.New(string(d.Rejection), rejectionStatus(d.Rejection), detail)
	if c.state != nil && d.Rejection != RejectKeyReused {
		problem = problem.WithExtra(extraState, c.state)
	}
	switch d.Rejection {
	case RejectBidTooLow, RejectQuoteStale, RejectQuoteExpired:
		problem = problem.WithExtra(extraMinNextBid, money.FromMinor(minNext, currency))
	case RejectNotEligible, RejectDepositRequired:
		if len(d.Blockers) > 0 {
			problem = problem.WithExtra(extraBlockers, describeBlockers(d.Blockers))
		}
	}
	return problem
}

// bufferedResponse collects what a handler would send, so that the body of a
// rejection can be stored with its command before anything goes to the client.
type bufferedResponse struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func newBufferedResponse() *bufferedResponse {
	return &bufferedResponse{header: make(http.Header)}
}

func (b *bufferedResponse) Header() http.Header { return b.header }

func (b *bufferedResponse) Write(p []byte) (int, error) { return b.body.Write(p) }

func (b *bufferedResponse) WriteHeader(status int) {
	if b.status == 0 {
		b.status = status
	}
}

// renderProblem returns the problem document the platform writes for err on this
// request, request id included. It also tells the access log the problem's code.
func renderProblem(r *http.Request, err *apperr.Error) []byte {
	buffer := newBufferedResponse()
	httpx.WriteProblem(buffer, r, err)
	return bytes.TrimSpace(buffer.body.Bytes())
}

// noteProblemCode records a problem code for the access log of a request whose
// body was written from storage instead of through the platform's renderer.
func noteProblemCode(r *http.Request, code string, status int) {
	httpx.WriteProblem(newBufferedResponse(), r, apperr.New(code, status, ""))
}
