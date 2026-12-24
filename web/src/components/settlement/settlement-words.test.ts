import { describe, expect, it } from 'vitest';
import { nextStepLine } from './settlement-words';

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
