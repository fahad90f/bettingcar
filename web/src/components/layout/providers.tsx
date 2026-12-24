'use client';

import { useEffect, type ReactNode } from 'react';
import { Announcer } from '@/components/ui/announcer';
import { ToastRegion } from '@/components/ui/toast';
import { TooltipProvider } from '@/components/ui/tooltip';
import { shareNonceWithStyleInjectors } from '@/lib/nonce';

// Runs once when the client bundle loads, before any dialog can open.
shareNonceWithStyleInjectors();

/**
 * Marks the document once React has attached its event handlers. End-to-end tests
 * wait for `html[data-hydrated]` before they click, so they never race hydration.
 */
function HydrationMarker() {
  useEffect(() => {
    document.documentElement.dataset.hydrated = 'true';
  }, []);
  return null;
}

/** Client-side context shared by the whole application. Mounted once, in the root layout. */
export function Providers({ children }: { children: ReactNode }) {
  return (
    <TooltipProvider delayDuration={300} skipDelayDuration={150}>
      {children}
      <ToastRegion />
      <Announcer />
      <HydrationMarker />
    </TooltipProvider>
  );
}
