import { describe, expect, it } from 'vitest';
import { chassisAlwaysMasked, privacyFindings } from './privacy';

const rulesFor = (text: string) => privacyFindings(text).map((finding) => finding.rule);

describe('privacyFindings', () => {
  it.each([
    ['a reserve amount', 'Reserve: PKR 8,400,000', 'reserve amount'],
    ['a reserve in a data attribute', '"reserve":8400000', 'reserve amount'],
    ['a vehicle identification number', 'Chassis NFBFC1654NR204531', 'full chassis number'],
    ['a frame number', 'Frame FC1-1204531', 'full frame number'],
    ['a registration plate', 'Plate LEA-1234', 'registration number'],
    ['an email address', 'Write to seller.name@example.com', 'email address'],
    ['a mobile number', 'Call 0300 1234567', 'phone number'],
    ['a mobile number with the country code', 'Call +92 300 1234567', 'phone number'],
    ['a landline', 'Office 042-35761234', 'phone number'],
    ['a telephone link', '<a href="tel:123">', 'contact link'],
  ])('reports %s', (_, text, rule) => {
    expect(rulesFor(text)).toContain(rule);
  });

  it.each([
    'Reserve met',
    'Reserves and extensions',
    '"reserve_status":"reserve_met"',
    'Chassis number ******204531',
    'Lot 024 · 2022 Honda Civic RS · 38,400 km',
    'Thu 24 Dec 2026, 18:00 and 2026-12-24T13:00:00Z',
    '7a1d2c3b-4e5f-4a6b-8c7d-9e0f1a2b3c01',
    'Bidder 3 asked on 19 Dec 2026',
    'next@16.5.3_react@19.3.1',
  ])('accepts %s', (text) => {
    expect(privacyFindings(text)).toEqual([]);
  });
});

describe('chassisAlwaysMasked', () => {
  it('accepts the masked form only', () => {
    expect(chassisAlwaysMasked('Chassis ******204531, twice ******204531', '204531')).toBe(true);
    expect(chassisAlwaysMasked('Chassis NFBFC1654NR204531', '204531')).toBe(false);
    expect(chassisAlwaysMasked('No chassis here', '204531')).toBe(true);
  });
});
