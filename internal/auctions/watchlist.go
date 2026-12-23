package auctions

import (
	"fmt"
	"net/http"
	"time"

	"github.com/fahad90f/bettingcar/internal/auctions/store"
	"github.com/fahad90f/bettingcar/internal/lotview"
	"github.com/fahad90f/bettingcar/internal/platform/httpx"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// lotCardList is the contract's LotCardList.
type lotCardList struct {
	Items      []lotview.LotCard `json:"items"`
	Page       httpx.PageInfo    `json:"page"`
	ServerTime time.Time         `json:"server_time"`
}

// listWatchlist serves GET /v1/me/watchlist: the lots the caller watches, most
// recently added first. The list is the caller's alone: every query names the
// session's account, and no parameter can name another.
func (m *Module) listWatchlist(w http.ResponseWriter, r *http.Request) error {
	p, err := caller(r)
	if err != nil {
		return err
	}
	page, err := pageOf(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := m.queries()
	ids, err := q.ListWatchlist(ctx, store.ListWatchlistParams{UserID: p.UserID, PageLimit: page.Limit(), PageOffset: page.Offset()})
	if err != nil {
		return fmt.Errorf("auctions: listing the watchlist: %w", err)
	}
	total, err := q.CountWatchlist(ctx, p.UserID)
	if err != nil {
		return fmt.Errorf("auctions: counting the watchlist: %w", err)
	}
	cards, err := m.lots.Cards(ctx, m.deps.Pool, ids, lotview.CardOptions{WatcherID: &p.UserID})
	if err != nil {
		return err
	}
	now, err := pg.ClockNow(ctx, m.deps.Pool)
	if err != nil {
		return fmt.Errorf("auctions: reading the clock: %w", err)
	}
	return httpx.JSON(w, http.StatusOK, lotCardList{Items: cards, Page: page.Info(total), ServerTime: now.UTC()})
}

// watchAuction serves PUT /v1/me/watchlist/{auction_id}. Watching a lot that is
// already watched changes nothing. A draft cannot be watched: it is not found.
func (m *Module) watchAuction(w http.ResponseWriter, r *http.Request) error {
	p, err := caller(r)
	if err != nil {
		return err
	}
	auctionID, err := httpx.PathUUID(r, "auction_id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := m.lots.Ref(ctx, m.deps.Pool, auctionID); err != nil {
		return err
	}
	if err := m.queries().AddToWatchlist(ctx, store.AddToWatchlistParams{UserID: p.UserID, AuctionID: auctionID}); err != nil {
		return fmt.Errorf("auctions: watching auction %s: %w", auctionID, err)
	}
	return httpx.OK(w)
}

// unwatchAuction serves DELETE /v1/me/watchlist/{auction_id}. Removing a lot that
// is not watched, or that does not exist, changes nothing and succeeds.
func (m *Module) unwatchAuction(w http.ResponseWriter, r *http.Request) error {
	p, err := caller(r)
	if err != nil {
		return err
	}
	auctionID, err := httpx.PathUUID(r, "auction_id")
	if err != nil {
		return err
	}
	if err := m.queries().RemoveFromWatchlist(r.Context(), store.RemoveFromWatchlistParams{UserID: p.UserID, AuctionID: auctionID}); err != nil {
		return fmt.Errorf("auctions: removing auction %s from the watchlist: %w", auctionID, err)
	}
	return httpx.OK(w)
}
