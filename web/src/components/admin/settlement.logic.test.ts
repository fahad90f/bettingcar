import { describe, expect, it } from 'vitest';
import type { Schema } from '@/lib/api/types';
import {
  canHold,
  canRelease,
  referenceProblem,
  refundable,
  refundProblem,
  refundSituation,
  releaseObstacles,
} from './settlement.logic';

type Settlement = Schema<'AdminSettlement'>;
type Order = Settlement['payment_orders'][number];

const money = (amount: string) => ({ amount, currency: 'PKR' });
const order = (status: Order['status'], refunded = '0.00') =>
  ({ status, amount: money('1000.00'), refunded: money(refunded) }) as Order;

const sale = (
  changes: Partial<Omit<Settlement, 'payout'>> = {},
  payout: Partial<Settlement['payout']> = {},
) => ({
  status: 'completed' as Settlement['status'],
  paid_at: '2026-12-18T03:38:00Z' as string | null,
  withheld: [] as Settlement['withheld'],
  payment_orders: [order('succeeded')],
  ...changes,
  payout: {
    status: 'due',
    amount: money('950.00'),
    destination: { id: 'd', bank_name: 'Bank', account_title: 'A', iban_last4: '0001' },
    ...payout,
  } as Settlement['payout'],
});

describe('releasing the proceeds', () => {
  it('is possible once the sale is complete and an account is approved', () => {
    expect(releaseObstacles(sale())).toEqual([]);
    expect(canRelease(sale())).toBe(true);
    expect(canRelease(sale({}, { status: 'held' }))).toBe(true);
  });

  it('names every obstacle at once', () => {
    const obstacles = releaseObstacles(
      sale({ status: 'awaiting_payment', paid_at: null }, { status: 'not_due', destination: null }),
    );
    expect(obstacles).toHaveLength(2);
    expect(obstacles[0]).toContain('has not confirmed');
    expect(obstacles[1]).toContain('no approved bank account');
  });

  it.each(['disputed', 'default_review'] as const)('waits for the case of a %s sale', (status) => {
    const held = sale({ status }, { status: 'not_due' });
    expect(releaseObstacles(held).join(' ')).toContain('Decide its case first');
    expect(canRelease(held)).toBe(false);
  });

  it('asks for the handover when only the payment has arrived', () => {
    expect(releaseObstacles(sale({ status: 'in_handover' }, { status: 'not_due' }))).toEqual([
      'The buyer and the seller have not both confirmed the handover.',
    ]);
  });

  it('does not mistake a withheld account for a missing one', () => {
    const withheld = sale({ withheld: ['payout_destination'] }, { destination: null });
    expect(releaseObstacles(withheld)).toEqual([]);
  });

  it('has nothing left to say once released, and nothing to pay when the sale was undone', () => {
    expect(releaseObstacles(sale({}, { status: 'released' }))).toEqual([]);
    expect(canRelease(sale({}, { status: 'released' }))).toBe(false);
    expect(releaseObstacles(sale({ status: 'cancelled' }))).toEqual([
      'The sale was undone, so there are no proceeds.',
    ]);
  });
});

describe('holding the proceeds', () => {
  it('is possible at any time before the release', () => {
    expect(canHold(sale({ status: 'in_handover' }, { status: 'not_due' }))).toBe(true);
    expect(canHold(sale())).toBe(true);
    expect(canHold(sale({}, { status: 'held' }))).toBe(false);
    expect(canHold(sale({}, { status: 'released' }))).toBe(false);
    expect(canHold(sale({ status: 'refunded' }, { status: 'not_due' }))).toBe(false);
  });
});

describe('refunding the buyer', () => {
  it('returns at most what was paid and not yet given back', () => {
    expect(refundable([order('failed'), order('succeeded')])).toEqual(money('1000.00'));
    expect(refundable([order('partially_refunded', '250.50')])).toEqual(money('749.50'));
    expect(refundable([order('succeeded', '1000.00')])).toBeNull();
    expect(refundable([order('created'), order('failed')])).toBeNull();
  });

  it('is owed after a cancellation and possible before the payout', () => {
    expect(refundSituation(sale({ status: 'cancelled' }, { status: 'not_due' }))).toEqual({
      state: 'possible',
      amount: money('1000.00'),
      owed: true,
    });
    expect(refundSituation(sale())).toMatchObject({ state: 'possible', owed: false });
  });

  it('says why it is not possible', () => {
    const why = (record: ReturnType<typeof sale>) => {
      const situation = refundSituation(record);
      return situation.state === 'impossible' ? situation.why : '';
    };
    expect(why(sale({}, { status: 'released' }))).toContain('gone to the seller');
    expect(why(sale({ status: 'disputed' }))).toContain('Decide the case first');
    expect(why(sale({ payment_orders: [] }))).toContain('no confirmed payment');
    expect(why(sale({ status: 'refunded', payment_orders: [] }))).toContain('has been returned');
  });

  it('checks a typed amount against the most that can go back', () => {
    expect(refundProblem('', '1000.00')).toBe('Enter an amount.');
    expect(refundProblem('0', '1000.00')).toContain('above zero');
    expect(refundProblem('1000.01', '1000.00')).toContain('more than the buyer paid');
    expect(refundProblem('1000', '1000.00')).toBeUndefined();
  });
});

it('accepts a bank reference of the length the API accepts', () => {
  expect(referenceProblem('  ab ')).toBeDefined();
  expect(referenceProblem('TRF-0019')).toBeUndefined();
  expect(referenceProblem('x'.repeat(81))).toBeDefined();
});
