import { describe, expect, it } from 'vitest';
import type { Schema } from '@/lib/api/types';
import { listing } from '@/test/fixtures/listing';
import {
  factsOf,
  listingState,
  listingTitle,
  listingView,
  listingViews,
  readOnlyReason,
} from './listing-status.logic';
import { listingTimeline, type TimelineSale } from './listing-timeline.logic';

type Listing = Schema<'SellerListing'>;

const lot = (changes: Partial<Schema<'LotCard'>>): Listing['auction'] => ({
  lot: {
    phase: 'live',
    bid_count: 14,
    starts_at: '2026-12-17T13:00:00Z',
    ends_at: '2026-12-24T13:00:00Z',
    closed_at: null,
    result: null,
    ...changes,
  } as Schema<'LotCard'>,
  pending_questions: 0,
  open_viewing_requests: 0,
});

const review = (
  revision: number,
  decision: Schema<'ListingReviewDecision'>,
): Schema<'ListingReview'> => ({
  revision,
  decision,
  reason: 'Because.',
  items: decision === 'changes_requested' ? [{ section: 'photos', message: 'Retake it.' }] : [],
  decided_at: `2026-12-1${revision}T06:10:00Z`,
});

const state = (changes: Partial<Listing>) => listingState(factsOf(listing(changes)));
const story = (changes: Partial<Listing>) =>
  listingTimeline(listing(changes)).map((entry) => `${entry.stateLabel}: ${entry.title}`);

describe('listingState', () => {
  it('counts what a reviewer asked for', () => {
    expect(
      state({ status: 'changes_requested', reviews: [review(1, 'changes_requested')] }),
    ).toMatchObject({
      label: 'Changes requested',
      tone: 'attention',
      next: '1 thing to correct before you send it back.',
    });
  });

  it('follows the auction through its phases', () => {
    const at = (changes: Partial<Schema<'LotCard'>>) =>
      state({ status: 'in_auction', auction: lot(changes) });
    expect(at({ phase: 'upcoming' })).toMatchObject({
      label: 'Scheduled',
      next: 'Bidding opens Thu 17 Dec 2026, 18:00 PKT.',
    });
    expect(at({})).toMatchObject({
      label: 'Live',
      next: '14 bids so far. Bidding ends Thu 24 Dec 2026, 18:00 PKT.',
    });
    expect(at({ bid_count: 0 }).next).toMatch(/^No bids yet\. Bidding ends /);
    expect(at({ phase: 'confirming' }).label).toBe('Confirming result');
  });

  it('says why a car did not sell', () => {
    const closed = (result: Schema<'AuctionResult'>) =>
      state({ status: 'completed', auction: lot({ phase: 'closed', result }) });
    expect(closed('sold').label).toBe('Sold');
    expect(closed('unsold_reserve_not_met').next).toContain('below your reserve');
    expect(closed('unsold_no_bids').next).toContain('Nobody bid');
  });

  it('gives a reason for every status that cannot be edited', () => {
    const statuses = [...new Set(listingViews.flatMap((view) => [...view.statuses]))];
    expect(statuses).toHaveLength(9);
    const open = statuses.filter((status) => readOnlyReason(status) === null);
    expect(open).toEqual(['draft', 'changes_requested']);
  });

  it('falls back to every listing for an unknown view', () => {
    expect(listingView('auction').statuses).toEqual(['in_auction']);
    expect(listingView('nonsense').id).toBe('all');
    expect(listingTitle({ title: null })).toBe('Untitled listing');
  });
});

describe('listingTimeline', () => {
  it('shows a draft what is ahead', () => {
    expect(story({})).toEqual([
      'Done: Draft started',
      'Waiting for you: Your submission',
      'Later: Staff review',
      'Later: Auction',
      'Later: Result and handover',
    ]);
  });

  it('tells the rounds of review in order, and which one is open', () => {
    expect(
      story({
        status: 'changes_requested',
        revision: 2,
        reviews: [review(2, 'changes_requested'), review(1, 'changes_requested')],
      }),
    ).toEqual([
      'Done: Draft started',
      'Done: Changes requested',
      'Waiting for you: Changes requested, round 2',
      'Later: Auction',
      'Later: Result and handover',
    ]);
    expect(
      story({ status: 'submitted', revision: 2, reviews: [review(1, 'changes_requested')] }),
    ).toContain('With staff: Sent back to staff');
  });

  it('follows a car to its sale', () => {
    const entries = listingTimeline(
      listing({
        status: 'completed',
        revision: 1,
        reviews: [review(1, 'approved')],
        frozen_at: '2026-12-14T06:00:00Z',
        auction: lot({ phase: 'closed', result: 'sold', closed_at: '2026-12-24T13:00:01Z' }),
        settlement_id: '8c1f4a6e-2b7d-4e90-b3a5-6d0e9f1c2b74',
      }),
    );
    expect(entries.map((entry) => entry.title)).toEqual([
      'Draft started',
      'Approved by staff',
      'Auction published',
      'Sold',
      'Payment and handover',
    ]);
    expect(entries.at(-1)).toMatchObject({ link: 'sale', state: 'current' });
    expect(entries.at(-2)).toMatchObject({ at: '2026-12-24T13:00:01Z' });
  });

  it('ends where the listing ended', () => {
    expect(story({ status: 'rejected', revision: 1, reviews: [review(1, 'rejected')] })).toEqual([
      'Done: Draft started',
      'Ended: Not accepted by staff',
    ]);
    expect(story({ status: 'withdrawn', revision: 1 }).at(-1)).toBe('Ended: Withdrawn by you');
    expect(
      story({
        status: 'cancelled',
        frozen_at: '2026-12-14T06:00:00Z',
        auction: lot({ phase: 'cancelled', result: 'cancelled' }),
      }).slice(-2),
    ).toEqual(['Done: Auction published', 'Ended: Auction cancelled']);
  });

  it('says how far the sale has come', () => {
    const sold = listing({
      status: 'completed',
      revision: 1,
      reviews: [review(1, 'approved')],
      frozen_at: '2026-12-14T06:00:00Z',
      auction: lot({ phase: 'closed', result: 'sold', closed_at: '2026-12-24T13:00:01Z' }),
      settlement_id: '8c1f4a6e-2b7d-4e90-b3a5-6d0e9f1c2b74',
    });
    const last = (sale: TimelineSale | null) => listingTimeline(sold, sale).at(-1);
    const documents = {
      code: 'documents_ready',
      label: 'Documents ready',
      responsible: 'seller',
    } as const;

    expect(last(null)).toMatchObject({ state: 'current', stateLabel: 'Under way', link: 'sale' });
    expect(
      last({
        status: 'in_handover',
        completed_at: null,
        needs_action: true,
        next_step: documents,
      }),
    ).toMatchObject({
      state: 'blocked',
      stateLabel: 'Waiting for you',
      text: 'Next: get the documents ready and confirm it',
    });
    expect(
      last({
        status: 'awaiting_payment',
        completed_at: null,
        needs_action: false,
        next_step: { code: 'payment', label: 'Payment', responsible: 'buyer' },
      }),
    ).toMatchObject({ state: 'current', text: 'Waiting for the buyer: the payment' });
    expect(
      last({
        status: 'completed',
        completed_at: '2026-12-30T09:00:00Z',
        needs_action: false,
        next_step: null,
      }),
    ).toMatchObject({ state: 'done', at: '2026-12-30T09:00:00Z' });
    expect(
      last({ status: 'cancelled', completed_at: null, needs_action: false, next_step: null }),
    ).toMatchObject({ state: 'blocked', stateLabel: 'Cancelled' });
  });
});
