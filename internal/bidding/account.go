package bidding

import (
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/bidding/store"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// The caller's own bids and the counts of the account home. Both are read from
// the bid ledger for the session's user alone: no parameter names an account.

const (
	filterActive = "active"
	filterPast   = "past"
)

// myBid is the contract's MyBid: the caller's part in one auction.
type myBid struct {
	Lot          lotview.LotCard `json:"lot"`
	MyAlias      string          `json:"my_alias"`
	MyHighestBid money.Amount    `json:"my_highest_bid"`
	MyBidCount   int64           `json:"my_bid_count"`
	MyLastBidAt  time.Time       `json:"my_last_bid_at"`
	Standing     string          `json:"standing"`
	SettlementID *uuid.UUID      `json:"settlement_id"`
}

// myBidList is the contract's MyBidList.
type myBidList struct {
	Items      []myBid        `json:"items"`
	Page       httpx.PageInfo `json:"page"`
	ServerTime time.Time      `json:"server_time"`
}

// accountOverview is the contract's AccountOverview.
type accountOverview struct {
	ActiveBids          int64     `json:"active_bids"`
	Leading             int64     `json:"leading"`
	Outbid              int64     `json:"outbid"`
	WinsAwaitingPayment int64     `json:"wins_awaiting_payment"`
	Watchlist           int64     `json:"watchlist"`
	UnreadNotifications int64     `json:"unread_notifications"`
	ServerTime          time.Time `json:"server_time"`
}

// standingOf is where the caller stands in an auction they have bid on. While the
// auction has no outcome, which includes the moment between its deadline and the
// committed close, it is leading or outbid: nobody has won until the outcome says
// so.
func standingOf(status string, leading bool, result *string, won bool) string {
	switch status {
	case statusCancelled:
		return standingCancelled
	case statusClosed:
		switch {
		case result == nil || *result != resultSold:
			return standingClosedUnsold
		case won:
			return standingWon
		default:
			return standingLost
		}
	}
	if leading {
		return standingLeading
	}
	return standingOutbid
}

// listMyBids handles GET /v1/me/bids.
func (m *Module) listMyBids(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	filter, err := enumQuery(r, "filter", filterActive, filterPast)
	if err != nil {
		return err
	}
	page, err := httpx.ParsePage(r, defaultPageSize, maxPageSize)
	if err != nil {
		return err
	}
	var active *bool
	if filter != nil {
		wanted := *filter == filterActive
		active = &wanted
	}

	ctx := r.Context()
	q := store.New(m.deps.Pool)
	total, err := q.CountMyBidAuctions(ctx, store.CountMyBidAuctionsParams{UserID: p.UserID, Active: active})
	if err != nil {
		return fmt.Errorf("bidding: counting the caller's auctions: %w", err)
	}
	rows, err := q.ListMyBidAuctions(ctx, store.ListMyBidAuctionsParams{
		UserID: &p.UserID, Active: active, PageLimit: page.Limit(), PageOffset: page.Offset(),
	})
	if err != nil {
		return fmt.Errorf("bidding: listing the caller's auctions: %w", err)
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.AuctionID)
	}
	cards, err := m.lots.Cards(ctx, m.deps.Pool, ids, lotview.CardOptions{WatcherID: &p.UserID})
	if err != nil {
		return err
	}
	byID := make(map[uuid.UUID]lotview.LotCard, len(cards))
	for _, card := range cards {
		byID[card.AuctionID] = card
	}
	now, err := pg.ClockNow(ctx, m.deps.Pool)
	if err != nil {
		return err
	}

	items := make([]myBid, 0, len(rows))
	for _, row := range rows {
		card, shown := byID[row.AuctionID]
		if !shown {
			continue // the projection left the lot out and logged why
		}
		item := myBid{
			Lot:          card,
			MyAlias:      lotview.Alias(int(row.AliasNo)),
			MyHighestBid: money.FromMinor(row.HighestMinor, row.Currency),
			MyBidCount:   row.BidCount,
			MyLastBidAt:  utc(row.LastBidAt),
			Standing:     standingOf(row.Status, row.Leading, row.Result, row.Won),
		}
		if item.Standing == standingWon {
			item.SettlementID = row.SettlementID
		}
		items = append(items, item)
	}
	return writeNoStore(w, http.StatusOK, myBidList{Items: items, Page: page.Info(total), ServerTime: now})
}

// getAccountOverview handles GET /v1/me/overview.
func (m *Module) getAccountOverview(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	row, err := store.New(m.deps.Pool).GetAccountOverview(r.Context(), &p.UserID)
	if err != nil {
		return fmt.Errorf("bidding: counting for the account home: %w", err)
	}
	return writeNoStore(w, http.StatusOK, accountOverview{
		ActiveBids:          row.Leading + row.Outbid,
		Leading:             row.Leading,
		Outbid:              row.Outbid,
		WinsAwaitingPayment: row.WinsAwaitingPayment,
		Watchlist:           row.Watchlist,
		UnreadNotifications: row.UnreadNotifications,
		ServerTime:          utc(row.ServerTime),
	})
}
