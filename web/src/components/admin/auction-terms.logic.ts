/*
 * The terms of a draft auction as a manager types them: what is suggested, and what can
 * be said about them before they are sent. The API checks them again.
 */
import type { IncrementStep } from '@/config/market';
import { compareAmounts, fromMinorUnits, toMinorUnits } from '@/lib/amount';
import { fromMarketInput } from '@/lib/format';

const HOUR = 3_600_000;
const DAY = 24 * HOUR;

export interface AuctionTermsValues {
  /** Canonical decimal strings, "" when empty. */
  opening: string;
  increment: string;
  reserve: string;
  /** What `reserve` means: a figure, or the statement that there is none. */
  reserveChoice: 'reserve' | 'no_reserve' | '';
  /** Market time, as a `datetime-local` input holds it. */
  starts: string;
  ends: string;
}

/** An API amount without empty decimals, as an input for whole units holds it. */
export const wholeUnits = (amount: string) => amount.replace(/\.0+$/, '');

/** The usual least step for an opening bid: the first rung that reaches it. "" when it cannot be read. */
export function suggestedIncrement(opening: string, ladder: readonly IncrementStep[]): string {
  if (opening === '') return '';
  const minor = toMinorUnits(opening);
  const step = ladder.find(({ up_to_minor: top }) => top === null || minor <= BigInt(top));
  return step ? wholeUnits(fromMinorUnits(BigInt(step.increment_minor))) : '';
}

/**
 * What is wrong with the terms, by field. `recorded` is the reserve on the seller's
 * listing: it is the seller's decision, so the figure typed here has to repeat it.
 */
export function termsProblems(
  values: AuctionTermsValues,
  recorded: string | null,
  now: number,
): Partial<Record<keyof AuctionTermsValues, string>> {
  const problems: Partial<Record<keyof AuctionTermsValues, string>> = {};
  const positive = (amount: string) => amount !== '' && compareAmounts(amount, '0') > 0;

  if (!positive(values.opening)) problems.opening = 'Enter the lowest first bid.';
  if (!positive(values.increment)) problems.increment = 'Enter the least step between two bids.';

  if (values.reserveChoice === '') {
    problems.reserveChoice = 'Say whether the seller has set a reserve.';
  } else if (values.reserveChoice === 'no_reserve') {
    if (recorded !== null) problems.reserveChoice = 'The seller has set a reserve on the listing.';
  } else if (recorded === null) {
    problems.reserveChoice = 'The listing says that there is no reserve.';
  } else if (!positive(values.reserve)) {
    problems.reserve = 'Enter the reserve that is recorded on the listing.';
  } else if (compareAmounts(values.reserve, recorded) !== 0) {
    problems.reserve = 'This is not the reserve recorded on the listing.';
  } else if (positive(values.opening) && compareAmounts(values.opening, recorded) > 0) {
    problems.opening = 'The opening bid cannot be above the reserve.';
  }

  const starts = fromMarketInput(values.starts);
  const ends = fromMarketInput(values.ends);
  if (!starts) problems.starts = 'Enter the day and time when bidding opens.';
  else if (Date.parse(starts) <= now) problems.starts = 'The start has to be in the future.';
  if (!ends) problems.ends = 'Enter the day and time when bidding is planned to end.';
  else if (starts && Date.parse(ends) <= Date.parse(starts)) {
    problems.ends = 'The end has to come after the start.';
  }
  return problems;
}

/**
 * The start and end to begin with: the seller's wishes where they are still possible,
 * otherwise the same hour tomorrow and a week later.
 */
export function proposedSchedule(
  wish: { startAt: string | null; days: number | null },
  now: number,
): { starts: number; ends: number } {
  const wished = wish.startAt === null ? NaN : Date.parse(wish.startAt);
  const starts = wished > now ? wished : Math.ceil((now + DAY) / HOUR) * HOUR;
  return { starts, ends: starts + (wish.days ?? 7) * DAY };
}
