'use client';

import { usePathname } from 'next/navigation';
import type { ReactNode } from 'react';
import { Container } from '@/components/ui/container';
import { TextLink } from '@/components/ui/link';
import { TabNav } from '@/components/ui/tabs';
import { cn } from '@/lib/cn';
import { formatNumber } from '@/lib/format';

export interface AreaNavItem {
  href: string;
  label: string;
  /** Open work behind the link. Nothing is shown for zero. */
  count?: number;
}

export interface AreaNavGroup {
  /** Heading over the group in the sidebar; needed only when there are several. */
  title?: string;
  items: readonly AreaNavItem[];
}

/** The item whose path is the longest match for the page being shown. */
export function currentItem(pathname: string, groups: readonly AreaNavGroup[]): string | null {
  let best: string | null = null;
  for (const { href } of groups.flatMap((group) => group.items)) {
    const matches = pathname === href || pathname.startsWith(`${href}/`);
    if (matches && href.length > (best?.length ?? 0)) best = href;
  }
  return best;
}

/**
 * A private area (account, selling, operations): its pages listed beside the content
 * from the lg breakpoint, and in a row that scrolls sideways above it on small screens.
 * It arranges; it protects nothing. Each page checks the session itself.
 */
export function AreaLayout({
  label,
  groups,
  children,
}: {
  label: string;
  groups: readonly AreaNavGroup[];
  children: ReactNode;
}) {
  const pathname = usePathname();
  const current = currentItem(pathname, groups);
  const items = groups.flatMap((group) => group.items);
  return (
    <Container className="grid gap-x-gutter pt-6 pb-section lg:grid-cols-12 lg:pt-10">
      <div className="min-w-0 lg:hidden">
        <TabNav
          label={label}
          items={items.map((item) => ({
            href: item.href,
            label: item.count ? `${item.label} (${formatNumber(item.count)})` : item.label,
            current: item.href === current,
          }))}
        />
      </div>
      <nav aria-label={label} className="hidden lg:col-span-2 lg:block">
        <div className="flex flex-col gap-6">
          {groups.map((group) => (
            <div key={group.title ?? 'items'}>
              {group.title && <p className="mb-2 eyebrow text-graphite">{group.title}</p>}
              <ul className="flex flex-col">
                {group.items.map((item) => (
                  <li key={item.href}>
                    <TextLink
                      href={item.href}
                      variant="quiet"
                      aria-current={item.href === current ? 'page' : undefined}
                      className={cn(
                        'flex justify-between gap-3 border-l-2 py-2 pl-3 text-small',
                        item.href === current
                          ? 'border-green font-semibold'
                          : 'border-transparent text-graphite',
                      )}
                    >
                      {item.label}
                      {item.count ? (
                        <span className="tabular">{formatNumber(item.count)}</span>
                      ) : null}
                    </TextLink>
                  </li>
                ))}
              </ul>
            </div>
          ))}
        </div>
      </nav>
      <div className="min-w-0 pt-6 lg:col-span-10 lg:pt-0 lg:pl-4">{children}</div>
    </Container>
  );
}
