import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import type { ReactNode } from 'react';
import { isLocalEnv } from '@/lib/env';

export const metadata: Metadata = {
  title: { default: 'Developer tools', template: '%s · Developer tools' },
  robots: { index: false, follow: false },
};

/**
 * Everything under /dev exists only in the local environment. The proxy enforces
 * that before any page here runs (src/proxy.ts); this repeats the rule for the case
 * that a request reaches the layout some other way. It is not enough on its own: a
 * page is rendered alongside its layouts.
 */
export default function DevLayout({ children }: { children: ReactNode }) {
  if (!isLocalEnv()) notFound();
  return children;
}
