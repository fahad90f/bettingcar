import { describe, expect, it } from 'vitest';
import { ApiError } from '@/lib/api/errors';
import { amount, blockers, lot024Quote, lot024State } from '@/test/fixtures/bidding';
import {
  bidFractionDigits,
  checkAmount,
  classifyBidFailure,
  describeMinimumNotice,
  explainRefusal,
  flowReducer,
  initialFlowState,
  isAwaitingOutcome,
  isDismissible,
  minimumCauseFor,
  pendingKey,
  toEntryAmount,
  type AmountRules,
  type BidFlowState,
  type BidRejectionCode,
  type FlowAction,
  type PlaceBidResult,
} from './bid-flow.logic';

const rules: AmountRules = {
  minNextBid: amount(8_475_000),
  bidUnit: amount(1),
  bidLimit: null,
};

const NOW = Date.parse('2026-12-23T11:01:10Z');
const ARM = 600;
const KEY = '6f1c2f0a-9b7e-4d1a-8f3c-2a5b7c9d0e1f';

const run = (state: BidFlowState, ...actions: FlowAction[]) => actions.reduce(flowReducer, state);

const valid = { ok: true, amount: '8475000' } as const;
const reviewRequested: FlowAction = { type: 'review_requested', check: valid, needsTerms: false };
const quoteReceived: FlowAction = {
  type: 'quote_received',
  quote: lot024Quote,
  now: NOW,
  armDelayMs: ARM,
};
const confirmed = (key = KEY, afterMs = ARM): FlowAction => ({
  type: 'confirmed',
  key,
  now: NOW + afterMs,
  serverNow: NOW + afterMs,
});

const entered = () => run(initialFlowState, { type: 'amount_changed', amount: '8475000' });
const reviewing = () => run(entered(), reviewRequested, quoteReceived);
const submitting = () => run(reviewing(), confirmed());

const accepted: PlaceBidResult = {
  status: 'accepted',
  bid: {
    seq: 15,
    alias: 'Bidder 6',
    amount: amount(8_475_000),
    accepted_at: '2026-12-23T11:02:36Z',
    extended: false,
  },
  state: lot024State({ version: 18 }),
  extended: false,
  previous_ends_at: '2026-12-24T13:00:00Z',
};

const explanation = explainRefusal('already_leading', { auction: lot024State(), bidLimit: null });

describe('checkAmount', () => {
  it('accepts the minimum and anything above it', () => {
    expect(checkAmount('8475000', rules)).toEqual({ ok: true, amount: '8475000' });
    expect(checkAmount('9000000', rules).ok).toBe(true);
  });

  it('says what to enter when the field is empty or the amount is below the minimum', () => {
    expect(checkAmount('', rules)).toMatchObject({
      ok: false,
      problem: 'empty',
      message: 'Enter PKR 8,475,000 or more',
    });
    expect(checkAmount('8474999', rules)).toMatchObject({
      ok: false,
      problem: 'below_minimum',
      message: 'Enter PKR 8,475,000 or more',
    });
  });

  it('compares exactly, however the amounts are written', () => {
    expect(checkAmount('8475000.00', rules).ok).toBe(true);
    // One rupee short of a figure no floating-point number can hold exactly.
    const huge: AmountRules = {
      ...rules,
      minNextBid: { amount: '9007199254740993.00', currency: 'PKR' },
    };
    expect(checkAmount('9007199254740992', huge).ok).toBe(false);
    expect(checkAmount('9007199254740993', huge).ok).toBe(true);
  });

  it('requires a whole multiple of the bid unit', () => {
    const thousands: AmountRules = { ...rules, bidUnit: amount(1_000) };
    expect(checkAmount('8475500', thousands)).toMatchObject({
      ok: false,
      problem: 'not_a_multiple',
      message: 'Enter a whole multiple of PKR 1,000',
    });
    expect(checkAmount('8476000', thousands).ok).toBe(true);
  });

  it("stops at the caller's bid limit", () => {
    const limited: AmountRules = { ...rules, bidLimit: amount(9_000_000) };
    expect(checkAmount('9000000', limited).ok).toBe(true);
    expect(checkAmount('9000001', limited)).toMatchObject({
      ok: false,
      problem: 'above_limit',
      message: 'Enter PKR 9,000,000 or less: that is your bidding limit',
    });
  });

  it('takes whole amounts unless the bid unit is smaller than one', () => {
    expect(bidFractionDigits(amount(1))).toBe(0);
    expect(bidFractionDigits(amount(1_000))).toBe(0);
    expect(bidFractionDigits({ amount: '0.50', currency: 'PKR' })).toBe(2);
    expect(toEntryAmount(amount(8_475_000), 0)).toBe('8475000');
    expect(toEntryAmount({ amount: '8475000.50', currency: 'PKR' }, 2)).toBe('8475000.5');
  });
});

describe('the amount', () => {
  it('is whatever the person entered, and "Use minimum" only fills it', () => {
    const state = run(initialFlowState, { type: 'minimum_used', amount: '8475000' });
    expect(state.amount).toBe('8475000');
    expect(state.open).toBe(false);
    expect(state.step).toEqual({ name: 'idle' });
  });

  it('shows the validation message once the field has been left, not while it is empty', () => {
    expect(run(initialFlowState, { type: 'amount_blurred' }).showAmountError).toBe(false);
    expect(run(entered(), { type: 'amount_blurred' }).showAmountError).toBe(true);
  });

  it('cannot change while a quote for it is under review or a bid is out', () => {
    const changed: FlowAction = { type: 'amount_changed', amount: '9999999' };
    expect(run(reviewing(), changed).amount).toBe('8475000');
    expect(run(submitting(), changed).amount).toBe('8475000');
    expect(run(submitting(), { type: 'minimum_used', amount: '8500000' }).amount).toBe('8475000');
  });
});

describe('asking for a review', () => {
  it('opens the review for a valid amount and asks for a quote', () => {
    const state = run(entered(), reviewRequested);
    expect(state.open).toBe(true);
    expect(state.step).toEqual({ name: 'quoting', acceptTerms: null });
  });

  it('shows the message and opens nothing for an invalid amount', () => {
    const state = run(initialFlowState, {
      type: 'review_requested',
      check: checkAmount('', rules),
      needsTerms: false,
    });
    expect(state.open).toBe(false);
    expect(state.step.name).toBe('idle');
    expect(state.showAmountError).toBe(true);
  });

  it('asks for the buyer terms first when they have not been accepted', () => {
    const state = run(entered(), { ...reviewRequested, needsTerms: true });
    expect(state.step).toEqual({ name: 'terms', mismatch: false });
    expect(run(state, { type: 'terms_accepted', version: '0.1-draft' }).step).toEqual({
      name: 'quoting',
      acceptTerms: '0.1-draft',
    });
  });

  it('goes back to the terms when the server says they are still needed', () => {
    const state = run(entered(), reviewRequested, { type: 'terms_required', mismatch: true });
    expect(state.step).toEqual({ name: 'terms', mismatch: true });
  });

  it('ignores a second request while the first is being prepared', () => {
    const once = run(entered(), reviewRequested);
    expect(run(once, reviewRequested)).toBe(once);
  });

  it('starts at the amount when opened from the bar', () => {
    const state = run(initialFlowState, { type: 'entry_opened' });
    expect(state.open).toBe(true);
    expect(state.step).toEqual({ name: 'amount' });
  });
});

describe('placing a bid', () => {
  const beforeConfirmation: [string, FlowAction[]][] = [
    ['entering an amount', [{ type: 'amount_changed', amount: '8475000' }]],
    ['using the minimum', [{ type: 'minimum_used', amount: '8475000' }]],
    ['opening the entry from the bar', [{ type: 'entry_opened' }]],
    ['asking for a review', [{ type: 'amount_changed', amount: '8475000' }, reviewRequested]],
    [
      'accepting the terms',
      [
        { type: 'amount_changed', amount: '8475000' },
        { ...reviewRequested, needsTerms: true },
        { type: 'terms_accepted', version: '0.1-draft' },
      ],
    ],
    [
      'receiving the quote',
      [{ type: 'amount_changed', amount: '8475000' }, reviewRequested, quoteReceived],
    ],
  ];

  it.each(beforeConfirmation)('is not done by %s', (_, actions) => {
    const state = run(initialFlowState, ...actions);
    expect(state.step.name).not.toBe('submitting');
    expect(pendingKey(state.step)).toBeNull();
  });

  it.each(['idle', 'amount', 'terms', 'quoting'] as const)(
    'cannot be confirmed from the %s step: there is no quote to confirm',
    (name) => {
      const states: Record<typeof name, BidFlowState> = {
        idle: entered(),
        amount: run(entered(), { type: 'entry_opened' }),
        terms: run(entered(), { ...reviewRequested, needsTerms: true }),
        quoting: run(entered(), reviewRequested),
      };
      const state = states[name];
      expect(state.step.name).toBe(name);
      expect(run(state, confirmed())).toBe(state);
    },
  );

  it('is done by confirming the reviewed quote, under the key of that confirmation', () => {
    const state = submitting();
    expect(state.step).toEqual({ name: 'submitting', quote: lot024Quote, key: KEY });
    expect(isAwaitingOutcome(state.step)).toBe(true);
  });

  it('happens once: a second confirmation changes nothing and brings no second key', () => {
    const once = submitting();
    const twice = run(once, confirmed('another-key-another-key'));
    expect(twice).toBe(once);
    expect(pendingKey(twice.step)).toBe(KEY);
  });

  it('does not answer in the moment after the review appears', () => {
    const state = reviewing();
    expect(run(state, confirmed(KEY, 0))).toBe(state);
    expect(run(state, confirmed(KEY, ARM - 1))).toBe(state);
    expect(run(state, confirmed(KEY, ARM)).step.name).toBe('submitting');
  });

  it('does not submit a quote that has expired', () => {
    const state = reviewing();
    const late: FlowAction = {
      type: 'confirmed',
      key: KEY,
      now: NOW + 120_000,
      serverNow: Date.parse(lot024Quote.expires_at),
    };
    expect(run(state, late)).toBe(state);
  });

  it('keeps the dialog open while the answer is on its way', () => {
    expect(isDismissible(submitting().step)).toBe(false);
    expect(run(submitting(), { type: 'dismissed' })).toEqual(submitting());
  });
});

describe('the outcome', () => {
  it('shows an accepted bid and clears the amount that was bid', () => {
    const state = run(submitting(), { type: 'bid_accepted', key: KEY, result: accepted });
    expect(state.step).toEqual({ name: 'accepted', result: accepted });
    expect(state.amount).toBe('');
    expect(pendingKey(state.step)).toBeNull();
  });

  it('is accepted once: the same decision arriving again changes nothing', () => {
    const shown = run(submitting(), { type: 'bid_accepted', key: KEY, result: accepted });
    expect(run(shown, { type: 'bid_accepted', key: KEY, result: accepted })).toBe(shown);
    const closed = run(shown, { type: 'dismissed' });
    expect(closed.step).toEqual({ name: 'idle' });
    expect(run(closed, { type: 'bid_accepted', key: KEY, result: accepted })).toBe(closed);
  });

  it('ignores a decision for any key but the one that is waiting', () => {
    const state = submitting();
    expect(run(state, { type: 'bid_accepted', key: 'some-other-key-0000', result: accepted })).toBe(
      state,
    );
    expect(
      run(state, { type: 'bid_rejected', key: 'some-other-key-0000', notice: null, explanation }),
    ).toBe(state);
  });

  it('shows a refusal with its explanation', () => {
    const state = run(submitting(), {
      type: 'bid_rejected',
      key: KEY,
      notice: null,
      explanation,
    });
    expect(state.step).toEqual({ name: 'refused', explanation });
    expect(state.amount).toBe('8475000');
  });
});

describe('when the minimum changes', () => {
  const stale: FlowAction = {
    type: 'bid_rejected',
    key: KEY,
    notice: { cause: 'another_bid', submitted: true },
    explanation,
  };

  it('keeps the amount exactly as entered and returns to it with the explanation', () => {
    const state = run(submitting(), stale);
    expect(state.amount).toBe('8475000');
    expect(state.step).toEqual({ name: 'amount' });
    expect(state.notice).toEqual({ cause: 'another_bid', submitted: true });
    expect(state.open).toBe(true);
  });

  it('needs a fresh review and a fresh confirmation: the old one cannot be used again', () => {
    const state = run(submitting(), stale);
    expect(pendingKey(state.step)).toBeNull();
    expect(run(state, confirmed())).toBe(state);
    // A new review of a new quote, then a new confirmation with its own key.
    const again = run(state, reviewRequested, quoteReceived, confirmed('second-key-second-key'));
    expect(again.step).toMatchObject({ name: 'submitting', key: 'second-key-second-key' });
    expect(again.notice).toBeNull();
  });

  it('interrupts a review when the auction moves on underneath it', () => {
    const state = run(reviewing(), {
      type: 'review_invalidated',
      notice: { cause: 'another_bid', submitted: false },
    });
    expect(state.step).toEqual({ name: 'amount' });
    expect(state.amount).toBe('8475000');
    expect(run(state, confirmed())).toBe(state);
  });

  it('does not interrupt a bid that has already been sent', () => {
    const state = submitting();
    expect(
      run(state, {
        type: 'review_invalidated',
        notice: { cause: 'another_bid', submitted: false },
      }),
    ).toBe(state);
  });

  it('explains the change with the minimum as it is now, and never alters the amount', () => {
    const below = describeMinimumNotice(
      { cause: 'another_bid', submitted: true },
      '8475000',
      amount(8_500_000),
    );
    expect(below.title).toBe('Your bid was not placed');
    expect(below.change).toBe('Another bid arrived. The minimum is now PKR 8,500,000.');
    expect(below.consequence).toBe(
      'Your amount of PKR 8,475,000 is below it. We have not changed it: enter a new amount to continue.',
    );

    const above = describeMinimumNotice(
      { cause: 'another_bid', submitted: false },
      '8600000',
      amount(8_500_000),
    );
    expect(above.title).toBe('Nothing has been placed');
    expect(above.consequence).toBe(
      'Your amount of PKR 8,600,000 still meets it. Review it again to continue.',
    );
  });

  it.each([
    ['quote_expired', 'Your review ran out of time'],
    ['bid_too_low', 'Your bid was below the minimum, which is now PKR 8,500,000.'],
    ['quote_mismatch', 'We could not match your bid to the costs you reviewed'],
    ['auction_changed', 'The auction changed while you were reviewing'],
  ] as const)('has a sentence for %s', (cause, sentence) => {
    const text = describeMinimumNotice({ cause, submitted: true }, '8475000', amount(8_500_000));
    expect(text.change).toContain(sentence);
    expect(text.change).toContain('PKR 8,500,000');
  });

  it('maps the rejection codes that mean "review again" to their cause', () => {
    expect(minimumCauseFor('quote_stale')).toBe('another_bid');
    expect(minimumCauseFor('quote_expired')).toBe('quote_expired');
    expect(minimumCauseFor('bid_too_low')).toBe('bid_too_low');
    expect(minimumCauseFor('quote_mismatch')).toBe('quote_mismatch');
    expect(minimumCauseFor('already_leading')).toBeUndefined();
  });
});

describe('when the response is lost', () => {
  const lost = () => run(submitting(), { type: 'response_lost', key: KEY });

  it('asks for the stored outcome under the same key, and offers nothing else meanwhile', () => {
    const state = lost();
    expect(state.step).toEqual({ name: 'recovering', quote: lot024Quote, key: KEY });
    expect(isAwaitingOutcome(state.step)).toBe(true);
    expect(isDismissible(state.step)).toBe(false);
    expect(run(state, confirmed('new-key-new-key-new'))).toBe(state);
    expect(run(state, reviewRequested)).toBe(state);
    expect(run(state, { type: 'entry_opened' }).step).toBe(state.step);
  });

  it('shows the outcome the server stored, accepted or rejected', () => {
    expect(run(lost(), { type: 'bid_accepted', key: KEY, result: accepted }).step.name).toBe(
      'accepted',
    );
    expect(
      run(lost(), { type: 'bid_rejected', key: KEY, notice: null, explanation }).step.name,
    ).toBe('refused');
  });

  it('stays unresolved, with the key, when the outcome cannot be read', () => {
    const state = run(lost(), { type: 'lookup_failed', key: KEY });
    expect(state.step).toEqual({ name: 'unresolved', quote: lot024Quote, key: KEY });
    expect(isAwaitingOutcome(state.step)).toBe(true);
    expect(run(state, confirmed('new-key-new-key-new'))).toBe(state);
    expect(run(state, reviewRequested)).toBe(state);
  });

  it('keeps the unresolved bid when the dialog is closed, and reopens on it', () => {
    const unresolved = run(lost(), { type: 'lookup_failed', key: KEY });
    const closed = run(unresolved, { type: 'dismissed' });
    expect(closed.open).toBe(false);
    expect(pendingKey(closed.step)).toBe(KEY);
    expect(run(closed, { type: 'entry_opened' }).step.name).toBe('unresolved');
    const again = run(closed, { type: 'lookup_restarted' });
    expect(again.step).toEqual({ name: 'recovering', quote: lot024Quote, key: KEY });
    expect(again.open).toBe(true);
  });

  it('says the bid never arrived when the server holds no decision, and may send it again', () => {
    const missing = run(lost(), { type: 'lookup_missing', key: KEY, now: NOW, armDelayMs: ARM });
    expect(missing.step).toMatchObject({ name: 'not_received', key: KEY });
    expect(isAwaitingOutcome(missing.step)).toBe(false);
    // Sending again is the person's choice, and it is the same confirmation: same key.
    const resent = run(missing, confirmed('a-different-key-0000'));
    expect(resent.step).toEqual({ name: 'submitting', quote: lot024Quote, key: KEY });
  });

  it('does not let a double click on the outcome land on "send again"', () => {
    const missing = run(lost(), { type: 'lookup_missing', key: KEY, now: NOW, armDelayMs: ARM });
    expect(run(missing, confirmed(KEY, ARM - 1))).toBe(missing);
  });
});

describe('when bidding ends while the dialog is open', () => {
  const ended: FlowAction = {
    type: 'bidding_ended',
    explanation: explainRefusal('auction_closed', { auction: lot024State(), bidLimit: null }),
  };

  it('replaces the review with the explanation', () => {
    expect(run(reviewing(), ended).step.name).toBe('refused');
    expect(run(entered(), { type: 'entry_opened' }, ended).step.name).toBe('refused');
  });

  it('leaves a bid that was already sent to get its own answer', () => {
    const state = submitting();
    expect(run(state, ended)).toBe(state);
  });

  it('does nothing when no dialog is open', () => {
    expect(run(entered(), ended)).toEqual(entered());
  });
});

describe('explainRefusal', () => {
  const context = { auction: lot024State(), bidLimit: amount(9_000_000) };

  const sentences: Record<
    Exclude<BidRejectionCode, 'quote_stale' | 'quote_expired' | 'quote_mismatch' | 'bid_too_low'>,
    string
  > = {
    already_leading: 'You already hold the highest bid',
    auction_closed: 'Bidding has closed',
    auction_not_started: 'Bidding has not opened yet',
    auction_cancelled: 'This auction was cancelled',
    not_eligible: 'Your account cannot bid on this lot yet',
    deposit_required: 'Your account cannot bid on this lot yet',
    bid_limit_exceeded: 'This is above your bidding limit',
    invalid_amount: 'This amount cannot be bid',
    idempotency_key_reused: 'Your bid was not placed',
  };

  it.each(Object.entries(sentences))('has a calm sentence for %s', (code, title) => {
    const text = explainRefusal(code, context);
    expect(text.title).toBe(title);
    expect(text.body).toContain('Nothing was placed.');
  });

  it('says when bidding opens, what the limit is and what the bid unit is', () => {
    expect(explainRefusal('auction_not_started', context).body).toContain(
      'Thu 17 Dec 2026, 18:00 PKT',
    );
    expect(explainRefusal('bid_limit_exceeded', context).body).toContain('PKR 9,000,000');
    expect(explainRefusal('invalid_amount', context).body).toContain('whole multiples of PKR 1');
  });

  it('gives the retry time of a rate limit', () => {
    const text = explainRefusal('rate_limited', { ...context, retryAfterSeconds: 30 });
    expect(text.title).toBe('Too many attempts in a short time');
    expect(text.body).toContain('You can try again in 30 seconds.');
    expect(text.next).toBe('review_again');
  });

  it('carries the blockers of an account that may not bid', () => {
    const text = explainRefusal('not_eligible', { ...context, blockers: [blockers.phone] });
    expect(text.next).toBe('resolve_blockers');
    expect(text.blockers).toEqual([blockers.phone]);
  });

  it('offers the right next step', () => {
    expect(explainRefusal('already_leading', context).next).toBe('none');
    expect(explainRefusal('auction_closed', context).next).toBe('none');
    expect(explainRefusal('bid_limit_exceeded', context).next).toBe('edit_amount');
    expect(explainRefusal('invalid_amount', context).next).toBe('edit_amount');
    expect(explainRefusal('unauthenticated', context).next).toBe('sign_in');
    expect(explainRefusal('network_error', context).next).toBe('review_again');
  });

  it("falls back to the server's own sentence for a code it does not know", () => {
    const text = explainRefusal('something_new', { ...context, detail: 'Try later.' });
    expect(text.body).toBe('Try later. Nothing was placed.');
  });
});

describe('classifyBidFailure', () => {
  const rejection = (status: number, code: string) =>
    new ApiError(status, { status, code, title: 'Conflict', detail: 'Refused.' });

  it.each([
    [409, 'quote_stale'],
    [409, 'auction_closed'],
    [409, 'already_leading'],
    [403, 'not_eligible'],
    [403, 'bid_limit_exceeded'],
    [422, 'quote_mismatch'],
    [422, 'idempotency_key_reused'],
  ])('reads %i %s as a decision by the server', (status, code) => {
    expect(classifyBidFailure(rejection(status, code))).toMatchObject({
      kind: 'rejected',
      rejection: { code },
    });
  });

  it.each([
    ['a dropped connection', new ApiError(0, { code: 'network_error' })],
    ['a gateway error', new ApiError(502, { code: 'unexpected_response' })],
    ['a server error', new ApiError(500, { code: 'internal_error' })],
    ['anything that is not an API error', new Error('boom')],
  ])('treats %s as an unknown outcome', (_, error) => {
    expect(classifyBidFailure(error)).toEqual({ kind: 'unknown' });
  });

  it('knows that a rate limit, an expired session and a refused token decide nothing', () => {
    const limited = new ApiError(429, { code: 'rate_limited', retry_after_seconds: 30 });
    expect(classifyBidFailure(limited)).toMatchObject({
      kind: 'not_decided',
      code: 'rate_limited',
      retryAfterSeconds: 30,
    });
    expect(classifyBidFailure(new ApiError(401, { code: 'unauthenticated' }))).toMatchObject({
      kind: 'not_decided',
      code: 'unauthenticated',
    });
    expect(classifyBidFailure(new ApiError(403, { code: 'csrf_invalid' }))).toMatchObject({
      kind: 'not_decided',
      code: 'csrf_invalid',
    });
  });

  it('does not mistake a problem that merely shares a status for a bid rejection', () => {
    expect(classifyBidFailure(new ApiError(422, { code: 'validation_failed' })).kind).toBe(
      'not_decided',
    );
  });
});
