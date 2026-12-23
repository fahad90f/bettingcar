import type { ComponentPropsWithoutRef } from 'react';
import { cn } from '@/lib/cn';

const markers = {
  /** Live, approved, paid, complete. */
  positive: 'bg-green',
  /** Needs attention soon: ending, awaiting payment, changes requested. */
  attention: 'bg-amber-border',
  /** Failed, rejected, overdue. */
  critical: 'bg-red-border',
  /** Informational states: scheduled, draft. */
  neutral: 'bg-control',
  /** Finished or not applicable: closed, withdrawn. A hollow marker. */
  inactive: 'border border-control bg-transparent',
} as const;

export type StatusTone = keyof typeof markers;

export interface StatusLabelProps extends ComponentPropsWithoutRef<'span'> {
  tone: StatusTone;
  /** The status in words. Required: the marker only reinforces it. */
  children: string;
}

/**
 * A status as a word with a small coloured marker: "Live", "Reserve met",
 * "Awaiting payment". The word carries the meaning; nobody has to read the colour.
 */
export function StatusLabel({ tone, className, children, ...props }: StatusLabelProps) {
  return (
    <span
      className={cn(
        'inline-flex items-center gap-2 text-small font-medium whitespace-nowrap text-ink',
        className,
      )}
      {...props}
    >
      <span aria-hidden="true" className={cn('size-2 shrink-0 rounded-full', markers[tone])} />
      {children}
    </span>
  );
}
