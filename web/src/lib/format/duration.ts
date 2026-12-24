import { market } from '@/config/market';
import type { DateInput } from './datetime';

const SECOND = 1000;
const MINUTE = 60 * SECOND;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

export interface DurationParts {
  days: number;
  hours: number;
  minutes: number;
  seconds: number;
  /** Whole seconds remaining, rounded up so that zero means the time has passed. */
  totalSeconds: number;
}

/**
 * Splits a remaining time into days, hours, minutes and seconds. Rounds up to the
 * next whole second: a countdown shows 0 only once the deadline has been reached.
 * Negative input is treated as zero.
 */
export function durationParts(milliseconds: number): DurationParts {
  const totalSeconds = Math.max(0, Math.ceil(milliseconds / SECOND));
  return {
    days: Math.floor(totalSeconds / 86_400),
    hours: Math.floor((totalSeconds % 86_400) / 3600),
    minutes: Math.floor((totalSeconds % 3600) / 60),
    seconds: totalSeconds % 60,
    totalSeconds,
  };
}

type Unit = 'day' | 'hour' | 'minute' | 'second';

const unitFormatters = new Map<string, Intl.NumberFormat>();

function unitFormatter(unit: Unit, display: 'long' | 'short' | 'narrow'): Intl.NumberFormat {
  const key = `${unit}|${display}`;
  let formatter = unitFormatters.get(key);
  if (!formatter) {
    formatter = new Intl.NumberFormat(market.locale, {
      style: 'unit',
      unit,
      unitDisplay: display,
    });
    unitFormatters.set(key, formatter);
  }
  return formatter;
}

export interface FormatDurationOptions {
  /** How many units to show, starting from the largest that is not zero. Default 2. */
  units?: 1 | 2 | 3 | 4;
}

/**
 * A length of time in words: "2 days 4 hours", "15 minutes", "45 seconds".
 * Shows the largest units only; smaller ones are dropped, not rounded.
 */
export function formatDuration(milliseconds: number, options: FormatDurationOptions = {}): string {
  const parts = durationParts(milliseconds);
  const values: [Unit, number][] = [
    ['day', parts.days],
    ['hour', parts.hours],
    ['minute', parts.minutes],
    ['second', parts.seconds],
  ];
  const first = values.findIndex(([, value]) => value > 0);
  if (first === -1) return unitFormatter('second', 'long').format(0);
  return values
    .slice(first, first + (options.units ?? 2))
    .filter(([, value]) => value > 0)
    .map(([unit, value]) => unitFormatter(unit, 'long').format(value))
    .join(' ');
}

export interface CountdownSegment {
  unit: 'day' | 'hour' | 'minute' | 'second';
  /** Digits to show: days as they are, the rest padded to two. */
  digits: string;
  /** Narrow unit suffix for the one-line form: "d", "h", "m", "s". */
  suffix: string;
  /** Short unit name for the stacked form: "days", "hr", "min", "sec". */
  label: string;
}

function unitText(unit: Unit, display: 'short' | 'narrow', value: number): string {
  return unitFormatter(unit, display)
    .formatToParts(value)
    .filter((part) => part.type === 'unit')
    .map((part) => part.value)
    .join('');
}

/**
 * The parts of a countdown. Days appear only when there are any, hours only when
 * there are days or hours; minutes and seconds are always present. Every part after
 * the first keeps two digits, so the text does not change width as it ticks.
 */
export function countdownSegments(milliseconds: number): CountdownSegment[] {
  const { days, hours, minutes, seconds } = durationParts(milliseconds);
  const pad = (value: number) => String(value).padStart(2, '0');
  const segment = (unit: Unit, value: number, digits: string): CountdownSegment => ({
    unit,
    digits,
    suffix: unitText(unit, 'narrow', value),
    label: unitText(unit, 'short', value),
  });
  const segments = [
    segment('minute', minutes, pad(minutes)),
    segment('second', seconds, pad(seconds)),
  ];
  if (days > 0 || hours > 0) segments.unshift(segment('hour', hours, pad(hours)));
  if (days > 0) segments.unshift(segment('day', days, String(days)));
  return segments;
}

/** The one-line clock face of a countdown: "2d 04h 15m 09s", "04h 15m 09s", "15m 09s". */
export function formatCountdown(milliseconds: number): string {
  return countdownSegments(milliseconds)
    .map((segment) => `${segment.digits}${segment.suffix}`)
    .join(' ');
}

/**
 * A moment relative to `now`: "in 2 days", "3 hours ago", "in 45 seconds".
 * `now` is required so that server and browser render the same text; pass the
 * server-synchronised clock (lib/clock) on the client.
 */
export function formatRelative(target: DateInput, now: DateInput): string {
  const difference = new Date(target).getTime() - new Date(now).getTime();
  if (Number.isNaN(difference)) {
    throw new RangeError('formatRelative needs two valid dates');
  }
  const magnitude = Math.abs(difference);
  const [unit, size]: [Unit, number] =
    magnitude >= DAY
      ? ['day', DAY]
      : magnitude >= HOUR
        ? ['hour', HOUR]
        : magnitude >= MINUTE
          ? ['minute', MINUTE]
          : ['second', SECOND];
  const amount = Math.trunc(difference / size);
  return new Intl.RelativeTimeFormat(market.locale, { numeric: 'always' }).format(amount, unit);
}
