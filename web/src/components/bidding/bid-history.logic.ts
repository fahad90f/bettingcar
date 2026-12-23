/*
 * Keeping the bid list in step with the auction state, as the event stream's contract
 * describes: when the list is one bid behind, `state.last_bid` is the missing bid;
 * when it is further behind, it is reloaded from GET /v1/auctions/{auction_id}/bids.
 *
 * `seq` runs from 1 without gaps, so the list held here is always one unbroken run of
 * bids, newest first, starting at the newest bid known.
 */
import type { AuctionState, PublicBid } from './auction-live.logic';

/** Bids fetched per request. The API allows up to 60. */
export const BID_PAGE_SIZE = 24;

export interface BidSync {
  bids: readonly PublicBid[];
  /** The list cannot be completed from the state: its first page must be fetched. */
  reload: boolean;
}

export function syncBids(bids: readonly PublicBid[], auction: AuctionState): BidSync {
  const newest = bids[0]?.seq ?? 0;
  if (auction.bid_count <= newest) return { bids, reload: false };
  const last = auction.last_bid;
  if (auction.bid_count === newest + 1 && last?.seq === auction.bid_count) {
    return { bids: [last, ...bids], reload: false };
  }
  return { bids, reload: true };
}

/**
 * Adds a fetched page to the list. Bids already held are kept once. If the page does
 * not join up with what is held (more than a page of bids arrived in between), the
 * older, disconnected part is dropped rather than shown with a hole in it.
 */
export function mergeBids(held: readonly PublicBid[], page: readonly PublicBid[]): PublicBid[] {
  const bySeq = new Map<number, PublicBid>();
  for (const bid of [...held, ...page]) bySeq.set(bid.seq, bid);
  const sorted = [...bySeq.values()].sort((a, b) => b.seq - a.seq);
  const run: PublicBid[] = [];
  for (const bid of sorted) {
    const previous = run.at(-1);
    if (previous && previous.seq !== bid.seq + 1) break;
    run.push(bid);
  }
  return run;
}

/** True while bids older than the ones held exist. */
export function hasOlderBids(bids: readonly PublicBid[]): boolean {
  const oldest = bids.at(-1);
  return oldest !== undefined && oldest.seq > 1;
}

/**
 * The page that holds the first bid not yet loaded. Pages are counted from the newest
 * bid, which moves as bids arrive, so a page may overlap what is held; `mergeBids`
 * removes the overlap.
 */
export function nextBidPage(
  bids: readonly PublicBid[],
  bidCount: number,
  pageSize: number,
): number {
  const oldest = bids.at(-1);
  const loadedFromNewest = oldest ? bidCount - oldest.seq + 1 : 0;
  return Math.floor(Math.max(0, loadedFromNewest) / pageSize) + 1;
}
