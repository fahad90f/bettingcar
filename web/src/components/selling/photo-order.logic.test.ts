import { describe, expect, it } from 'vitest';
import { asset } from '@/test/fixtures/listing';
import { moved, photoGroups } from './photo-order.logic';

const photo = (id: string, sort_order: number, category: 'exterior' | 'interior' = 'exterior') =>
  asset({ id, sort_order, category, slot: null });

describe('extra photographs', () => {
  it('stand by category and in order', () => {
    const groups = photoGroups(
      [photo('b', 2), photo('seat', 0, 'interior'), photo('a', 1), photo('c', 2)],
      {},
    );
    expect(groups.map((group) => [group.id, group.assets.map((entry) => entry.id)])).toEqual([
      ['exterior', ['a', 'b', 'c']],
      ['interior', ['seat']],
    ]);
  });

  it('follow a change that is not saved yet', () => {
    const groups = photoGroups([photo('a', 0), photo('b', 1)], {
      'asset.a.sort_order': 1,
      'asset.b.sort_order': 0,
    });
    expect(groups[0]?.assets.map((entry) => entry.id)).toEqual(['b', 'a']);
    const changed = photoGroups([photo('a', 0)], { 'asset.a.category': 'interior' });
    expect(changed.map((group) => group.id)).toEqual(['interior']);
  });

  it('are numbered afresh when one moves', () => {
    const photographs = [photo('a', 0), photo('b', 0), photo('c', 0)];
    expect(moved(photographs, 2, 1)).toEqual([
      { id: 'a', sort_order: 0 },
      { id: 'c', sort_order: 1 },
      { id: 'b', sort_order: 2 },
    ]);
    expect(moved(photographs, 0, -1)).toEqual([]);
    expect(moved(photographs, 2, 3)).toEqual([]);
  });
});
