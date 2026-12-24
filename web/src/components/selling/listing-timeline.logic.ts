/*
 * The life of a listing as a list of moments: what has happened, where it stands, and
 * what is still to come. Built only from what the API reports; nothing is inferred
 * from the clock.
 */
import { nextStepLine, settlementStatus } from '@/components/settlement/settlement-words';
import type { ChecklistState } from '@/components/ui/checklist';
import type { Schema } from '@/lib/api/types';
import { formatCount } from '@/lib/format';

export type TimelineListing = Pick<
  Schema<'SellerListing'>,
  | 'status'
  | 'revision'
  | 'reviews'
  | 'auction'
  | 'settlement_id'
  | 'closed_reason'
  | 'created_at'
  | 'updated_at'
  | 'submitted_at'
  | 'frozen_at'
>;

/** What the timeline says about the sale that followed. */
export type TimelineSale = Pick<
  Schema<'SettlementSummary'>,
  'status' | 'completed_at' | 'next_step' | 'needs_action'
>;

export interface TimelineEntry {
  id: string;
  state: ChecklistState;
  /** The state in words. */
  stateLabel: string;
  title: string;
  /** When it happened, or when it is due. */
  at?: string;
  text?: string;
  /** The reviewer's itemised requests, which the page links to the steps they concern. */
  requests?: Schema<'ListingReview'>['items'];
  /** Where the entry leads, if anywhere. */
  link?: 'edit' | 'sale';
}

type Moment = Omit<TimelineEntry, 'state' | 'stateLabel'>;

const done = (entry: Moment): TimelineEntry => ({ ...entry, state: 'done', stateLabel: 'Done' });
const now = (entry: Moment, stateLabel: string): TimelineEntry => ({
  ...entry,
  state: 'current',
  stateLabel,
});
const later = (id: string, title: string): TimelineEntry => ({
  id,
  title,
  state: 'pending',
  stateLabel: 'Later',
});

const laterReview = later('review', 'Staff review');
const laterAuction = later('auction', 'Auction');
const laterResult = later('result', 'Result and handover');

const reviewTitles: Record<Schema<'ListingReviewDecision'>, string> = {
  approved: 'Approved by staff',
  changes_requested: 'Changes requested',
  rejected: 'Not accepted by staff',
};

function reviewEntry(listing: TimelineListing, review: Schema<'ListingReview'>): TimelineEntry {
  const open = listing.status === 'changes_requested' && review.revision === listing.revision;
  const ended = review.decision === 'rejected';
  const title = reviewTitles[review.decision];
  return {
    id: `review-${review.revision}`,
    state: open || ended ? 'blocked' : 'done',
    stateLabel: open ? 'Waiting for you' : ended ? 'Ended' : 'Done',
    title: review.revision > 1 ? `${title}, round ${review.revision}` : title,
    at: review.decided_at,
    text: review.reason,
    requests: review.items,
    ...(open ? { link: 'edit' as const } : {}),
  };
}

const resultTexts: Record<Schema<'AuctionResult'>, string> = {
  sold: 'The highest bid won.',
  unsold_no_bids: 'Nobody bid.',
  unsold_reserve_not_met: 'The highest bid was below your reserve.',
  cancelled: 'The auction was cancelled.',
};

function saleEntry(sale: TimelineSale | null): TimelineEntry {
  const entry: Moment = { id: 'sale', title: 'Payment and handover', link: 'sale' };
  if (!sale) return now(entry, 'Under way');
  const { label } = settlementStatus[sale.status];
  switch (sale.status) {
    case 'completed':
      return done({
        ...entry,
        at: sale.completed_at ?? undefined,
        text: 'Paid, handed over and confirmed by both sides.',
      });
    case 'cancelled':
    case 'refunded':
      return { ...entry, state: 'blocked', stateLabel: label, text: 'This sale did not stand.' };
    default: {
      const text = nextStepLine(sale, 'seller') ?? undefined;
      return sale.needs_action
        ? { ...entry, text, state: 'blocked', stateLabel: 'Waiting for you' }
        : now({ ...entry, text }, label);
    }
  }
}

function auctionEntries(listing: TimelineListing, sale: TimelineSale | null): TimelineEntry[] {
  const lot = listing.auction?.lot;
  if (!lot || !listing.frozen_at) return [];
  const published = done({
    id: 'published',
    title: 'Auction published',
    at: listing.frozen_at,
    text: 'From here on the listing is frozen: what bidders see cannot change.',
  });
  switch (lot.phase) {
    case 'upcoming':
      return [
        published,
        now({ id: 'opens', title: 'Bidding opens', at: lot.starts_at }, 'Scheduled'),
        laterResult,
      ];
    case 'live':
      return [
        published,
        now(
          {
            id: 'live',
            title: 'Bidding ends',
            at: lot.ends_at,
            text: `${formatCount(lot.bid_count, 'bid')} so far.`,
          },
          'Live',
        ),
        laterResult,
      ];
    case 'confirming':
      return [
        published,
        now({ id: 'confirming', title: 'Bidding closed' }, 'Confirming result'),
        laterResult,
      ];
    case 'cancelled':
      return [published];
    case 'closed': {
      const closed = done({
        id: 'closed',
        title: lot.result === 'sold' ? 'Sold' : 'Not sold',
        at: lot.closed_at ?? lot.ends_at,
        text: lot.result ? resultTexts[lot.result] : undefined,
      });
      return listing.settlement_id ? [published, closed, saleEntry(sale)] : [published, closed];
    }
  }
}

/** `sale` is the settlement of the lot, once there is one and it could be read. */
export function listingTimeline(
  listing: TimelineListing,
  sale: TimelineSale | null = null,
): TimelineEntry[] {
  const created = done({ id: 'created', title: 'Draft started', at: listing.created_at });
  // Reviews arrive newest first; the story is told oldest first.
  const reviews = [...listing.reviews].reverse().map((review) => reviewEntry(listing, review));
  const past = [created, ...reviews];

  switch (listing.status) {
    case 'draft':
      return [
        created,
        now(
          {
            id: 'writing',
            title: 'Your submission',
            text: 'Fill in the steps in any order. Everything is saved as you go.',
          },
          'Waiting for you',
        ),
        laterReview,
        laterAuction,
        laterResult,
      ];
    case 'submitted':
      return [
        ...past,
        now(
          {
            id: 'submitted',
            title: listing.revision > 1 ? 'Sent back to staff' : 'Submitted',
            at: listing.submitted_at ?? undefined,
            text: 'A reviewer checks every section, photograph and document.',
          },
          'With staff',
        ),
        laterAuction,
        laterResult,
      ];
    case 'changes_requested':
      return [...past, laterAuction, laterResult];
    case 'approved':
      return [
        ...past,
        now(
          {
            id: 'preparing',
            title: 'Auction being prepared',
            text: 'Staff set the opening bid, the increment and the times, starting from what you proposed.',
          },
          'With staff',
        ),
        laterResult,
      ];
    case 'in_auction':
    case 'completed':
      return [...past, ...auctionEntries(listing, sale)];
    case 'rejected':
      return past;
    case 'withdrawn':
    case 'cancelled':
      return [
        ...past,
        ...auctionEntries(listing, sale),
        {
          id: listing.status,
          state: 'blocked',
          stateLabel: 'Ended',
          title: listing.status === 'withdrawn' ? 'Withdrawn by you' : 'Auction cancelled',
          at: listing.updated_at,
          text: listing.closed_reason ?? undefined,
        },
      ];
  }
}
