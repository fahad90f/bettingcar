import type { Schema } from '@/lib/api/types';
import { can, type PermissionHolder, type StaffPermission } from '@/lib/permissions';
import type { AdminRecordKind } from '@/lib/routes';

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

/** The part of the staff area in which each kind of record has its page. */
const recordPages = {
  seller: 'sellers',
  bidder: 'bidders',
  listing: 'listings',
  auction: 'auctions',
  flag: 'flags',
  case: 'cases',
  approval: 'approvals',
  settlement: 'settlements',
  user: 'users',
} as const satisfies Readonly<Record<AdminRecordKind, AdminPage>>;

/**
 * Whether a link to a record would open for this person. A case needs the permission of
 * its type: without the type the answer is yes only for those who work every type.
 */
export function mayOpenRecord(
  holder: PermissionHolder,
  kind: AdminRecordKind,
  caseType?: unknown,
): boolean {
  if (kind !== 'case') return can(holder, ...adminAccess[recordPages[kind]]);
  const known = caseAccess[caseType as keyof typeof caseAccess] as StaffPermission | undefined;
  return known
    ? can(holder, known)
    : Object.values(caseAccess).every((permission) => can(holder, permission));
}

const listingMedia = ['media.review', 'listings.review'] as const;
const personalPapers = ['documents.view_private'] as const;
const settlementPapers = ['settlements.manage', 'disputes.handle'] as const;

/** Any one of these opens a private file of that purpose (getAdminMediaAccess). */
const documentAccess: Readonly<Record<Schema<'MediaPurpose'>, readonly StaffPermission[]>> = {
  identity_document: personalPapers,
  ownership_document: personalPapers,
  authority_document: personalPapers,
  listing_photo: listingMedia,
  listing_document_public: listingMedia,
  inspection_report: listingMedia,
  service_evidence: listingMedia,
  handover_evidence: settlementPapers,
  transfer_evidence: settlementPapers,
  dispute_evidence: settlementPapers,
  payment_receipt: settlementPapers,
};

export function mayOpenDocument(
  holder: { permissions: readonly string[] },
  purpose: Schema<'MediaPurpose'>,
): boolean {
  return can(holder, ...documentAccess[purpose]);
}
