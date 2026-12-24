import type { ReactNode } from 'react';
import { Heading, Text } from '@/components/ui/typography';
import { cn } from '@/lib/cn';

/** One part of a staff record: a heading over a fine rule, then its content. */
export function RecordSection({
  title,
  id,
  lead,
  actions,
  className,
  children,
}: {
  title: string;
  /** Lets a link or a blocker point at this part. */
  id?: string;
  lead?: ReactNode;
  /** Buttons that change this part, beside its heading. */
  actions?: ReactNode;
  className?: string;
  children: ReactNode;
}) {
  return (
    <section
      id={id}
      aria-label={title}
      className={cn('scroll-mt-6 border-t border-control pt-4 not-first:mt-10', className)}
    >
      <div className="mb-4 flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
        <div className="max-w-2xl min-w-0">
          <Heading level={2} size="title-3">
            {title}
          </Heading>
          {lead && (
            <Text size="small" tone="muted" className="mt-1">
              {lead}
            </Text>
          )}
        </div>
        {actions && <div className="flex flex-wrap gap-2">{actions}</div>}
      </div>
      {children}
    </section>
  );
}
