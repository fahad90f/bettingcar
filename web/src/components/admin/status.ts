/*
 * Every status of a staff record in words, with the marker that reinforces it. The
 * maps are complete by type: a status the contract adds later does not compile until it
 * has been given a word.
 */
import type { StatusTone } from '@/components/ui/status-label';
import type { Schema } from '@/lib/api/types';

export interface StatusWord {
  label: string;
  tone: StatusTone;
}

type Words<Name extends string> = Readonly<Record<Name, StatusWord>>;

const positive = (label: string): StatusWord => ({ label, tone: 'positive' });
const attention = (label: string): StatusWord => ({ label, tone: 'attention' });
const critical = (label: string): StatusWord => ({ label, tone: 'critical' });
const neutral = (label: string): StatusWord => ({ label, tone: 'neutral' });
const inactive = (label: string): StatusWord => ({ label, tone: 'inactive' });

const account: Words<Schema<'AdminUserStatus'>> = {
  active: positive('Active'),
  suspended: critical('Suspended'),
  closed: inactive('Closed'),
};

const seller: Words<Schema<'SellerStatus'>> = {
  draft: neutral('Not submitted'),
  pending: attention('Waiting for review'),
  verified: positive('Verified'),
  rejected: critical('Rejected'),
  suspended: critical('Suspended'),
};

const bidder: Words<Schema<'BidderStatus'>> = {
  draft: neutral('Not submitted'),
  pending: attention('Waiting for review'),
  approved: positive('Approved'),
  rejected: critical('Rejected'),
  suspended: critical('Suspended'),
};

const listing: Words<Schema<'ListingStatus'>> = {
  draft: neutral('Draft'),
  submitted: attention('Waiting for review'),
  changes_requested: neutral('With the seller for changes'),
  approved: positive('Approved, not in auction'),
  in_auction: positive('In auction'),
  completed: inactive('Auction closed'),
  withdrawn: inactive('Withdrawn by the seller'),
  rejected: critical('Rejected'),
  cancelled: inactive('Cancelled'),
};

const auction: Words<Schema<'AuctionStatus'>> = {
  draft: attention('Draft, not published'),
  scheduled: neutral('Scheduled'),
  live: positive('Live'),
  closed: inactive('Closed'),
  cancelled: inactive('Cancelled'),
};

const result: Words<Schema<'AuctionResult'>> = {
  sold: positive('Sold'),
  unsold_no_bids: inactive('Unsold, no bids'),
  unsold_reserve_not_met: inactive('Unsold, reserve not met'),
  cancelled: inactive('Cancelled'),
};

const reserve: Words<Schema<'ReserveStatus'>> = {
  no_reserve: neutral('No reserve'),
  reserve_not_met: neutral('Reserve not met'),
  reserve_met: positive('Reserve met'),
};

const question: Words<Schema<'QuestionStatus'>> = {
  pending: attention('Waiting for a decision'),
  published: positive('Published'),
  rejected: inactive('Rejected'),
};

const flag: Words<Schema<'AdminBiddingFlagStatus'>> = {
  open: attention('Not reviewed'),
  reviewed: inactive('Reviewed'),
};

const caseStatus: Words<Schema<'CaseStatus'>> = {
  open: attention('Open'),
  in_review: neutral('In review'),
  awaiting_approval: neutral('Waiting for an approval'),
  resolved: positive('Resolved'),
  dismissed: inactive('Dismissed'),
};

const priority: Words<Schema<'AdminCasePriority'>> = {
  urgent: critical('Urgent'),
  high: attention('High'),
  normal: neutral('Normal'),
  low: inactive('Low'),
};

const approval: Words<Schema<'AdminApprovalStatus'>> = {
  pending: attention('Waiting for the second person'),
  approved: positive('Approved and carried out'),
  rejected: critical('Rejected'),
  withdrawn: inactive('Withdrawn'),
  expired: inactive('Expired'),
};

const payoutDestination: Words<Schema<'PayoutDestinationStatus'>> = {
  pending_approval: attention('Waiting for approval'),
  active: positive('Active'),
  superseded: inactive('Replaced'),
  rejected: critical('Rejected'),
  withdrawn: inactive('Withdrawn'),
};

const settlement: Words<Schema<'SettlementStatus'>> = {
  awaiting_payment: neutral('Awaiting payment'),
  payment_pending: neutral('Payment pending'),
  paid: positive('Paid'),
  in_handover: positive('In handover'),
  completed: positive('Completed'),
  default_review: attention('Payment overdue, in review'),
  disputed: attention('Disputed'),
  cancelled: inactive('Cancelled'),
  refunded: inactive('Refunded'),
};

const payout: Words<Schema<'PayoutStatus'>> = {
  not_due: neutral('Not due yet'),
  due: attention('Due'),
  held: attention('Held'),
  released: positive('Released'),
};

const paymentOrder: Words<Schema<'PaymentOrderStatus'>> = {
  created: neutral('Created'),
  pending: neutral('Pending'),
  succeeded: positive('Succeeded'),
  failed: critical('Failed'),
  cancelled: inactive('Cancelled'),
  refunded: inactive('Refunded'),
  partially_refunded: neutral('Partly refunded'),
};

const paymentEvent: Words<Schema<'PaymentEventOutcome'>> = {
  applied: positive('Applied'),
  stale: inactive('Older than what was applied'),
  mismatch: critical('Does not match the order'),
  unknown_order: critical('Names no order of ours'),
  ignored: inactive('Nothing to change'),
};

const media: Words<Schema<'MediaAssetStatus'>> = {
  pending_upload: neutral('No file yet'),
  quarantined: neutral('Not checked yet'),
  processing: neutral('Processing'),
  ready: neutral('Ready, not public'),
  published: positive('Public'),
  rejected: critical('Rejected'),
  removed: critical('Taken down'),
};

const redaction: Words<Schema<'MediaRedactionStatus'>> = {
  not_reviewed: attention('Not reviewed'),
  not_required: positive('Nothing to hide'),
  required: attention('Needs covering'),
  redacted: positive('Covered'),
};

const scan: Words<Schema<'MediaScanStatus'>> = {
  pending: neutral('Scan pending'),
  clean: positive('Scanned, clean'),
  infected: critical('Malware found'),
  error: critical('Scan failed'),
  skipped_local: neutral('Not scanned (local setup)'),
};

const words = {
  account,
  seller,
  bidder,
  listing,
  auction,
  result,
  reserve,
  question,
  flag,
  case: caseStatus,
  priority,
  approval,
  payout_destination: payoutDestination,
  settlement,
  payout,
  payment_order: paymentOrder,
  payment_event: paymentEvent,
  media,
  redaction,
  scan,
} as const;

export type StatusKind = keyof typeof words;
export type StatusOf<Kind extends StatusKind> = keyof (typeof words)[Kind] & string;

export function statusWord<Kind extends StatusKind>(kind: Kind, value: StatusOf<Kind>): StatusWord {
  // A deployment may be a version ahead of this page: an unknown status is shown as it is.
  const known = (words[kind] as Readonly<Record<string, StatusWord | undefined>>)[value];
  return known ?? neutral(humanise(value));
}

/** Choices for a status filter, in the order of the map. */
export function statusOptions<Kind extends StatusKind>(
  kind: Kind,
  leaveOut: readonly StatusOf<Kind>[] = [],
): { value: string; label: string }[] {
  return Object.entries(words[kind] as Readonly<Record<string, StatusWord>>)
    .filter(([value]) => !(leaveOut as readonly string[]).includes(value))
    .map(([value, word]) => ({ value, label: word.label }));
}

/** A code of the API in readable form, where it has no words of its own: `rate_limited`. */
export function humanise(code: string): string {
  const text = code.replaceAll(/[._]/g, ' ').trim();
  return text ? text.charAt(0).toUpperCase() + text.slice(1) : text;
}
