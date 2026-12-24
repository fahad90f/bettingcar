import { describe, expect, it } from 'vitest';
import {
  compareAmounts,
  fromMinorUnits,
  isAmount,
  moneyFromMinor,
  parseAmount,
  sumMoney,
  toMinorUnits,
} from './amount';

describe('parseAmount', () => {
  it('splits a decimal string', () => {
    expect(parseAmount('8475000.00')).toEqual({
      negative: false,
      integer: '8475000',
      fraction: '00',
    });
    expect(parseAmount('-12.5')).toEqual({ negative: true, integer: '12', fraction: '5' });
    expect(parseAmount('007')).toEqual({ negative: false, integer: '7', fraction: '' });
  });

  it('rejects anything else', () => {
    for (const value of ['', '1,000', '1e3', '.5', '5.', 'NaN', '１２']) {
      expect(() => parseAmount(value)).toThrow(TypeError);
      expect(isAmount(value)).toBe(false);
    }
    expect(isAmount('0.00')).toBe(true);
  });
});

describe('minor units', () => {
  it('converts in both directions without loss', () => {
    expect(toMinorUnits('8475000.00')).toBe(847_500_000n);
    expect(toMinorUnits('84750')).toBe(8_475_000n);
    expect(toMinorUnits('0.05')).toBe(5n);
    expect(fromMinorUnits(847_500_000n)).toBe('8475000.00');
    expect(fromMinorUnits(5)).toBe('0.05');
    expect(fromMinorUnits(0n)).toBe('0.00');
    expect(fromMinorUnits(-169_500_00n)).toBe('-169500.00');
  });

  it('is exact beyond the range of floating point', () => {
    const amount = '90071992547409.93';
    expect(fromMinorUnits(toMinorUnits(amount))).toBe(amount);
    expect(toMinorUnits('123456789012345678901234567890.12')).toBe(
      12345678901234567890123456789012n,
    );
  });

  it('refuses digits it would have to round away', () => {
    expect(() => toMinorUnits('1.005')).toThrow(RangeError);
    expect(toMinorUnits('1.500')).toBe(150n);
  });

  it('refuses unsafe numbers', () => {
    expect(() => fromMinorUnits(2 ** 53)).toThrow(RangeError);
    expect(() => fromMinorUnits(1.5)).toThrow(RangeError);
  });

  it('supports currencies without minor units', () => {
    expect(toMinorUnits('1500', 0)).toBe(1500n);
    expect(fromMinorUnits(1500n, 0)).toBe('1500');
  });
});

describe('moneyFromMinor', () => {
  it('builds the API shape in the market currency', () => {
    expect(moneyFromMinor(300_000)).toEqual({ amount: '3000.00', currency: 'PKR' });
  });
});

describe('compareAmounts', () => {
  it('compares exactly', () => {
    expect(compareAmounts('8475000', '8475000.00')).toBe(0);
    expect(compareAmounts('8474999.99', '8475000')).toBe(-1);
    expect(compareAmounts('8475000.01', '8475000')).toBe(1);
    expect(compareAmounts('9007199254740993', '9007199254740992')).toBe(1);
  });
});

describe('sumMoney', () => {
  it('adds amounts of one currency', () => {
    const total = sumMoney([
      { amount: '8475000.00', currency: 'PKR' },
      { amount: '84750.00', currency: 'PKR' },
    ]);
    expect(total).toEqual({ amount: '8559750.00', currency: 'PKR' });
  });

  it('avoids the classic floating-point error', () => {
    expect(
      sumMoney([
        { amount: '0.10', currency: 'PKR' },
        { amount: '0.20', currency: 'PKR' },
      ]).amount,
    ).toBe('0.30');
  });

  it('refuses to mix currencies', () => {
    expect(() => sumMoney([{ amount: '1.00', currency: 'USD' }])).toThrow(RangeError);
  });
});
