import { describe, expect, it } from 'vitest';
import {
  countdownSegments,
  durationParts,
  formatCountdown,
  formatDuration,
  formatRelative,
} from './duration';

const SECOND = 1000;
const MINUTE = 60 * SECOND;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

describe('durationParts', () => {
  it('splits a duration into days, hours, minutes and seconds', () => {
    expect(durationParts(2 * DAY + 4 * HOUR + 15 * MINUTE + 9 * SECOND)).toEqual({
      days: 2,
      hours: 4,
      minutes: 15,
      seconds: 9,
      totalSeconds: 188_109,
    });
  });

  it('rounds up, so zero means the deadline has passed', () => {
    expect(durationParts(1).totalSeconds).toBe(1);
    expect(durationParts(999).totalSeconds).toBe(1);
    expect(durationParts(1000).totalSeconds).toBe(1);
    expect(durationParts(1001).totalSeconds).toBe(2);
    expect(durationParts(0).totalSeconds).toBe(0);
  });

  it('treats a negative duration as zero', () => {
    expect(durationParts(-5000)).toEqual({
      days: 0,
      hours: 0,
      minutes: 0,
      seconds: 0,
      totalSeconds: 0,
    });
  });
});

describe('formatCountdown', () => {
  it('shows days only when there are any', () => {
    expect(formatCountdown(2 * DAY + 4 * HOUR + 15 * MINUTE + 9 * SECOND)).toBe('2d 04h 15m 09s');
    expect(formatCountdown(4 * HOUR + 15 * MINUTE + 9 * SECOND)).toBe('04h 15m 09s');
  });

  it('drops hours in the last hour and keeps two digits', () => {
    expect(formatCountdown(15 * MINUTE + 9 * SECOND)).toBe('15m 09s');
    expect(formatCountdown(9 * SECOND)).toBe('00m 09s');
    expect(formatCountdown(0)).toBe('00m 00s');
  });

  it('keeps hours when there are days but no hours', () => {
    expect(formatCountdown(DAY + 5 * SECOND)).toBe('1d 00h 00m 05s');
  });
});

describe('countdownSegments', () => {
  it('labels each unit, singular and plural', () => {
    expect(countdownSegments(DAY + HOUR + MINUTE + SECOND).map((segment) => segment.label)).toEqual(
      ['day', 'hr', 'min', 'sec'],
    );
    expect(
      countdownSegments(2 * DAY + 2 * HOUR + 2 * MINUTE + 2 * SECOND).map(
        (segment) => segment.label,
      ),
    ).toEqual(['days', 'hrs', 'mins', 'secs']);
  });
});

describe('formatDuration', () => {
  it('shows the two largest units by default', () => {
    expect(formatDuration(2 * DAY + 4 * HOUR + 15 * MINUTE)).toBe('2 days 4 hours');
    expect(formatDuration(4 * HOUR + 15 * MINUTE + 9 * SECOND)).toBe('4 hours 15 minutes');
    expect(formatDuration(45 * SECOND)).toBe('45 seconds');
  });

  it('uses singular units', () => {
    expect(formatDuration(DAY + HOUR)).toBe('1 day 1 hour');
    expect(formatDuration(MINUTE)).toBe('1 minute');
  });

  it('skips a unit that is zero', () => {
    expect(formatDuration(2 * DAY + 30 * MINUTE)).toBe('2 days');
    expect(formatDuration(2 * HOUR)).toBe('2 hours');
  });

  it('respects the number of units asked for', () => {
    const duration = 2 * DAY + 4 * HOUR + 15 * MINUTE + 9 * SECOND;
    expect(formatDuration(duration, { units: 1 })).toBe('2 days');
    expect(formatDuration(duration, { units: 4 })).toBe('2 days 4 hours 15 minutes 9 seconds');
  });

  it('formats zero', () => {
    expect(formatDuration(0)).toBe('0 seconds');
  });
});

describe('formatRelative', () => {
  const now = '2026-12-24T12:00:00Z';

  it('describes the future', () => {
    expect(formatRelative('2026-12-26T12:00:00Z', now)).toBe('in 2 days');
    expect(formatRelative('2026-12-24T15:30:00Z', now)).toBe('in 3 hours');
    expect(formatRelative('2026-12-24T12:05:00Z', now)).toBe('in 5 minutes');
    expect(formatRelative('2026-12-24T12:00:45Z', now)).toBe('in 45 seconds');
  });

  it('describes the past', () => {
    expect(formatRelative('2026-12-23T12:00:00Z', now)).toBe('1 day ago');
    expect(formatRelative('2026-12-24T09:00:00Z', now)).toBe('3 hours ago');
    expect(formatRelative('2026-12-24T11:59:00Z', now)).toBe('1 minute ago');
  });

  it('needs two valid dates', () => {
    expect(() => formatRelative('nonsense', now)).toThrow(RangeError);
  });
});
