import { describe, expect, it } from 'vitest';
import { formatCount, formatFixed, formatNumber, numberSeparators } from './number';

describe('formatNumber', () => {
  it('groups whole numbers', () => {
    expect(formatNumber(1498)).toBe('1,498');
    expect(formatNumber(0)).toBe('0');
    expect(formatNumber(12345678901234567890n)).toBe('12,345,678,901,234,567,890');
  });
});

describe('formatCount', () => {
  it('chooses singular or plural', () => {
    expect(formatCount(1, 'bid')).toBe('1 bid');
    expect(formatCount(0, 'bid')).toBe('0 bids');
    expect(formatCount(1400, 'bid')).toBe('1,400 bids');
    expect(formatCount(2, 'enquiry', 'enquiries')).toBe('2 enquiries');
  });
});

describe('formatFixed', () => {
  it('keeps a fixed number of decimal places', () => {
    expect(formatFixed(4.479, 2)).toBe('4.48');
    expect(formatFixed(21, 2)).toBe('21.00');
    expect(formatFixed(1234.5, 1)).toBe('1,234.5');
  });
});

describe('numberSeparators', () => {
  it('reads the separators of a locale', () => {
    expect(numberSeparators()).toEqual({ groupSeparator: ',', decimalSeparator: '.' });
    expect(numberSeparators('de-DE')).toEqual({ groupSeparator: '.', decimalSeparator: ',' });
  });
});
