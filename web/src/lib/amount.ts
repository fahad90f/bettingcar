/*
 * Exact decimal arithmetic for money. Amounts cross the API as decimal strings in
 * major units ("8475000.00"); here they become bigint minor units and never touch a
 * floating-point number. Fee arithmetic stays on the server; this module is for
 * comparing, summing and converting amounts that the API already produced.
 */
import { market } from '@/config/market';

/** The API's Money shape. */
export interface Money {
  /** Decimal string in major units, for example "8475000.00". */
  amount: string;
  /** ISO 4217 code. */
  currency: string;
}

const AMOUNT_PATTERN = /^(-?)(\d+)(?:\.(\d+))?$/;

export interface AmountParts {
  negative: boolean;
  /** Integer digits without leading zeros ("0" for zero). */
  integer: string;
  /** Fraction digits exactly as written, possibly empty. */
  fraction: string;
}

/** Splits a decimal string. Throws on anything that is not a plain decimal number. */
export function parseAmount(amount: string): AmountParts {
  const match = AMOUNT_PATTERN.exec(amount);
  if (!match) {
    throw new TypeError(`Not a decimal amount: ${JSON.stringify(amount)}`);
  }
  const [, sign = '', integer = '0', fraction = ''] = match;
  const trimmed = integer.replace(/^0+(?=\d)/, '');
  const isZero = /^0*$/.test(trimmed) && /^0*$/.test(fraction);
  return { negative: sign === '-' && !isZero, integer: trimmed, fraction };
}

export function isAmount(value: string): boolean {
  return AMOUNT_PATTERN.test(value);
}

/** Converts a decimal string to minor units. Extra fraction digits are an error. */
export function toMinorUnits(amount: string, minorDigits = market.currency_minor_digits): bigint {
  const { negative, integer, fraction } = parseAmount(amount);
  if (fraction.length > minorDigits && /[1-9]/.test(fraction.slice(minorDigits))) {
    throw new RangeError(`${amount} has more than ${minorDigits} decimal places`);
  }
  const minor = BigInt(integer + fraction.slice(0, minorDigits).padEnd(minorDigits, '0'));
  return negative ? -minor : minor;
}

/** Converts minor units to the API's decimal string, always with every minor digit. */
export function fromMinorUnits(
  minor: bigint | number,
  minorDigits = market.currency_minor_digits,
): string {
  if (typeof minor === 'number' && !Number.isSafeInteger(minor)) {
    throw new RangeError('Minor units must be a safe integer or a bigint');
  }
  const value = BigInt(minor);
  const digits = (value < 0n ? -value : value).toString().padStart(minorDigits + 1, '0');
  const integer = digits.slice(0, digits.length - minorDigits);
  const fraction = minorDigits > 0 ? `.${digits.slice(-minorDigits)}` : '';
  return `${value < 0n ? '-' : ''}${integer}${fraction}`;
}

/** Builds a Money value from minor units, for amounts that come from market.json. */
export function moneyFromMinor(minor: bigint | number, currency = market.currency): Money {
  return { amount: fromMinorUnits(minor), currency };
}

/** -1, 0 or 1, comparing two decimal strings exactly. */
export function compareAmounts(a: string, b: string): -1 | 0 | 1 {
  const digits = Math.max(parseAmount(a).fraction.length, parseAmount(b).fraction.length);
  const left = toMinorUnits(a, digits);
  const right = toMinorUnits(b, digits);
  if (left === right) return 0;
  return left < right ? -1 : 1;
}

/** Sums Money values of one currency. Mixed currencies are a programming error. */
export function sumMoney(values: readonly Money[], currency = market.currency): Money {
  let total = 0n;
  for (const value of values) {
    if (value.currency !== currency) {
      throw new RangeError(`Cannot add ${value.currency} to ${currency}`);
    }
    total += toMinorUnits(value.amount);
  }
  return { amount: fromMinorUnits(total), currency };
}
