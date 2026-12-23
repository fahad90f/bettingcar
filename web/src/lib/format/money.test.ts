import { describe, expect, it } from 'vitest';
import { formatBasisPoints, formatDecimal, formatMoney } from './money';

const pkr = (amount: string) => ({ amount, currency: 'PKR' });

describe('formatMoney', () => {
  it.each([
    ['8450000.00', 'PKR 8,450,000'],
    ['8475000.00', 'PKR 8,475,000'],
    ['84750.00', 'PKR 84,750'],
    ['8559750.00', 'PKR 8,559,750'],
  ])('formats the acceptance value %s as %s', (amount, expected) => {
    expect(formatMoney(pkr(amount))).toBe(expected);
  });

  it('puts the currency code first, separated by a plain space', () => {
    const text = formatMoney(pkr('1000.00'));
    expect(text).toBe('PKR 1,000');
    expect(text).not.toMatch(/[\u00a0\u202f]/);
  });

  it('omits the fraction when it is zero', () => {
    expect(formatMoney(pkr('25000.00'))).toBe('PKR 25,000');
    expect(formatMoney(pkr('25000'))).toBe('PKR 25,000');
    expect(formatMoney(pkr('25000.0'))).toBe('PKR 25,000');
  });

  it('prints a non-zero fraction exactly as given', () => {
    expect(formatMoney(pkr('84750.50'))).toBe('PKR 84,750.50');
    expect(formatMoney(pkr('84750.05'))).toBe('PKR 84,750.05');
    expect(formatMoney(pkr('0.99'))).toBe('PKR 0.99');
  });

  it('is exact for amounts beyond the range of floating point', () => {
    // 2^53 + 1 cannot be represented as a number.
    expect(formatMoney(pkr('9007199254740993.00'))).toBe('PKR 9,007,199,254,740,993');
    expect(formatMoney(pkr('123456789012345678901234567890.07'))).toBe(
      'PKR 123,456,789,012,345,678,901,234,567,890.07',
    );
    expect(formatMoney(pkr('999999999999999.99'))).toBe('PKR 999,999,999,999,999.99');
  });

  it('formats zero and small amounts', () => {
    expect(formatMoney(pkr('0.00'))).toBe('PKR 0');
    expect(formatMoney(pkr('7.00'))).toBe('PKR 7');
    expect(formatMoney(pkr('999.00'))).toBe('PKR 999');
  });

  it('ignores leading zeros', () => {
    expect(formatMoney(pkr('0008475000.00'))).toBe('PKR 8,475,000');
  });

  it('keeps the sign of a negative amount and never prints negative zero', () => {
    expect(formatMoney(pkr('-169500.00'))).toBe('-PKR 169,500');
    expect(formatMoney(pkr('-0.50'))).toBe('-PKR 0.50');
    expect(formatMoney(pkr('-0.00'))).toBe('PKR 0');
  });

  it('uses the currency of the value, not of the market', () => {
    expect(formatMoney({ amount: '1500.00', currency: 'USD' })).toBe('USD 1,500');
  });

  it('follows the conventions of another locale', () => {
    const text = formatMoney({ amount: '8475000.50', currency: 'EUR' }, { locale: 'de-DE' });
    expect(text).toBe('8.475.000,50 EUR');
  });

  it.each(['', 'abc', '1,000.00', '1e6', '12.', '.5', ' 100', '1 000', '--5'])(
    'rejects %j instead of guessing',
    (amount) => {
      expect(() => formatMoney(pkr(amount))).toThrow(TypeError);
    },
  );
});

describe('formatDecimal', () => {
  it('groups digits and keeps the fraction as written', () => {
    expect(formatDecimal('8475000')).toBe('8,475,000');
    expect(formatDecimal('8475000.5')).toBe('8,475,000.5');
    expect(formatDecimal('8475000.00')).toBe('8,475,000.00');
    expect(formatDecimal('0')).toBe('0');
  });
});

describe('formatBasisPoints', () => {
  it.each([
    [100, '1%'],
    [200, '2%'],
    [250, '2.5%'],
    [125, '1.25%'],
    [5, '0.05%'],
    [0, '0%'],
    [10000, '100%'],
    [-150, '-1.5%'],
  ])('formats %i basis points as %s', (bps, expected) => {
    expect(formatBasisPoints(bps)).toBe(expected);
  });

  it('rejects fractions of a basis point', () => {
    expect(() => formatBasisPoints(12.5)).toThrow(RangeError);
  });
});
