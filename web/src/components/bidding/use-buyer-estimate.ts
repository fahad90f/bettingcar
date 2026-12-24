'use client';

import { useCallback, useEffect, useReducer } from 'react';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { compareAmounts } from '@/lib/amount';

export type BuyerCostBreakdown = Schema<'BuyerCostBreakdown'>;

interface EstimateState {
  /** The last breakdown the server returned. Its own `amount` says which bid it prices. */
  breakdown: BuyerCostBreakdown | null;
  /** The amount of the latest request that finished, and whether it failed. */
  settled: { amount: string; failed: boolean } | null;
  retries: number;
}

type EstimateAction =
  | { type: 'priced'; amount: string; breakdown: BuyerCostBreakdown }
  | { type: 'failed'; amount: string }
  | { type: 'retry' };

function estimateReducer(state: EstimateState, action: EstimateAction): EstimateState {
  switch (action.type) {
    case 'priced':
      return {
        ...state,
        breakdown: action.breakdown,
        settled: { amount: action.amount, failed: false },
      };
    case 'failed':
      return { ...state, settled: { amount: action.amount, failed: true } };
    case 'retry':
      return { ...state, settled: null, retries: state.retries + 1 };
  }
}

export interface BuyerEstimate {
  /**
   * The last figures the server confirmed, or null before the first answer. While a
   * new amount is being priced these are still the figures for the previous one, and
   * `breakdown.amount` says so.
   */
  breakdown: BuyerCostBreakdown | null;
  /** The amount now wanted is not the one `breakdown` prices, and a request is under way. */
  refreshing: boolean;
  /** The latest request failed. `breakdown`, if any, is for an earlier amount. */
  failed: boolean;
  retry: () => void;
}

const sameAmount = (a: string, b: string) => compareAmounts(a, b) === 0;

/**
 * What a buyer would pay for a bid of `amount`, from POST /v1/fees/buyer-estimate:
 * the calculator that also prices quotes and settlement statements. No fee is ever
 * worked out in the browser. Requests wait for typing to pause and a newer amount
 * abandons the request before it.
 */
export function useBuyerEstimate(
  /** Prices with this auction's frozen fee schedule; null for the current schedule. */
  auctionId: string | null,
  /** A canonical decimal string, or null when there is nothing to price. */
  amount: string | null,
  options: { initial?: BuyerCostBreakdown | null | undefined; debounceMs: number },
): BuyerEstimate {
  const [state, dispatch] = useReducer(estimateReducer, {
    breakdown: options.initial ?? null,
    settled: options.initial ? { amount: options.initial.amount.amount, failed: false } : null,
    retries: 0,
  });

  const current =
    amount !== null && state.settled !== null && sameAmount(state.settled.amount, amount);
  const { debounceMs } = options;

  useEffect(() => {
    if (amount === null || current) return undefined;
    const controller = new AbortController();
    const timer = setTimeout(async () => {
      try {
        const breakdown = await unwrap(
          api.POST('/v1/fees/buyer-estimate', {
            body: auctionId === null ? { amount } : { amount, auction_id: auctionId },
            signal: controller.signal,
          }),
        );
        if (!controller.signal.aborted) dispatch({ type: 'priced', amount, breakdown });
      } catch {
        if (!controller.signal.aborted) dispatch({ type: 'failed', amount });
      }
    }, debounceMs);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [auctionId, amount, current, debounceMs, state.retries]);

  const retry = useCallback(() => dispatch({ type: 'retry' }), []);

  return {
    breakdown: state.breakdown,
    refreshing: amount !== null && !current,
    failed: current && state.settled !== null && state.settled.failed,
    retry,
  };
}
