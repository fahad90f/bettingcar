import { describe, expect, it } from 'vitest';
import type { Schema } from '@/lib/api/types';
import { groupResults, resultTitle, searchableTypes } from './search.logic';

const result = (type: Schema<'AdminSearchType'>, id: string) =>
  ({ type, id, title: id, lot_number: null, case_number: null }) as Schema<'AdminSearchResult'>;

describe('searchableTypes', () => {
  it('offers accounts and cases only to those who may see some', () => {
    expect(searchableTypes({ permissions: ['records.view'] })).toEqual([
      'listing',
      'auction',
      'settlement',
    ]);
    expect(
      searchableTypes({ permissions: ['records.view', 'users.view', 'reports.handle'] }),
    ).toEqual(['user', 'listing', 'auction', 'settlement', 'case']);
  });
});

describe('results', () => {
  it('are named by lot or case number where they have one', () => {
    expect(resultTitle({ title: '2022 Honda Civic RS', lot_number: 24, case_number: null })).toBe(
      'Lot 024: 2022 Honda Civic RS',
    );
    expect(resultTitle({ title: 'Dispute', lot_number: 15, case_number: 1002 })).toBe(
      'No. 1002: Dispute',
    );
    expect(resultTitle({ title: 'Omar Farooq', lot_number: null, case_number: null })).toBe(
      'Omar Farooq',
    );
  });

  it('are grouped by kind in the order they came', () => {
    const groups = groupResults([
      result('listing', 'a'),
      result('listing', 'b'),
      result('case', 'c'),
    ]);
    expect(groups.map(({ type, items }) => [type, items.length])).toEqual([
      ['listing', 2],
      ['case', 1],
    ]);
  });
});
