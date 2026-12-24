import type { StatusTone } from '@/components/ui/status-label';
import type { Schema } from '@/lib/api/types';

/** Where a person stands on a lot they have bid on. */
export const bidStanding: Record<Schema<'MyBidStanding'>, { tone: StatusTone; label: string }> = {
  leading: { tone: 'positive', label: 'You’re leading' },
  outbid: { tone: 'attention', label: 'You’ve been outbid' },
  won: { tone: 'positive', label: 'You won' },
  lost: { tone: 'inactive', label: 'Not won' },
  closed_unsold: { tone: 'inactive', label: 'Not sold' },
  cancelled: { tone: 'inactive', label: 'Auction cancelled' },
};
