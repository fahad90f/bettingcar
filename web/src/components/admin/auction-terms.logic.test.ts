import { describe, expect, it } from 'vitest';
import { bidding } from '@/config/market';
import {
  proposedSchedule,
  suggestedIncrement,
  termsProblems,
  type AuctionTermsValues,
} from './auction-terms.logic';

const now = Date.parse('2026-12-24T08:20:00Z');

const terms = (changes: Partial<AuctionTermsValues> = {}): AuctionTermsValues => ({
  opening: '7900000',
  increment: '25000',
  reserve: '8400000',
  reserveChoice: 'reserve',
  starts: '2026-12-28T18:00',
  ends: '2027-01-04T18:00',
  ...changes,
});

describe('suggestedIncrement', () => {
  const ladder = bidding.default_increment_ladder;

  it('takes the first rung that reaches the opening bid', () => {
    expect(suggestedIncrement('900000', ladder)).toBe('5000');
    expect(suggestedIncrement('1000000', ladder)).toBe('5000');
    expect(suggestedIncrement('1000001', ladder)).toBe('10000');
    expect(suggestedIncrement('7900000', ladder)).toBe('25000');
    expect(suggestedIncrement('50000000', ladder)).toBe('50000');
  });

  it('suggests nothing before there is an opening bid', () => {
    expect(suggestedIncrement('', ladder)).toBe('');
  });
});

describe('termsProblems', () => {
  it('accepts terms that repeat the recorded reserve', () => {
    expect(termsProblems(terms(), '8400000.00', now)).toEqual({});
    expect(termsProblems(terms({ reserveChoice: 'no_reserve', reserve: '' }), null, now)).toEqual(
      {},
    );
  });

  it('refuses a reserve that is not the seller’s', () => {
    expect(termsProblems(terms({ reserve: '8300000' }), '8400000.00', now)).toHaveProperty(
      'reserve',
    );
    expect(termsProblems(terms({ reserveChoice: 'no_reserve' }), '8400000', now)).toHaveProperty(
      'reserveChoice',
    );
    expect(termsProblems(terms(), null, now)).toHaveProperty('reserveChoice');
    expect(termsProblems(terms({ reserveChoice: '' }), null, now)).toHaveProperty('reserveChoice');
  });

  it('refuses an opening bid above the reserve', () => {
    expect(termsProblems(terms({ opening: '8400001' }), '8400000', now)).toHaveProperty('opening');
  });

  it('wants a start in the future and an end after it', () => {
    expect(termsProblems(terms({ starts: '2026-12-24T13:20' }), '8400000', now)).toHaveProperty(
      'starts',
    );
    expect(termsProblems(terms({ ends: '2026-12-28T18:00' }), '8400000', now)).toHaveProperty(
      'ends',
    );
    expect(Object.keys(termsProblems(terms({ starts: '', ends: '' }), '8400000', now))).toEqual([
      'starts',
      'ends',
    ]);
  });
});

describe('proposedSchedule', () => {
  it('follows the seller where that is still possible', () => {
    const wished = '2026-12-30T13:00:00Z';
    expect(proposedSchedule({ startAt: wished, days: 5 }, now)).toEqual({
      starts: Date.parse(wished),
      ends: Date.parse('2027-01-04T13:00:00Z'),
    });
  });

  it('starts tomorrow, on the hour, when the wish has passed or there is none', () => {
    const tomorrow = {
      starts: Date.parse('2026-12-25T09:00:00Z'),
      ends: Date.parse('2027-01-01T09:00:00Z'),
    };
    expect(proposedSchedule({ startAt: '2026-12-01T13:00:00Z', days: null }, now)).toEqual(
      tomorrow,
    );
    expect(proposedSchedule({ startAt: null, days: 7 }, now)).toEqual(tomorrow);
  });
});
