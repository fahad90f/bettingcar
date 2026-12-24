import 'server-only';

import type { Queue, QueueKey } from '@/components/admin/overview.logic';
import { isApiError, serverApi, unwrap } from '@/lib/api/server';
import type { ApiClient, Schema } from '@/lib/api/types';
import { formatLot } from '@/lib/format';
import { adminRecordPath, routes } from '@/lib/routes';

export interface NextInLine {
  label: string;
  href: string;
  /** When it arrived. */
  since: string | null;
}

type Reader = (api: ApiClient) => Promise<NextInLine | null>;

const one = { page_size: 1 } as const;

const firstCase =
  (type: Schema<'AdminCaseType'>): Reader =>
  async (api) => {
    const query = { type, status: 'open', ...one } as const;
    const { items } = await unwrap(api.GET('/v1/admin/cases', { params: { query } }));
    const [first] = items;
    return first
      ? {
          label: `Case ${first.case_number}`,
          href: adminRecordPath('case', first.id),
          since: first.created_at,
        }
      : null;
  };

/*
 * The first record of each queue whose list the API returns in the order it should be
 * worked. Lists that come newest first (drafts, approvals, payout destinations) cannot
 * say which has waited longest, so they have no entry here.
 */
const readers: Partial<Record<QueueKey, Reader>> = {
  seller_reviews: async (api) => {
    const query = { status: 'pending', ...one } as const;
    const { items } = await unwrap(api.GET('/v1/admin/seller-profiles', { params: { query } }));
    const [first] = items;
    return first
      ? {
          label: first.user.display_name,
          href: adminRecordPath('seller', first.user.id),
          since: first.submitted_at,
        }
      : null;
  },
  bidder_reviews: async (api) => {
    const query = { status: 'pending', ...one } as const;
    const { items } = await unwrap(api.GET('/v1/admin/bidder-profiles', { params: { query } }));
    const [first] = items;
    return first
      ? {
          label: first.user.display_name,
          href: adminRecordPath('bidder', first.user.id),
          since: first.submitted_at,
        }
      : null;
  },
  listing_reviews: async (api) => {
    const query = { status: 'submitted', ...one } as const;
    const { items } = await unwrap(api.GET('/v1/admin/listings', { params: { query } }));
    const [first] = items;
    return first
      ? {
          label: first.title,
          href: adminRecordPath('listing', first.id),
          since: first.submitted_at,
        }
      : null;
  },
  questions_to_moderate: async (api) => {
    const query = { status: 'pending', ...one } as const;
    const { items } = await unwrap(api.GET('/v1/admin/questions', { params: { query } }));
    const [first] = items;
    return first
      ? {
          label: `Question on ${formatLot(first.auction.lot_number)}`,
          href: routes.adminQuestions,
          since: first.asked_at,
        }
      : null;
  },
  reports: firstCase('report'),
  support_requests: firstCase('support_request'),
  suspicious_bidding: firstCase('suspicious_bidding'),
  disputes: firstCase('dispute'),
  default_reviews: firstCase('default_review'),
  settlement_exceptions: firstCase('settlement_exception'),
};

/** What to pick up first in each queue that has something in it. */
export async function readNextInLine(
  queues: readonly Queue[],
): Promise<ReadonlyMap<QueueKey, NextInLine>> {
  const api = await serverApi();
  const found = await Promise.all(
    queues.map(async ({ key, count }) => {
      const reader = readers[key];
      if (!reader || count === 0) return null;
      try {
        const next = await reader(api);
        return next ? ([key, next] as const) : null;
      } catch (error) {
        // The count is still right; only the pointer to the first record is missing.
        if (isApiError(error)) return null;
        throw error;
      }
    }),
  );
  return new Map(found.filter((entry) => entry !== null));
}
