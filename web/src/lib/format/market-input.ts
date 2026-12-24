import { market } from '@/config/market';

/*
 * Dates and times that somebody types. A `datetime-local` input has no time zone; what
 * is typed into it means the market's time, wherever the browser is.
 */

const parts = new Intl.DateTimeFormat('en-CA', {
  timeZone: market.time_zone,
  hourCycle: 'h23',
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
});

/** The market's wall clock at an instant, as if it were UTC. */
function wallClock(instant: number): number {
  const part = Object.fromEntries(
    parts.formatToParts(instant).map(({ type, value }) => [type, Number(value)]),
  );
  return Date.UTC(part.year!, part.month! - 1, part.day!, part.hour!, part.minute!, part.second!);
}

/** "2026-12-27T11:00" for an instant, in the market's time: the value of the input. */
export function toMarketInput(value: string | number): string {
  const instant = typeof value === 'number' ? value : Date.parse(value);
  return new Date(wallClock(instant)).toISOString().slice(0, 16);
}

/** The instant a typed market time names, as an ISO string, or null when it is not one. */
export function fromMarketInput(value: string): string | null {
  if (!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/.test(value)) return null;
  const typed = Date.parse(`${value}:00Z`);
  if (Number.isNaN(typed)) return null;
  // The offset is read twice, so that a time just after a clock change is right too.
  const guess = typed - (wallClock(typed) - typed);
  const instant = typed - (wallClock(guess) - guess);
  return new Date(instant).toISOString();
}
