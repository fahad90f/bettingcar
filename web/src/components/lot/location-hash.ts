import { useSyncExternalStore } from 'react';

/*
 * The fragment of the page's address as React state. The browser announces a
 * fragment that the user or a link changed; one replaced through the History API is
 * silent, so replaceLocationHash() tells subscribers itself.
 */

const listeners = new Set<() => void>();

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  window.addEventListener('hashchange', listener);
  return () => {
    listeners.delete(listener);
    window.removeEventListener('hashchange', listener);
  };
}

const currentHash = () => window.location.hash;
// The fragment never reaches the server, so the first render is always without one.
const noHash = () => '';

/** The current fragment, with its leading "#", or "" when there is none. */
export function useLocationHash(): string {
  return useSyncExternalStore(subscribe, currentHash, noHash);
}

/**
 * Puts `hash` ("#finding-03", or "" for none) in the address bar without adding a
 * history entry and without scrolling, so that the view can be linked and survives
 * a reload while the back button still leaves the page.
 */
export function replaceLocationHash(hash: string): void {
  const { pathname, search } = window.location;
  window.history.replaceState(null, '', `${pathname}${search}${hash}`);
  for (const listener of listeners) listener();
}
