import type { ReactNode } from 'react';
import { AreaLayout } from '@/components/layout/area-layout';
import { routes } from '@/lib/routes';
import { getSession } from '@/lib/session';

/** The account's pages beside each other. Every page checks the session itself. */
export default async function AccountLayout({ children }: { children: ReactNode }) {
  const session = await getSession();
  const unread = session.state === 'signed_in' ? session.unread_notifications : 0;
  return (
    <AreaLayout
      label="Account"
      groups={[
        {
          title: 'Buying',
          items: [
            { href: routes.account, label: 'Overview' },
            { href: routes.accountBids, label: 'Bids' },
            { href: routes.accountWins, label: 'Wins' },
            { href: routes.accountSavedSearches, label: 'Saved searches' },
            { href: routes.accountViewings, label: 'Viewings' },
            { href: routes.accountBidderApproval, label: 'Bidder approval' },
          ],
        },
        {
          title: 'Account',
          items: [
            { href: routes.accountNotifications, label: 'Notifications', count: unread },
            { href: routes.accountSettings, label: 'Settings' },
            { href: routes.accountSecurity, label: 'Security' },
          ],
        },
      ]}
    >
      {children}
    </AreaLayout>
  );
}
