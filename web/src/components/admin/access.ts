import type { StaffPermission } from '@/lib/permissions';

/*
 * Which permissions open each part of the staff area: any one of them is enough. The
 * table follows the operations the page reads (api/src/admin-*.yaml). The pages pass
 * their entry to requireStaff() and the navigation lists what it admits, so the two
 * cannot drift apart. The API decides on every request, whatever is written here.
 */
export const adminAccess = {
  sellers: ['sellers.review'],
  bidders: ['bidders.review'],
  listings: ['listings.review', 'auctions.manage', 'records.view'],
  auctions: ['auctions.manage', 'bidding.review_suspicious', 'records.view'],
  newAuction: ['auctions.manage'],
  questions: ['questions.moderate'],
  flags: ['bidding.review_suspicious'],
  cases: [
    'reports.handle',
    'support.handle',
    'bidding.review_suspicious',
    'disputes.handle',
    'settlements.manage',
  ],
  approvals: [
    'auctions.request_live_cancellation',
    'auctions.approve_live_cancellation',
    'payout_destinations.request_change',
    'payout_destinations.approve_change',
  ],
  payoutDestinations: ['payout_destinations.request_change', 'payout_destinations.approve_change'],
  settlements: ['settlements.manage', 'disputes.handle', 'records.view'],
  reconciliation: ['settlements.manage'],
  users: ['users.view'],
  staff: ['staff.manage'],
  search: ['records.view'],
  audit: ['audit_log.view'],
} as const satisfies Readonly<Record<string, readonly StaffPermission[]>>;

export type AdminPage = keyof typeof adminAccess;

/** The permission each type of case needs (api/src/admin-operations.yaml, listAdminCases). */
export const caseAccess = {
  report: 'reports.handle',
  support_request: 'support.handle',
  suspicious_bidding: 'bidding.review_suspicious',
  dispute: 'disputes.handle',
  settlement_exception: 'settlements.manage',
  default_review: 'settlements.manage',
} as const satisfies Readonly<Record<string, StaffPermission>>;
