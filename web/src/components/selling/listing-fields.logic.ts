/*
 * Between what stands in a field of the listing form and what the API stores: reading
 * a stored value into an input, turning typed text into a value, and the messages that
 * follow from what the API says a section still lacks.
 */
import { parseAmount } from '@/lib/amount';
import type { Schema } from '@/lib/api/types';
import { formatNumber, fromMarketInput, toMarketInput } from '@/lib/format';
import type { DraftSnapshot, PatchSection } from './listing-draft';

export type Entered = { value: unknown } | { error: string };

export function enteredText(text: string): Entered {
  return { value: text.trim() || null };
}

export interface WholeNumberRule {
  min: number;
  max: number;
  /** What to do when the text is not a number in the range. */
  message: string;
}

/** A whole number, however its digits are grouped. Empty clears the value. */
export function enteredWhole(text: string, rule: WholeNumberRule): Entered {
  const digits = text.replace(/[\s,]/g, '');
  if (digits === '') return { value: null };
  if (!/^\d{1,9}$/.test(digits)) return { error: rule.message };
  const value = Number(digits);
  return value < rule.min || value > rule.max ? { error: rule.message } : { value };
}

/** A chassis or registration number: letters, digits, spaces and dashes. */
export function enteredIdentifier(
  text: string,
  rule: { minimum: number; message: string },
): Entered {
  const trimmed = text.trim();
  if (trimmed === '') return { value: null };
  if (!/^[A-Za-z0-9][A-Za-z0-9 -]*$/.test(trimmed) || !/[A-Za-z0-9]$/.test(trimmed)) {
    return { error: 'Use letters, digits, spaces and dashes only.' };
  }
  return trimmed.replace(/[ -]/g, '').length < rule.minimum
    ? { error: rule.message }
    : { value: trimmed };
}

export function enteredAmount(amount: string): Entered {
  if (amount === '') return { value: null };
  return /[1-9]/.test(amount) ? { value: amount } : { error: 'Enter an amount above zero.' };
}

/** What a date and time input holds, in the market's time, as the instant it names. */
export function enteredMoment(text: string): Entered {
  if (text === '') return { value: null };
  const value = fromMarketInput(text);
  return value ? { value } : { error: 'Enter a date and a time.' };
}

/** The canonical text a money input works with: "8431000.00" is "8431000". */
export function amountInput(money: Schema<'Money'> | null): string {
  if (!money) return '';
  const { integer, fraction } = parseAmount(money.amount);
  return /[1-9]/.test(fraction) ? `${integer}.${fraction}` : integer;
}

/** The stored value of a field as its input shows it. */
export function storedInput(
  listing: Schema<'SellerListing'>,
  section: PatchSection,
  field: string,
): unknown {
  const value = (listing[section] as Record<string, unknown>)[field];
  if (value === null || value === undefined) return '';
  if (typeof value === 'number') return field === 'mileage_km' ? formatNumber(value) : `${value}`;
  if (typeof value === 'object') return amountInput(value as Schema<'Money'>);
  if (field === 'proposed_start_at') return toMarketInput(value as string);
  return value;
}

/*
 * A draft may hold a text that cannot be published and a reserve below the opening bid.
 * The API stores them and says that the section is not complete; the field says why.
 */
const judged: Record<string, string> = {
  'reserve.reserve': 'The reserve cannot be lower than the opening bid you propose.',
};
for (const path of [
  'authority.ownership_notes',
  'history.service_history_summary',
  'history.seller_description',
  'history.known_faults_summary',
  'collection.viewing_notes',
]) {
  judged[path] =
    'Take out the phone number, email address or web address. Contact details cannot be published: buyers reach you through the platform.';
}

/** What is wrong with a field that has a value, or undefined. */
export function fieldProblem(
  state: Pick<DraftSnapshot, 'errors' | 'completeness'>,
  section: PatchSection,
  field: string,
  input: unknown,
): string | undefined {
  const path = `${section}.${field}`;
  const error = state.errors[path];
  if (error) return error;
  if (typeof input !== 'string' || input.trim() === '') return undefined;
  return state.completeness.sections[section].missing.includes(field) ? judged[path] : undefined;
}
