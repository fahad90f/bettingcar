'use client';

import NextLink from 'next/link';
import { usePathname } from 'next/navigation';
import { cn } from '@/lib/cn';
import { isCurrentSection, type NavItem } from './navigation';

/** The primary links in the header bar, from 768px. The current section is underlined. */
export function PrimaryNav({
  items,
  className,
}: {
  items: readonly NavItem[];
  className?: string;
}) {
  const pathname = usePathname();
  return (
    <nav aria-label="Primary" className={className}>
      <ul className="flex items-center gap-x-5 lg:gap-x-7">
        {items.map((item) => {
          const current = isCurrentSection(pathname, item.href);
          return (
            <li key={item.href}>
              <NextLink
                href={item.href}
                aria-current={current ? 'page' : undefined}
                className={cn(
                  'inline-flex h-10 items-center border-b border-transparent text-small font-medium whitespace-nowrap text-ink',
                  'transition-colors duration-fast hover:text-green',
                  current && 'border-ink',
                )}
              >
                {item.label}
              </NextLink>
            </li>
          );
        })}
      </ul>
    </nav>
  );
}
