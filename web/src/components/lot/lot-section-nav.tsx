'use client';

import { useEffect, useRef, useState } from 'react';
import { cn } from '@/lib/cn';
import { revealHorizontally } from './lot-gallery.logic';

export interface LotNavItem {
  /** The id of the section the link jumps to. */
  id: string;
  label: string;
}

export interface LotSectionNavProps {
  items: readonly LotNavItem[];
  className?: string;
}

/**
 * A section is the one being read once its top is within this many pixels of the top
 * of the viewport: just below where a jump to it lands.
 */
const READING_LINE = 200;
/** Further than any page is long. */
const FAR_ABOVE = 1_000_000;

/**
 * Links to the sections of the vehicle page. They are ordinary in-page links, so the
 * tab key, Enter and a screen reader's link list all work, and the browser moves
 * focus into the section that is jumped to. From 1024px the row stays in view under
 * whatever the site pins to the top edge; the section being read is marked.
 */
export function LotSectionNav({ items, className }: LotSectionNavProps) {
  const navRef = useRef<HTMLElement>(null);
  const [current, setCurrent] = useState<string | null>(null);
  const ids = items.map((item) => item.id).join(' ');

  // The page's pinned bar (the demo notice) varies in height. Its height is published
  // to the page layout as --sticky-chrome, which this row and the bidding column use
  // as their sticky offset. Until it is known the row simply is not pinned.
  useEffect(() => {
    const page = navRef.current?.closest<HTMLElement>('[data-lot-page]');
    if (!page) return;
    const chrome = document.querySelector<HTMLElement>('[data-sticky-chrome]');
    const publish = () =>
      page.style.setProperty('--sticky-chrome', `${chrome?.offsetHeight ?? 0}px`);
    publish();
    if (!chrome || typeof ResizeObserver === 'undefined') return;
    const observer = new ResizeObserver(publish);
    observer.observe(chrome);
    return () => observer.disconnect();
  }, []);

  useEffect(() => {
    if (typeof IntersectionObserver === 'undefined') return;
    const sections = ids
      .split(' ')
      .map((id) => document.getElementById(id))
      .filter((section) => section !== null);

    // The last section whose top has passed the reading line; none above the first.
    const mark = () => {
      let reading: string | null = null;
      for (const section of sections) {
        if (section.getBoundingClientRect().top <= READING_LINE) reading = section.id;
      }
      setCurrent(reading);
    };

    // The observer's root is everything above the reading line, so a section is
    // inside it exactly while its top has passed the line. That is a state, not an
    // event: a jump from the foot of the page to its head is reported as reliably as
    // slow scrolling, and nothing listens to scrolling. The line is measured from the
    // top, so the observer is rebuilt when the viewport's height changes.
    let observer: IntersectionObserver | undefined;
    const observe = () => {
      observer?.disconnect();
      const below = Math.max(window.innerHeight - READING_LINE, 0);
      observer = new IntersectionObserver(mark, {
        rootMargin: `${FAR_ABOVE}px 0px -${below}px 0px`,
      });
      for (const section of sections) observer.observe(section);
    };
    observe();
    window.addEventListener('resize', observe);
    return () => {
      observer?.disconnect();
      window.removeEventListener('resize', observe);
    };
  }, [ids]);

  // Keep the marked link in view inside the row, without moving the page.
  useEffect(() => {
    const list = navRef.current?.querySelector('ul');
    const link = list?.querySelector<HTMLElement>('[aria-current]');
    if (list && link) revealHorizontally(list, link, 24);
  }, [current]);

  return (
    <nav
      ref={navRef}
      aria-label="Sections of this lot"
      className={cn('z-sticky bg-page lg:sticky lg:top-(--sticky-chrome)', className)}
    >
      <ul className="relative flex [scrollbar-width:none] gap-6 overflow-x-auto border-b border-mineral [&::-webkit-scrollbar]:hidden">
        {items.map((item) => {
          const reading = item.id === current;
          return (
            <li key={item.id} className="flex">
              <a
                href={`#${item.id}`}
                aria-current={reading ? 'location' : undefined}
                className={cn(
                  '-mb-px inline-flex h-11 shrink-0 items-center border-b-2 text-small font-medium whitespace-nowrap',
                  'transition-colors duration-fast hover:text-ink focus-visible:-outline-offset-2',
                  reading ? 'border-green text-ink' : 'border-transparent text-graphite',
                )}
              >
                {item.label}
              </a>
            </li>
          );
        })}
      </ul>
    </nav>
  );
}
