/*
 * The steps between "I want to bid this much" and a decision by the server, as a pure
 * state machine. The rules it enforces:
 *
 *   - Entering an amount, using the minimum and opening the review change nothing on
 *     the server. Exactly one action submits a bid: `confirmed`, and only from the
 *     review of a server quote that is still current.
 *   - One confirmation has one idempotency key. The key stays with the flow until
 *     the server's decision is known, and a decision is accepted only for the key
 *     that is waiting for it.
 *   - Nothing here raises an amount or sends a bid again. After a refusal the amount
 *     the person entered is kept as it was, and a new review and a new confirmation
 *     are needed.
 *
 * The requests themselves are made by use-bid-flow.ts.
 */
import { market } from '@/config/market';
import { compareAmounts, toMinorUnits } from '@/lib/amount';
import { isApiError } from '@/lib/api/errors';
import type { Schema } from '@/lib/api/types';
import { formatDateTime, formatDuration, formatMoney, type Money } from '@/lib/format';
import type { AuctionState } from './auction-live.logic';

export type BidQuote = Schema<'BidQuote'>;
export type PlaceBidResult = Schema<'PlaceBidResult'>;
export type BidRejection = Schema<'BidRejection'>;
export type BidRejectionCode = Schema<'BidRejectionCode'>;
export type BidBlocker = Schema<'BidBlocker'>;
export type BidCommandStatus = Schema<'BidCommandStatus'>;

export interface FlowTimings {
  /**
   * How long the final button ignores activation after the review appears, so that
   * the second half of a double click or double tap on "Review bid" cannot land on it.
   */
  armDelayMs: number;
  /** How long to wait for the answer to a submitted bid before asking what happened. */
  placeBidTimeoutMs: number;
  /** How long one request for the stored outcome may take. */
  lookupTimeoutMs: number;
  /** Pauses before each further attempt to read the stored outcome. */
  lookupRetryDelaysMs: readonly number[];
  /** How long typing must pause before the cost estimate is requested. */
  estimateDebounceMs: number;
}

export const DEFAULT_FLOW_TIMINGS: FlowTimings = {
  armDelayMs: 600,
  placeBidTimeoutMs: 10_000,
  lookupTimeoutMs: 5_000,
  lookupRetryDelaysMs: [1_500, 3_000],
  estimateDebounceMs: 350,
};

/* --- The amount -------------------------------------------------------------------- */

export interface AmountRules {
  minNextBid: Money;
  bidUnit: Money;
  /** The caller's personal limit, when staff have set one. */
  bidLimit: Money | null;
}

export type AmountProblem = 'empty' | 'below_minimum' | 'not_a_multiple' | 'above_limit';

export type AmountCheck =
  { ok: true; amount: string } | { ok: false; problem: AmountProblem; message: string };

/** Decimal places a bid on this auction may have: none when bids are whole units. */
export function bidFractionDigits(bidUnit: Money): number {
  const unit = toMinorUnits(bidUnit.amount);
  const whole = 10n ** BigInt(market.currency_minor_digits);
  return unit % whole === 0n ? 0 : market.currency_minor_digits;
}

/**
 * Checks an entered amount against the auction's rules, exactly: no number is ever
 * made from the text. The messages say what to enter.
 */
export function checkAmount(amount: string, rules: AmountRules): AmountCheck {
  if (amount === '') {
    return {
      ok: false,
      problem: 'empty',
      message: `Enter ${formatMoney(rules.minNextBid)} or more`,
    };
  }
  if (compareAmounts(amount, rules.minNextBid.amount) < 0) {
    return {
      ok: false,
      problem: 'below_minimum',
      message: `Enter ${formatMoney(rules.minNextBid)} or more`,
    };
  }
  const unit = toMinorUnits(rules.bidUnit.amount);
  if (unit > 0n && toMinorUnits(amount) % unit !== 0n) {
    return {
      ok: false,
      problem: 'not_a_multiple',
      message: `Enter a whole multiple of ${formatMoney(rules.bidUnit)}`,
    };
  }
  if (rules.bidLimit && compareAmounts(amount, rules.bidLimit.amount) > 0) {
    return {
      ok: false,
      problem: 'above_limit',
      message: `Enter ${formatMoney(rules.bidLimit)} or less: that is your bidding limit`,
    };
  }
  return { ok: true, amount };
}

/** The amount as the entry field holds it: "8475000.00" becomes "8475000" for whole-unit bids. */
export function toEntryAmount(money: Money, fractionDigits: number): string {
  const [integer = '0', fraction = ''] = money.amount.split('.');
  const kept = fraction.slice(0, fractionDigits).replace(/0+$/, '');
  return kept ? `${integer}.${kept}` : integer;
}

/* --- What went wrong, in words ------------------------------------------------------- */

/**
 * Why a review has to be repeated. The amount the person entered is kept; the
 * sentences are built from the auction as it is now, so they never quote an old
 * minimum.
 */
export interface MinimumNotice {
  cause: 'another_bid' | 'auction_changed' | 'quote_expired' | 'bid_too_low' | 'quote_mismatch';
  /** True when a bid had been submitted and was refused; false when the review was interrupted. */
  submitted: boolean;
}

export interface NoticeText {
  title: string;
  /** What changed. For `another_bid`: "Another bid arrived. The minimum is now PKR 8,500,000." */
  change: string;
  /** How the kept amount stands against the minimum now, and what to do. */
  consequence: string;
}

export function describeMinimumNotice(
  notice: MinimumNotice,
  amount: string,
  minNextBid: Money,
): NoticeText {
  const minimum = formatMoney(minNextBid);
  const change = {
    another_bid: `Another bid arrived. The minimum is now ${minimum}.`,
    auction_changed: `The auction changed while you were reviewing. The minimum is ${minimum}.`,
    quote_expired: `Your review ran out of time, so the costs must be confirmed again. The minimum is ${minimum}.`,
    bid_too_low: `Your bid was below the minimum, which is now ${minimum}.`,
    quote_mismatch: `We could not match your bid to the costs you reviewed. The minimum is ${minimum}.`,
  }[notice.cause];

  let consequence: string;
  if (amount === '') {
    consequence = 'Enter an amount to continue.';
  } else {
    const kept = formatMoney({ amount, currency: minNextBid.currency });
    consequence =
      compareAmounts(amount, minNextBid.amount) < 0
        ? `Your amount of ${kept} is below it. We have not changed it: enter a new amount to continue.`
        : `Your amount of ${kept} still meets it. Review it again to continue.`;
  }
  return {
    title: notice.submitted ? 'Your bid was not placed' : 'Nothing has been placed',
    change,
    consequence,
  };
}

/** What the person can do after a refusal. */
export type NextAction = 'edit_amount' | 'review_again' | 'sign_in' | 'resolve_blockers' | 'none';

/** A refusal or failure the dialog shows in place of the review. */
export interface Explanation {
  code: string;
  tone: 'info' | 'attention' | 'error';
  title: string;
  body: string;
  next: NextAction;
  blockers: readonly BidBlocker[];
}

export interface ExplanationContext {
  /** The newest public state known, for times and amounts. */
  auction: AuctionState;
  bidLimit: Money | null;
  /** Seconds the server asked the client to wait, on a rate-limit response. */
  retryAfterSeconds?: number | undefined;
  /** The server's own sentence, used where this file has nothing more specific. */
  detail?: string | undefined;
  blockers?: readonly BidBlocker[] | undefined;
}

const NOT_PLACED = 'Nothing was placed.';

/** The codes that mean "the minimum or the quote moved": handled as a `MinimumNotice`. */
const MINIMUM_CAUSES: Partial<Record<string, MinimumNotice['cause']>> = {
  quote_stale: 'another_bid',
  quote_expired: 'quote_expired',
  bid_too_low: 'bid_too_low',
  quote_mismatch: 'quote_mismatch',
};

export function minimumCauseFor(code: string): MinimumNotice['cause'] | undefined {
  return MINIMUM_CAUSES[code];
}

/** The sentence for every other way a quote or a bid can be refused. */
export function explainRefusal(code: string, context: ExplanationContext): Explanation {
  const base = { code, blockers: [] as readonly BidBlocker[] };
  switch (code) {
    case 'already_leading':
      return {
        ...base,
        tone: 'info',
        title: 'You already hold the highest bid',
        body: `There is nobody to outbid, so no new bid is needed. ${NOT_PLACED}`,
        next: 'none',
      };
    case 'auction_closed':
      return {
        ...base,
        tone: 'info',
        title: 'Bidding has closed',
        body: `The deadline has passed and no more bids are accepted. ${NOT_PLACED}`,
        next: 'none',
      };
    case 'auction_not_started':
      return {
        ...base,
        tone: 'info',
        title: 'Bidding has not opened yet',
        body: `Bids are accepted from ${formatDateTime(context.auction.starts_at)}. ${NOT_PLACED}`,
        next: 'none',
      };
    case 'auction_cancelled':
      return {
        ...base,
        tone: 'info',
        title: 'This auction was cancelled',
        body: `No bids are being accepted on this lot. ${NOT_PLACED}`,
        next: 'none',
      };
    case 'not_eligible':
    case 'deposit_required':
      return {
        ...base,
        tone: 'attention',
        title: 'Your account cannot bid on this lot yet',
        body: `${NOT_PLACED} Here is what stands in the way.`,
        next: 'resolve_blockers',
        blockers: context.blockers ?? [],
      };
    case 'bid_limit_exceeded':
      return {
        ...base,
        tone: 'attention',
        title: 'This is above your bidding limit',
        body: context.bidLimit
          ? `Your limit is ${formatMoney(context.bidLimit)}. ${NOT_PLACED} Enter a lower amount, or contact support to have your limit reviewed.`
          : `${NOT_PLACED} Enter a lower amount, or contact support to have your limit reviewed.`,
        next: 'edit_amount',
      };
    case 'invalid_amount':
      return {
        ...base,
        tone: 'attention',
        title: 'This amount cannot be bid',
        body: `Bids on this lot are whole multiples of ${formatMoney(context.auction.bid_unit)}. ${NOT_PLACED}`,
        next: 'edit_amount',
      };
    case 'rate_limited':
      return {
        ...base,
        tone: 'attention',
        title: 'Too many attempts in a short time',
        body: context.retryAfterSeconds
          ? `You can try again in ${formatDuration(context.retryAfterSeconds * 1000)}. ${NOT_PLACED}`
          : `Wait a moment before you try again. ${NOT_PLACED}`,
        next: 'review_again',
      };
    case 'unauthenticated':
      return {
        ...base,
        tone: 'attention',
        title: 'Your session has ended',
        body: `Sign in again to bid. ${NOT_PLACED}`,
        next: 'sign_in',
      };
    case 'network_error':
      return {
        ...base,
        tone: 'error',
        title: 'We could not reach the auction',
        body: `Your bid has not been prepared or sent. ${NOT_PLACED} Check your connection, then review your bid again.`,
        next: 'review_again',
      };
    default:
      return {
        ...base,
        tone: 'error',
        title: 'Your bid was not placed',
        body: context.detail
          ? `${context.detail} ${NOT_PLACED}`
          : `The auction did not accept the request. ${NOT_PLACED} Review your bid again.`,
        next: 'review_again',
      };
  }
}

/* --- Reading a failed request ---------------------------------------------------------- */

const REJECTION_CODES: ReadonlySet<string> = new Set<BidRejectionCode>([
  'auction_not_started',
  'auction_closed',
  'auction_cancelled',
  'not_eligible',
  'already_leading',
  'quote_expired',
  'quote_stale',
  'quote_mismatch',
  'bid_too_low',
  'invalid_amount',
  'bid_limit_exceeded',
  'deposit_required',
  'idempotency_key_reused',
]);

export type BidFailure =
  /** The server decided and refused. The problem document is a `BidRejection`. */
  | { kind: 'rejected'; rejection: BidRejection }
  /** The server answered without deciding (rate limit, session, validation). Nothing is stored. */
  | {
      kind: 'not_decided';
      code: string;
      detail: string | undefined;
      retryAfterSeconds: number | undefined;
    }
  /** No answer, or an answer that says nothing about the decision. The outcome is unknown. */
  | { kind: 'unknown' };

/**
 * Classifies the failure of a `placeBid` or `createBidQuote` call. Anything that does
 * not prove the server's decision is `unknown`: a dropped connection, a timeout, an
 * error from a gateway. Only the stored outcome can settle those.
 */
export function classifyBidFailure(error: unknown): BidFailure {
  if (!isApiError(error)) return { kind: 'unknown' };
  if (error.status === 0 || error.status >= 500) return { kind: 'unknown' };
  if (REJECTION_CODES.has(error.code) && [403, 409, 422].includes(error.status)) {
    return { kind: 'rejected', rejection: error.problem as BidRejection };
  }
  const code =
    error.status === 429 ? 'rate_limited' : error.status === 401 ? 'unauthenticated' : error.code;
  return {
    kind: 'not_decided',
    code,
    detail: error.detail,
    retryAfterSeconds: error.retryAfterSeconds,
  };
}

/* --- The steps ------------------------------------------------------------------------- */

export type FlowStep =
  /** Nothing in progress. */
  | { name: 'idle' }
  /** Entering or correcting the amount inside the dialog. */
  | { name: 'amount' }
  /** The buyer terms must be accepted before a quote can be issued. */
  | { name: 'terms'; mismatch: boolean }
  /** A high amount: the person confirms who they are before the costs are prepared. */
  | { name: 'verify'; acceptTerms: string | null }
  /** Waiting for the server's quote. `acceptTerms` is the version just accepted, if any. */
  | { name: 'quoting'; acceptTerms: string | null }
  /** Showing the quote. The final button answers from `armedAt` (device clock). */
  | { name: 'review'; quote: BidQuote; armedAt: number }
  /** The confirmed bid has been sent under `key`. */
  | { name: 'submitting'; quote: BidQuote; key: string }
  /** No answer arrived; the stored outcome is being asked for. */
  | { name: 'recovering'; quote: BidQuote; key: string }
  /** The stored outcome could not be read either. Nothing else is offered until it is. */
  | { name: 'unresolved'; quote: BidQuote; key: string }
  /** The server holds no decision under the key: the bid never arrived. */
  | { name: 'not_received'; quote: BidQuote; key: string; armedAt: number }
  | { name: 'accepted'; result: PlaceBidResult }
  | { name: 'refused'; explanation: Explanation };

export interface BidFlowState {
  /** The amount as entered: a canonical decimal string, or "" when empty. Never rewritten here. */
  amount: string;
  /** Show the field's validation message: after leaving the field or asking for a review. */
  showAmountError: boolean;
  /** Whether the dialog is open. A pending bid survives the dialog being closed. */
  open: boolean;
  step: FlowStep;
  notice: MinimumNotice | null;
}

export const initialFlowState: BidFlowState = {
  amount: '',
  showAmountError: false,
  open: false,
  step: { name: 'idle' },
  notice: null,
};

export type FlowAction =
  | { type: 'amount_changed'; amount: string }
  | { type: 'amount_blurred' }
  /** "Use minimum": fills the field and does nothing else. */
  | { type: 'minimum_used'; amount: string }
  /** The bar's button: open the dialog at the amount. */
  | { type: 'entry_opened' }
  /** "Review bid" or Enter in the field. `needsTerms` when the caller has not accepted them. */
  | { type: 'review_requested'; check: AmountCheck; needsTerms: boolean }
  | { type: 'terms_accepted'; version: string }
  | { type: 'terms_required'; mismatch: boolean }
  | { type: 'verification_required' }
  | { type: 'verified' }
  | { type: 'quote_received'; quote: BidQuote; now: number; armDelayMs: number }
  | { type: 'quote_refused'; explanation: Explanation }
  /** The review can no longer be confirmed: the auction moved on, or the quote ran out. */
  | { type: 'review_invalidated'; notice: MinimumNotice }
  /** The final button. `now` is the device clock, `serverNow` the server's. */
  | { type: 'confirmed'; key: string; now: number; serverNow: number }
  | { type: 'bid_accepted'; key: string; result: PlaceBidResult }
  | { type: 'bid_rejected'; key: string; notice: MinimumNotice | null; explanation: Explanation }
  | { type: 'bid_not_decided'; key: string; explanation: Explanation }
  | { type: 'response_lost'; key: string }
  | { type: 'lookup_failed'; key: string }
  /** "Check again": ask once more for the stored outcome of the bid that is waiting. */
  | { type: 'lookup_restarted' }
  | { type: 'lookup_missing'; key: string; now: number; armDelayMs: number }
  /** Bidding stopped being possible while the dialog was open: the deadline passed, or worse. */
  | { type: 'bidding_ended'; explanation: Explanation }
  /** "Change amount" after a refusal. */
  | { type: 'edit_requested' }
  | { type: 'reopened' }
  | { type: 'dismissed' };

/** The key a decision is awaited for, if any. */
export function pendingKey(step: FlowStep): string | null {
  switch (step.name) {
    case 'submitting':
    case 'recovering':
    case 'unresolved':
    case 'not_received':
      return step.key;
    default:
      return null;
  }
}

/** A bid is out and its outcome is not known: nothing new may be submitted. */
export function isAwaitingOutcome(step: FlowStep): boolean {
  return step.name === 'submitting' || step.name === 'recovering' || step.name === 'unresolved';
}

/** The dialog cannot be closed in the moments when the answer is on its way. */
export function isDismissible(step: FlowStep): boolean {
  return step.name !== 'submitting' && step.name !== 'recovering';
}

export function flowReducer(state: BidFlowState, action: FlowAction): BidFlowState {
  const { step } = state;
  const awaiting = pendingKey(step);

  switch (action.type) {
    case 'amount_changed':
      // The amount under review is fixed by its quote; it changes only from the entry step.
      if (step.name !== 'idle' && step.name !== 'amount') return state;
      return { ...state, amount: action.amount };

    case 'amount_blurred':
      return state.amount === '' || state.showAmountError
        ? state
        : { ...state, showAmountError: true };

    case 'minimum_used':
      if (step.name !== 'idle' && step.name !== 'amount') return state;
      return { ...state, amount: action.amount };

    case 'entry_opened':
      if (step.name !== 'idle') return { ...state, open: true };
      return { ...state, open: true, step: { name: 'amount' } };

    case 'review_requested': {
      if (step.name !== 'idle' && step.name !== 'amount') return state;
      if (!action.check.ok) return { ...state, showAmountError: true };
      return {
        ...state,
        open: true,
        showAmountError: false,
        step: action.needsTerms
          ? { name: 'terms', mismatch: false }
          : { name: 'quoting', acceptTerms: null },
      };
    }

    case 'terms_accepted':
      if (step.name !== 'terms') return state;
      return { ...state, step: { name: 'quoting', acceptTerms: action.version } };

    case 'terms_required':
      if (step.name !== 'quoting') return state;
      return { ...state, step: { name: 'terms', mismatch: action.mismatch } };

    case 'verification_required':
      if (step.name !== 'quoting') return state;
      return { ...state, step: { name: 'verify', acceptTerms: step.acceptTerms } };

    case 'verified':
      if (step.name !== 'verify') return state;
      return { ...state, step: { name: 'quoting', acceptTerms: step.acceptTerms } };

    case 'quote_received':
      if (step.name !== 'quoting') return state;
      return {
        ...state,
        notice: null,
        step: { name: 'review', quote: action.quote, armedAt: action.now + action.armDelayMs },
      };

    case 'quote_refused':
      if (step.name !== 'quoting') return state;
      return { ...state, step: { name: 'refused', explanation: action.explanation } };

    case 'review_invalidated':
      // Also covers the moment before a quote arrives: it would be out of date already.
      if (step.name !== 'review' && step.name !== 'not_received' && step.name !== 'quoting') {
        return state;
      }
      return { ...state, notice: action.notice, step: { name: 'amount' } };

    case 'confirmed': {
      const reviewable = step.name === 'review' || step.name === 'not_received';
      if (!reviewable) return state;
      if (action.now < step.armedAt) return state;
      if (action.serverNow >= Date.parse(step.quote.expires_at)) return state;
      // Sending again after "never arrived" is the same confirmation, so the same key.
      const key = step.name === 'not_received' ? step.key : action.key;
      return { ...state, step: { name: 'submitting', quote: step.quote, key } };
    }

    case 'bid_accepted':
      if (awaiting !== action.key) return state;
      return {
        ...state,
        open: true,
        amount: '',
        showAmountError: false,
        notice: null,
        step: { name: 'accepted', result: action.result },
      };

    case 'bid_rejected':
      if (awaiting !== action.key) return state;
      return action.notice
        ? { ...state, open: true, notice: action.notice, step: { name: 'amount' } }
        : { ...state, open: true, step: { name: 'refused', explanation: action.explanation } };

    case 'bid_not_decided':
      if (awaiting !== action.key) return state;
      return { ...state, open: true, step: { name: 'refused', explanation: action.explanation } };

    case 'response_lost':
      if (step.name !== 'submitting' || step.key !== action.key) return state;
      return { ...state, step: { ...step, name: 'recovering' } };

    case 'lookup_failed':
      if (step.name !== 'recovering' || step.key !== action.key) return state;
      return { ...state, step: { ...step, name: 'unresolved' } };

    case 'lookup_restarted':
      if (step.name !== 'unresolved') return state;
      return { ...state, open: true, step: { ...step, name: 'recovering' } };

    case 'lookup_missing':
      if (step.name !== 'recovering' || step.key !== action.key) return state;
      return {
        ...state,
        open: true,
        step: {
          name: 'not_received',
          quote: step.quote,
          key: step.key,
          armedAt: action.now + action.armDelayMs,
        },
      };

    case 'bidding_ended':
      switch (step.name) {
        case 'amount':
        case 'terms':
        case 'verify':
        case 'quoting':
        case 'review':
        case 'not_received':
          return { ...state, step: { name: 'refused', explanation: action.explanation } };
        default:
          // A bid already sent keeps waiting for its own answer.
          return state;
      }

    case 'edit_requested':
      if (step.name !== 'refused') return state;
      return { ...state, step: { name: 'amount' } };

    case 'reopened':
      return step.name === 'idle' ? state : { ...state, open: true };

    case 'dismissed':
      if (!isDismissible(step)) return state;
      // A bid whose outcome is unknown stays pending behind the closed dialog.
      if (step.name === 'unresolved') return { ...state, open: false };
      return { ...state, open: false, step: { name: 'idle' } };
  }
}
