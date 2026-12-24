import NextLink from 'next/link';
import { ChevronRight } from 'lucide-react';
import { cn } from '@/lib/cn';
import { Icon } from './icon';

export interface Crumb {
  label: string;
  /** Omit for the current page, which is the last crumb. */
  href?: string;
}

export interface BreadcrumbsProps {
  items: readonly Crumb[];
  className?: string;
}

/** The path from the home page to this one. The last item is the current page. */
export function Breadcrumbs({ items, className }: BreadcrumbsProps) {
  return (
    <nav aria-label="Breadcrumb" className={className}>
      <ol className="flex flex-wrap items-center gap-x-1.5 gap-y-1 text-small text-graphite">
        {items.map((item, index) => {
          const isLast = index === items.length - 1;
          return (
            <li
              key={`${item.href ?? ''}:${item.label}`}
              className="flex min-w-0 items-center gap-1.5"
            >
              {item.href && !isLast ? (
                <NextLink
                  href={item.href}
                  className="rounded-sm transition-colors duration-fast hover:text-ink hover:underline hover:underline-offset-[0.2em]"
                >
                  {item.label}
                </NextLink>
              ) : (
                <span
                  aria-current={isLast ? 'page' : undefined}
                  className={cn('truncate', isLast && 'text-ink')}
                >
                  {item.label}
                </span>
              )}
              {!isLast && <Icon icon={ChevronRight} size="sm" className="text-control" />}
            </li>
          );
        })}
      </ol>
    </nav>
  );
}
