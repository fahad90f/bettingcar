import type { Metadata, Viewport } from 'next';
import type { ReactNode } from 'react';
import { LiveNotifications } from '@/components/layout/live-notifications';
import { DemoBanner } from '@/components/layout/demo-banner';
import { NavigationProgress } from '@/components/layout/navigation-progress';
import { Providers } from '@/components/layout/providers';
import { SiteFooter } from '@/components/layout/site-footer';
import { SiteHeader } from '@/components/layout/site-header';
import { ServerClockSync } from '@/components/ui/server-clock-sync';
import { SkipLink } from '@/components/ui/skip-link';
import { brand, market } from '@/config/market';
import { fontVariables } from '@/fonts';
import { appEnv, siteUrl } from '@/lib/env';
import { marketYear } from '@/lib/format';
import { isDemoEnvironment } from '@/lib/meta';
import { siteOpenGraph } from '@/lib/metadata';
import { requestTime } from '@/lib/request-time';
import { getSession } from '@/lib/session';
import { palette } from '@/styles/palette';
import '@/styles/globals.css';

export function generateMetadata(): Metadata {
  return {
    metadataBase: siteUrl(),
    title: { default: brand.name, template: `%s · ${brand.name}` },
    description: brand.tagline,
    applicationName: brand.name,
    openGraph: { ...siteOpenGraph, title: brand.name, description: brand.tagline, url: '/' },
    twitter: { card: 'summary_large_image' },
    // Phone numbers and VIN fragments must not turn into links on iOS.
    formatDetection: { telephone: false, address: false, email: false },
    // Only the production environment is indexed; private areas opt out page by page.
    robots: appEnv() === 'production' ? undefined : { index: false, follow: false },
  };
}

export const viewport: Viewport = {
  width: 'device-width',
  initialScale: 1,
  themeColor: palette.page,
};

export default async function RootLayout({ children }: { children: ReactNode }) {
  const [session, demo] = await Promise.all([getSession(), isDemoEnvironment()]);
  const renderedAt = requestTime();

  return (
    <html lang={market.locale} className={fontVariables}>
      <body className="flex min-h-dvh flex-col">
        <Providers>
          <SkipLink />
          {/* Pinned to the top edge of the viewport; empty unless there is something to say.
              Pages that pin something of their own below it measure [data-sticky-chrome]. */}
          <div data-sticky-chrome className="sticky top-0 z-header">
            {demo && <DemoBanner />}
            <NavigationProgress surface={demo ? 'inverse' : 'page'} />
          </div>
          <SiteHeader session={session} />
          <main id="main" tabIndex={-1} className="flex-1">
            {children}
          </main>
          {session.state === 'signed_in' && <LiveNotifications />}
          <SiteFooter demo={demo} year={marketYear(renderedAt)} />
        </Providers>
        <ServerClockSync serverTime={renderedAt} />
      </body>
    </html>
  );
}
