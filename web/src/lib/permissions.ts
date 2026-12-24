/*
 * What a member of staff may be allowed to do, as the API names it
 * (internal/platform/authz). `Session.permissions` lists what the signed-in person's
 * roles grant together. Pages and navigation use it to leave out what the API would
 * refuse; the API checks every request on its own.
 */
export const STAFF_PERMISSIONS = [
  'sellers.review',
  'bidders.review',
  'listings.review',
  'media.review',
  'documents.view_private',
  'auctions.manage',
  'auctions.request_live_cancellation',
  'auctions.approve_live_cancellation',
  'questions.moderate',
  'reports.handle',
  'support.handle',
  'bidding.review_suspicious',
  'disputes.handle',
  'settlements.manage',
  'refunds.issue',
  'payouts.release',
  'payout_destinations.request_change',
  'payout_destinations.approve_change',
  'users.view',
  'users.suspend',
  'records.view',
  'audit_log.view',
  'staff.manage',
] as const;

export type StaffPermission = (typeof STAFF_PERMISSIONS)[number];

/** Anything that lists permissions: a session, or a set handed to a client component. */
export interface PermissionHolder {
  permissions: readonly string[];
}

/** True when the holder has at least one of the permissions asked about. */
export function can(holder: PermissionHolder, ...anyOf: readonly StaffPermission[]): boolean {
  return anyOf.some((permission) => holder.permissions.includes(permission));
}
