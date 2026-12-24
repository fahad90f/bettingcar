import { market } from '@/config/market';
import { parseAmount, type Money } from '@/lib/amount';
import { numberSeparators } from './number';

const formatters = new Map<string, Intl.NumberFormat>();

function currencyFormatter(locale: string, currency: string): Intl.NumberFormat {
  const key = `${locale}|${currency}`;
  let formatter = formatters.get(key);
  if (!formatter) {
    formatter = new Intl.NumberFormat(locale, {
      style: 'currency',
      currency,
      currencyDisplay: 'code',
      minimumFractionDigits: 0,
      maximumFractionDigits: 0,
    });
    formatters.set(key, formatter);
  }
  return formatter;
}

const decimalSeparator = (locale: string) => numberSeparators(locale).decimalSeparator;

/** Intl separates code and number with a no-break space; the UI uses a plain one. */
const plainSpaces = (text: string) => text.replace(/[\u00a0\u202f]/g, ' ');

export interface FormatMoneyOptions {
  /** Defaults to the market locale. */
  locale?: string;
}

/**
 * Formats the API's Money shape: `{ amount: "8475000.00", currency: "PKR" }` becomes
 * "PKR 8,475,000". The fraction is printed only when it is not zero ("PKR 84,750.50").
 *
 * The integer part goes through Intl as a bigint and the fraction is copied digit for
 * digit, so the result is exact for any size of amount.
 */
export function formatMoney(money: Money, options: FormatMoneyOptions = {}): string {
  const locale = options.locale ?? market.locale;
  const { negative, integer, fraction } = parseAmount(money.amount);
  const parts = currencyFormatter(locale, money.currency).formatToParts(BigInt(integer));

  const showFraction = /[1-9]/.test(fraction);
  const lastInteger = parts.findLastIndex((part) => part.type === 'integer');
  let text = '';
  parts.forEach((part, index) => {
    text += part.value;
    if (showFraction && index === lastInteger) {
      text += decimalSeparator(locale) + fraction;
    }
  });
  return plainSpaces(`${negative ? '-' : ''}${text}`);
}

/**
 * Groups a decimal string without a currency ("8475000.5" becomes "8,475,000.5").
 * The fraction is kept exactly as written.
 */
export function formatDecimal(amount: string, locale: string = market.locale): string {
  const { negative, integer, fraction } = parseAmount(amount);
  const grouped = new Intl.NumberFormat(locale, { maximumFractionDigits: 0 }).format(
    BigInt(integer),
  );
  const tail = fraction ? decimalSeparator(locale) + fraction : '';
  return plainSpaces(`${negative ? '-' : ''}${grouped}${tail}`);
}

/** Basis points as a percentage, exactly: 100 becomes "1%", 250 becomes "2.5%". */
export function formatBasisPoints(bps: number, locale: string = market.locale): string {
  if (!Number.isInteger(bps)) {
    throw new RangeError('Basis points must be an integer');
  }
  const sign = bps < 0 ? '-' : '';
  const absolute = Math.abs(bps);
  const fraction = String(absolute % 100)
    .padStart(2, '0')
    .replace(/0+$/, '');
  const tail = fraction ? decimalSeparator(locale) + fraction : '';
  return `${sign}${Math.trunc(absolute / 100)}${tail}%`;
}
