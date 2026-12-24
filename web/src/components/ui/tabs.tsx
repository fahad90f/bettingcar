'use client';

import NextLink from 'next/link';
import { Tabs as TabsPrimitive } from 'radix-ui';
import { useEffect, useRef, type ComponentPropsWithoutRef } from 'react';
import { cn } from '@/lib/cn';

const listClasses = 'flex gap-6 overflow-x-auto border-b border-mineral';

// The ring sits inside the tab: the scrolling list would clip one drawn outside.
const tabClasses = cn(
  '-mb-px inline-flex h-11 shrink-0 items-center border-b-2 border-transparent text-small font-medium whitespace-nowrap text-graphite',
  'transition-colors duration-fast hover:text-ink focus-visible:-outline-offset-2',
);

const activeTab = 'border-green text-ink';

export const Tabs = TabsPrimitive.Root;

export function TabsList({
  className,
  ...props
}: ComponentPropsWithoutRef<typeof TabsPrimitive.List>) {
  return <TabsPrimitive.List className={cn(listClasses, className)} {...props} />;
}

export function TabsTrigger({
  className,
  ...props
}: ComponentPropsWithoutRef<typeof TabsPrimitive.Trigger>) {
  return (
    <TabsPrimitive.Trigger
      className={cn(
        tabClasses,
        'data-[state=active]:border-green data-[state=active]:text-ink',
        className,
      )}
      {...props}
    />
  );
}

export function TabsContent({
  className,
  ...props
}: ComponentPropsWithoutRef<typeof TabsPrimitive.Content>) {
  return <TabsPrimitive.Content className={cn('pt-6', className)} {...props} />;
}

export interface TabNavItem {
  href: string;
  label: string;
  /** True for the page being shown. */
  current?: boolean;
}

export interface TabNavProps {
  /** Names the set of pages: "Auctions", "Account sections". */
  label: string;
  items: readonly TabNavItem[];
  className?: string;
}

/**
 * Tabs that are links to separate pages (live and upcoming auctions, account
 * sections). Looks like `<Tabs>`, behaves like navigation. On a narrow screen the row
 * scrolls sideways, and starts where the current page can be seen.
 */
export function TabNav({ label, items, className }: TabNavProps) {
  const list = useRef<HTMLUListElement>(null);
  const current = items.find((item) => item.current)?.href;

  useEffect(() => {
    const row = list.current;
    const tab = row?.querySelector<HTMLElement>('[aria-current="page"]');
    if (!row || !tab) return;
    // Moves the row only: scrollIntoView would move the page as well.
    const hidden = tab.getBoundingClientRect().right - row.getBoundingClientRect().right;
    const before = tab.getBoundingClientRect().left - row.getBoundingClientRect().left;
    if (hidden > 0) row.scrollLeft += hidden;
    else if (before < 0) row.scrollLeft += before;
  }, [current]);

  return (
    <nav aria-label={label} className={className}>
      <ul ref={list} className={listClasses}>
        {items.map((item) => (
          <li key={`${item.href}:${item.label}`} className="flex">
            <NextLink
              href={item.href}
              aria-current={item.current ? 'page' : undefined}
              className={cn(tabClasses, item.current && activeTab)}
            >
              {item.label}
            </NextLink>
          </li>
        ))}
      </ul>
    </nav>
  );
}
