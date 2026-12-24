import type { Schema } from '@/lib/api/types';
import { formatCount } from '@/lib/format';
import { routes, withQuery } from '@/lib/routes';

export type QueueKey = keyof Schema<'AdminQueueCounts'>;

export interface Queue {
  key: QueueKey;
  label: string;
  /** What is waiting there, in a few words. */
  about: string;
  href: string;
  count: number;
}

const caseQueue = (type: Schema<'AdminCaseType'>) => withQuery(routes.adminCases, { type });

const definitions: readonly Omit<Queue, 'count'>[] = [
  {
    key: 'seller_reviews',
    label: 'Sellers to review',
    about: 'Identity checks. A seller’s listings wait for them.',
    href: routes.adminSellers,
  },
  {
    key: 'bidder_reviews',
    label: 'Bidders to review',
    about: 'Nobody can bid before their profile is approved.',
    href: routes.adminBidders,
  },
  {
    key: 'listing_reviews',
    label: 'Listings to review',
    about: 'Vehicles submitted by sellers.',
    href: routes.adminListings,
  },
  {
    key: 'media_redaction_reviews',
    label: 'Photographs to check',
    about: 'Number plates and personal details, on the listings above.',
    href: routes.adminListings,
  },
  {
    key: 'auctions_awaiting_approval',
    label: 'Auctions to publish',
    about: 'Drafts that are not public yet.',
    href: withQuery(routes.adminAuctions, { status: 'draft' }),
  },
  {
    key: 'questions_to_moderate',
    label: 'Questions and answers',
    about: 'Hidden from the lot page until somebody has read them.',
    href: routes.adminQuestions,
  },
  {
    key: 'reports',
    label: 'Reports about lots',
    about: 'Sent by visitors and members.',
    href: caseQueue('report'),
  },
  {
    key: 'support_requests',
    label: 'Support requests',
    about: 'Messages from the contact form.',
    href: caseQueue('support_request'),
  },
  {
    key: 'suspicious_bidding',
    label: 'Suspicious bidding',
    about: 'Patterns an automatic check found. None is a finding by itself.',
    href: caseQueue('suspicious_bidding'),
  },
  {
    key: 'disputes',
    label: 'Disputes',
    about: 'The settlement is on hold until each is decided.',
    href: caseQueue('dispute'),
  },
  {
    key: 'default_reviews',
    label: 'Overdue payments',
    about: 'The buyer did not pay in time.',
    href: caseQueue('default_review'),
  },
  {
    key: 'settlement_exceptions',
    label: 'Settlement exceptions',
    about: 'Our record and the payment provider’s disagree.',
    href: caseQueue('settlement_exception'),
  },
  {
    key: 'pending_approvals',
    label: 'Two-person approvals',
    about: 'Requests that wait for a second member of staff.',
    href: routes.adminApprovals,
  },
  {
    key: 'payout_destinations',
    label: 'Payout destinations',
    about: 'Bank accounts nobody has checked yet.',
    href: routes.adminPayoutDestinations,
  },
];

/**
 * The queues this person can work. A count the API withheld (null) is a queue that is
 * not theirs: it is left out, never shown as nothing to do.
 */
export function workableQueues(counts: Schema<'AdminQueueCounts'>): Queue[] {
  return definitions.flatMap((queue) => {
    const count = counts[queue.key];
    return count === null ? [] : [{ ...queue, count }];
  });
}

export interface HealthLine {
  key: keyof Schema<'AdminHealthSignals'>;
  label: string;
  healthy: boolean;
  /** What the number means, in a sentence. */
  text: string;
}

/** The health signals in words, those that need attention first. */
export function healthLines(health: Schema<'AdminHealthSignals'>): HealthLine[] {
  const line = (
    key: HealthLine['key'],
    label: string,
    fine: string,
    problem: (count: string) => string,
    noun: readonly [string, string],
  ): HealthLine => {
    const count = health[key];
    return {
      key,
      label,
      healthy: count === 0,
      text: count === 0 ? fine : problem(formatCount(count, ...noun)),
    };
  };
  const lines = [
    line(
      'overdue_auctions',
      'Closing auctions',
      'Every lot whose deadline has passed is closed.',
      (count) =>
        `${count} past the deadline and not closed. The closing worker may not be running.`,
      ['lot is', 'lots are'],
    ),
    line(
      'unreconciled_payments',
      'Payments',
      'Our records and the payment provider’s agree.',
      (count) => `${count} on which the provider and we disagree. See Reconciliation.`,
      ['payment', 'payments'],
    ),
    line(
      'expiring_approvals',
      'Approvals',
      'No request is about to expire.',
      (count) => `${count} within two hours if nobody decides.`,
      ['request expires', 'requests expire'],
    ),
    line(
      'failed_jobs',
      'Background work',
      'No job has failed.',
      (count) => `${count}. Each is tried again until it runs out of attempts.`,
      ['job has failed', 'jobs have failed'],
    ),
    line(
      'stalled_jobs',
      'Workers',
      'Work is picked up as it arrives.',
      (count) => `${count} for more than five minutes. No worker may be running.`,
      ['job has waited', 'jobs have waited'],
    ),
    line(
      'failed_emails',
      'Email',
      'Nothing sent in the last 24 hours has failed.',
      (count) => `${count} in the last 24 hours. The people concerned were not told.`,
      ['email was not delivered', 'emails were not delivered'],
    ),
  ];
  return lines.sort((a, b) => Number(a.healthy) - Number(b.healthy));
}
