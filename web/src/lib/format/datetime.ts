import { market } from '@/config/market';

export type DateInput = string | number | Date;

/*
 * Month and weekday names are fixed per language instead of coming from Intl. Names
 * differ between ICU versions ("Sep" and "Sept" both exist for this locale), and a
 * server and a browser that disagree would break hydration. Languages without a
 * table fall back to Intl.
 */
const NAMES: Record<string, { months: readonly string[]; weekdays: readonly string[] }> = {
  en: {
    months: ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'],
    weekdays: ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'],
  },
};

interface ZonedFields {
  year: number;
  month: number;
  day: number;
  weekday: number;
  hour: string;
  minute: string;
  second: string;
}

const fieldFormatters = new Map<string, Intl.DateTimeFormat>();

/** Calendar fields of an instant in a time zone, read through a fixed numeric locale. */
function zonedFields(date: Date, timeZone: string): ZonedFields {
  let formatter = fieldFormatters.get(timeZone);
  if (!formatter) {
    formatter = new Intl.DateTimeFormat('en-US-u-nu-latn-ca-gregory', {
      timeZone,
      year: 'numeric',
      month: 'numeric',
      day: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
      hourCycle: 'h23',
    });
    fieldFormatters.set(timeZone, formatter);
  }
  const fields: Record<string, string> = {};
  for (const part of formatter.formatToParts(date)) {
    fields[part.type] = part.value;
  }
  const year = Number(fields.year);
  const month = Number(fields.month);
  const day = Number(fields.day);
  return {
    year,
    month,
    day,
    weekday: new Date(Date.UTC(year, month - 1, day)).getUTCDay(),
    hour: fields.hour ?? '00',
    minute: fields.minute ?? '00',
    second: fields.second ?? '00',
  };
}

function monthName(month: number, language: string): string {
  const table = NAMES[language];
  if (table) return table.months[month - 1] ?? '';
  return new Intl.DateTimeFormat(language, { month: 'short', timeZone: 'UTC' }).format(
    new Date(Date.UTC(2024, month - 1, 1)),
  );
}

function weekdayName(weekday: number, language: string): string {
  const table = NAMES[language];
  if (table) return table.weekdays[weekday] ?? '';
  // 2024-09-01 was a Sunday.
  return new Intl.DateTimeFormat(language, { weekday: 'short', timeZone: 'UTC' }).format(
    new Date(Date.UTC(2024, 8, 1 + weekday)),
  );
}

function toDate(value: DateInput): Date {
  const date = value instanceof Date ? value : new Date(value);
  if (Number.isNaN(date.getTime())) {
    throw new RangeError(`Not a valid date: ${String(value)}`);
  }
  return date;
}

export interface DateFormatOptions {
  /** Include the weekday. Default true. */
  weekday?: boolean;
  /** Time zone to show; defaults to the market zone. */
  timeZone?: string;
  /** Label printed after the time; defaults to the market's label for its zone. */
  timeZoneLabel?: string;
}

export interface TimeFormatOptions extends DateFormatOptions {
  /** Include seconds, for bid histories and audit trails. Default false. */
  seconds?: boolean;
}

function datePart(fields: ZonedFields, options: DateFormatOptions): string {
  const date = `${fields.day} ${monthName(fields.month, market.language)} ${fields.year}`;
  return options.weekday === false
    ? date
    : `${weekdayName(fields.weekday, market.language)} ${date}`;
}

function timePart(fields: ZonedFields, options: TimeFormatOptions): string {
  const clock = `${fields.hour}:${fields.minute}${options.seconds ? `:${fields.second}` : ''}`;
  const label = options.timeZoneLabel ?? (options.timeZone ? '' : market.time_zone_label);
  return label ? `${clock} ${label}` : clock;
}

/** "Thu 24 Dec 2026" in the market time zone. */
export function formatDate(value: DateInput, options: DateFormatOptions = {}): string {
  return datePart(zonedFields(toDate(value), options.timeZone ?? market.time_zone), options);
}

/** "18:00 PKT" in the market time zone, on a 24-hour clock. */
export function formatTime(value: DateInput, options: TimeFormatOptions = {}): string {
  return timePart(zonedFields(toDate(value), options.timeZone ?? market.time_zone), options);
}

/** "Thu 24 Dec 2026, 18:00 PKT" in the market time zone. */
export function formatDateTime(value: DateInput, options: TimeFormatOptions = {}): string {
  const fields = zonedFields(toDate(value), options.timeZone ?? market.time_zone);
  return `${datePart(fields, options)}, ${timePart(fields, options)}`;
}

/**
 * The instant in the viewer's own locale and time zone, with the zone's name. Browser
 * only: on the server this would describe the server, so it must never be rendered
 * there (see <DateTime>, which adds it after hydration).
 */
export function formatInViewerZone(value: DateInput): string {
  return new Intl.DateTimeFormat(undefined, {
    weekday: 'short',
    day: 'numeric',
    month: 'short',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    timeZoneName: 'short',
  }).format(toDate(value));
}

/** The calendar year of an instant in the market time zone, for copyright lines. */
export function marketYear(value: DateInput): number {
  return zonedFields(toDate(value), market.time_zone).year;
}

/** The instant as an ISO 8601 string, for the dateTime attribute of <time>. */
export function toIsoString(value: DateInput): string {
  return toDate(value).toISOString();
}

const pad = (value: number, length = 2) => String(value).padStart(length, '0');

/**
 * The instant as a `datetime-local` input holds it, in the market time zone:
 * "2026-12-28T18:00".
 */
export function toMarketInput(value: DateInput): string {
  const fields = zonedFields(toDate(value), market.time_zone);
  return `${pad(fields.year, 4)}-${pad(fields.month)}-${pad(fields.day)}T${fields.hour}:${fields.minute}`;
}

/** Today's calendar date in the market time zone, as a `date` input holds it. */
export function toMarketDateInput(value: DateInput): string {
  return toMarketInput(value).slice(0, 10);
}

const LOCAL_TIME = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})(?::(\d{2}))?$/;

/**
 * Reads what somebody typed into a `datetime-local` input as a time in the market time
 * zone and returns the instant as an ISO 8601 string for the API. Null when it is empty
 * or not a date. The viewer's own time zone plays no part.
 */
export function fromMarketInput(local: string): string | null {
  const match = LOCAL_TIME.exec(local.trim());
  if (!match) return null;
  const [year = 0, month = 0, day = 0, hour = 0, minute = 0, second = 0] = match
    .slice(1)
    .map((part) => Number(part ?? 0));
  const wall = Date.UTC(year, month - 1, day, hour, minute, second);
  const date = new Date(wall);
  if (date.getUTCMonth() !== month - 1 || date.getUTCDate() !== day || hour > 23 || minute > 59) {
    return null;
  }
  // The offset is read at the wall time itself, then once more at the instant that gives,
  // which settles it for zones that change their clocks.
  const offsetAt = (instant: number) => {
    const fields = zonedFields(new Date(instant), market.time_zone);
    return (
      Date.UTC(
        fields.year,
        fields.month - 1,
        fields.day,
        Number(fields.hour),
        Number(fields.minute),
        Number(fields.second),
      ) - instant
    );
  };
  const instant = wall - offsetAt(wall - offsetAt(wall));
  return new Date(instant).toISOString();
}
