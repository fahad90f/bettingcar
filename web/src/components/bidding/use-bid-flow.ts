'use client';

import { useCallback, useEffect, useMemo, useReducer, useRef } from 'react';
import { api, isApiError, unwrap } from '@/lib/api/client';
import { compareAmounts } from '@/lib/amount';
import { serverNow } from '@/lib/clock';
import type { AuctionPhase, AuctionState } from './auction-live.logic';
import {
  bidFractionDigits,
  checkAmount,
  classifyBidFailure,
  explainRefusal,
  flowReducer,
  initialFlowState,
  minimumCauseFor,
  toEntryAmount,
  type AmountCheck,
  type AmountRules,
  type BidCommandStatus,
  type BidFlowState,
  type BidQuote,
  type BidRejection,
  type FlowStep,
  type FlowTimings,
  type MinimumNotice,
  type PlaceBidResult,
} from './bid-flow.logic';
import type { Standing } from './bid-view.logic';

export interface BidFlow {
  state: BidFlowState;
  rules: AmountRules;
  /** The entered amount against the auction's rules as they are now. */
  check: AmountCheck;
  /** Decimal places the amount field accepts. */
  fractionDigits: number;
  setAmount: (amount: string) => void;
  blurAmount: () => void;
  /** Fills the field with the next minimum. Does nothing else. */
  fillMinimum: () => void;
  /** Opens the dialog at the amount, for the bar. */
  openEntry: () => void;
  /** Asks for the review of the entered amount. Places nothing. */
  requestReview: () => void;
  acceptTerms: (version: string) => void;
  /** The person has confirmed who they are: ask for the review again. */
  verified: () => void;
  /** The final button: submits the reviewed quote, once. */
  confirm: () => void;
  /** Asks again for the stored outcome of a bid whose answer never arrived. */
  checkAgain: () => void;
  /** Back to the amount after a refusal. */
  editAmount: () => void;
  dismiss: () => void;
  reopen: () => void;
}

export interface UseBidFlowOptions {
  auction: AuctionState;
  phase: AuctionPhase;
  standing: Standing;
  timings: FlowTimings;
  /** Hands a state from a bid response to the live state. */
  observe: (state: AuctionState) => void;
  refreshStanding: () => void;
  noteAccepted: (result: PlaceBidResult) => void;
}

function newIdempotencyKey(): string {
  if (typeof crypto.randomUUID === 'function') return crypto.randomUUID();
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('');
}

const pause = (milliseconds: number) =>
  new Promise<void>((resolve) => {
    setTimeout(resolve, milliseconds);
  });

const ENDED_CODE: Partial<Record<AuctionPhase, string>> = {
  upcoming: 'auction_not_started',
  confirming: 'auction_closed',
  closed: 'auction_closed',
  cancelled: 'auction_cancelled',
};

/**
 * Runs the bid flow (bid-flow.logic.ts) against the API: the quote, the one request
 * that places a bid, and the recovery of its outcome when the answer is lost. Every
 * request here follows from a state the reducer reached; none is made on its own
 * initiative, and none is repeated without the person asking.
 */
export function useBidFlow({
  auction,
  phase,
  standing,
  timings,
  observe,
  refreshStanding,
  noteAccepted,
}: UseBidFlowOptions): BidFlow {
  const [state, dispatch] = useReducer(flowReducer, initialFlowState);
  const { step } = state;
  const auctionId = auction.auction_id;

  const rules = useMemo<AmountRules>(
    () => ({
      minNextBid: auction.min_next_bid,
      bidUnit: auction.bid_unit,
      bidLimit: standing.bidLimit,
    }),
    [auction.min_next_bid, auction.bid_unit, standing.bidLimit],
  );
  const check = useMemo(() => checkAmount(state.amount, rules), [state.amount, rules]);
  const fractionDigits = bidFractionDigits(auction.bid_unit);

  // What requests that outlive a render need to read when they finish.
  const latest = useRef({ auction, bidLimit: standing.bidLimit });
  useEffect(() => {
    latest.current = { auction, bidLimit: standing.bidLimit };
  });

  /** The newer of the state held and one that came with a response. */
  const newest = useCallback((incoming: AuctionState | undefined): AuctionState => {
    const held = latest.current.auction;
    return incoming && incoming.version > held.version ? incoming : held;
  }, []);

  // A decision is shown once, whichever way it arrived.
  const settled = useRef(new Set<string>());

  const settleAccepted = useCallback(
    (key: string, result: PlaceBidResult) => {
      if (settled.current.has(key)) return;
      settled.current.add(key);
      dispatch({ type: 'bid_accepted', key, result });
      observe(result.state);
      noteAccepted(result);
      refreshStanding();
    },
    [observe, noteAccepted, refreshStanding],
  );

  const settleRejected = useCallback(
    (key: string, rejection: BidRejection, quote: BidQuote) => {
      if (settled.current.has(key)) return;
      settled.current.add(key);
      if (rejection.state) observe(rejection.state);
      const current = newest(rejection.state);
      const minimum = rejection.min_next_bid ?? current.min_next_bid;

      const cause = minimumCauseFor(rejection.code);
      let notice: MinimumNotice | null = null;
      if (cause) {
        const minimumMoved = compareAmounts(minimum.amount, quote.min_required.amount) !== 0;
        notice = {
          cause: cause === 'another_bid' && !minimumMoved ? 'auction_changed' : cause,
          submitted: true,
        };
      }
      dispatch({
        type: 'bid_rejected',
        key,
        notice,
        explanation: explainRefusal(rejection.code, {
          auction: current,
          bidLimit: latest.current.bidLimit,
          detail: rejection.detail,
          blockers: rejection.blockers,
        }),
      });
      refreshStanding();
    },
    [observe, newest, refreshStanding],
  );

  // The quote: requested when, and only when, the flow asks for one.
  const { amount } = state;
  useEffect(() => {
    if (step.name !== 'quoting') return undefined;
    const controller = new AbortController();
    void (async () => {
      try {
        const quote = await unwrap(
          api.POST('/v1/auctions/{auction_id}/bid-quotes', {
            params: { path: { auction_id: auctionId } },
            body: step.acceptTerms
              ? { amount, accept_terms_version: step.acceptTerms }
              : { amount },
            signal: controller.signal,
          }),
        );
        if (controller.signal.aborted) return;
        if (step.acceptTerms) refreshStanding();
        const held = latest.current.auction;
        if (held.version > quote.auction_version) {
          // The auction moved on while the quote was on its way.
          const moved = compareAmounts(held.min_next_bid.amount, quote.min_required.amount) !== 0;
          dispatch({
            type: 'review_invalidated',
            notice: { cause: moved ? 'another_bid' : 'auction_changed', submitted: false },
          });
          return;
        }
        dispatch({
          type: 'quote_received',
          quote,
          now: Date.now(),
          armDelayMs: timings.armDelayMs,
        });
      } catch (error) {
        if (controller.signal.aborted) return;
        if (isApiError(error, 'terms_acceptance_required', 'terms_version_mismatch')) {
          dispatch({
            type: 'terms_required',
            mismatch: error.code === 'terms_version_mismatch',
          });
          refreshStanding();
          return;
        }
        if (isApiError(error, 'reauth_required')) {
          dispatch({ type: 'verification_required' });
          return;
        }
        const failure = classifyBidFailure(error);
        if (failure.kind === 'rejected') {
          const { rejection } = failure;
          if (rejection.state) observe(rejection.state);
          const cause = minimumCauseFor(rejection.code);
          if (cause) {
            dispatch({ type: 'review_invalidated', notice: { cause, submitted: false } });
          } else {
            dispatch({
              type: 'quote_refused',
              explanation: explainRefusal(rejection.code, {
                auction: newest(rejection.state),
                bidLimit: latest.current.bidLimit,
                detail: rejection.detail,
                blockers: rejection.blockers,
              }),
            });
          }
          refreshStanding();
          return;
        }
        dispatch({
          type: 'quote_refused',
          explanation: explainRefusal(
            failure.kind === 'not_decided' ? failure.code : 'network_error',
            {
              auction: latest.current.auction,
              bidLimit: latest.current.bidLimit,
              detail: failure.kind === 'not_decided' ? failure.detail : undefined,
              retryAfterSeconds:
                failure.kind === 'not_decided' ? failure.retryAfterSeconds : undefined,
            },
          ),
        });
      }
    })();
    return () => controller.abort();
  }, [step, amount, auctionId, timings.armDelayMs, observe, newest, refreshStanding]);

  // The bid: sent once for each time the flow enters `submitting`, and never
  // cancelled by a re-render. A timeout stops the wait, not the bid; what happened to
  // it is then read from the stored outcome.
  const sent = useRef<FlowStep | null>(null);
  useEffect(() => {
    if (step.name !== 'submitting' || sent.current === step) return;
    sent.current = step;
    const { quote, key } = step;
    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), timings.placeBidTimeoutMs);
    void (async () => {
      try {
        const result = await unwrap(
          api.POST('/v1/auctions/{auction_id}/bids', {
            params: { path: { auction_id: auctionId }, header: { 'Idempotency-Key': key } },
            body: { quote_id: quote.quote_id, amount: quote.amount.amount },
            signal: controller.signal,
          }),
        );
        settleAccepted(key, result);
      } catch (error) {
        const failure = classifyBidFailure(error);
        if (failure.kind === 'rejected') {
          settleRejected(key, failure.rejection, quote);
        } else if (failure.kind === 'not_decided') {
          dispatch({
            type: 'bid_not_decided',
            key,
            explanation: explainRefusal(failure.code, {
              auction: latest.current.auction,
              bidLimit: latest.current.bidLimit,
              detail: failure.detail,
              retryAfterSeconds: failure.retryAfterSeconds,
            }),
          });
        } else {
          dispatch({ type: 'response_lost', key });
        }
      } finally {
        clearTimeout(timeout);
      }
    })();
  }, [step, auctionId, timings.placeBidTimeoutMs, settleAccepted, settleRejected]);

  // The stored outcome, asked for before anything else is offered.
  useEffect(() => {
    if (step.name !== 'recovering') return undefined;
    const { key, quote } = step;
    let cancelled = false;
    const requests = new AbortController();

    const readOutcome = async (): Promise<BidCommandStatus> => {
      const attempt = new AbortController();
      const abort = () => attempt.abort();
      requests.signal.addEventListener('abort', abort);
      const timeout = setTimeout(abort, timings.lookupTimeoutMs);
      try {
        return await unwrap(
          api.GET('/v1/me/bid-commands/{idempotency_key}', {
            params: { path: { idempotency_key: key } },
            signal: attempt.signal,
          }),
        );
      } finally {
        clearTimeout(timeout);
        requests.signal.removeEventListener('abort', abort);
      }
    };

    void (async () => {
      // "Not found" can mean the bid is still on its way, so it is asked more than once.
      let notStored = false;
      for (const delay of [0, ...timings.lookupRetryDelaysMs]) {
        if (delay > 0) await pause(delay);
        if (cancelled) return;
        try {
          const command = await readOutcome();
          if (cancelled) return;
          if (command.status === 'accepted' && command.result) {
            settleAccepted(key, command.result);
            return;
          }
          if (command.status === 'rejected' && command.rejection) {
            settleRejected(key, command.rejection, quote);
            return;
          }
          notStored = false;
        } catch (error) {
          if (cancelled) return;
          notStored = isApiError(error) && error.status === 404;
        }
      }
      dispatch(
        notStored
          ? { type: 'lookup_missing', key, now: Date.now(), armDelayMs: timings.armDelayMs }
          : { type: 'lookup_failed', key },
      );
    })();

    return () => {
      cancelled = true;
      requests.abort();
    };
  }, [step, timings, settleAccepted, settleRejected]);

  // A review is only good for the auction as it was when the quote was issued.
  const { version } = auction;
  const minimumNow = auction.min_next_bid.amount;
  useEffect(() => {
    if (step.name !== 'review' && step.name !== 'not_received') return;
    if (version <= step.quote.auction_version) return;
    const moved = compareAmounts(minimumNow, step.quote.min_required.amount) !== 0;
    dispatch({
      type: 'review_invalidated',
      notice: { cause: moved ? 'another_bid' : 'auction_changed', submitted: false },
    });
  }, [step, version, minimumNow]);

  // ...and only until the quote expires, on the server's clock.
  useEffect(() => {
    if (step.name !== 'review' && step.name !== 'not_received') return undefined;
    const remaining = Date.parse(step.quote.expires_at) - serverNow();
    const timer = setTimeout(
      () =>
        dispatch({
          type: 'review_invalidated',
          notice: { cause: 'quote_expired', submitted: false },
        }),
      Math.max(0, remaining),
    );
    return () => clearTimeout(timer);
  }, [step]);

  // Bidding ended while the dialog was open: say so instead of offering a button.
  useEffect(() => {
    const code = ENDED_CODE[phase];
    if (!code) return;
    dispatch({
      type: 'bidding_ended',
      explanation: explainRefusal(code, {
        auction: latest.current.auction,
        bidLimit: latest.current.bidLimit,
      }),
    });
  }, [phase, step.name]);

  const needsTerms = !standing.termsAccepted;
  const minimum = auction.min_next_bid;

  return {
    state,
    rules,
    check,
    fractionDigits,
    setAmount: useCallback(
      (value: string) => dispatch({ type: 'amount_changed', amount: value }),
      [],
    ),
    blurAmount: useCallback(() => dispatch({ type: 'amount_blurred' }), []),
    fillMinimum: useCallback(
      () => dispatch({ type: 'minimum_used', amount: toEntryAmount(minimum, fractionDigits) }),
      [minimum, fractionDigits],
    ),
    openEntry: useCallback(() => dispatch({ type: 'entry_opened' }), []),
    requestReview: useCallback(
      () => dispatch({ type: 'review_requested', check, needsTerms }),
      [check, needsTerms],
    ),
    acceptTerms: useCallback(
      (accepted: string) => dispatch({ type: 'terms_accepted', version: accepted }),
      [],
    ),
    verified: useCallback(() => dispatch({ type: 'verified' }), []),
    confirm: useCallback(
      () =>
        dispatch({
          type: 'confirmed',
          key: newIdempotencyKey(),
          now: Date.now(),
          serverNow: serverNow(),
        }),
      [],
    ),
    checkAgain: useCallback(() => dispatch({ type: 'lookup_restarted' }), []),
    editAmount: useCallback(() => dispatch({ type: 'edit_requested' }), []),
    dismiss: useCallback(() => dispatch({ type: 'dismissed' }), []),
    reopen: useCallback(() => dispatch({ type: 'reopened' }), []),
  };
}
