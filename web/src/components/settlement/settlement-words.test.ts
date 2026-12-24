import { describe, expect, it } from 'vitest';
import { nextStepLine, stepStateLabel } from './settlement-words';

const payment = { code: 'payment', label: 'Payment received', responsible: 'buyer' } as const;
const pickup = { code: 'pickup_arranged', label: 'Pickup arranged', responsible: 'both' } as const;

describe('nextStepLine', () => {
  it('tells the person whose move it is what to do', () => {
    expect(nextStepLine({ next_step: payment, needs_action: true }, 'buyer')).toBe(
      'Next: pay for the car',
    );
    expect(nextStepLine({ next_step: pickup, needs_action: true }, 'seller')).toBe(
      'Next: agree a time for the collection',
    );
  });

  it('tells everybody else what they are waiting for', () => {
    expect(nextStepLine({ next_step: payment, needs_action: false }, 'seller')).toBe(
      'Waiting for the buyer: the payment',
    );
    // The seller has something else to do, but this step is not it.
    expect(nextStepLine({ next_step: payment, needs_action: true }, 'seller')).toBe(
      'Waiting for the buyer: the payment',
    );
    expect(nextStepLine({ next_step: pickup, needs_action: false }, 'buyer')).toBe(
      'Waiting for the other side: a collection time',
    );
  });

  it('says nothing when no step remains', () => {
    expect(nextStepLine({ next_step: null, needs_action: false }, 'buyer')).toBeNull();
  });
});

describe('stepStateLabel', () => {
  const step = {
    status: 'in_progress',
    can_act: true,
    buyer_confirmed_at: null,
    seller_confirmed_at: null,
  } as const;

  it('never tells a person who can act to wait for somebody else', () => {
    expect(stepStateLabel(step, 'buyer')).toBe('Waiting for you');
    expect(stepStateLabel(step, 'seller')).toBe('Waiting for you');
  });

  it('tells the one who has confirmed that the other side has not', () => {
    const confirmed = { ...step, can_act: false, buyer_confirmed_at: '2026-12-25T06:00:00Z' };
    expect(stepStateLabel(confirmed, 'buyer')).toBe('Waiting for the other side');
    expect(stepStateLabel(confirmed, 'seller')).toBe('In progress');
  });

  it('otherwise names the state', () => {
    expect(stepStateLabel({ ...step, status: 'done', can_act: false }, 'buyer')).toBe('Done');
    expect(stepStateLabel({ ...step, status: 'blocked', can_act: false }, 'buyer')).toBe('On hold');
  });
});
