'use client';

import { useEffect, useReducer, useRef, useSyncExternalStore } from 'react';
import { serverNow, subscribeToSeconds } from '@/lib/clock';
import { cn } from '@/lib/cn';
import { countdownSegments, formatDateTime, type DateInput } from '@/lib/format';

const LAST_MINUTE_SECONDS = 60;
const MAX_TIMEOUT_MS = 2 ** 31 - 1;

const secondsUntil = (deadline: number, now: number) =>
  Math.max(0, Math.ceil((deadline - now) / 1000));

export interface CountdownProps {
  /** The deadline: `ends_at` from the API. */
  endsAt: DateInput;
  /**
   * The server's time when the page was rendered: pass `Date.now()` from a server
   * component so the first paint shows a real value. Without it the countdown
   * appears once the page is interactive.
   */
  now?: number;
  /**
   * Called once when the deadline is reached, and again if `endsAt` moves to a later
   * time and that is reached too. Reaching zero decides nothing: show "Confirming
   * result" and wait for the server.
   */
  onZero?: () => void;
  /** `inline` "04h 15m 09s"; `segments` sets each unit over its name, for the lot page. */
  variant?: 'inline' | 'segments';
  /** What screen readers hear. Default: "Ends Thu 24 Dec 2026, 18:00 PKT". */
  label?: string;
  className?: string;
}

/**
 * Time remaining until a deadline, on the server-synchronised clock (lib/clock).
 * It turns over once per second together with every other countdown on the page.
 * The ticking digits are hidden from assistive technology, which gets the fixed
 * end time instead of an announcement every second.
 */
export function Countdown({
  endsAt,
  now,
  onZero,
  variant = 'inline',
  label,
  className,
}: CountdownProps) {
  const deadline = new Date(endsAt).getTime();
  const [, recheck] = useReducer((count: number) => count + 1, 0);

  const remaining = useSyncExternalStore(
    subscribeToSeconds,
    () => secondsUntil(deadline, serverNow()),
    () => (now === undefined ? null : secondsUntil(deadline, now)),
  );

  // The shared tick lands on whole seconds; a deadline rarely does. In the last
  // minute, wake up exactly at the deadline so zero is not shown late.
  const inLastMinute = remaining !== null && remaining > 0 && remaining <= LAST_MINUTE_SECONDS;
  useEffect(() => {
    if (!inLastMinute) return undefined;
    const delay = deadline - serverNow();
    if (delay <= 0 || delay > MAX_TIMEOUT_MS) return undefined;
    const timer = setTimeout(recheck, delay + 4);
    return () => clearTimeout(timer);
  }, [deadline, inLastMinute]);

  const reported = useRef<number | null>(null);
  useEffect(() => {
    if (remaining === 0 && reported.current !== deadline) {
      reported.current = deadline;
      onZero?.();
    }
  }, [remaining, deadline, onZero]);

  const segments = remaining === null ? null : countdownSegments(remaining * 1000);

  return (
    <span className={cn('inline-flex whitespace-nowrap tabular', className)}>
      <span className="sr-only">{label ?? `Ends ${formatDateTime(endsAt)}`}</span>
      {variant === 'segments' ? (
        <span aria-hidden="true" className="inline-flex divide-x divide-mineral">
          {(segments ?? PLACEHOLDER).map((segment) => (
            <span key={segment.unit} className="flex min-w-14 flex-col px-3 first:pl-0 last:pr-0">
              <span className="text-title-2 font-semibold text-ink">{segment.digits}</span>
              <span className="text-micro text-graphite">{segment.label}</span>
            </span>
          ))}
        </span>
      ) : (
        <span aria-hidden="true">
          {segments
            ? segments.map((segment) => `${segment.digits}${segment.suffix}`).join(' ')
            : '\u2014'}
        </span>
      )}
    </span>
  );
}

// Holds the layout of the segments variant until the first value is known.
const PLACEHOLDER = [
  { unit: 'hour', digits: '\u2013\u2013', label: '\u00a0' },
  { unit: 'minute', digits: '\u2013\u2013', label: '\u00a0' },
  { unit: 'second', digits: '\u2013\u2013', label: '\u00a0' },
] as const;
