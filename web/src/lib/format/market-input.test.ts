import { describe, expect, it } from 'vitest';
import { fromMarketInput, toMarketDateInput, toMarketInput } from './market-input';

describe('typed times mean the market’s time', () => {
  it('converts both ways', () => {
    expect(fromMarketInput('2026-12-27T11:00')).toBe('2026-12-27T06:00:00.000Z');
    expect(toMarketInput('2026-12-27T06:00:00Z')).toBe('2026-12-27T11:00');
    expect(toMarketInput('2026-12-31T20:30:00Z')).toBe('2027-01-01T01:30');
  });

  it('gives the calendar date in the market', () => {
    expect(toMarketDateInput('2026-12-31T20:00:00Z')).toBe('2027-01-01');
  });

  it('refuses what is not a time', () => {
    expect(fromMarketInput('')).toBeNull();
    expect(fromMarketInput('2026-13-40T99:00')).toBeNull();
    expect(fromMarketInput('2026-02-30T10:00')).toBeNull();
    expect(fromMarketInput('2026-12-28T24:00')).toBeNull();
    expect(fromMarketInput('tomorrow')).toBeNull();
  });
});
