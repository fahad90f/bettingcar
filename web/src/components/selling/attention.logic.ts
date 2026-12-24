/*
 * What waits for the seller, most urgent first: what other people are waiting for, then
 * what holds up the seller's own account. The overview shows it above everything else.
 */
import { nextStepLine } from '@/components/settlement/settlement-words';
import type { Schema } from '@/lib/api/types';
import { formatCount } from '@/lib/format';
import {
  routes,
  salePath,
  sellingListingPath,
  sellingListingQuestionsPath,
  sellingListingViewingsPath,
} from '@/lib/routes';
import { listingTitle, type ListingSummary } from './listing-status.logic';

export interface AttentionItem {
  id: string;
  /** What has to be done: "Answer 2 questions". */
  title: string;
  /** Where: the car, or why it matters. */
  detail: string;
  href: string;
}

export interface AttentionInput {
  /** Listings sent back or at auction. */
  listings: readonly ListingSummary[];
  sales: readonly Schema<'SettlementSummary'>[];
  profile: Pick<Schema<'SellerProfile'>, 'status'>;
  payout: Schema<'SellerPayoutDestination'>;
}

const finished: readonly Schema<'SettlementStatus'>[] = ['completed', 'cancelled', 'refunded'];

export function attentionItems({
  listings,
  sales,
  profile,
  payout,
}: AttentionInput): AttentionItem[] {
  const items: AttentionItem[] = [];

  for (const sale of sales) {
    if (!sale.needs_action) continue;
    items.push({
      id: `sale-${sale.id}`,
      title: 'Take the next step of a sale',
      detail: [sale.lot.title, nextStepLine(sale, 'seller')].filter(Boolean).join('. '),
      href: salePath(sale.id, 'seller'),
    });
  }
  for (const listing of listings) {
    if (listing.status !== 'changes_requested') continue;
    const count = listing.open_change_requests;
    items.push({
      id: `changes-${listing.id}`,
      title: count > 0 ? `Correct ${formatCount(count, 'thing')}` : 'Correct the listing',
      detail: `${listingTitle(listing)}. The reviewer sent it back to you.`,
      href: sellingListingPath(listing.id),
    });
  }
  for (const listing of listings) {
    const questions = listing.auction?.pending_questions ?? 0;
    if (questions === 0) continue;
    items.push({
      id: `questions-${listing.id}`,
      title: `Answer ${formatCount(questions, 'question')}`,
      detail: listingTitle(listing),
      href: sellingListingQuestionsPath(listing.id),
    });
  }
  for (const listing of listings) {
    const viewings = listing.auction?.open_viewing_requests ?? 0;
    if (viewings === 0) continue;
    items.push({
      id: `viewings-${listing.id}`,
      title: `Reply to ${formatCount(viewings, 'viewing request')}`,
      detail: listingTitle(listing),
      href: sellingListingViewingsPath(listing.id),
    });
  }
  if (profile.status === 'rejected') {
    items.push({
      id: 'profile',
      title: 'Correct your seller profile',
      detail: 'Staff did not approve it. The reason is on the page.',
      href: routes.sellingProfile,
    });
  }
  if (payout.last_rejected && !payout.pending) {
    items.push({
      id: 'payout-rejected',
      title: 'Request your payout account again',
      detail: `The account ending in ${payout.last_rejected.iban_last4} was not approved.`,
      href: routes.sellingPayout,
    });
  } else if (
    !payout.active &&
    !payout.pending &&
    sales.some((sale) => !finished.includes(sale.status))
  ) {
    items.push({
      id: 'payout-missing',
      title: 'Add the account your proceeds are sent to',
      detail: 'A sale is under way, and nothing can be paid out without it.',
      href: routes.sellingPayout,
    });
  }
  return items;
}
