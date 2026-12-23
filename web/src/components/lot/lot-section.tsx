import { useId, type ReactNode } from 'react';
import { Heading, Text } from '@/components/ui/typography';
import { cn } from '@/lib/cn';

export interface LotSectionProps {
  /** The anchor the section navigation and links jump to: `#specification`. */
  id?: string;
  title: ReactNode;
  /** 2 for a section of the page, 3 for a part of one. */
  level?: 2 | 3;
  /** A sentence or two under the title: what the section is, and how far to trust it. */
  lead?: ReactNode;
  /** A source label that applies to everything in the section, shown beside the title. */
  aside?: ReactNode;
  className?: string;
  children: ReactNode;
}

/**
 * One section of the vehicle page, or a part of one. A section opens with a fine
 * rule; both keep clear of the pinned bars when they are jumped to.
 */
export function LotSection({
  id,
  title,
  level = 2,
  lead,
  aside,
  className,
  children,
}: LotSectionProps) {
  const headingId = useId();
  return (
    <section
      id={id}
      aria-labelledby={headingId}
      className={cn(
        'scroll-mt-6',
        // The rule separates a section from the one before it; the first has none.
        level === 2
          ? 'border-t border-mineral pt-10 first:border-t-0 first:pt-0 lg:pt-12'
          : 'not-first:mt-12',
        className,
      )}
    >
      <div className={cn(level === 2 ? 'mb-8' : 'mb-5')}>
        <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2">
          <Heading level={level} id={headingId}>
            {title}
          </Heading>
          {aside}
        </div>
        {lead && (
          <Text tone="muted" className="mt-3 max-w-2xl">
            {lead}
          </Text>
        )}
      </div>
      {children}
    </section>
  );
}
