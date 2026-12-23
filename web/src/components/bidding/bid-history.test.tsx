import { cleanup, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { renderBidding, resetBidding, settle } from '@/test/bidding-harness';
import { amount, lot024Bids, visitor } from '@/test/fixtures/bidding';
import { BidHistory } from './bid-history';

afterEach(() => {
  cleanup();
  resetBidding();
});

const history = () => within(screen.getByRole('region', { name: 'Bid history' }));
const rows = () => history().queryAllByRole('listitem');
const seqs = () => rows().map((row) => Number(row.textContent?.match(/^Bid (\d+)/)?.[1]));

/** A longer auction: 60 bids by five bidders. */
function manyBids(count: number) {
  const base = Date.parse('2026-12-23T06:00:00Z');
  return Array.from({ length: count }, (_, index) => ({
    seq: index + 1,
    alias: `Bidder ${(index % 5) + 1}`,
    amount: amount(7_900_000 + index * 25_000),
    accepted_at: new Date(base + index * 60_000).toISOString(),
    extended: false,
  }));
}

describe('BidHistory', () => {
  it('lists the newest bids first, under aliases, with amounts and exact times', async () => {
    renderBidding({ ui: <BidHistory />, viewer: visitor });

    await waitFor(() => expect(rows()).toHaveLength(8));
    expect(seqs()).toEqual([14, 13, 12, 11, 10, 9, 8, 7]);
    const newest = within(rows()[0] as HTMLElement);
    expect(newest.getByText('Bidder 3')).toBeInTheDocument();
    expect(newest.getByText('PKR 8,450,000')).toBeInTheDocument();
    expect(newest.getByText(/^\d\d:\d\d:\d\d PKT$/)).toBeInTheDocument();
    expect(history().getByText('14 bids, newest first')).toBeInTheDocument();
  });

  it('marks nobody as "You" for a visitor', async () => {
    renderBidding({ ui: <BidHistory />, viewer: visitor });
    await waitFor(() => expect(rows()).toHaveLength(8));
    expect(history().queryByText('You')).toBeNull();
  });

  it("marks the caller's own bids from their standing, and only theirs", async () => {
    renderBidding({ ui: <BidHistory />, viewer: { alias: 'Bidder 2' } });
    await waitFor(() => expect(rows()).toHaveLength(8));

    const mine = rows().filter((row) => within(row).queryByText('You'));
    expect(mine.length).toBeGreaterThan(0);
    for (const row of mine) expect(within(row).getByText('Bidder 2')).toBeInTheDocument();
    const others = rows().filter((row) => !within(row).queryByText('You'));
    for (const row of others) expect(within(row).queryByText('Bidder 2')).toBeNull();
  });

  it('adds a new bid from the live state without asking for the list again', async () => {
    const harness = renderBidding({
      ui: <BidHistory />,
      viewer: visitor,
      endsInMs: 3_600_000,
    });
    await waitFor(() => expect(rows()).toHaveLength(8));
    const requests = harness.server.countOf('GET', '/bids');

    harness.server.rivalBid(harness.auctionId);
    await waitFor(() => expect(seqs()[0]).toBe(15));
    // The short list keeps its length: the oldest row leaves as the new one arrives.
    expect(rows()).toHaveLength(8);
    expect(history().getByText('15 bids, newest first')).toBeInTheDocument();
    await settle();
    expect(harness.server.countOf('GET', '/bids')).toBe(requests);
  });

  it('notes the bid that extended the auction', async () => {
    const harness = renderBidding({ ui: <BidHistory />, viewer: visitor, endsInMs: 60_000 });
    await waitFor(() => expect(rows()).toHaveLength(8));
    harness.server.rivalBid(harness.auctionId);

    await waitFor(() => expect(seqs()[0]).toBe(15));
    expect(within(rows()[0] as HTMLElement).getByText('Extended the auction')).toBeInTheDocument();
    expect(history().getAllByText('Extended the auction')).toHaveLength(1);
  });

  it('shows all bids by paging through the history', async () => {
    const harness = renderBidding({
      ui: <BidHistory />,
      viewer: visitor,
      bids: manyBids(60),
      state: { min_next_bid: amount(9_400_000) },
    });
    await waitFor(() => expect(rows()).toHaveLength(8));
    expect(harness.server.countOf('GET', '/bids')).toBe(1);

    await harness.user.click(history().getByRole('button', { name: 'Show all 60 bids' }));
    await waitFor(() => expect(rows()).toHaveLength(60));
    expect(seqs()).toEqual(Array.from({ length: 60 }, (_, index) => 60 - index));
    // Pages of 24: the first was already loaded, two more complete the list.
    expect(harness.server.countOf('GET', '/bids')).toBe(3);

    await harness.user.click(history().getByRole('button', { name: 'Show fewer' }));
    expect(rows()).toHaveLength(8);
  });

  it('keeps every bid exactly once when bids arrive while it pages', async () => {
    const harness = renderBidding({
      ui: <BidHistory />,
      viewer: visitor,
      bids: manyBids(60),
      state: { min_next_bid: amount(9_400_000) },
      endsInMs: 3_600_000,
    });
    await waitFor(() => expect(rows()).toHaveLength(8));
    harness.server.setLatency(40);
    await harness.user.click(history().getByRole('button', { name: /^Show all/ }));
    harness.server.rivalBid(harness.auctionId);
    harness.server.rivalBid(harness.auctionId);

    await waitFor(() => expect(rows()).toHaveLength(62));
    expect(seqs()).toEqual(Array.from({ length: 62 }, (_, index) => 62 - index));
  });

  it('uses the first page the server rendered, without fetching it again', async () => {
    const bids = lot024Bids();
    const harness = renderBidding({
      ui: (
        <BidHistory
          initialBids={{
            items: [...bids].reverse(),
            page: { page: 1, page_size: 24, total: bids.length, total_pages: 1 },
          }}
        />
      ),
      viewer: visitor,
      bids,
    });
    expect(rows()).toHaveLength(8);
    await settle();
    expect(harness.server.countOf('GET', '/bids')).toBe(0);
  });

  it('says so when there are no bids yet', () => {
    renderBidding({
      ui: <BidHistory />,
      viewer: visitor,
      bids: [],
      state: { min_next_bid: amount(7_900_000) },
    });
    expect(history().getByText('No bids yet')).toBeInTheDocument();
    expect(
      history().getByText('Nobody has bid yet. The opening bid is PKR 7,900,000.'),
    ).toBeInTheDocument();
    expect(rows()).toHaveLength(0);
  });

  it('says so when the history cannot be loaded, and tries again when asked', async () => {
    const harness = renderBidding({ ui: <BidHistory />, viewer: visitor });
    harness.server.setOffline(true);
    expect(await screen.findByText(/We could not load the bid history/)).toBeInTheDocument();

    harness.server.setOffline(false);
    await harness.user.click(history().getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(rows()).toHaveLength(8));
  });
});
