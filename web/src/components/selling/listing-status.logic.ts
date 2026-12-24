/*
 * Where a listing stands, in the seller's words: a status, and one sentence that says
 * what happens next and who has to act.
 */
import { lotStatus } from '@/components/catalogue/lot-facts.logic';
import type { StatusTone } from '@/components/ui/status-label';
import type { Schema } from '@/lib/api/types';
import { formatCount, formatDateTime } from '@/lib/format';

export type ListingSummary = Schema<'SellerListingSummary'>;
type Status = Schema<'ListingStatus'>;

export interface ListingState {
  tone: StatusTone;
  label: string;
  /** What happens next. */
  next: string;
}

/** What both the list entry and the whole listing say about where it stands. */
export interface ListingFacts {
  status: Status;
  complete: boolean;
  open_change_requests: number;
  auction: ListingSummary['auction'];
  settlement_id: string | null;
}

function auctionState(lot: Schema<'LotCard'>): ListingState {
  const { tone, label } = lotStatus(lot);
  switch (lot.phase) {
    case 'upcoming':
      return {
        tone: 'neutral',
        label: 'Scheduled',
        next: `Bidding opens ${formatDateTime(lot.starts_at)}.`,
      };
    case 'live':
      return {
        tone,
        label,
        next: `${bidsSoFar(lot.bid_count)} Bidding ends ${formatDateTime(lot.ends_at)}.`,
      };
    case 'confirming':
      return { tone, label, next: 'Bidding has closed. The result is being confirmed.' };
    case 'closed':
    case 'cancelled':
      return { tone, label, next: 'The auction has ended.' };
  }
}

/** "3 bids so far." or "No bids yet." */
export function bidsSoFar(count: number): string {
  return count === 0 ? 'No bids yet.' : `${formatCount(count, 'bid')} so far.`;
}

export function listingState(listing: ListingFacts): ListingState {
  const lot = listing.auction?.lot;
  switch (listing.status) {
    case 'draft':
      return {
        tone: 'neutral',
        label: 'Draft',
        next: listing.complete
          ? 'Everything required is there. Review it and submit it.'
          : 'Not finished yet. Only you can see it.',
      };
    case 'submitted':
      return {
        tone: 'neutral',
        label: 'With staff',
        next: 'Staff are reviewing it. We tell you as soon as there is a decision.',
      };
    case 'changes_requested':
      return {
        tone: 'attention',
        label: 'Changes requested',
        next:
          listing.open_change_requests > 0
            ? `${formatCount(listing.open_change_requests, 'thing')} to correct before you send it back.`
            : 'Read what the reviewer asked for, correct it and send it back.',
      };
    case 'approved':
      return {
        tone: 'positive',
        label: 'Approved',
        next: 'Staff are preparing the auction. Its dates appear here once it is published.',
      };
    case 'in_auction':
      return lot
        ? auctionState(lot)
        : { tone: 'positive', label: 'At auction', next: 'The auction is published.' };
    case 'completed':
      if (lot?.result === 'sold') {
        return {
          tone: 'positive',
          label: 'Sold',
          next: listing.settlement_id
            ? 'Follow the payment and the handover on the page of the sale.'
            : 'The sale is being opened.',
        };
      }
      return {
        tone: 'inactive',
        label: 'Not sold',
        next:
          lot?.result === 'unsold_reserve_not_met'
            ? 'The highest bid was below your reserve. You can list the car again.'
            : 'Nobody bid. You can list the car again.',
      };
    case 'withdrawn':
      return {
        tone: 'inactive',
        label: 'Withdrawn',
        next: 'You ended this listing before its auction. You can list the car again.',
      };
    case 'rejected':
      return {
        tone: 'critical',
        label: 'Not accepted',
        next: 'Staff did not accept this listing. Read the reason before you list the car again.',
      };
    case 'cancelled':
      return {
        tone: 'inactive',
        label: 'Auction cancelled',
        next: 'The auction was cancelled. You can list the car again.',
      };
  }
}

export function factsOf(listing: Schema<'SellerListing'>): ListingFacts {
  return {
    status: listing.status,
    complete: listing.completeness.complete,
    open_change_requests:
      listing.status === 'changes_requested' ? (listing.reviews[0]?.items.length ?? 0) : 0,
    auction: listing.auction,
    settlement_id: listing.settlement_id,
  };
}

/** The name of a listing, also before its make, model and year are known. */
export function listingTitle(listing: { title: string | null }): string {
  return listing.title ?? 'Untitled listing';
}

/** The groups the list of listings can be narrowed to, and the statuses in each. */
export const listingViews = [
  { id: 'all', label: 'All', statuses: [] },
  { id: 'preparing', label: 'In preparation', statuses: ['draft', 'changes_requested'] },
  { id: 'review', label: 'With staff', statuses: ['submitted', 'approved'] },
  { id: 'auction', label: 'At auction', statuses: ['in_auction'] },
  { id: 'ended', label: 'Ended', statuses: ['completed', 'withdrawn', 'rejected', 'cancelled'] },
] as const satisfies readonly { id: string; label: string; statuses: readonly Status[] }[];

export function listingView(id: string | undefined): (typeof listingViews)[number] {
  return listingViews.find((view) => view.id === id) ?? listingViews[0];
}

/** Why a listing cannot be edited now, or null when it can. */
export function readOnlyReason(status: Status): string | null {
  switch (status) {
    case 'draft':
    case 'changes_requested':
      return null;
    case 'submitted':
      return 'Staff are reviewing the listing, so you cannot change it. They may still send it back to you.';
    case 'approved':
      return 'This listing passed review. What was reviewed is what gets published, so it can no longer be changed.';
    case 'in_auction':
      return 'The auction is published and the listing is frozen: nobody, staff included, can change what bidders are bidding on.';
    case 'completed':
      return 'The auction has ended. The listing is kept as it was when people bid on it.';
    case 'withdrawn':
      return 'You withdrew this listing. It is kept as a record.';
    case 'rejected':
      return 'Staff did not accept this listing. It is kept as a record.';
    case 'cancelled':
      return 'The auction was cancelled. The listing is kept as a record.';
  }
}
