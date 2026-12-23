import type { ReactNode } from 'react';
import { Container } from '@/components/ui/container';
import { Heading, Text } from '@/components/ui/typography';
import { cn } from '@/lib/cn';

/** One numbered chapter of the styleguide. */
export function Chapter({
  id,
  title,
  lead,
  children,
}: {
  id: string;
  title: string;
  lead?: ReactNode;
  children: ReactNode;
}) {
  return (
    <Container
      as="section"
      aria-labelledby={`${id}-title`}
      className="border-t border-mineral py-section"
    >
      <div className="mb-10 max-w-2xl">
        <Heading level={2} id={`${id}-title`} className="scroll-mt-24">
          <a id={id} href={`#${id}`} className="rounded-sm hover:text-green">
            {title}
          </a>
        </Heading>
        {lead && (
          <Text tone="muted" className="mt-3">
            {lead}
          </Text>
        )}
      </div>
      <div className="flex flex-col gap-12">{children}</div>
    </Container>
  );
}

/** A titled example inside a chapter. */
export function Specimen({
  title,
  note,
  children,
  className,
}: {
  title: string;
  note?: ReactNode;
  children: ReactNode;
  className?: string;
}) {
  return (
    <div>
      <div className="mb-4 flex flex-wrap items-baseline gap-x-4 gap-y-1">
        <Heading level={3} size="subheading" className="eyebrow text-graphite">
          {title}
        </Heading>
        {note && (
          <Text as="span" size="small" tone="muted">
            {note}
          </Text>
        )}
      </div>
      <div className={cn(className)}>{children}</div>
    </div>
  );
}

/** A row of examples that wraps. */
export function Row({ children, className }: { children: ReactNode; className?: string }) {
  return <div className={cn('flex flex-wrap items-center gap-4', className)}>{children}</div>;
}

/**
 * A specimen that may be wider than a phone. It scrolls sideways on its own, and can
 * be scrolled from the keyboard, instead of widening the page.
 */
export function ScrollRegion({
  label,
  children,
  className,
}: {
  label: string;
  children: ReactNode;
  className?: string;
}) {
  return (
    <div
      role="group"
      aria-label={label}
      // A scrollable region must be reachable by keyboard to be scrolled with it.
      // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex
      tabIndex={0}
      className={cn('overflow-x-auto pb-2 focus-visible:-outline-offset-2', className)}
    >
      {children}
    </div>
  );
}
