import { describe, expect, it } from 'vitest';
import { ALL, choice, isRecordId, pageNumber, param, searchText } from './list-query.logic';

describe('reading a list’s address', () => {
  it('trims values and ignores repeated ones', () => {
    expect(param({ q: ' civic ' }, 'q')).toBe('civic');
    expect(param({ q: ['a', 'b'] }, 'q')).toBe('');
    expect(param({}, 'q')).toBe('');
  });

  it('cuts a search to the length the API accepts', () => {
    expect(searchText({ q: 'x'.repeat(200) })).toHaveLength(80);
  });

  it.each([
    ['3', 3],
    ['0', 1],
    ['-1', 1],
    ['2.5', 1],
    ['99999999', 1],
    [undefined, 1],
  ])('reads page %s as %s', (page, expected) => {
    expect(pageNumber({ page })).toBe(expected);
  });

  it('falls back when a filter has no known value', () => {
    expect(choice({ status: 'open' }, 'status', ['open', 'closed'], ALL)).toBe('open');
    expect(choice({ status: 'odd' }, 'status', ['open', 'closed'], ALL)).toBe(ALL);
  });

  it('recognises an identifier', () => {
    expect(isRecordId('0b9f6c1e-7d3a-4c58-9e21-4a6f0d2b8c24')).toBe(true);
    expect(isRecordId('24')).toBe(false);
    expect(isRecordId('../users')).toBe(false);
  });
});
