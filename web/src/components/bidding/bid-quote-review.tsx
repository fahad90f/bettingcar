import { DateTime } from '@/components/ui/date-time';
import { TextLink } from '@/components/ui/link';
import { formatDistance, formatLot } from '@/lib/format';
import { legalPath } from '@/lib/routes';
import type { BidQuote } from './bid-flow.logic';
import { CostSummary } from './cost-summary';

export interface BidQuoteReviewProps {
  /** The server's quote: exactly what the buyer is asked to confirm. */
  quote: BidQuote;
  /** Where the vehicle is and what its odometer reads, when the page knows. */
  city?: string | null | undefined;
  mileageKm?: number | null | undefined;
}

/**
 * The quote, set out for a decision: the vehicle and its lot number, the exact bid,
 * the buyer fee, known taxes and the total, the costs outside that total, the terms
 * the bid is bound to, and when the quote runs out. It only shows; the button that
 * acts on it belongs to the dialog.
 */
export function BidQuoteReview({ quote, city, mileageKm }: BidQuoteReviewProps) {
  const { lot, terms, fee_schedule: schedule } = quote;
  const facts = [
    city,
    mileageKm === null || mileageKm === undefined ? null : formatDistance(mileageKm),
  ]
    .filter(Boolean)
    .join(' · ');

  return (
    <div>
      <div className="border-b border-mineral pb-4">
        <p className="eyebrow text-graphite tabular">{formatLot(lot.lot_number)}</p>
        <p className="mt-1 font-serif text-title-3 font-semibold text-ink">{lot.title}</p>
        {facts && <p className="mt-0.5 text-small text-graphite tabular">{facts}</p>}
      </div>

      <CostSummary
        costs={quote}
        bidLabel="Your bid"
        density="comfortable"
        emphasiseBid
        className="pt-4"
      />

      <dl className="mt-5 flex flex-col gap-2 border-t border-mineral pt-4 text-small">
        <div>
          <dt className="font-medium text-ink">Terms</dt>
          <dd className="text-graphite">
            <TextLink href={legalPath(terms.kind, terms.version)} external>
              {terms.title}, version {terms.version}
            </TextLink>
            {terms.needs_legal_review && (
              <span className="block">Draft text that has not been approved by counsel.</span>
            )}
          </dd>
        </div>
        <div>
          <dt className="font-medium text-ink">Fees</dt>
          <dd className="text-graphite">
            {schedule.label}, version {schedule.version}
            {schedule.is_sample && (
              <span className="block">
                Sample rates for this demonstration, not a commercial offer.
              </span>
            )}
          </dd>
        </div>
        <div>
          <dt className="font-medium text-ink">Valid until</dt>
          <dd className="text-graphite">
            <DateTime value={quote.expires_at} format="time" seconds />. After that the costs are
            confirmed again before you can bid.
          </dd>
        </div>
      </dl>
    </div>
  );
}
