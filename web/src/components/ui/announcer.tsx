'use client';

import { useSyncExternalStore } from 'react';

/*
 * Speaks a short message to screen-reader users without showing anything:
 *
 *   announce('12 lots match your filters');
 *   announce('Your session has expired', 'assertive');
 *
 * Use it when the page changes in a way a sighted user can see at a glance but that
 * moves no focus: results updating, a button starting work. <Announcer> is mounted
 * once by the root layout.
 */

type Politeness = 'polite' | 'assertive';

interface Announcements {
  polite: string;
  assertive: string;
}

const silence: Announcements = { polite: '', assertive: '' };
let announcements = silence;
let count = 0;
const listeners = new Set<() => void>();

export function announce(message: string, politeness: Politeness = 'polite'): void {
  count += 1;
  // A live region only speaks when its text changes, so a repeated message
  // alternates an invisible trailing character.
  const text = count % 2 === 0 ? message : `${message}\u00a0`;
  announcements = { ...announcements, [politeness]: text };
  for (const listener of listeners) listener();
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function Announcer() {
  const current = useSyncExternalStore(
    subscribe,
    () => announcements,
    () => silence,
  );
  return (
    <>
      <div aria-live="polite" aria-atomic="true" className="sr-only">
        {current.polite}
      </div>
      <div aria-live="assertive" aria-atomic="true" className="sr-only">
        {current.assertive}
      </div>
    </>
  );
}
