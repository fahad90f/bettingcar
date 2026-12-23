import type { ReactNode } from 'react';
import { cn } from '@/lib/cn';

export interface EmptyStateProps {
  /** An `<Icon size="lg">`, optional. */
  icon?: ReactNode;
  title: string;
  /** Why it is empty and what the visitor can do about it. */
  children?: ReactNode;
  /** One button or link, at most two. */
  action?: ReactNode;
  /** Heading level of the title in the page outline. */
  headingLevel?: 2 | 3 | 4;
  className?: string;
}

/** What a list or page shows when there is nothing in it yet. */
export function EmptyState({
  icon,
  title,
  children,
  action,
  headingLevel = 2,
  className,
}: EmptyStateProps) {
  const Heading = `h${headingLevel}` as const;
  return (
    <div
      className={cn(
        'flex flex-col items-start gap-3 rounded-lg border border-dashed border-control px-6 py-10 sm:px-10',
        className,
      )}
    >
      {icon && <span className="text-graphite">{icon}</span>}
      <Heading className="font-serif text-title-3 font-semibold text-ink">{title}</Heading>
      {children && <div className="max-w-prose text-body text-graphite">{children}</div>}
      {action && <div className="mt-2 flex flex-wrap gap-3">{action}</div>}
    </div>
  );
}
