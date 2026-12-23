import { describe, expect, it } from 'vitest';
import { amount, lot024Bids, lot024State } from '@/test/fixtures/bidding';
import type { PublicBid } from './auction-live.logic';
import { hasOlderBids, mergeBids, nextBidPage, syncBids } from './bid-history.logic';

/** The fixture's 14 bids, newest first, as the API lists them. */
const newestFirst = () => [...lot024Bids()].reverse();

const bid15: PublicBid = {
  seq: 15,
  alias: 'Bidder 6',
  amount: amount(8_475_000),
  accepted_at: '2026-12-23T11:02:36Z',
  extended: false,
};

const state15 = () => lot024State({ version: 18, bid_count: 15, last_bid: bid15 });

describe('syncBids', () => {
  it('changes nothing when the list is in step with the state', () => {
    const bids = newestFirst();
    expect(syncBids(bids, lot024State())).toEqual({ bids, reload: false });
  });

  it('adds the one new bid from the state, without asking the server', () => {
    const result = syncBids(newestFirst(), state15());
    expect(result.reload).toBe(false);
    expect(result.bids[0]).toEqual(bid15);
    expect(result.bids).toHaveLength(15);
  });

  it('asks for a reload when it is more than one bid behind', () => {
    const state = lot024State({ bid_count: 17, last_bid: { ...bid15, seq: 17 } });
    const bids = newestFirst();
    expect(syncBids(bids, state)).toEqual({ bids, reload: true });
  });

  it('asks for a reload when the state does not carry the missing bid', () => {
    const state = lot024State({ bid_count: 15, last_bid: null });
    expect(syncBids(newestFirst(), state).reload).toBe(true);
  });

  it('keeps a list that is ahead of an older state', () => {
    const ahead = [bid15, ...newestFirst()];
    expect(syncBids(ahead, lot024State())).toEqual({ bids: ahead, reload: false });
  });

  it('starts an empty list from the first bid', () => {
    const first = lot024Bids()[0] as PublicBid;
    const state = lot024State({ bid_count: 1, last_bid: first });
    expect(syncBids([], state)).toEqual({ bids: [first], reload: false });
    expect(syncBids([], lot024State({ bid_count: 0, last_bid: null }))).toEqual({
      bids: [],
      reload: false,
    });
  });
});

describe('mergeBids', () => {
  it('joins a page to the list, newest first, each bid once', () => {
    const held = newestFirst().slice(0, 8);
    const page = newestFirst().slice(6, 14);
    const merged = mergeBids(held, page);
    expect(merged.map((bid) => bid.seq)).toEqual([14, 13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1]);
  });

  it('drops the part that does not join up rather than show a hole', () => {
    const held = newestFirst().slice(8); // bids 6 to 1
    const page = [bid15, ...newestFirst().slice(0, 3)]; // bids 15 to 12
    expect(mergeBids(held, page).map((bid) => bid.seq)).toEqual([15, 14, 13, 12]);
  });
});

describe('paging', () => {
  it('knows when older bids remain', () => {
    expect(hasOlderBids(newestFirst().slice(0, 8))).toBe(true);
    expect(hasOlderBids(newestFirst())).toBe(false);
    expect(hasOlderBids([])).toBe(false);
  });

  it('asks for the page that holds the first bid not yet loaded', () => {
    expect(nextBidPage([], 14, 24)).toBe(1);
    expect(nextBidPage(newestFirst().slice(0, 5), 14, 5)).toBe(2);
    expect(nextBidPage(newestFirst().slice(0, 10), 14, 5)).toBe(3);
    // Two bids arrived since the first page was loaded: the pages have shifted, and
    // the page asked for overlaps what is held instead of skipping anything.
    expect(nextBidPage(newestFirst().slice(0, 5), 16, 5)).toBe(2);
  });
});
