import NextLink from 'next/link';
import { ChevronLeft, ChevronRight } from 'lucide-react';
import type { ReactNode } from 'react';
import { cn } from '@/lib/cn';
import { Icon } from './icon';
import { pageHref, paginationRange, type SearchParamsInput } from './pagination.logic';

export interface PaginationProps {
  /** Current page, starting at 1. */
  page: number;
  totalPages: number;
  /** Path of the list, for example "/auctions". */
  pathname: string;
  /** The page's current query; everything except the page number is preserved. */
  searchParams?: SearchParamsInput;
  /** Name of the page parameter. Default "page". */
  param?: string;
  /** Names the list being paged: "Live auctions". */
  label?: string;
  className?: string;
}

const cell =
  'inline-flex h-10 min-w-10 items-center justify-center rounded-md px-3 text-small tabular';
const link = 'font-medium text-ink transition-colors duration-fast hover:bg-sunken';

function Step({ href, children }: { href: string | null; children: ReactNode }) {
  if (href === null) {
    return (
      <span aria-disabled="true" className={cn(cell, 'gap-1 text-disabled')}>
        {children}
      </span>
    );
  }
  return (
    <NextLink href={href} className={cn(cell, link, 'gap-1')}>
      {children}
    </NextLink>
  );
}

/**
 * Page links for a list. Plain links, so they work without JavaScript, can be
 * opened in a new tab, and keep filters and sorting in the URL. Renders nothing
 * when there is a single page.
 */
export function Pagination({
  page,
  totalPages,
  pathname,
  searchParams,
  param = 'page',
  label = 'Pagination',
  className,
}: PaginationProps) {
  if (totalPages <= 1) return null;
  const current = Math.min(Math.max(1, page), totalPages);
  const href = (target: number) => pageHref(pathname, searchParams, target, param);

  return (
    <nav aria-label={label} className={cn('flex items-center justify-between gap-2', className)}>
      <Step href={current > 1 ? href(current - 1) : null}>
        <Icon icon={ChevronLeft} size="sm" />
        Previous
      </Step>

      <p className="text-small text-graphite tabular sm:hidden">
        Page {current} of {totalPages}
      </p>
      <ol className="hidden items-center gap-1 sm:flex">
        {paginationRange(current, totalPages).map((entry, index) =>
          entry === 'gap' ? (
            // eslint-disable-next-line react/no-array-index-key -- gaps have no identity of their own
            <li key={`gap-${index}`} aria-hidden="true" className={cn(cell, 'px-0 text-graphite')}>
              …
            </li>
          ) : (
            <li key={entry}>
              {entry === current ? (
                <span
                  aria-current="page"
                  className={cn(cell, 'bg-green font-semibold text-on-inverse')}
                >
                  <span className="sr-only">Page</span> {entry}
                </span>
              ) : (
                <NextLink href={href(entry)} className={cn(cell, link)}>
                  <span className="sr-only">Page</span> {entry}
                </NextLink>
              )}
            </li>
          ),
        )}
      </ol>

      <Step href={current < totalPages ? href(current + 1) : null}>
        Next
        <Icon icon={ChevronRight} size="sm" />
      </Step>
    </nav>
  );
}
