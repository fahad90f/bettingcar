package bidding

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/bidding/store"
	"github.com/fahad90f/bettingcar/internal/fees"
)

// The rules of a bid are pure functions, so every boundary is tested here to the
// microsecond without a database or a clock. The tests that go through HTTP and
// PostgreSQL show that the engine calls these functions with rows read under the
// lock and with the database's own time.

var (
	testSeller   = uuid.MustParse("00000000-0000-4000-8000-00000000000a")
	testBidder   = uuid.MustParse("00000000-0000-4000-8000-00000000000b")
	testRival    = uuid.MustParse("00000000-0000-4000-8000-00000000000c")
	testAuction  = uuid.MustParse("00000000-0000-4000-8000-0000000000a1")
	testQuote    = uuid.MustParse("00000000-0000-4000-8000-0000000000b1")
	testSchedule = uuid.MustParse("00000000-0000-4000-8000-0000000000c1")
	testTerms    = uuid.MustParse("00000000-0000-4000-8000-0000000000d1")
)

// The acceptance lot's numbers in minor units: opening PKR 7,900,000, increment
// PKR 25,000, a bid unit of PKR 1, a buyer fee of 1%.
const (
	opening   = int64(790_000_000)
	increment = int64(2_500_000)
	bidUnit   = int64(100)
)

func at(clock string) time.Time {
	t, err := time.Parse("2006-01-02 15:04:05.999999", "2026-12-24 "+clock)
	if err != nil {
		panic(err)
	}
	return t
}

func schedule() fees.Schedule {
	return fees.Schedule{
		ID: testSchedule, Code: "TEST", Version: 1, Label: "Test schedule", Currency: "PKR",
		BuyerFeeBps: 100, RoundingUnitMinor: 100, PaymentWindowHours: 72,
	}
}

// liveAuction is a live lot without bids: bidding opened at 09:00 and the
// deadline is 18:00:00, with the market's 120 second window and extension.
func liveAuction() Auction {
	return Auction{
		ID:              testAuction,
		Status:          statusLive,
		SellerUserID:    testSeller,
		Currency:        "PKR",
		OpeningMinor:    opening,
		IncrementMinor:  increment,
		BidUnitMinor:    bidUnit,
		StartsAt:        at("09:00:00"),
		EndsAt:          at("18:00:00"),
		ExtensionWindow: 120 * time.Second,
		Extension:       120 * time.Second,
		Version:         2,
		FeeScheduleID:   &testSchedule,
		TermsVersionID:  &testTerms,
	}
}

func eligibleBidder(id uuid.UUID) Bidder {
	return Bidder{UserID: id, EmailVerified: true, PhoneVerified: true, ApprovalStatus: bidderApproved, TermsAccepted: true}
}

// input is a bid that every rule accepts: the first bid, at the opening price,
// by an eligible bidder holding a fresh quote, well before the deadline.
func input() Input {
	return inputFor(liveAuction(), testBidder, opening, at("12:00:00"))
}

// inputFor builds a bid on a by bidder for amount at when, with a quote issued for
// exactly that auction version and amount.
func inputFor(a Auction, bidder uuid.UUID, amount int64, when time.Time) Input {
	breakdown, err := fees.Buyer(schedule(), amount)
	if err != nil {
		panic(err)
	}
	return Input{
		Auction: a,
		Bidder:  eligibleBidder(bidder),
		Quote: &Quote{
			ID: testQuote, UserID: bidder, AuctionID: a.ID, AmountMinor: amount, Currency: a.Currency,
			BuyerFeeMinor: breakdown.FeeMinor, BuyerTaxMinor: breakdown.TaxMinor, TotalMinor: breakdown.TotalMinor,
			FeeScheduleID: testSchedule, TermsVersionID: testTerms,
			AuctionVersion: a.Version, ExpiresAt: when.Add(time.Minute),
		},
		Command:  Command{UserID: bidder, AuctionID: a.ID, QuoteID: testQuote, AmountMinor: amount},
		Schedule: schedule(),
		At:       when,
	}
}

// after returns the auction as it is once acc has been applied to it.
func after(a Auction, bidder uuid.UUID, acc *Acceptance) Auction {
	a.Status = statusLive
	a.CurrentBidMinor = &acc.CurrentBidMinor
	a.LeaderUserID = &bidder
	a.BidCount = acc.BidCount
	a.Version = acc.Version
	a.EndsAt = acc.EndsAtAfter
	a.ExtensionCount = acc.ExtensionCount
	return a
}

func mustAccept(t *testing.T, in Input) *Acceptance {
	t.Helper()
	d := Decide(in)
	if !d.Accepted() {
		t.Fatalf("the bid was rejected with %q (blockers %v), want it accepted", d.Rejection, d.Blockers)
	}
	if d.Rejection != "" || len(d.Blockers) != 0 {
		t.Fatalf("an accepted decision carries a rejection: %+v", d)
	}
	return d.Accept
}

func mustReject(t *testing.T, in Input, want RejectionCode, blockers ...BlockerCode) {
	t.Helper()
	d := Decide(in)
	if d.Accepted() {
		t.Fatalf("the bid was accepted (%+v), want it rejected with %q", *d.Accept, want)
	}
	if d.Rejection != want {
		t.Fatalf("rejection = %q (blockers %v), want %q", d.Rejection, d.Blockers, want)
	}
	if !slices.Equal(d.Blockers, blockers) {
		t.Fatalf("blockers = %v, want %v", d.Blockers, blockers)
	}
}

func TestDecideAcceptsTheFirstBidAtTheOpeningPrice(t *testing.T) {
	in := input()
	acc := mustAccept(t, in)
	want := Acceptance{
		Seq: 1, AcceptedAt: in.At, EndsAtBefore: at("18:00:00"), EndsAtAfter: at("18:00:00"),
		CurrentBidMinor: opening, BidCount: 1, Version: 3,
	}
	if *acc != want {
		t.Errorf("acceptance = %+v\nwant         %+v", *acc, want)
	}
}

// The brief's closing example, to the second: deadline 18:00:00; a bid at
// 17:59:45 moves it to 18:01:45; another at 18:01:30 moves it to 18:03:30; a bid
// at exactly 18:03:30 is late.
func TestDecideClosingExample(t *testing.T) {
	a := liveAuction()

	first := mustAccept(t, inputFor(a, testBidder, opening, at("17:59:45")))
	if !first.EndsAtBefore.Equal(at("18:00:00")) || !first.EndsAtAfter.Equal(at("18:01:45")) || !first.Extended || first.ExtensionCount != 1 {
		t.Fatalf("a bid at 17:59:45: deadline %s -> %s, extended=%t, count=%d; want 18:00:00 -> 18:01:45, extended once",
			first.EndsAtBefore.Format(time.TimeOnly), first.EndsAtAfter.Format(time.TimeOnly), first.Extended, first.ExtensionCount)
	}
	a = after(a, testBidder, first)

	second := mustAccept(t, inputFor(a, testRival, opening+increment, at("18:01:30")))
	if !second.EndsAtBefore.Equal(at("18:01:45")) || !second.EndsAtAfter.Equal(at("18:03:30")) || !second.Extended || second.ExtensionCount != 2 {
		t.Fatalf("a bid at 18:01:30: deadline %s -> %s, extended=%t, count=%d; want 18:01:45 -> 18:03:30, extended twice",
			second.EndsAtBefore.Format(time.TimeOnly), second.EndsAtAfter.Format(time.TimeOnly), second.Extended, second.ExtensionCount)
	}
	a = after(a, testRival, second)

	// At exactly the deadline the bid is late, however valid it otherwise is.
	mustReject(t, inputFor(a, testBidder, opening+2*increment, at("18:03:30")), RejectClosed)
	mustReject(t, inputFor(a, testBidder, opening+2*increment, at("18:03:30.000001")), RejectClosed)

	// One microsecond earlier it is in time, and extends once more.
	last := mustAccept(t, inputFor(a, testBidder, opening+2*increment, at("18:03:29.999999")))
	if !last.EndsAtAfter.Equal(at("18:05:29.999999")) || last.ExtensionCount != 3 || last.Seq != 3 || last.Version != 5 {
		t.Fatalf("a bid at 18:03:29.999999 = %+v, want the deadline at 18:05:29.999999, the third extension, seq 3 and version 5", *last)
	}
}

func TestDecideBiddingWindow(t *testing.T) {
	tests := []struct {
		name   string
		status string
		when   string
		want   RejectionCode // empty: accepted
	}{
		{"live, one microsecond before the start", statusLive, "08:59:59.999999", RejectNotStarted},
		{"live, at exactly the start", statusLive, "09:00:00", ""},
		{"live, mid-auction", statusLive, "12:00:00", ""},
		{"live, one microsecond before the deadline", statusLive, "17:59:59.999999", ""},
		{"live, at exactly the deadline", statusLive, "18:00:00", RejectClosed},
		{"live, after the deadline with no closer having run", statusLive, "23:00:00", RejectClosed},
		{"scheduled, before the start", statusScheduled, "08:00:00", RejectNotStarted},
		{"scheduled, the start worker has not run yet", statusScheduled, "09:00:00.000001", ""},
		{"scheduled, never started and past its deadline", statusScheduled, "18:00:00", RejectClosed},
		{"closed, inside the old window", statusClosed, "12:00:00", RejectClosed},
		{"cancelled, inside the old window", statusCancelled, "12:00:00", RejectCancelled},
		{"cancelled, before the start", statusCancelled, "08:00:00", RejectCancelled},
		{"draft", statusDraft, "12:00:00", RejectNotStarted},
		{"unknown status", "paused", "12:00:00", RejectNotStarted},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := liveAuction()
			a.Status = tt.status
			in := inputFor(a, testBidder, opening, at(tt.when))
			if tt.want == "" {
				if acc := mustAccept(t, in); !acc.AcceptedAt.Equal(at(tt.when)) {
					t.Errorf("accepted_at = %s, want the decision time", acc.AcceptedAt)
				}
				return
			}
			mustReject(t, in, tt.want)
		})
	}
}

func TestDecideExtensionRule(t *testing.T) {
	tests := []struct {
		name      string
		window    time.Duration
		extension time.Duration
		when      string
		wantEnd   string
		extended  bool
	}{
		{"well outside the window", 120 * time.Second, 120 * time.Second, "12:00:00", "18:00:00", false},
		{"one microsecond outside the window", 120 * time.Second, 120 * time.Second, "17:57:59.999999", "18:00:00", false},
		// 120 seconds or less remaining is inside the window; at exactly 120 the
		// later of the two deadlines is the existing one.
		{"exactly the window remaining", 120 * time.Second, 120 * time.Second, "17:58:00", "18:00:00", false},
		{"one microsecond inside the window", 120 * time.Second, 120 * time.Second, "17:58:00.000001", "18:00:00.000001", true},
		{"fifteen seconds remaining", 120 * time.Second, 120 * time.Second, "17:59:45", "18:01:45", true},
		{"the last microsecond", 120 * time.Second, 120 * time.Second, "17:59:59.999999", "18:01:59.999999", true},
		// A window longer than the extension: the deadline never moves earlier.
		{"inside a long window, extension ends before the deadline", 300 * time.Second, 120 * time.Second, "17:56:00", "18:00:00", false},
		{"inside a long window, extension ends after the deadline", 300 * time.Second, 120 * time.Second, "17:58:30", "18:00:30", true},
		// A window shorter than the extension.
		{"outside a short window", 30 * time.Second, 120 * time.Second, "17:59:00", "18:00:00", false},
		{"inside a short window", 30 * time.Second, 120 * time.Second, "17:59:40", "18:01:40", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := liveAuction()
			a.ExtensionWindow, a.Extension, a.ExtensionCount = tt.window, tt.extension, 4
			acc := mustAccept(t, inputFor(a, testBidder, opening, at(tt.when)))
			if !acc.EndsAtAfter.Equal(at(tt.wantEnd)) || acc.Extended != tt.extended {
				t.Fatalf("deadline after = %s (extended=%t), want %s (extended=%t)",
					acc.EndsAtAfter.Format("15:04:05.000000"), acc.Extended, tt.wantEnd, tt.extended)
			}
			if !acc.EndsAtBefore.Equal(a.EndsAt) {
				t.Errorf("ends_at_before = %s, want the deadline the bid was decided against", acc.EndsAtBefore)
			}
			if acc.EndsAtAfter.Before(acc.EndsAtBefore) {
				t.Errorf("the deadline moved earlier: %s -> %s", acc.EndsAtBefore, acc.EndsAtAfter)
			}
			wantCount := a.ExtensionCount
			if tt.extended {
				wantCount++
			}
			if acc.ExtensionCount != wantCount {
				t.Errorf("extension_count = %d, want %d", acc.ExtensionCount, wantCount)
			}
			if acc.Extended != acc.EndsAtAfter.After(acc.EndsAtBefore) {
				t.Errorf("extended=%t does not say whether the deadline moved", acc.Extended)
			}
		})
	}
}

// Extensions repeat for as long as accepted bids keep arriving inside the window.
func TestDecideExtensionsRepeat(t *testing.T) {
	a := liveAuction()
	bidders := []uuid.UUID{testBidder, testRival}
	when := at("17:59:30")
	for i := range 25 {
		amount := opening + int64(i)*increment
		acc := mustAccept(t, inputFor(a, bidders[i%2], amount, when))
		if !acc.Extended || !acc.EndsAtAfter.Equal(when.Add(120*time.Second)) || acc.ExtensionCount != int32(i+1) {
			t.Fatalf("bid %d at %s: deadline %s, extended=%t, count=%d", i+1, when.Format(time.TimeOnly),
				acc.EndsAtAfter.Format(time.TimeOnly), acc.Extended, acc.ExtensionCount)
		}
		if acc.Seq != int32(i+1) || acc.BidCount != int32(i+1) || acc.Version != int64(3+i) || acc.CurrentBidMinor != amount {
			t.Fatalf("bid %d: %+v", i+1, *acc)
		}
		a = after(a, bidders[i%2], acc)
		// The next bid arrives 90 seconds later, 30 seconds before the new deadline.
		when = when.Add(90 * time.Second)
	}
}

func TestDecideEligibility(t *testing.T) {
	tests := []struct {
		name     string
		change   func(in *Input)
		want     RejectionCode
		blockers []BlockerCode
	}{
		{"email not verified", func(in *Input) { in.Bidder.EmailVerified = false },
			RejectNotEligible, []BlockerCode{BlockEmailUnverified}},
		{"mobile number not verified", func(in *Input) { in.Bidder.PhoneVerified = false },
			RejectNotEligible, []BlockerCode{BlockPhoneUnverified}},
		{"no bidder profile", func(in *Input) { in.Bidder.ApprovalStatus = "" },
			RejectNotEligible, []BlockerCode{BlockApprovalRequired}},
		{"bidder profile still a draft", func(in *Input) { in.Bidder.ApprovalStatus = bidderDraft },
			RejectNotEligible, []BlockerCode{BlockApprovalRequired}},
		{"bidder approval pending", func(in *Input) { in.Bidder.ApprovalStatus = bidderPending },
			RejectNotEligible, []BlockerCode{BlockApprovalPending}},
		{"bidder approval rejected", func(in *Input) { in.Bidder.ApprovalStatus = bidderRejected },
			RejectNotEligible, []BlockerCode{BlockApprovalRejected}},
		{"bidder approval suspended", func(in *Input) { in.Bidder.ApprovalStatus = bidderSuspended },
			RejectNotEligible, []BlockerCode{BlockApprovalSuspended}},
		{"the seller, even when approved to bid", func(in *Input) {
			in.Bidder.UserID, in.Command.UserID, in.Quote.UserID = testSeller, testSeller, testSeller
		}, RejectNotEligible, []BlockerCode{BlockOwnLot}},
		{"an account on the seller's team", func(in *Input) { in.Bidder.OnSellerTeam = true },
			RejectNotEligible, []BlockerCode{BlockSellerTeam}},
		{"a staff account", func(in *Input) { in.Bidder.IsStaff = true; in.Bidder.ApprovalStatus = "" },
			RejectNotEligible, []BlockerCode{BlockStaffAccount}},
		{"a staff account that was once approved to bid", func(in *Input) { in.Bidder.IsStaff = true },
			RejectNotEligible, []BlockerCode{BlockStaffAccount}},
		{"everything at once, in the order shown", func(in *Input) {
			in.Bidder = Bidder{UserID: testSeller, OnSellerTeam: true}
		}, RejectNotEligible, []BlockerCode{BlockEmailUnverified, BlockPhoneUnverified, BlockApprovalRequired, BlockOwnLot, BlockSellerTeam}},
		{"above the personal bid limit", func(in *Input) { limit := opening - bidUnit; in.Bidder.BidLimitMinor = &limit },
			RejectBidLimit, nil},
		{"the schedule requires a deposit nobody can pay", func(in *Input) { in.Schedule.DepositEnabled = true },
			RejectDepositRequired, []BlockerCode{BlockDepositRequired}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := input()
			tt.change(&in)
			mustReject(t, in, tt.want, tt.blockers...)
		})
	}

	t.Run("exactly at the personal bid limit", func(t *testing.T) {
		in := input()
		limit := opening
		in.Bidder.BidLimitMinor = &limit
		mustAccept(t, in)
	})
}

func TestDecideRefusesTheLeaderOutbiddingThemselves(t *testing.T) {
	a := liveAuction()
	first := mustAccept(t, inputFor(a, testBidder, opening, at("12:00:00")))
	a = after(a, testBidder, first)

	// The leader may not raise their own bid, by any amount.
	mustReject(t, inputFor(a, testBidder, opening+increment, at("12:01:00")), RejectAlreadyLeading)
	mustReject(t, inputFor(a, testBidder, opening+100*increment, at("12:01:00")), RejectAlreadyLeading)

	// Once somebody else leads, they may bid again.
	second := mustAccept(t, inputFor(a, testRival, opening+increment, at("12:02:00")))
	a = after(a, testRival, second)
	mustAccept(t, inputFor(a, testBidder, opening+2*increment, at("12:03:00")))
	mustReject(t, inputFor(a, testRival, opening+2*increment, at("12:03:00")), RejectAlreadyLeading)
}

func TestDecidePriceRules(t *testing.T) {
	leader := opening + 4*increment
	withBids := liveAuction()
	withBids.BidCount, withBids.CurrentBidMinor, withBids.LeaderUserID, withBids.Version = 5, &leader, &testRival, 7

	tests := []struct {
		name    string
		auction Auction
		amount  int64
		want    RejectionCode
	}{
		{"first bid at the opening price", liveAuction(), opening, ""},
		{"first bid above the opening price", liveAuction(), opening + 3*increment + bidUnit, ""},
		{"first bid one unit below the opening price", liveAuction(), opening - bidUnit, RejectBidTooLow},
		{"first bid far below the opening price", liveAuction(), bidUnit, RejectBidTooLow},
		{"first bid off the bid unit", liveAuction(), opening + 1, RejectInvalidAmount},
		{"first bid off the bid unit and too low", liveAuction(), opening - 1, RejectInvalidAmount},
		{"later bid at exactly the current bid plus the increment", withBids, leader + increment, ""},
		{"later bid above the minimum, on the unit", withBids, leader + increment + bidUnit, ""},
		{"later bid one unit below the minimum", withBids, leader + increment - bidUnit, RejectBidTooLow},
		{"later bid equal to the current bid", withBids, leader, RejectBidTooLow},
		{"later bid below the current bid", withBids, leader - increment, RejectBidTooLow},
		{"later bid at the opening price", withBids, opening, RejectBidTooLow},
		{"later bid off the bid unit", withBids, leader + increment + 50, RejectInvalidAmount},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := inputFor(tt.auction, testBidder, tt.amount, at("12:00:00"))
			if tt.want == "" {
				acc := mustAccept(t, in)
				if acc.CurrentBidMinor != tt.amount || acc.Seq != tt.auction.BidCount+1 || acc.Version != tt.auction.Version+1 {
					t.Errorf("acceptance = %+v", *acc)
				}
				return
			}
			mustReject(t, in, tt.want)
		})
	}
}

func TestDecideVerifiesTheQuoteAgain(t *testing.T) {
	other := uuid.MustParse("00000000-0000-4000-8000-0000000000ff")
	tests := []struct {
		name   string
		change func(in *Input)
		want   RejectionCode
	}{
		{"no such quote", func(in *Input) { in.Quote = nil }, RejectQuoteMismatch},
		{"a different quote id", func(in *Input) { in.Quote.ID = other }, RejectQuoteMismatch},
		{"issued to another user", func(in *Input) { in.Quote.UserID = testRival }, RejectQuoteMismatch},
		{"issued for another auction", func(in *Input) { in.Quote.AuctionID = other }, RejectQuoteMismatch},
		{"the command names another auction", func(in *Input) { in.Command.AuctionID = other }, RejectQuoteMismatch},
		{"issued for another amount", func(in *Input) { in.Quote.AmountMinor += increment }, RejectQuoteMismatch},
		{"the command changes the amount", func(in *Input) { in.Command.AmountMinor += increment }, RejectQuoteMismatch},
		{"issued in another currency", func(in *Input) { in.Quote.Currency = "USD" }, RejectQuoteMismatch},
		{"already used", func(in *Input) { in.Quote.Consumed = true }, RejectQuoteMismatch},
		{"expires at exactly the decision time", func(in *Input) { in.Quote.ExpiresAt = in.At }, RejectQuoteExpired},
		{"expired a microsecond ago", func(in *Input) { in.Quote.ExpiresAt = in.At.Add(-time.Microsecond) }, RejectQuoteExpired},
		{"priced under another fee schedule", func(in *Input) { in.Quote.FeeScheduleID = other }, RejectQuoteMismatch},
		{"bound to other terms", func(in *Input) { in.Quote.TermsVersionID = other }, RejectQuoteMismatch},
		{"the buyer has not accepted the auction's terms", func(in *Input) { in.Bidder.TermsAccepted = false }, RejectQuoteMismatch},
		{"the fee no longer matches the schedule", func(in *Input) { in.Quote.BuyerFeeMinor += 100; in.Quote.TotalMinor += 100 }, RejectQuoteMismatch},
		{"the tax no longer matches the schedule", func(in *Input) { in.Quote.BuyerTaxMinor += 100; in.Quote.TotalMinor += 100 }, RejectQuoteMismatch},
		{"the total no longer matches the schedule", func(in *Input) { in.Quote.TotalMinor += 100 }, RejectQuoteMismatch},
		{"the schedule now charges another rate", func(in *Input) { in.Schedule.BuyerFeeBps = 200 }, RejectQuoteMismatch},
		{"the auction moved on after the quote", func(in *Input) { in.Auction.Version++ }, RejectQuoteStale},
		{"an expired quote for a stale version is reported as expired", func(in *Input) {
			in.Auction.Version++
			in.Quote.ExpiresAt = in.At
		}, RejectQuoteExpired},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := input()
			tt.change(&in)
			mustReject(t, in, tt.want)
		})
	}

	t.Run("a quote one microsecond from expiry is still good", func(t *testing.T) {
		in := input()
		in.Quote.ExpiresAt = in.At.Add(time.Microsecond)
		mustAccept(t, in)
	})
}

// The order of the rules decides which rejection a bid gets when several apply:
// the window first, then the bidder, then the quote, then the price.
func TestDecideRuleOrder(t *testing.T) {
	leader := opening + increment
	a := liveAuction()
	a.BidCount, a.CurrentBidMinor, a.LeaderUserID, a.Version = 2, &leader, &testBidder, 4

	// Everything is wrong with this bid at once: it is late, the bidder leads
	// and is unverified, the quote is stale and expired and the amount is low.
	in := inputFor(a, testBidder, opening, at("18:00:00"))
	in.Bidder.PhoneVerified = false
	in.Quote.AuctionVersion = 2
	in.Quote.ExpiresAt = at("17:00:00")
	mustReject(t, in, RejectClosed)

	in.At = at("17:00:00")
	mustReject(t, in, RejectNotEligible, BlockPhoneUnverified)

	in.Bidder.PhoneVerified = true
	mustReject(t, in, RejectAlreadyLeading)

	in.Auction.LeaderUserID = &testRival
	mustReject(t, in, RejectQuoteExpired)

	in.Quote.ExpiresAt = at("17:05:00")
	mustReject(t, in, RejectQuoteStale)

	in.Quote.AuctionVersion = 4
	mustReject(t, in, RejectBidTooLow)
}

// A rejection changes nothing: Decide never hands back a new state with one.
func TestDecideRejectionsCarryNoState(t *testing.T) {
	changes := []func(in *Input){
		func(in *Input) { in.At = at("18:00:00") },
		func(in *Input) { in.Auction.Status = statusCancelled },
		func(in *Input) { in.Bidder.IsStaff = true },
		func(in *Input) { in.Quote = nil },
		func(in *Input) { in.Auction.Version++ },
		func(in *Input) { in.Command.AmountMinor, in.Quote.AmountMinor = 1, 1 },
	}
	for i, change := range changes {
		// Inside the extension window, where an acceptance would extend.
		in := inputFor(liveAuction(), testBidder, opening, at("17:59:50"))
		change(&in)
		if d := Decide(in); d.Accept != nil || d.Rejection == "" {
			t.Errorf("case %d: decision = %+v, want a rejection and no acceptance", i, d)
		}
	}
}

func TestQuotableAppliesEveryRuleButTheQuote(t *testing.T) {
	a := liveAuction()
	ok := func(d Decision) bool { return d.Rejection == "" && d.Accept == nil && len(d.Blockers) == 0 }

	if d := Quotable(a, eligibleBidder(testBidder), opening, schedule(), at("12:00:00")); !ok(d) {
		t.Fatalf("a usable amount is not quotable: %+v", d)
	}
	// A buyer who has not accepted the terms yet can still be quoted: asking
	// for the quote is where they accept.
	fresh := eligibleBidder(testBidder)
	fresh.TermsAccepted = false
	if d := Quotable(a, fresh, opening, schedule(), at("12:00:00")); !ok(d) {
		t.Fatalf("a buyer who has yet to accept the terms is not quotable: %+v", d)
	}

	leader := opening
	led := a
	led.BidCount, led.CurrentBidMinor, led.LeaderUserID = 1, &leader, &testBidder
	unverified := eligibleBidder(testBidder)
	unverified.EmailVerified = false
	deposit := schedule()
	deposit.DepositEnabled = true
	limit := opening - bidUnit
	limited := eligibleBidder(testBidder)
	limited.BidLimitMinor = &limit

	tests := []struct {
		name     string
		decision Decision
		want     RejectionCode
	}{
		{"before the start", Quotable(a, eligibleBidder(testBidder), opening, schedule(), at("08:00:00")), RejectNotStarted},
		{"at the deadline", Quotable(a, eligibleBidder(testBidder), opening, schedule(), at("18:00:00")), RejectClosed},
		{"not eligible", Quotable(a, unverified, opening, schedule(), at("12:00:00")), RejectNotEligible},
		{"already leading", Quotable(led, eligibleBidder(testBidder), opening+increment, schedule(), at("12:00:00")), RejectAlreadyLeading},
		{"above the limit", Quotable(a, limited, opening, schedule(), at("12:00:00")), RejectBidLimit},
		{"deposit required", Quotable(a, eligibleBidder(testBidder), opening, deposit, at("12:00:00")), RejectDepositRequired},
		{"off the unit", Quotable(a, eligibleBidder(testBidder), opening+1, schedule(), at("12:00:00")), RejectInvalidAmount},
		{"too low", Quotable(a, eligibleBidder(testBidder), opening-bidUnit, schedule(), at("12:00:00")), RejectBidTooLow},
		{"below the increment", Quotable(led, eligibleBidder(testRival), opening+increment-bidUnit, schedule(), at("12:00:00")), RejectBidTooLow},
	}
	for _, tt := range tests {
		if tt.decision.Rejection != tt.want || tt.decision.Accept != nil {
			t.Errorf("%s: decision = %+v, want %q", tt.name, tt.decision, tt.want)
		}
	}
}

func TestMinNextBid(t *testing.T) {
	a := liveAuction()
	if got := a.MinNextBid(); got != opening {
		t.Errorf("before the first bid the minimum is %d, want the opening bid %d", got, opening)
	}
	current := opening + 7*increment
	a.BidCount, a.CurrentBidMinor = 8, &current
	if got := a.MinNextBid(); got != current+increment {
		t.Errorf("after bids the minimum is %d, want the current bid plus the increment %d", got, current+increment)
	}
}

// The outcome follows from the ledger and the reserve, and from nothing else.
func TestOutcomeOf(t *testing.T) {
	amount := func(v int64) *int64 { return &v }
	tests := []struct {
		name     string
		bidCount int32
		current  *int64
		reserve  *int64
		want     string
	}{
		{"no bids, no reserve", 0, nil, nil, resultUnsoldNoBids},
		{"no bids, with a reserve", 0, nil, amount(900), resultUnsoldNoBids},
		{"bids, no reserve", 3, amount(500), nil, resultSold},
		{"highest bid one unit below the reserve", 3, amount(899), amount(900), resultUnsoldReserveNotMet},
		{"highest bid exactly at the reserve", 3, amount(900), amount(900), resultSold},
		{"highest bid above the reserve", 3, amount(901), amount(900), resultSold},
	}
	for _, tt := range tests {
		if got := OutcomeOf(tt.bidCount, tt.current, tt.reserve); got != tt.want {
			t.Errorf("%s: outcome = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestRejectionStatuses(t *testing.T) {
	want := map[RejectionCode]int{
		RejectNotStarted: 409, RejectClosed: 409, RejectCancelled: 409, RejectAlreadyLeading: 409,
		RejectQuoteExpired: 409, RejectQuoteStale: 409, RejectBidTooLow: 409,
		RejectNotEligible: 403, RejectDepositRequired: 403, RejectBidLimit: 403,
		RejectQuoteMismatch: 422, RejectInvalidAmount: 422, RejectKeyReused: 422,
	}
	for code, status := range want {
		if got := rejectionStatus(code); got != status {
			t.Errorf("%s travels under %d, want %d", code, got, status)
		}
	}
}

func TestAlternatingPair(t *testing.T) {
	// Newest first.
	run := func(ids ...uuid.UUID) []store.ListRecentBiddersRow {
		rows := make([]store.ListRecentBiddersRow, len(ids))
		for i, id := range ids {
			rows[i] = store.ListRecentBiddersRow{BidderUserID: id, AcceptedAt: at("12:00:00").Add(-time.Duration(i) * time.Minute)}
		}
		return rows
	}
	tests := []struct {
		name   string
		recent []store.ListRecentBiddersRow
		want   bool
	}{
		{"six bids traded one for one", run(testBidder, testRival, testBidder, testRival, testBidder, testRival), true},
		{"a third bidder inside the run", run(testBidder, testRival, testBidder, testSeller, testBidder, testRival), false},
		{"too short", run(testBidder, testRival, testBidder, testRival), false},
		{"the run does not end with this bidder", run(testRival, testBidder, testRival, testBidder, testRival, testBidder), false},
	}
	for _, tt := range tests {
		other, ok := alternatingPair(tt.recent, testBidder)
		if ok != tt.want || (ok && other != testRival) {
			t.Errorf("%s: other=%s ok=%t, want ok=%t", tt.name, other, ok, tt.want)
		}
	}
}
