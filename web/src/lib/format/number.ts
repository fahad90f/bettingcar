import { market } from '@/config/market';

const integerFormatter = new Intl.NumberFormat(market.locale, { maximumFractionDigits: 0 });

/** A whole number with the market's digit grouping: 38400 becomes "38,400". */
export function formatNumber(value: number | bigint): string {
  return integerFormatter.format(value);
}

/** "17 bids", "1 bid". Pass the plural when adding an "s" is not enough. */
export function formatCount(count: number, singular: string, plural = `${singular}s`): string {
  return `${formatNumber(count)} ${count === 1 ? singular : plural}`;
}

/**
 * A measurement with a fixed number of decimal places, for ratios and scores: 4.479
 * becomes "4.48". Not for money: amounts are strings and are never rounded.
 */
export function formatFixed(value: number, fractionDigits: number): string {
  return new Intl.NumberFormat(market.locale, {
    minimumFractionDigits: fractionDigits,
    maximumFractionDigits: fractionDigits,
  }).format(value);
}

/** A part of a whole, 0 to 1, as a percentage: 0.415 becomes "41.5%". */
export function formatFraction(value: number): string {
  return new Intl.NumberFormat(market.locale, {
    style: 'percent',
    maximumFractionDigits: 1,
  }).format(value);
}

const KIBIBYTE = 1024;
const MEBIBYTE = KIBIBYTE * KIBIBYTE;

/** The size of a file: "884 KB", "5.5 MB". */
export function formatBytes(bytes: number): string {
  if (bytes >= MEBIBYTE) return `${formatFixed(bytes / MEBIBYTE, 1)} MB`;
  return `${formatNumber(Math.max(1, Math.round(bytes / KIBIBYTE)))} KB`;
}

export interface NumberSeparators {
  groupSeparator: string;
  decimalSeparator: string;
}

const separatorCache = new Map<string, NumberSeparators>();

/** The grouping and decimal marks a locale uses: "," and "." for the default market. */
export function numberSeparators(locale: string = market.locale): NumberSeparators {
  let separators = separatorCache.get(locale);
  if (!separators) {
    const parts = new Intl.NumberFormat(locale, { useGrouping: true }).formatToParts(1234567.5);
    separators = {
      groupSeparator: parts.find((part) => part.type === 'group')?.value ?? ',',
      decimalSeparator: parts.find((part) => part.type === 'decimal')?.value ?? '.',
    };
    separatorCache.set(locale, separators);
  }
  return separators;
}
