/*
 * What a catalogue card says about a lot: the status in words, what its price is, and
 * when the thing that matters next happens. A final offer on an unsold lot is never
 * called a sale price.
 */
import type { StatusTone } from '@/components/ui/status-label';
import type { Schema } from '@/lib/api/types';

export type LotCardData = Schema<'LotCard'>;

export interface LotStatus {
  tone: StatusTone;
  label: string;
}

export function lotStatus(lot: Pick<LotCardData, 'phase' | 'result'>): LotStatus {
  switch (lot.phase) {
    case 'upcoming':
      return { tone: 'neutral', label: 'Upcoming' };
    case 'live':
      return { tone: 'positive', label: 'Live' };
    case 'confirming':
      return { tone: 'attention', label: 'Confirming result' };
    case 'cancelled':
      return { tone: 'inactive', label: 'Cancelled' };
    case 'closed':
      return lot.result === 'sold'
        ? { tone: 'inactive', label: 'Sold' }
        : { tone: 'inactive', label: 'Not sold' };
  }
}

const priceLabels: Record<Schema<'DisplayPrice'>['kind'], string> = {
  current_bid: 'Current bid',
  opening_bid: 'Opening bid',
  sold_for: 'Sold for',
  final_offer: 'Final offer',
  no_bids: 'Bids',
};

export function priceLabel(price: Schema<'DisplayPrice'>): string {
  return priceLabels[price.kind];
}

export type LotTiming =
  | { kind: 'countdown'; label: string; at: string }
  | { kind: 'date'; label: string; at: string }
  | { kind: 'text'; label: string; text: string };

export function lotTiming(
  lot: Pick<LotCardData, 'phase' | 'starts_at' | 'ends_at' | 'closed_at'>,
): LotTiming {
  switch (lot.phase) {
    case 'upcoming':
      return { kind: 'date', label: 'Opens', at: lot.starts_at };
    case 'live':
      return { kind: 'countdown', label: 'Time left', at: lot.ends_at };
    case 'confirming':
      return { kind: 'text', label: 'Time left', text: 'Confirming' };
    case 'closed':
    case 'cancelled':
      return {
        kind: 'date',
        label: lot.phase === 'closed' ? 'Closed' : 'Cancelled',
        at: lot.closed_at ?? lot.ends_at,
      };
  }
}

/** The reserve in the public's words, or null where saying nothing is clearer. */
export function reserveNote(
  lot: Pick<LotCardData, 'reserve_status' | 'bid_count' | 'phase'>,
): string | null {
  if (lot.phase === 'cancelled') return null;
  switch (lot.reserve_status) {
    case 'no_reserve':
      return 'No reserve';
    case 'reserve_met':
      return 'Reserve met';
    case 'reserve_not_met':
      return lot.bid_count === 0 ? 'Has a reserve' : 'Reserve not met';
  }
}
