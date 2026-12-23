package lotview

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fahad90f/bettingcar/internal/lotview/store"
	"github.com/fahad90f/bettingcar/internal/platform/money"
	"github.com/fahad90f/bettingcar/internal/platform/pg"
)

// State returns the public state of one auction, or ErrNotFound for an auction
// that does not exist or is still a draft.
//
// Inside a transaction it shows the transaction's own changes, which is how the
// bidding engine builds the state a bid produced before it commits.
func (r *Reader) State(ctx context.Context, q pg.DBTX, auctionID uuid.UUID) (AuctionState, error) {
	states, err := r.States(ctx, q, []uuid.UUID{auctionID})
	if err != nil {
		return AuctionState{}, err
	}
	if len(states) == 0 {
		return AuctionState{}, notFound("auction")
	}
	return states[0], nil
}

// States returns the public state of the given auctions in the order of ids. An id
// that is not a public auction is left out, so the result can be shorter than ids.
// Every state of one call carries the same server_time.
func (r *Reader) States(ctx context.Context, q pg.DBTX, ids []uuid.UUID) ([]AuctionState, error) {
	if len(ids) == 0 {
		return []AuctionState{}, nil
	}
	rows, err := store.New(q).ListAuctionStates(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("lotview: reading auction states: %w", err)
	}
	found := make(map[uuid.UUID]AuctionState, len(rows))
	for _, row := range rows {
		state, err := stateFromRow(row)
		if err != nil {
			return nil, err
		}
		found[row.AuctionID] = state
	}
	return inOrder(ids, found), nil
}

// Bids returns one page of an auction's bid history, newest first, and the number
// of bids in all. It returns ErrNotFound for an auction that is not public. A limit
// of zero or less returns the total alone.
func (r *Reader) Bids(ctx context.Context, q pg.DBTX, auctionID uuid.UUID, limit, offset int) ([]PublicBid, int, error) {
	queries := store.New(q)
	count, err := queries.CountPublicBids(ctx, auctionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, notFound("auction")
	}
	if err != nil {
		return nil, 0, fmt.Errorf("lotview: counting bids: %w", err)
	}
	total := int(count)
	offset = max(offset, 0)
	if limit <= 0 || offset >= total {
		return []PublicBid{}, total, nil
	}
	rows, err := queries.ListPublicBids(ctx, store.ListPublicBidsParams{
		AuctionID:  auctionID,
		PageLimit:  int32(min(limit, math.MaxInt32)),
		PageOffset: int32(min(offset, math.MaxInt32)),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("lotview: reading bids: %w", err)
	}
	bids := make([]PublicBid, 0, len(rows))
	for _, row := range rows {
		if err := knownCurrency(row.Currency, auctionID); err != nil {
			return nil, 0, err
		}
		bids = append(bids, PublicBid{
			Seq:        int(row.Seq),
			Alias:      Alias(int(row.AliasNo)),
			Amount:     money.FromMinor(row.AmountMinor, row.Currency),
			AcceptedAt: row.AcceptedAt.UTC(),
			Extended:   row.Extended,
		})
	}
	return bids, total, nil
}

// stateFromRow turns a row of public_auctions, with its highest bid, into the
// contract's AuctionState. Nothing is decided here: the next minimum, the reserve
// status, the phase and the result are the view's, because only the view may look
// at the reserve.
func stateFromRow(row store.ListAuctionStatesRow) (AuctionState, error) {
	currency := row.Currency
	if err := knownCurrency(currency, row.AuctionID); err != nil {
		return AuctionState{}, err
	}
	state := AuctionState{
		AuctionID:              row.AuctionID,
		LotNumber:              int(row.LotNumber),
		Version:                row.Version,
		Status:                 PublicAuctionStatus(row.Status),
		Phase:                  AuctionPhase(row.Phase),
		Currency:               currency,
		OpeningBid:             money.FromMinor(row.OpeningMinor, currency),
		CurrentBid:             money.FromMinorPtr(row.CurrentBidMinor, currency),
		BidCount:               int(row.BidCount),
		MinNextBid:             money.FromMinor(row.MinNextBidMinor, currency),
		Increment:              money.FromMinor(row.IncrementMinor, currency),
		BidUnit:                money.FromMinor(int64(row.BidUnitMinor), currency),
		ReserveStatus:          ReserveStatus(row.ReserveStatus),
		StartsAt:               row.StartsAt.UTC(),
		EndsAt:                 row.EndsAt.UTC(),
		ScheduledEndsAt:        row.ScheduledEndsAt.UTC(),
		Extended:               row.EndsAt.After(row.ScheduledEndsAt),
		ExtensionCount:         int(row.ExtensionCount),
		ExtensionWindowSeconds: int(row.ExtensionWindowSeconds),
		ExtensionSeconds:       int(row.ExtensionSeconds),
		ClosedAt:               endedAt(row.ClosedAt, row.CancelledAt),
		ServerTime:             row.ServerTime.UTC(),
	}
	if row.LeaderAliasNo != nil {
		alias := Alias(int(*row.LeaderAliasNo))
		state.LeaderAlias = &alias
	}
	if row.LastBidSeq != nil && row.LastBidAliasNo != nil && row.LastBidAmountMinor != nil && row.LastBidAcceptedAt != nil {
		state.LastBid = &PublicBid{
			Seq:        int(*row.LastBidSeq),
			Alias:      Alias(int(*row.LastBidAliasNo)),
			Amount:     money.FromMinor(*row.LastBidAmountMinor, currency),
			AcceptedAt: row.LastBidAcceptedAt.UTC(),
			Extended:   row.LastBidExtended,
		}
	}
	if row.Result != nil {
		result := AuctionResult(*row.Result)
		state.Result = &result
		state.FinalAmount = money.FromMinorPtr(highestOffer(row.FinalAmountMinor, row.CurrentBidMinor), currency)
	}
	return state, nil
}

// highestOffer is the amount that goes with a result: the recorded final amount,
// or the highest accepted bid when the outcome row carries none. The schema checks
// the final amount of a closed auction against the bid ledger but leaves it free
// for a cancelled one, and the contract promises the highest offer for both.
func highestOffer(finalMinor, currentBidMinor *int64) *int64 {
	if finalMinor != nil {
		return finalMinor
	}
	return currentBidMinor
}

// priceFor chooses the one price a card shows. It follows the recorded result and
// nothing else: while a deadline has passed but the close is not committed, the
// lot still shows its highest bid, because whether that bid bought the car depends
// on a reserve only the closing transaction may read.
func priceFor(result *string, finalMinor, currentBidMinor *int64, openingMinor int64, currency string) DisplayPrice {
	amount := func(kind DisplayPriceKind, minor int64) DisplayPrice {
		a := money.FromMinor(minor, currency)
		return DisplayPrice{Kind: kind, Amount: &a}
	}
	if result == nil {
		if currentBidMinor != nil {
			return amount(PriceCurrentBid, *currentBidMinor)
		}
		return amount(PriceOpeningBid, openingMinor)
	}
	offer := highestOffer(finalMinor, currentBidMinor)
	switch {
	case offer == nil:
		return DisplayPrice{Kind: PriceNoBids}
	case AuctionResult(*result) == ResultSold:
		return amount(PriceSoldFor, *offer)
	default:
		return amount(PriceFinalOffer, *offer)
	}
}

// endedAt is when an auction ended for good: the close, or the cancellation.
func endedAt(closedAt, cancelledAt *time.Time) *time.Time {
	at := closedAt
	if at == nil {
		at = cancelledAt
	}
	if at == nil {
		return nil
	}
	utc := at.UTC()
	return &utc
}

// knownCurrency guards the money formatting, which panics for a currency that is
// not registered. Publication requires a fee schedule in the auction's currency,
// so this fails only for a row that was written around the application.
func knownCurrency(currency string, auctionID uuid.UUID) error {
	if !money.Known(currency) {
		return fmt.Errorf("lotview: auction %s is priced in %q, which is not a registered currency", auctionID, currency)
	}
	return nil
}

// inOrder returns the found items in the order of ids, skipping what was not
// found.
func inOrder[T any](ids []uuid.UUID, found map[uuid.UUID]T) []T {
	out := make([]T, 0, len(ids))
	for _, id := range ids {
		if item, ok := found[id]; ok {
			out = append(out, item)
		}
	}
	return out
}
