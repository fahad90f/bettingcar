'use client';

import { useEffect } from 'react';
import { syncServerClock } from '@/lib/clock';

/**
 * Sets the shared clock (lib/clock) from the time the server rendered this page.
 * The root layout mounts it once with `Date.now()`. The value is matched to the
 * moment the document response began arriving, which is as close as the browser
 * can get to when it was produced; live-event heartbeats refine it later.
 */
export function ServerClockSync({ serverTime }: { serverTime: number }) {
  useEffect(() => {
    const navigation = performance.getEntriesByType('navigation')[0] as
      PerformanceNavigationTiming | undefined;
    const receivedAt =
      navigation && navigation.responseStart > 0
        ? performance.timeOrigin + navigation.responseStart
        : Date.now();
    syncServerClock(serverTime, receivedAt);
  }, [serverTime]);
  return null;
}
