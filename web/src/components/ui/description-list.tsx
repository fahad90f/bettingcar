import type { ReactNode } from 'react';
import { cn } from '@/lib/cn';
import { UNKNOWN } from '@/lib/format';

export interface DescriptionListProps {
  /** Lay the rows out in two columns from 768px. */
  columns?: 1 | 2;
  className?: string;
  /** `<DescriptionItem>`s. */
  children: ReactNode;
}

/**
 * Label and value rows for specifications and other facts. A missing value is shown
 * as "Unknown"; it is never left blank or filled in with a guess.
 */
export function DescriptionList({ columns = 1, className, children }: DescriptionListProps) {
  return (
    <dl
      className={cn(
        'border-t border-mineral',
        columns === 2 && 'md:grid md:grid-cols-2 md:gap-x-gutter',
        className,
      )}
    >
      {children}
    </dl>
  );
}

export interface DescriptionItemProps {
  label: ReactNode;
  /** The value. null, undefined and "" are shown as "Unknown". */
  children?: ReactNode;
  /** A short note under the value: the source of the fact, or a caveat. */
  note?: ReactNode;
  className?: string;
}

const isMissing = (value: ReactNode) => value === null || value === undefined || value === '';

export function DescriptionItem({ label, children, note, className }: DescriptionItemProps) {
  const missing = isMissing(children);
  return (
    <div
      className={cn(
        'grid grid-cols-[minmax(7rem,2fr)_3fr] items-baseline gap-x-4 border-b border-mineral py-3',
        className,
      )}
    >
      <dt className="text-small text-graphite">{label}</dt>
      <dd className={cn('min-w-0 text-body break-words', missing ? 'text-graphite' : 'text-ink')}>
        {missing ? UNKNOWN : children}
        {note && <span className="mt-0.5 block text-small text-graphite">{note}</span>}
      </dd>
    </div>
  );
}
