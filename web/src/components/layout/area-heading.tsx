import type { ReactNode } from 'react';
import { Breadcrumbs, type Crumb } from '@/components/ui/breadcrumbs';
import { Heading, Text } from '@/components/ui/typography';

/** The heading of a page inside `<AreaLayout>`: smaller than a public page's. */
export function AreaHeading({
  title,
  lead,
  actions,
  breadcrumbs,
}: {
  title: ReactNode;
  lead?: ReactNode;
  actions?: ReactNode;
  breadcrumbs?: readonly Crumb[];
}) {
  return (
    <header className="mb-8">
      {breadcrumbs && <Breadcrumbs items={breadcrumbs} className="mb-4" />}
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div className="max-w-2xl min-w-0">
          <Heading level={1} size="title-2">
            {title}
          </Heading>
          {lead && (
            <Text tone="muted" className="mt-2">
              {lead}
            </Text>
          )}
        </div>
        {actions && <div className="flex flex-wrap gap-3">{actions}</div>}
      </div>
    </header>
  );
}
