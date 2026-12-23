package lotview

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/fahad90f/bettingcar/internal/lotview/store"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// CardOptions says who the cards are for.
type CardOptions struct {
	// WatcherID is the signed-in caller, or nil for a visitor. With it every card
	// says whether that account watches the lot; without it Watching is null.
	// Pass the session's own user id, never one a client supplied.
	WatcherID *uuid.UUID
}

// Ref returns what names one public lot, or ErrNotFound.
func (r *Reader) Ref(ctx context.Context, q pg.DBTX, auctionID uuid.UUID) (LotRef, error) {
	refs, err := r.Refs(ctx, q, []uuid.UUID{auctionID})
	if err != nil {
		return LotRef{}, err
	}
	if len(refs) == 0 {
		return LotRef{}, notFound("lot")
	}
	return refs[0], nil
}

// Refs returns what names the given lots, in the order of ids. An id that is not a
// public auction is left out.
func (r *Reader) Refs(ctx context.Context, q pg.DBTX, ids []uuid.UUID) ([]LotRef, error) {
	if len(ids) == 0 {
		return []LotRef{}, nil
	}
	rows, err := store.New(q).ListLotRefs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("lotview: reading lots: %w", err)
	}
	found := make(map[uuid.UUID]LotRef, len(rows))
	for _, row := range rows {
		found[row.AuctionID] = LotRef{
			AuctionID: row.AuctionID,
			LotNumber: int(row.LotNumber),
			Slug:      publicSlug(int(row.LotNumber), row.Slug),
			Title:     titleOf(row.ModelYear, row.Make, row.Model, row.Trim),
		}
	}
	return inOrder(ids, found), nil
}

// Card returns the catalogue card of one public lot, or ErrNotFound.
func (r *Reader) Card(ctx context.Context, q pg.DBTX, auctionID uuid.UUID, opts CardOptions) (LotCard, error) {
	cards, err := r.Cards(ctx, q, []uuid.UUID{auctionID}, opts)
	if err != nil {
		return LotCard{}, err
	}
	if len(cards) == 0 {
		return LotCard{}, notFound("lot")
	}
	return cards[0], nil
}

// Cards returns the catalogue cards of the given lots, in the order of ids. The
// caller chooses and orders the ids (a search, a watchlist, a seller's lots); this
// method decides what each card may say.
//
// An id that is not a public auction is left out. So is a published lot whose
// listing lacks a fact the card requires, which a completed submission never
// does: that is logged, and one faulty row does not take a whole page down.
func (r *Reader) Cards(ctx context.Context, q pg.DBTX, ids []uuid.UUID, opts CardOptions) ([]LotCard, error) {
	if len(ids) == 0 {
		return []LotCard{}, nil
	}
	rows, err := store.New(q).ListLotCards(ctx, store.ListLotCardsParams{WatcherID: opts.WatcherID, AuctionIds: ids})
	if err != nil {
		return nil, fmt.Errorf("lotview: reading lot cards: %w", err)
	}
	listingIDs := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		listingIDs = append(listingIDs, row.ListingID)
	}
	covers, err := r.covers(ctx, q, listingIDs)
	if err != nil {
		return nil, err
	}

	found := make(map[uuid.UUID]LotCard, len(rows))
	for _, row := range rows {
		if err := knownCurrency(row.Currency, row.AuctionID); err != nil {
			return nil, err
		}
		card, missing := cardFromRow(row)
		if len(missing) > 0 {
			r.log.WarnContext(ctx, "lotview: a published lot is left out of a list: its listing lacks required public facts",
				"auction_id", row.AuctionID, "missing", missing)
			continue
		}
		if cover, ok := covers[row.ListingID]; ok {
			card.Cover = &cover
		}
		if opts.WatcherID != nil {
			watching := row.Watching
			card.Watching = &watching
		}
		found[row.AuctionID] = card
	}
	return inOrder(ids, found), nil
}

// cardFromRow builds a card without its cover and watch flag. missing names the
// required facts the listing does not have.
func cardFromRow(row store.ListLotCardsRow) (card LotCard, missing []string) {
	require := func(name string, present bool) {
		if !present {
			missing = append(missing, name)
		}
	}
	makeName, model, city := text(row.Make), text(row.Model), text(row.PickupCity)
	require("make", makeName != nil)
	require("model", model != nil)
	require("year", row.ModelYear != nil)
	require("city", city != nil)
	require("mileage_km", row.MileageKm != nil)
	require("transmission", row.Transmission != nil)
	require("fuel_type", row.FuelType != nil)
	require("body_type", row.BodyType != nil)
	if len(missing) > 0 {
		return LotCard{}, missing
	}

	var result *AuctionResult
	if row.Result != nil {
		r := AuctionResult(*row.Result)
		result = &r
	}
	return LotCard{
		AuctionID:     row.AuctionID,
		LotNumber:     int(row.LotNumber),
		Slug:          publicSlug(int(row.LotNumber), row.Slug),
		Title:         titleOf(row.ModelYear, row.Make, row.Model, row.Trim),
		Year:          int(*row.ModelYear),
		Make:          *makeName,
		Model:         *model,
		Trim:          text(row.Trim),
		City:          *city,
		MileageKM:     int(*row.MileageKm),
		Transmission:  *row.Transmission,
		FuelType:      *row.FuelType,
		BodyType:      *row.BodyType,
		Phase:         AuctionPhase(row.Phase),
		DisplayPrice:  priceFor(row.Result, row.FinalAmountMinor, row.CurrentBidMinor, row.OpeningMinor, row.Currency),
		BidCount:      int(row.BidCount),
		ReserveStatus: ReserveStatus(row.ReserveStatus),
		StartsAt:      row.StartsAt.UTC(),
		EndsAt:        row.EndsAt.UTC(),
		Extended:      row.EndsAt.After(row.ScheduledEndsAt),
		Result:        result,
		ClosedAt:      endedAt(row.ClosedAt, row.CancelledAt),
		IsDemo:        row.IsDemo,
	}, nil
}

// titleOf is Title for nullable columns.
func titleOf(year *int32, makeName, model, trim *string) string {
	value := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	y := 0
	if year != nil {
		y = int(*year)
	}
	return Title(y, value(makeName), value(model), value(trim))
}
