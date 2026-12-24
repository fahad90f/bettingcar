import { describe, expect, it } from 'vitest';
import { fromMarketInput, toMarketInput } from './market-input';

describe('typed times mean the market’s time', () => {
  it('converts both ways', () => {
    expect(fromMarketInput('2026-12-27T11:00')).toBe('2026-12-27T06:00:00.000Z');
    expect(toMarketInput('2026-12-27T06:00:00Z')).toBe('2026-12-27T11:00');
    expect(toMarketInput('2026-12-31T20:30:00Z')).toBe('2027-01-01T01:30');
  });

  it('refuses what is not a time', () => {
    expect(fromMarketInput('')).toBeNull();
    expect(fromMarketInput('2026-13-40T99:00')).toBeNull();
    expect(fromMarketInput('tomorrow')).toBeNull();
  });
});
