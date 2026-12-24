'use client';

import { usePathname, useSearchParams } from 'next/navigation';
import { Suspense, useEffect, useState } from 'react';
import { cn } from '@/lib/cn';
import { startsPageNavigation } from './navigation-progress.logic';

/**
 * A click that has led nowhere after this long was not a navigation after all (a
 * handler cancelled it, or the browser took over), so the line is withdrawn.
 */
const GIVE_UP_AFTER_MS = 10_000;

/** What the line is drawn on: the page, or a dark strip pinned above it. */
export type ProgressSurface = 'page' | 'inverse';

const lineColours: Record<ProgressSurface, string> = {
  page: 'bg-green',
  // The light tone used for rules and rings on dark surfaces.
  inverse: 'bg-on-inverse',
};

function ProgressLine({ surface }: { surface: ProgressSurface }) {
  const [pending, setPending] = useState(false);

  useEffect(() => {
    const onClick = (event: MouseEvent) => {
      const anchor = event.target instanceof Element ? event.target.closest('a') : null;
      if (anchor && startsPageNavigation(event, anchor, window.location)) setPending(true);
    };
    document.addEventListener('click', onClick);
    return () => document.removeEventListener('click', onClick);
  }, []);

  useEffect(() => {
    if (!pending) return;
    const timer = window.setTimeout(() => setPending(false), GIVE_UP_AFTER_MS);
    return () => window.clearTimeout(timer);
  }, [pending]);

  if (!pending) return null;
  return (
    <div
      aria-hidden="true"
      data-navigation-progress
      className="pointer-events-none absolute inset-x-0 top-0 h-0.5 overflow-hidden"
    >
      <div className={cn('h-full origin-left scale-x-0 animate-progress', lineColours[surface])} />
    </div>
  );
}

function RouteProgress({ surface }: { surface: ProgressSurface }) {
  const address = `${usePathname()}?${useSearchParams().toString()}`;
  // A new address is a new line: whatever was pending has arrived.
  return <ProgressLine key={address} surface={surface} />;
}

/**
 * A fine line along the top edge while a link's destination is being prepared. Pages
 * are rendered in full before they are sent (see CONVENTIONS.md, "Status codes and
 * loading"), so without it a slow page would give no sign that the click was taken.
 * It waits 200ms before showing, which a quick navigation never reaches, and advances
 * once without looping. Screen readers hear the new page announced when it arrives.
 *
 * Place it in a positioned element that stays at the top of the viewport, and say
 * whether that element is a dark strip.
 */
export function NavigationProgress({ surface = 'page' }: { surface?: ProgressSurface }) {
  return (
    // Reading the query string must not hold back a statically rendered page.
    <Suspense fallback={null}>
      <RouteProgress surface={surface} />
    </Suspense>
  );
}
