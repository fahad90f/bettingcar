import { describe, expect, it } from 'vitest';
import type { Schema } from '@/lib/api/types';
import { adminNavigation } from './admin-nav.logic';

const labels = (permissions: string[], counts: Partial<Schema<'AdminQueueCounts'>> | null = null) =>
  adminNavigation({ permissions }, counts as Schema<'AdminQueueCounts'> | null).flatMap((group) =>
    group.items.map((item) => item.label),
  );

describe('adminNavigation', () => {
  it('lists only what the permissions open', () => {
    expect(labels([])).toEqual(['Overview']);
    expect(labels(['auctions.manage', 'auctions.request_live_cancellation'])).toEqual([
      'Overview',
      'Listings',
      'Auctions',
      'Approvals',
    ]);
    expect(
      labels([
        'settlements.manage',
        'refunds.issue',
        'payouts.release',
        'payout_destinations.request_change',
      ]),
    ).toEqual([
      'Overview',
      'Cases',
      'Approvals',
      'Payout destinations',
      'Settlements',
      'Reconciliation',
    ]);
  });

  it('leaves out a heading without pages', () => {
    const groups = adminNavigation({ permissions: ['audit_log.view'] }, null);
    expect(groups.map((group) => group.title)).toEqual([undefined, 'Records']);
  });

  it('adds up the work behind a page and counts nothing it was not told', () => {
    const groups = adminNavigation({ permissions: ['reports.handle'] }, {
      reports: 2,
      support_requests: 1,
      disputes: null,
    } as Schema<'AdminQueueCounts'>);
    expect(groups[1]?.items).toEqual([{ href: '/admin/cases', label: 'Cases', count: 3 }]);
  });
});
