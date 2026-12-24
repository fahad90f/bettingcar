import { describe, expect, it } from 'vitest';
import { listing } from '@/test/fixtures/listing';
import { differences } from './conflict.logic';
import { rowKey, rowsOf } from './listing-draft';

describe('differences', () => {
  it('sets what was typed here beside what is stored now', () => {
    const current = listing({
      specification: { ...listing().specification, mileage_km: 40_000, fuel_type: 'hybrid' },
      reserve: { ...listing().reserve, proposed_start_at: '2026-12-31T13:00:00Z' },
    });
    const rows = {
      ...rowsOf(listing()),
      findings: [
        ...rowsOf(listing()).findings,
        { key: rowKey(), value: { area: 'Bonnet', finding: 'Dent', severity: 'minor' as const } },
      ],
    };
    const inputs = {
      'specification.mileage_km': '38,400',
      'specification.fuel_type': 'petrol',
      'collection.viewing_available': true,
      'identification.chassis_number': 'NLHFE1650N0204531',
      'specification.interior_color': '',
      'reserve.proposed_start_at': '2026-12-30T18:00',
      'specification.make': 'Saved already',
    };
    const paths = Object.keys(inputs).filter((path) => path !== 'specification.make');
    expect(differences({ inputs, rows }, { paths, lists: ['findings'] }, current)).toEqual([
      expect.objectContaining({ label: 'Odometer reading', mine: '38,400', theirs: '40,000' }),
      expect.objectContaining({ label: 'Fuel', mine: 'Petrol', theirs: 'Hybrid' }),
      expect.objectContaining({ label: 'Viewings', mine: 'Yes', theirs: 'No' }),
      expect.objectContaining({ label: 'Chassis number', theirs: '******204531' }),
      expect.objectContaining({ label: 'Interior colour', mine: 'Empty', theirs: 'Empty' }),
      expect.objectContaining({
        label: 'Proposed start',
        mine: 'Wed 30 Dec 2026, 18:00 PKT',
        theirs: 'Thu 31 Dec 2026, 18:00 PKT',
      }),
      expect.objectContaining({ label: 'Known faults', mine: '2 entries', theirs: '1 entry' }),
    ]);
  });
});
