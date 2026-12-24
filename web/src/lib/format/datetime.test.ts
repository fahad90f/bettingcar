import { describe, expect, it } from 'vitest';
import { formatDate, formatDateTime, formatTime, marketYear, toIsoString } from './datetime';

describe('formatDateTime', () => {
  it('shows the market time zone with its label', () => {
    // 13:00 UTC is 18:00 in Karachi.
    expect(formatDateTime('2026-12-24T13:00:00Z')).toBe('Thu 24 Dec 2026, 18:00 PKT');
  });

  it('accepts a Date and a timestamp', () => {
    const instant = Date.UTC(2026, 11, 24, 13, 0, 0);
    expect(formatDateTime(new Date(instant))).toBe('Thu 24 Dec 2026, 18:00 PKT');
    expect(formatDateTime(instant)).toBe('Thu 24 Dec 2026, 18:00 PKT');
  });

  it('rolls over to the next day in the market zone', () => {
    expect(formatDateTime('2026-12-24T19:30:00Z')).toBe('Fri 25 Dec 2026, 00:30 PKT');
    expect(formatDateTime('2026-12-31T19:00:00Z')).toBe('Fri 1 Jan 2027, 00:00 PKT');
  });

  it('uses a 24-hour clock with leading zeros and no leading zero on the day', () => {
    expect(formatDateTime('2026-03-04T02:05:00Z')).toBe('Wed 4 Mar 2026, 07:05 PKT');
    expect(formatDateTime('2026-03-04T19:00:00Z')).toBe('Thu 5 Mar 2026, 00:00 PKT');
  });

  it('uses three-letter month and weekday names all year', () => {
    const months = Array.from({ length: 12 }, (_, month) =>
      formatDate(Date.UTC(2026, month, 15, 6), { weekday: false }),
    );
    expect(months).toEqual([
      '15 Jan 2026',
      '15 Feb 2026',
      '15 Mar 2026',
      '15 Apr 2026',
      '15 May 2026',
      '15 Jun 2026',
      '15 Jul 2026',
      '15 Aug 2026',
      '15 Sep 2026',
      '15 Oct 2026',
      '15 Nov 2026',
      '15 Dec 2026',
    ]);
    const weekdays = Array.from({ length: 7 }, (_, day) =>
      formatDate(Date.UTC(2026, 11, 20 + day, 6)).slice(0, 3),
    );
    expect(weekdays).toEqual(['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat']);
  });

  it('can show seconds and omit the weekday', () => {
    expect(formatDateTime('2026-12-24T13:01:45Z', { seconds: true })).toBe(
      'Thu 24 Dec 2026, 18:01:45 PKT',
    );
    expect(formatDateTime('2026-12-24T13:01:45Z', { weekday: false })).toBe(
      '24 Dec 2026, 18:01 PKT',
    );
  });

  it('formats another time zone without the market label unless one is given', () => {
    expect(formatDateTime('2026-12-24T13:00:00Z', { timeZone: 'UTC' })).toBe(
      'Thu 24 Dec 2026, 13:00',
    );
    expect(formatDateTime('2026-12-24T13:00:00Z', { timeZone: 'UTC', timeZoneLabel: 'UTC' })).toBe(
      'Thu 24 Dec 2026, 13:00 UTC',
    );
    expect(formatDateTime('2026-07-01T12:00:00Z', { timeZone: 'Europe/London' })).toBe(
      'Wed 1 Jul 2026, 13:00',
    );
  });

  it('rejects an invalid date', () => {
    expect(() => formatDateTime('not a date')).toThrow(RangeError);
  });
});

describe('formatDate and formatTime', () => {
  it('format the two halves separately', () => {
    expect(formatDate('2026-12-24T13:00:00Z')).toBe('Thu 24 Dec 2026');
    expect(formatTime('2026-12-24T13:00:00Z')).toBe('18:00 PKT');
    expect(formatTime('2026-12-24T13:00:09Z', { seconds: true })).toBe('18:00:09 PKT');
  });
});

describe('toIsoString', () => {
  it('returns the instant in UTC for the dateTime attribute', () => {
    expect(toIsoString('2026-12-24T18:00:00+05:00')).toBe('2026-12-24T13:00:00.000Z');
  });
});

describe('marketYear', () => {
  it('is the year in the market time zone, not in UTC', () => {
    expect(marketYear('2026-12-31T18:59:59Z')).toBe(2026);
    expect(marketYear('2026-12-31T19:00:00Z')).toBe(2027);
  });
});
