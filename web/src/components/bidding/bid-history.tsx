'use client';

import { useEffect, useId, useReducer } from 'react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { DateTime } from '@/components/ui/date-time';
import { Money } from '@/components/ui/money';
import { Skeleton } from '@/components/ui/skeleton';
import { Heading } from '@/components/ui/typography';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { cn } from '@/lib/cn';
import { formatCount, formatMoney } from '@/lib/format';
import type { PublicBid } from './auction-live.logic';
import { BID_PAGE_SIZE, hasOlderBids, mergeBids, nextBidPage, syncBids } from './bid-history.logic';
import { useBidding } from './bidding-provider';

export interface BidHistoryProps {
  /** The first page of the history, if the server fetched it for the first paint. */
  initialBids?: Schema<'PublicBidList'> | null;
  /** How many bids are shown before "Show all". */
  preview?: number;
  /** The level of the "Bid history" heading in the page outline. */
  headingLevel?: 2 | 3;
  className?: string;
}

interface HistoryState {
  /** One unbroken run of bids, newest first. */
  bids: readonly PublicBid[];
  /** False until the first page has been seen. */
  loaded: boolean;
  /** Showing every bid, loading older pages until there are none left. */
  expanded: boolean;
  failed: boolean;
  /** Changes to ask for the same page again after a failure. */
  attempt: number;
}

type HistoryAction =
  | { type: 'synced'; bids: readonly PublicBid[] }
  | { type: 'page'; bids: readonly PublicBid[] }
  | { type: 'failed' }
  | { type: 'retry' }
  | { type: 'expand' }
  | { type: 'collapse' };

function historyReducer(state: HistoryState, action: HistoryAction): HistoryState {
  switch (action.type) {
    case 'synced':
      return { ...state, bids: action.bids };
    case 'page':
      return { ...state, bids: mergeBids(state.bids, action.bids), loaded: true, failed: false };
    case 'failed':
      return { ...state, failed: true };
    case 'retry':
      return { ...state, failed: false, attempt: state.attempt + 1 };
    case 'expand':
      return { ...state, expanded: true };
    case 'collapse':
      return { ...state, expanded: false };
  }
}

/**
 * The accepted bids of the auction, newest first, under the bidders' per-auction
 * aliases. It follows the live state without asking again for what the state already
 * carries, and marks a bid as the caller's only when their own standing says which
 * alias is theirs. The short list keeps its length as bids arrive, so nothing below
 * it moves.
 */
export function BidHistory({
  initialBids = null,
  preview = 8,
  headingLevel = 2,
  className,
}: BidHistoryProps) {
  const { auction, phase, standing } = useBidding();
  const headingId = useId();
  const auctionId = auction.auction_id;
  const [state, dispatch] = useReducer(historyReducer, {
    bids: initialBids?.items ?? [],
    loaded: initialBids !== null,
    expanded: false,
    failed: false,
    attempt: 0,
  });

  // Bring the list in step with the state: add the one new bid it carries, or note
  // that the first page is needed.
  const sync = syncBids(state.bids, auction);
  useEffect(() => {
    if (sync.bids !== state.bids) dispatch({ type: 'synced', bids: sync.bids });
  }, [sync.bids, state.bids]);

  const needsFirstPage = (!state.loaded && auction.bid_count > 0) || sync.reload;
  const needsOlderPage =
    state.expanded && state.loaded && !needsFirstPage && hasOlderBids(state.bids);
  const page = needsFirstPage
    ? 1
    : needsOlderPage
      ? nextBidPage(state.bids, auction.bid_count, BID_PAGE_SIZE)
      : null;
  // The oldest bid held identifies how far paging has got.
  const cursor = state.bids.at(-1)?.seq ?? 0;

  useEffect(() => {
    if (page === null || state.failed) return undefined;
    const controller = new AbortController();
    void (async () => {
      try {
        const list = await unwrap(
          api.GET('/v1/auctions/{auction_id}/bids', {
            params: {
              path: { auction_id: auctionId },
              query: { page, page_size: BID_PAGE_SIZE },
            },
            signal: controller.signal,
          }),
        );
        if (!controller.signal.aborted) dispatch({ type: 'page', bids: list.items });
      } catch {
        if (!controller.signal.aborted) dispatch({ type: 'failed' });
      }
    })();
    return () => controller.abort();
  }, [auctionId, page, cursor, state.failed, state.attempt]);

  const bids = sync.bids;
  const shown = state.expanded ? bids : bids.slice(0, preview);
  const total = Math.max(auction.bid_count, bids.length);
  const loading = page !== null && !state.failed;
  const placeholders = !state.loaded && bids.length === 0 ? Math.min(preview, total) : 0;

  return (
    <section aria-labelledby={headingId} className={className}>
      <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
        <Heading level={headingLevel} size="title-3" id={headingId}>
          Bid history
        </Heading>
        <p className="text-small text-graphite tabular">
          {total === 0 ? 'No bids yet' : `${formatCount(total, 'bid')}, newest first`}
        </p>
      </div>

      {total === 0 ? (
        <p className="mt-3 border-t border-mineral pt-4 text-body text-graphite">
          {phase === 'upcoming'
            ? `Bidding has not opened. The opening bid is ${formatMoney(auction.opening_bid)}.`
            : `Nobody has bid yet. The opening bid is ${formatMoney(auction.opening_bid)}.`}
        </p>
      ) : (
        <ol className="mt-3 border-t border-mineral">
          {shown.map((bid) => {
            const mine = standing.alias !== null && bid.alias === standing.alias;
            return (
              <li
                key={bid.seq}
                className="grid grid-cols-[2.25rem_minmax(0,1fr)_auto] gap-x-3 border-b border-mineral py-3"
              >
                <span className="text-small leading-6 text-graphite tabular">
                  <span className="sr-only">Bid </span>
                  {bid.seq}
                </span>
                <span className="min-w-0">
                  <span className="flex flex-wrap items-center gap-x-2 text-body text-ink">
                    {bid.alias}
                    {mine && <Badge tone="green">You</Badge>}
                  </span>
                  <span className="block text-small text-graphite">
                    <DateTime value={bid.accepted_at} seconds hideWeekday />
                  </span>
                  {bid.extended && (
                    <span className="block text-small text-graphite">Extended the auction</span>
                  )}
                </span>
                <Money
                  value={bid.amount}
                  className={cn('text-body text-ink', bid.seq === total && 'font-semibold')}
                />
              </li>
            );
          })}
          {Array.from({ length: placeholders }, (_, index) => (
            <li key={`placeholder-${index}`} className="border-b border-mineral py-3">
              <Skeleton className="h-5 w-2/5" />
              <Skeleton className="mt-1.5 h-4 w-3/5" />
            </li>
          ))}
        </ol>
      )}

      <div className="mt-3 flex min-h-8 flex-wrap items-center gap-x-4 gap-y-2">
        {state.failed && (
          <p role="alert" className="text-small text-ink">
            We could not load the bid history.{' '}
            <Button
              variant="quiet"
              size="sm"
              className="-ml-1"
              onClick={() => dispatch({ type: 'retry' })}
            >
              Try again
            </Button>
          </p>
        )}
        {loading && state.loaded && (
          <p role="status" className="text-small text-graphite">
            Loading earlier bids
          </p>
        )}
        {!state.expanded && total > preview && (
          <Button variant="secondary" size="sm" onClick={() => dispatch({ type: 'expand' })}>
            Show all {formatCount(total, 'bid')}
          </Button>
        )}
        {state.expanded && !loading && !state.failed && total > preview && (
          <Button variant="secondary" size="sm" onClick={() => dispatch({ type: 'collapse' })}>
            Show fewer
          </Button>
        )}
      </div>
    </section>
  );
}
