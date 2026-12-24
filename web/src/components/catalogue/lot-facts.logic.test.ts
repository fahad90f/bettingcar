import { describe, expect, it } from 'vitest';
import { lotStatus, lotTiming, priceLabel, reserveNote } from './lot-facts.logic';

const times = {
  starts_at: '2026-12-20T13:00:00Z',
  ends_at: '2026-12-27T13:00:00Z',
  closed_at: null,
};

describe('what a card says about a lot', () => {
  it('never calls a final offer a sale price', () => {
    expect(priceLabel({ kind: 'final_offer', amount: null })).toBe('Final offer');
    expect(priceLabel({ kind: 'sold_for', amount: null })).toBe('Sold for');
    expect(lotStatus({ phase: 'closed', result: 'unsold_reserve_not_met' }).label).toBe('Not sold');
    expect(lotStatus({ phase: 'closed', result: 'sold' }).label).toBe('Sold');
  });

  it('counts down only while bidding is open', () => {
    expect(lotTiming({ ...times, phase: 'live' })).toEqual({
      kind: 'countdown',
      label: 'Time left',
      at: times.ends_at,
    });
    expect(lotTiming({ ...times, phase: 'confirming' }).kind).toBe('text');
    expect(lotTiming({ ...times, phase: 'upcoming' })).toMatchObject({ label: 'Opens' });
    expect(lotTiming({ ...times, phase: 'closed', closed_at: times.ends_at }).label).toBe('Closed');
  });

  it('states the reserve in public words', () => {
    const lot = { phase: 'live', bid_count: 3 } as const;
    expect(reserveNote({ ...lot, reserve_status: 'reserve_not_met' })).toBe('Reserve not met');
    expect(reserveNote({ ...lot, bid_count: 0, reserve_status: 'reserve_not_met' })).toBe(
      'Has a reserve',
    );
    expect(reserveNote({ ...lot, phase: 'cancelled', reserve_status: 'reserve_met' })).toBeNull();
  });
});
