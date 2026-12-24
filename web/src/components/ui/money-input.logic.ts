/*
 * The text handling behind <MoneyInput>, kept free of React so it can be tested
 * exhaustively. Amounts are strings from end to end; nothing here creates a number
 * from user input.
 */
import type { NumberSeparators } from '@/lib/format';

export interface MoneyInputFormat extends NumberSeparators {
  /** Digits allowed after the decimal separator: 0 for whole units. */
  fractionDigits: number;
  /** Longest integer part accepted. The API takes up to 15 digits. */
  maxIntegerDigits: number;
}

export interface MoneyInputState {
  /** Canonical decimal string for the API ("8475000", "8475000.5") or "" when empty. */
  value: string;
  /** What the input shows: grouped, and possibly ending in a separator while typing. */
  display: string;
}

function groupInteger(digits: string, separator: string): string {
  return digits.replace(/\B(?=(\d{3})+(?!\d))/g, separator);
}

/**
 * Turns whatever was typed or pasted into a value and its display text. Everything
 * except digits and the first decimal separator is discarded, so "PKR 8,475,000"
 * pasted from elsewhere becomes 8475000. Digits beyond the allowed decimal places are
 * dropped, never shifted into the integer part: "8475000.00" in a whole-unit input
 * is 8475000, not a hundred times that.
 */
export function parseMoneyInput(raw: string, format: MoneyInputFormat): MoneyInputState {
  // A full stop also ends the integer part unless this locale groups with it, so a
  // value copied from the API ("8475000.00") can be pasted in any locale that allows it.
  const endsInteger = (character: string) =>
    character === format.decimalSeparator || (character === '.' && format.groupSeparator !== '.');

  let integer = '';
  let fraction = '';
  let seenSeparator = false;
  for (const character of raw) {
    if (character >= '0' && character <= '9') {
      if (seenSeparator) fraction += character;
      else integer += character;
    } else if (endsInteger(character)) {
      seenSeparator = true;
    }
  }

  integer = integer.replace(/^0+(?=\d)/, '').slice(0, format.maxIntegerDigits);
  fraction = fraction.slice(0, format.fractionDigits);
  const showSeparator = seenSeparator && format.fractionDigits > 0;

  if (integer === '' && fraction === '' && !showSeparator) {
    return { value: '', display: '' };
  }
  if (integer === '') integer = '0';

  const grouped = groupInteger(integer, format.groupSeparator);
  return {
    value: fraction ? `${integer}.${fraction}` : integer,
    display: showSeparator ? `${grouped}${format.decimalSeparator}${fraction}` : grouped,
  };
}

/** Display text for a canonical value coming from outside the input. */
export function formatMoneyInput(value: string, format: MoneyInputFormat): string {
  if (value === '') return '';
  const [integer = '', fraction = ''] = value.split('.');
  return parseMoneyInput(
    fraction ? `${integer}${format.decimalSeparator}${fraction}` : integer,
    format,
  ).display;
}

/**
 * Where the caret belongs after reformatting: after the same number of digits (and
 * decimal separator) as before, so grouping separators appearing or disappearing do
 * not move it.
 */
export function caretAfterFormat(
  rawBeforeCaret: string,
  display: string,
  format: MoneyInputFormat,
): number {
  const significant = (character: string) =>
    (character >= '0' && character <= '9') || character === format.decimalSeparator;
  let remaining = [...rawBeforeCaret].filter(significant).length;
  if (remaining === 0) return 0;
  for (let index = 0; index < display.length; index += 1) {
    if (significant(display.charAt(index))) {
      remaining -= 1;
      if (remaining === 0) return index + 1;
    }
  }
  return display.length;
}
