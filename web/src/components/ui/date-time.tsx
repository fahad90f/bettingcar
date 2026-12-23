'use client';

import { Fragment, useSyncExternalStore } from 'react';
import { cn } from '@/lib/cn';
import {
  formatDate,
  formatInViewerZone,
  formatTime,
  toIsoString,
  type DateInput,
} from '@/lib/format';

const subscribeToNothing = () => () => {};

/** False on the server and during hydration, true afterwards. */
function useHydrated(): boolean {
  return useSyncExternalStore(
    subscribeToNothing,
    () => true,
    () => false,
  );
}

export interface DateTimeProps {
  /** An ISO 8601 string from the API, a timestamp, or a Date. */
  value: DateInput;
  /** `datetime` "Thu 24 Dec 2026, 18:00 PKT", `date` "Thu 24 Dec 2026", `time` "18:00 PKT". */
  format?: 'datetime' | 'date' | 'time';
  /** Show seconds, for bid histories and audit trails. */
  seconds?: boolean;
  /** Leave out the weekday. */
  hideWeekday?: boolean;
  className?: string;
}

/**
 * A moment shown in the market's time zone, with the zone label. The text is the
 * same on the server and in the browser; once the page is interactive, hovering
 * shows the viewer's own local time.
 */
export function DateTime({
  value,
  format = 'datetime',
  seconds = false,
  hideWeekday = false,
  className,
}: DateTimeProps) {
  const hydrated = useHydrated();
  const options = { seconds, weekday: !hideWeekday };
  // Date and time are separate unbreakable units: in a narrow column the line may
  // break between them, never inside "18:00 PKT".
  const parts =
    format === 'date'
      ? [formatDate(value, options)]
      : format === 'time'
        ? [formatTime(value, options)]
        : [`${formatDate(value, options)},`, formatTime(value, options)];

  return (
    <time
      dateTime={toIsoString(value)}
      title={hydrated ? `Your local time: ${formatInViewerZone(value)}` : undefined}
      className={cn('tabular', className)}
    >
      {parts.map((part, index) => (
        <Fragment key={part}>
          {index > 0 && ' '}
          <span className="whitespace-nowrap">{part}</span>
        </Fragment>
      ))}
    </time>
  );
}
