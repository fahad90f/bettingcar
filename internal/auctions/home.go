package auctions

import (
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// homeSectionSize is the length of each list on the home page (the contract's
// maxItems).
const homeSectionSize = 12

// Why a lot is featured.
const (
	featuredLive     = "live"
	featuredUpcoming = "upcoming"
	featuredNone     = "none"
)

// home is the contract's Home.
type home struct {
	Featured       *lotview.LotCard  `json:"featured"`
	FeaturedReason string            `json:"featured_reason"`
	EndingSoon     []lotview.LotCard `json:"ending_soon"`
	Upcoming       []lotview.LotCard `json:"upcoming"`
	RecentResults  []lotview.LotCard `json:"recent_results"`
	Counts         homeCounts        `json:"counts"`
	ServerTime     time.Time         `json:"server_time"`
}

type homeCounts struct {
	Live     int64 `json:"live"`
	Upcoming int64 `json:"upcoming"`
}

// getHome serves GET /v1/home.
//
// The featured lot is always a lot staff ranked: the best-ranked one that is live
// or, when none is live, the next ranked one to start. When no ranked lot is live
// or upcoming there is no featured lot, and the response says so; another lot is
// never put in its place.
func (m *Module) getHome(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	q := m.queries()
	rows, err := q.ListHomeLots(ctx, homeSectionSize)
	if err != nil {
		return fmt.Errorf("auctions: selecting the home page lots: %w", err)
	}
	counts, err := q.CountHomeLots(ctx)
	if err != nil {
		return fmt.Errorf("auctions: counting the home page lots: %w", err)
	}

	// One lot can be in two sections (featured and ending soon); it is read once.
	var ids []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, row := range rows {
		if !seen[row.AuctionID] {
			seen[row.AuctionID] = true
			ids = append(ids, row.AuctionID)
		}
	}
	cards, err := m.lots.Cards(ctx, m.deps.Pool, ids, lotview.CardOptions{WatcherID: watcher(r)})
	if err != nil {
		return err
	}
	byID := make(map[uuid.UUID]lotview.LotCard, len(cards))
	for _, card := range cards {
		byID[card.AuctionID] = card
	}

	page := home{
		FeaturedReason: featuredNone,
		EndingSoon:     []lotview.LotCard{},
		Upcoming:       []lotview.LotCard{},
		RecentResults:  []lotview.LotCard{},
		Counts:         homeCounts{Live: counts.Live, Upcoming: counts.Upcoming},
	}
	// The rows arrive by section name, so a live featured lot comes before an
	// upcoming one and wins.
	for _, row := range rows {
		card, ok := byID[row.AuctionID]
		if !ok {
			continue
		}
		switch row.Section {
		case "featured_live":
			page.Featured, page.FeaturedReason = &card, featuredLive
		case "featured_upcoming":
			if page.Featured == nil {
				page.Featured, page.FeaturedReason = &card, featuredUpcoming
			}
		case "ending_soon":
			page.EndingSoon = append(page.EndingSoon, card)
		case "upcoming":
			page.Upcoming = append(page.Upcoming, card)
		case "recent_results":
			page.RecentResults = append(page.RecentResults, card)
		}
	}

	now, err := pg.ClockNow(ctx, m.deps.Pool)
	if err != nil {
		return fmt.Errorf("auctions: reading the clock: %w", err)
	}
	page.ServerTime = now.UTC()
	return httpx.JSON(w, http.StatusOK, page)
}
