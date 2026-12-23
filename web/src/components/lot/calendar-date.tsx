import { formatDate, UNKNOWN } from '@/lib/format';
import { cn } from '@/lib/cn';

const CALENDAR_DATE = /^\d{4}-\d{2}-\d{2}$/;

export interface CalendarDateProps {
  /** A date without a time, as the API sends it: "2026-12-10". Null is shown as "Unknown". */
  value: string | null;
  className?: string;
}

/**
 * A day on the calendar: an inspection date, a service date. It is not an instant,
 * so it is printed as written and never shifted into a time zone.
 */
export function CalendarDate({ value, className }: CalendarDateProps) {
  if (!value || !CALENDAR_DATE.test(value)) {
    return <span className={className}>{value || UNKNOWN}</span>;
  }
  return (
    <time dateTime={value} className={cn('whitespace-nowrap', className)}>
      {formatDate(`${value}T00:00:00Z`, { timeZone: 'UTC', weekday: false })}
    </time>
  );
}
