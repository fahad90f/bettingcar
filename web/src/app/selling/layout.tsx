import type { ReactNode } from 'react';
import { AreaLayout } from '@/components/layout/area-layout';
import { routes } from '@/lib/routes';

/** The seller's pages beside each other. It protects nothing: every page checks the session itself. */
export default function SellingLayout({ children }: { children: ReactNode }) {
  return (
    <AreaLayout
      label="Selling"
      groups={[
        {
          title: 'Selling',
          items: [
            { href: routes.selling, label: 'Overview' },
            { href: routes.sellingListings, label: 'Listings' },
            { href: routes.sellingSales, label: 'Sales' },
          ],
        },
        {
          title: 'Seller account',
          items: [
            { href: routes.sellingProfile, label: 'Profile' },
            { href: routes.sellingTeam, label: 'Team' },
            { href: routes.sellingPayout, label: 'Payout account' },
          ],
        },
      ]}
    >
      {children}
    </AreaLayout>
  );
}
