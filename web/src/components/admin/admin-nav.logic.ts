import type { AreaNavGroup } from '@/components/layout/area-layout';
import type { Schema } from '@/lib/api/types';
import { can, type PermissionHolder } from '@/lib/permissions';
import { routes } from '@/lib/routes';
import { adminAccess, type AdminPage } from './access';

type Counts = Schema<'AdminQueueCounts'>;

interface NavEntry {
  page: AdminPage;
  href: string;
  label: string;
  /** Queues whose open work the entry stands for. */
  queues?: readonly (keyof Counts)[];
}

const groups: readonly { title: string; items: readonly NavEntry[] }[] = [
  {
    title: 'Review',
    items: [
      { page: 'sellers', href: routes.adminSellers, label: 'Sellers', queues: ['seller_reviews'] },
      { page: 'bidders', href: routes.adminBidders, label: 'Bidders', queues: ['bidder_reviews'] },
      {
        page: 'listings',
        href: routes.adminListings,
        label: 'Listings',
        queues: ['listing_reviews'],
      },
    ],
  },
  {
    title: 'Auctions',
    items: [
      {
        page: 'auctions',
        href: routes.adminAuctions,
        label: 'Auctions',
        queues: ['auctions_awaiting_approval'],
      },
      {
        page: 'questions',
        href: routes.adminQuestions,
        label: 'Questions',
        queues: ['questions_to_moderate'],
      },
      {
        page: 'flags',
        href: routes.adminFlags,
        label: 'Suspicious bidding',
        queues: ['suspicious_bidding'],
      },
    ],
  },
  {
    title: 'Decisions',
    items: [
      {
        page: 'cases',
        href: routes.adminCases,
        label: 'Cases',
        queues: [
          'reports',
          'support_requests',
          'suspicious_bidding',
          'disputes',
          'settlement_exceptions',
          'default_reviews',
        ],
      },
      {
        page: 'approvals',
        href: routes.adminApprovals,
        label: 'Approvals',
        queues: ['pending_approvals'],
      },
    ],
  },
  {
    title: 'Money',
    items: [
      {
        page: 'payoutDestinations',
        href: routes.adminPayoutDestinations,
        label: 'Payout destinations',
        queues: ['payout_destinations'],
      },
      { page: 'settlements', href: routes.adminSettlements, label: 'Settlements' },
      { page: 'reconciliation', href: routes.adminReconciliation, label: 'Reconciliation' },
    ],
  },
  {
    title: 'Records',
    items: [
      { page: 'search', href: routes.adminSearch, label: 'Search' },
      { page: 'users', href: routes.adminUsers, label: 'Accounts' },
      { page: 'staff', href: routes.adminStaff, label: 'Staff' },
      { page: 'audit', href: routes.adminAudit, label: 'Audit log' },
    ],
  },
];

/** The pages the person may open, with the work waiting behind each. */
export function adminNavigation(holder: PermissionHolder, counts: Counts | null): AreaNavGroup[] {
  const allowed = groups
    .map(({ title, items }) => ({
      title,
      items: items
        .filter((item) => can(holder, ...adminAccess[item.page]))
        .map(({ href, label, queues }) => ({
          href,
          label,
          count: queues?.reduce((sum, queue) => sum + (counts?.[queue] ?? 0), 0),
        })),
    }))
    .filter((group) => group.items.length > 0);
  return [{ items: [{ href: routes.admin, label: 'Overview' }] }, ...allowed];
}
