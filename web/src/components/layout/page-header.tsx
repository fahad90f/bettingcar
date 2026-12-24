import type { ReactNode } from 'react';
import { Breadcrumbs, type Crumb } from '@/components/ui/breadcrumbs';
import { Container, type ContainerSize } from '@/components/ui/container';
import { Rule } from '@/components/ui/rule';
import { Heading, Eyebrow, Text, type HeadingSize } from '@/components/ui/typography';
import { cn } from '@/lib/cn';

export interface PageHeaderProps {
  /** The page's h1. */
  title: ReactNode;
  /** A sentence or two under the title. */
  lead?: ReactNode;
  /** Small label above the title: "Lot 024", "Help". */
  eyebrow?: ReactNode;
  breadcrumbs?: readonly Crumb[];
  /** Buttons or links aligned with the title on wide screens. */
  actions?: ReactNode;
  /** `display` for the few feature pages; everything else uses the default. */
  titleSize?: Extract<HeadingSize, 'display' | 'title-1'>;
  size?: ContainerSize;
  className?: string;
}

/** The top of a page: breadcrumbs, title, lead and actions, with consistent spacing. */
export function PageHeader({
  title,
  lead,
  eyebrow,
  breadcrumbs,
  actions,
  titleSize = 'title-1',
  size = 'page',
  className,
}: PageHeaderProps) {
  return (
    <Container as="header" size={size} className={cn('pt-8 pb-8 lg:pt-12 lg:pb-10', className)}>
      {breadcrumbs && <Breadcrumbs items={breadcrumbs} className="mb-6" />}
      <div className="flex flex-col gap-6 lg:flex-row lg:items-end lg:justify-between">
        <div className="max-w-3xl min-w-0">
          {eyebrow && <Eyebrow className="mb-3">{eyebrow}</Eyebrow>}
          <Heading level={1} size={titleSize}>
            {title}
          </Heading>
          {lead && (
            <Text size="lead" tone="muted" className="mt-4 max-w-2xl">
              {lead}
            </Text>
          )}
        </div>
        {actions && <div className="flex shrink-0 flex-wrap gap-3">{actions}</div>}
      </div>
    </Container>
  );
}

export interface SectionProps {
  /** The section's h2, if it has one. */
  title?: ReactNode;
  /** Text under the title. */
  lead?: ReactNode;
  /** A link or button on the title row: "View all". */
  action?: ReactNode;
  size?: ContainerSize;
  /** Draw a fine rule above the section. */
  ruled?: boolean;
  className?: string;
  children: ReactNode;
}

/** A band of page content with the standard vertical rhythm and an optional heading row. */
export function Section({
  title,
  lead,
  action,
  size = 'page',
  ruled = false,
  className,
  children,
}: SectionProps) {
  return (
    <Container
      as="section"
      size={size}
      className={cn(ruled ? 'pb-section' : 'py-section', className)}
    >
      {ruled && <Rule className="mb-section" />}
      {(title || action) && (
        <div className="mb-8 flex flex-wrap items-end justify-between gap-x-6 gap-y-3">
          <div className="max-w-2xl min-w-0">
            {title && <Heading level={2}>{title}</Heading>}
            {lead && (
              <Text tone="muted" className="mt-2">
                {lead}
              </Text>
            )}
          </div>
          {action}
        </div>
      )}
      {children}
    </Container>
  );
}
