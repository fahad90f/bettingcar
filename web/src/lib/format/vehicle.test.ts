import { describe, expect, it } from 'vitest';
import { lotPath } from '@/lib/routes';
import { UNKNOWN, formatDistance, formatLot, vehicleTitle } from './vehicle';

describe('formatDistance', () => {
  it('groups digits and adds the market unit', () => {
    expect(formatDistance(38_400)).toBe('38,400 km');
    expect(formatDistance(0)).toBe('0 km');
    expect(formatDistance(1_234_567)).toBe('1,234,567 km');
  });

  it('says Unknown for a missing value', () => {
    expect(formatDistance(null)).toBe(UNKNOWN);
    expect(formatDistance(undefined)).toBe('Unknown');
  });
});

describe('formatLot', () => {
  it('pads lot numbers to three digits', () => {
    expect(formatLot(24)).toBe('Lot 024');
    expect(formatLot(7)).toBe('Lot 007');
    expect(formatLot(118)).toBe('Lot 118');
    expect(formatLot(1024)).toBe('Lot 1024');
  });
});

describe('vehicleTitle', () => {
  it('joins year, make, model and trim', () => {
    expect(vehicleTitle({ year: 2022, make: 'Honda', model: 'Civic', trim: 'RS' })).toBe(
      '2022 Honda Civic RS',
    );
  });

  it('accepts model_year and skips missing parts', () => {
    expect(vehicleTitle({ model_year: 2019, make: 'Toyota', model: 'Hilux', trim: null })).toBe(
      '2019 Toyota Hilux',
    );
    expect(vehicleTitle({ make: ' Suzuki ', model: 'Alto', trim: '' })).toBe('Suzuki Alto');
  });

  it('says Unknown when nothing is known', () => {
    expect(vehicleTitle({})).toBe('Unknown');
  });
});

describe('lotPath', () => {
  it('builds the lot URL from its slug', () => {
    expect(lotPath('024-2022-honda-civic-rs')).toBe('/lots/024-2022-honda-civic-rs');
  });

  it('escapes anything that is not a plain slug', () => {
    expect(lotPath('a/b?c')).toBe('/lots/a%2Fb%3Fc');
  });
});
