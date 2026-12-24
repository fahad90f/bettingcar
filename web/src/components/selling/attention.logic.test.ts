import { describe, expect, it } from 'vitest';
import type { Schema } from '@/lib/api/types';
import { attentionItems, type AttentionInput } from './attention.logic';
import type { ListingSummary } from './listing-status.logic';

const summary = (changes: Partial<ListingSummary>): ListingSummary => ({
  id: 'listing-1',
  status: 'in_auction',
  revision: 1,
  title: '2022 Honda Civic RS',
  cover: null,
  complete: true,
  open_change_requests: 0,
  auction: null,
  settlement_id: null,
  created_at: '2026-12-09T15:20:00Z',
  updated_at: '2026-12-10T08:31:17Z',
  ...changes,
});

const atAuction = (questions: number, viewings: number): ListingSummary['auction'] => ({
  lot: {} as Schema<'LotCard'>,
  pending_questions: questions,
  open_viewing_requests: viewings,
});

const sale = (changes: Partial<Schema<'SettlementSummary'>>): Schema<'SettlementSummary'> =>
  ({
    id: 'sale-1',
    status: 'in_handover',
    lot: { title: '2021 Toyota Corolla' },
    needs_action: false,
    next_step: { code: 'documents_ready', label: 'Documents ready', responsible: 'seller' },
    ...changes,
  }) as Schema<'SettlementSummary'>;

const destination = (changes: Partial<Schema<'PayoutDestination'>> = {}) =>
  ({ iban_last4: '0702', status: 'active', ...changes }) as Schema<'PayoutDestination'>;

const quiet: AttentionInput = {
  listings: [],
  sales: [],
  profile: { status: 'verified' },
  payout: { active: destination(), pending: null, last_rejected: null },
};
const titles = (changes: Partial<AttentionInput>) =>
  attentionItems({ ...quiet, ...changes }).map((item) => item.title);

describe('attentionItems', () => {
  it('is empty when nobody waits for the seller', () => {
    expect(
      titles({
        listings: [summary({ auction: atAuction(0, 0) }), summary({ status: 'submitted' })],
        sales: [sale({})],
      }),
    ).toEqual([]);
  });

  it('puts what other people wait for first', () => {
    expect(
      titles({
        listings: [
          summary({ auction: atAuction(1, 2) }),
          summary({ id: 'listing-2', status: 'changes_requested', open_change_requests: 3 }),
        ],
        sales: [sale({ needs_action: true })],
        profile: { status: 'rejected' },
        payout: {
          active: null,
          pending: null,
          last_rejected: destination({ status: 'rejected' }),
        },
      }),
    ).toEqual([
      'Take the next step of a sale',
      'Correct 3 things',
      'Answer 1 question',
      'Reply to 2 viewing requests',
      'Correct your seller profile',
      'Request your payout account again',
    ]);
  });

  it('leads to the page where each thing is done', () => {
    const items = attentionItems({
      ...quiet,
      listings: [summary({ auction: atAuction(1, 1) })],
      sales: [sale({ needs_action: true })],
    });
    expect(items.map((item) => item.href)).toEqual([
      '/selling/sales/sale-1',
      '/selling/listings/listing-1/questions',
      '/selling/listings/listing-1/viewing-requests',
    ]);
  });

  it('asks for a payout account only while a sale needs one', () => {
    const none = { active: null, pending: null, last_rejected: null };
    expect(titles({ payout: none })).toEqual([]);
    expect(titles({ payout: none, sales: [sale({ status: 'completed' })] })).toEqual([]);
    expect(titles({ payout: none, sales: [sale({})] })).toEqual([
      'Add the account your proceeds are sent to',
    ]);
    expect(titles({ payout: { ...none, pending: destination() }, sales: [sale({})] })).toEqual([]);
  });
});
