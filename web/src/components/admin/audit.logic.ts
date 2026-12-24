import type { Schema } from '@/lib/api/types';
import type { PermissionHolder } from '@/lib/permissions';
import { adminRecordPath, routes, withQuery } from '@/lib/routes';
import { mayOpenRecord } from './access';
import { isRecordId, param, type SearchParams } from './list-query.logic';
import { humanise } from './status';

type Entry = Schema<'AdminAuditEntry'>;

/** The kinds of record the log names most, in the words of the console. */
export const auditTargets: Readonly<Record<string, string>> = {
  auction: 'Auction',
  bid: 'Bid',
  listing: 'Listing',
  media_asset: 'File',
  user: 'Account',
  seller_profile: 'Seller profile',
  bidder_profile: 'Bidder profile',
  settlement: 'Settlement',
  payment_order: 'Payment order',
  payout_destination: 'Payout destination',
  dual_approval: 'Two-person request',
  case: 'Case',
};

/** Actions to suggest when somebody filters by one. The log knows more than these. */
export const auditActions: readonly string[] = [
  'approval.approved',
  'approval.rejected',
  'approval.requested',
  'approval.withdrawn',
  'auction.cancelled',
  'auction.closed',
  'auction.created',
  'auction.published',
  'bid.accepted',
  'bid.rejected',
  'bidder.approved',
  'bidder.rejected',
  'bidder.suspended',
  'case.assigned',
  'case.dismissed',
  'case.resolved',
  'document.accessed',
  'listing.approved',
  'listing.changes_requested',
  'listing.rejected',
  'listing.verification_recorded',
  'media.redacted',
  'media.rejected',
  'media.removed',
  'payment.mismatch',
  'payment.refunded',
  'payment.succeeded',
  'payout.held',
  'payout.released',
  'record.viewed',
  'seller.rejected',
  'seller.suspended',
  'seller.verified',
  'settlement.cancelled',
  'staff.role_granted',
  'staff.role_revoked',
  'user.reinstated',
  'user.suspended',
];

const recordPages = {
  auction: 'auction',
  listing: 'listing',
  settlement: 'settlement',
  case: 'case',
  user: 'user',
  seller_profile: 'seller',
  bidder_profile: 'bidder',
  dual_approval: 'approval',
} as const;

/**
 * The staff page of the record an entry is about: null for a kind that has none, and for
 * a record the reader may not open.
 */
export function auditTargetPath(
  entry: Pick<Entry, 'target_type' | 'target_id' | 'metadata'>,
  reader: PermissionHolder,
): string | null {
  const kind = recordPages[entry.target_type as keyof typeof recordPages];
  if (!kind || !isRecordId(entry.target_id)) return null;
  return mayOpenRecord(reader, kind, entry.metadata.case_type)
    ? adminRecordPath(kind, entry.target_id)
    : null;
}

export const auditTargetLabel = (type: string): string => auditTargets[type] ?? humanise(type);

const TARGET = /^[a-z][a-z0-9_]{0,39}$/;
const ACTION = /^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$/;

export interface AuditQuery {
  filters: { target_type?: string; target_id?: string; actor?: string; action?: string };
  before?: number;
  /** What was asked for and cannot be, by the name of the field. */
  problems: Readonly<Partial<Record<'action' | 'target_id' | 'actor', string>>>;
}

/** Reads the address of the log. What the API would refuse is left out and explained. */
export function readAuditQuery(query: SearchParams): AuditQuery {
  const filters: AuditQuery['filters'] = {};
  const problems: Partial<Record<'action' | 'target_id' | 'actor', string>> = {};

  const type = param(query, 'target_type');
  if (TARGET.test(type)) filters.target_type = type;

  const id = param(query, 'target_id');
  if (id && !filters.target_type) problems.target_id = 'Choose the kind of record as well.';
  else if (id.length > 64) problems.target_id = 'An identifier has at most 64 characters.';
  else if (id) filters.target_id = id;

  const actor = param(query, 'actor');
  if (actor && !isRecordId(actor)) problems.actor = 'That is not the identifier of an account.';
  else if (actor) filters.actor = actor;

  const action = param(query, 'action').toLowerCase();
  if (action && !(ACTION.test(action) && action.length <= 80)) {
    problems.action = 'Write it as the log does, such as auction.cancelled.';
  } else if (action) filters.action = action;

  const before = param(query, 'before');
  return {
    filters,
    problems,
    before: /^[1-9]\d{0,17}$/.test(before) ? Number(before) : undefined,
  };
}

/** The next, older page of the log with the same filters. */
export const olderEntriesPath = (filters: AuditQuery['filters'], before: number): string =>
  withQuery(routes.adminAudit, { ...filters, before });

export interface AuditFact {
  label: string;
  value: { text: string } | { minor: number; currency: string };
}

/** The further facts of an entry, readable one by one. */
export function auditFacts(metadata: Entry['metadata']): AuditFact[] {
  const { currency } = metadata;
  return Object.entries(metadata).flatMap(([key, value]): AuditFact[] => {
    if (value === null || value === undefined || value === '') return [];
    if (key.endsWith('_minor') && typeof value === 'number' && typeof currency === 'string') {
      return [{ label: humanise(key.replace(/_minor$/, '')), value: { minor: value, currency } }];
    }
    if (key === 'currency' && Object.keys(metadata).some((name) => name.endsWith('_minor'))) {
      return [];
    }
    if (Array.isArray(value) && value.length === 0) return [];
    const text =
      value === true
        ? 'Yes'
        : value === false
          ? 'No'
          : typeof value === 'object'
            ? JSON.stringify(value)
            : String(value);
    return [{ label: humanise(key), value: { text } }];
  });
}
