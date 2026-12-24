package seed

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"time"
)

// plannedBid is one bid of a lot's history before it is written.
type plannedBid struct {
	bidder      string
	amountMinor int64
	at          time.Time
}

// bidPlan describes the history to make up: how many bids, from the opening to the
// final amount, by whom and in which window. The rest is chosen by the plan's own
// generator, which is seeded with the lot number: the same inventory gives the
// same history.
type bidPlan struct {
	lot            int
	count          int
	openingMinor   int64
	incrementMinor int64
	finalMinor     int64
	// bidders are the accounts that take part; last places the final bid.
	bidders []string
	last    string
	// alternating has the bidders take turns, one bid each.
	alternating bool
	startsAt    time.Time
	// scheduledEnd is the deadline as published. window and extension are the
	// auction's extension rule.
	scheduledEnd time.Time
	window       time.Duration
	extension    time.Duration
	// extensions is how many bids at the end move the deadline. leads says how long
	// before the deadline then in force each of them is placed.
	extensions int
	leads      []time.Duration
	// until is the latest moment for the bids before those.
	until time.Time
}

// alternatingLimit is the length of a run of two accounts trading bids that the
// suspicious-bidding check flags. Ordinary histories stay below it.
const alternatingLimit = 6

const (
	// firstBidAfter is the earliest a first bid comes after the opening.
	firstBidAfter = 12 * time.Minute
	// bidSpacing is the least time between two bids of a history.
	bidSpacing = 95 * time.Second
)

// plan makes the history. Amounts rise by whole increments from the opening bid to
// the final amount, nobody outbids themselves, everyone named bids at least once
// and the last bid is the last bidder's.
func (p bidPlan) plan() ([]plannedBid, error) {
	if p.count == 0 {
		return nil, nil
	}
	switch {
	case p.count < len(p.bidders):
		return nil, fmt.Errorf("lot %d: %d bids cannot come from %d bidders", p.lot, p.count, len(p.bidders))
	case !slices.Contains(p.bidders, p.last):
		return nil, fmt.Errorf("lot %d: the last bidder %q is not among the bidders", p.lot, p.last)
	case p.count > 1 && len(p.bidders) < 2:
		return nil, fmt.Errorf("lot %d: nobody can outbid themselves", p.lot)
	case len(p.leads) != p.extensions || p.extensions > p.count:
		return nil, fmt.Errorf("lot %d: %d extensions need as many late bids, not %d", p.lot, p.extensions, len(p.leads))
	}
	random := rand.New(rand.NewPCG(uint64(p.lot), 0x616c646572))
	amounts, err := p.amounts(random)
	if err != nil {
		return nil, err
	}
	times, err := p.times(random)
	if err != nil {
		return nil, err
	}
	bidders, err := p.order(random)
	if err != nil {
		return nil, err
	}
	bids := make([]plannedBid, p.count)
	for i := range bids {
		bids[i] = plannedBid{bidder: bidders[i], amountMinor: amounts[i], at: times[i]}
	}
	return bids, nil
}

func (p bidPlan) amounts(random *rand.Rand) ([]int64, error) {
	rise := p.finalMinor - p.openingMinor
	if rise < 0 || rise%p.incrementMinor != 0 {
		return nil, fmt.Errorf("lot %d: %d is not a whole number of increments above the opening bid", p.lot, p.finalMinor)
	}
	steps, gaps := rise/p.incrementMinor, int64(p.count-1)
	if steps < gaps || (gaps == 0 && steps != 0) {
		return nil, fmt.Errorf("lot %d: %d bids cannot rise by %d increments", p.lot, p.count, steps)
	}
	// One increment for every bid after the first, and what is left over spread
	// among them.
	sizes := make([]int64, gaps)
	for i := range sizes {
		sizes[i] = 1
	}
	for range steps - gaps {
		sizes[random.IntN(len(sizes))]++
	}
	amounts := make([]int64, 0, p.count)
	amount := p.openingMinor
	amounts = append(amounts, amount)
	for _, size := range sizes {
		amount += size * p.incrementMinor
		amounts = append(amounts, amount)
	}
	return amounts, nil
}

func (p bidPlan) times(random *rand.Rand) ([]time.Time, error) {
	early := p.count - p.extensions
	first := p.startsAt.Add(firstBidAfter)
	span := p.until.Sub(first)
	if early > 0 && span < time.Duration(early)*bidSpacing {
		return nil, fmt.Errorf("lot %d: %d bids do not fit into %s", p.lot, early, span)
	}
	times := make([]time.Time, 0, p.count)
	for range early {
		// Interest is spread over the days, and gathers towards the end.
		position := random.Float64()
		if random.IntN(5) < 2 {
			position = 1 - 0.12*position*position
		}
		times = append(times, first.Add(time.Duration(position*float64(span))))
	}
	if early > 0 {
		slices.SortFunc(times, time.Time.Compare)
		times[early-1] = p.until
		// Pushed apart from the end backwards, so that the last one stays put.
		for i := early - 2; i >= 0; i-- {
			if latest := times[i+1].Add(-bidSpacing); times[i].After(latest) {
				times[i] = latest
			}
		}
	}
	// The late bids: each falls inside the extension window of the deadline the one
	// before it left.
	deadline := p.scheduledEnd
	for _, lead := range p.leads {
		at := deadline.Add(-lead)
		if lead <= 0 || lead > p.window {
			return nil, fmt.Errorf("lot %d: a bid %s before the deadline does not extend it", p.lot, lead)
		}
		times = append(times, at)
		if extended := at.Add(p.extension); extended.After(deadline) {
			deadline = extended
		}
	}
	for i := range times {
		times[i] = times[i].Truncate(time.Millisecond)
		if i > 0 && !times[i].After(times[i-1]) {
			return nil, fmt.Errorf("lot %d: bid %d would come before bid %d", p.lot, i+1, i)
		}
	}
	return times, nil
}

// order chooses who places each bid.
func (p bidPlan) order(random *rand.Rand) ([]string, error) {
	if p.alternating {
		if len(p.bidders) != 2 {
			return nil, fmt.Errorf("lot %d: only two bidders can alternate", p.lot)
		}
		other := p.bidders[0]
		if other == p.last {
			other = p.bidders[1]
		}
		order := make([]string, p.count)
		for i := range order {
			order[i] = p.last
			if (p.count-1-i)%2 == 1 {
				order[i] = other
			}
		}
		return order, nil
	}
	for range 10_000 {
		order := make([]string, p.count)
		order[p.count-1] = p.last
		for i := p.count - 2; i >= 0; i-- {
			order[i] = p.bidders[random.IntN(len(p.bidders))]
			for order[i] == order[i+1] {
				order[i] = p.bidders[random.IntN(len(p.bidders))]
			}
		}
		if everyoneBids(order, p.bidders) && longestExchange(order) < alternatingLimit {
			return order, nil
		}
	}
	return nil, errors.New("seed: no order of bidders satisfies the rules")
}

func everyoneBids(order, bidders []string) bool {
	return !slices.ContainsFunc(bidders, func(bidder string) bool { return !slices.Contains(order, bidder) })
}

// longestExchange is the length of the longest run in which two accounts take
// turns.
func longestExchange(order []string) int {
	longest, run := min(len(order), 2), min(len(order), 2)
	for i := 2; i < len(order); i++ {
		if order[i] == order[i-2] {
			run++
		} else {
			run = 2
		}
		longest = max(longest, run)
	}
	return longest
}
