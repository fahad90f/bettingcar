'use client';

import { useEffect, useRef } from 'react';

/**
 * Moves focus to the first field of a step that has just replaced another one, so that
 * keyboard and screen-reader users are not left on a button that no longer exists.
 */
export function useFocusOnMount<T extends HTMLElement>() {
  const ref = useRef<T>(null);
  useEffect(() => ref.current?.focus(), []);
  return ref;
}
