'use client';

import { useCallback, useEffect, useMemo, useReducer, useRef } from 'react';
import { api, isApiError, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import type { MyAuctionStatus, Viewer } from './bid-view.logic';

/** Changes of version arrive in bursts near the end of an auction; ask once per burst. */
const REFRESH_DELAY_MS = 250;

interface StandingState {
  standing: MyAuctionStatus | null;
  /** The API answered that there is no session, whatever the page was rendered with. */
  signedOut: boolean;
  /** Counts requests for a refresh that the version did not cause. */
  requested: number;
}

type StandingAction =
  | { type: 'loaded'; standing: MyAuctionStatus }
  | { type: 'signed_out' }
  | { type: 'refresh' }
  | { type: 'bid_accepted'; result: Schema<'PlaceBidResult'> };

function standingReducer(state: StandingState, action: StandingAction): StandingState {
  switch (action.type) {
    case 'loaded':
      return { ...state, standing: action.standing, signedOut: false };
    case 'signed_out':
      return { ...state, standing: null, signedOut: true };
    case 'refresh':
      return { ...state, requested: state.requested + 1 };
    case 'bid_accepted': {
      if (!state.standing) return state;
      // The accepted bid is the caller's own, under their alias, and is now the
      // highest. The full standing follows from the server a moment later.
      const { bid } = action.result;
      return {
        ...state,
        standing: {
          ...state.standing,
          my_alias: bid.alias,
          is_leading: true,
          is_outbid: false,
          my_highest_bid: bid.amount,
          my_bid_count: state.standing.my_bid_count + 1,
        },
      };
    }
  }
}

export interface MyStanding {
  viewer: Viewer;
  /** Ask again now: after a refusal, or after terms were accepted. */
  refresh: () => void;
  /** Record the caller's own accepted bid without waiting for the next refresh. */
  noteAccepted: (result: Schema<'PlaceBidResult'>) => void;
}

export interface UseMyStandingOptions {
  auctionId: string;
  /** Whether the page was rendered for a signed-in account. Visitors are never asked about. */
  signedIn: boolean;
  /** The standing the server rendered the page with, if it fetched one. */
  initial?: MyAuctionStatus | null | undefined;
  /** The version of the auction state being shown: the standing is refreshed when it changes. */
  version: number;
}

/**
 * The caller's own standing in an auction (GET /v1/auctions/{auction_id}/me): whether
 * they may bid, what stands in the way, their alias and their highest bid. It is
 * private to the caller and is fetched from the browser, never placed in public props.
 */
export function useMyStanding({
  auctionId,
  signedIn,
  initial = null,
  version,
}: UseMyStandingOptions): MyStanding {
  const [state, dispatch] = useReducer(standingReducer, {
    standing: initial,
    signedOut: false,
    requested: 0,
  });
  const active = signedIn && !state.signedOut;
  // A standing the page arrived with belongs to the version it arrived with.
  const arrivedWith = useRef(initial ? version : null);
  // The first request goes out at once; later ones wait for a burst of changes to settle.
  const asked = useRef(initial !== null);

  useEffect(() => {
    if (!active) return undefined;
    if (state.requested === 0 && version === arrivedWith.current) return undefined;
    const controller = new AbortController();
    const delay = asked.current ? REFRESH_DELAY_MS : 0;
    asked.current = true;
    const timer = setTimeout(async () => {
      try {
        const standing = await unwrap(
          api.GET('/v1/auctions/{auction_id}/me', {
            params: { path: { auction_id: auctionId } },
            signal: controller.signal,
          }),
        );
        if (!controller.signal.aborted) dispatch({ type: 'loaded', standing });
      } catch (error) {
        if (controller.signal.aborted) return;
        // Any other failure keeps the standing already held; the next version asks again.
        if (isApiError(error) && error.status === 401) dispatch({ type: 'signed_out' });
      }
    }, delay);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [active, auctionId, version, state.requested]);

  const refresh = useCallback(() => dispatch({ type: 'refresh' }), []);
  const noteAccepted = useCallback(
    (result: Schema<'PlaceBidResult'>) => dispatch({ type: 'bid_accepted', result }),
    [],
  );

  const viewer = useMemo<Viewer>(
    () => (active ? { kind: 'member', standing: state.standing } : { kind: 'visitor' }),
    [active, state.standing],
  );
  return { viewer, refresh, noteAccepted };
}
