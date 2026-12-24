import { TextLink } from '@/components/ui/link';
import { StatusLabel } from '@/components/ui/status-label';
import { VehicleImage } from '@/components/ui/vehicle-image';
import { formatCount, formatLot } from '@/lib/format';
import {
  lotPath,
  salePath,
  sellingListingPath,
  sellingListingQuestionsPath,
  sellingListingViewingsPath,
} from '@/lib/routes';
import { listingState, listingTitle, type ListingSummary } from './listing-status.logic';

/** The seller's listings, each with where it stands and what happens next. */
export function ListingRows({
  listings,
  label,
}: {
  listings: readonly ListingSummary[];
  label: string;
}) {
  return (
    <ul aria-label={label} className="border-t border-mineral">
      {listings.map((listing) => {
        const state = listingState(listing);
        const { auction } = listing;
        return (
          <li
            key={listing.id}
            className="grid grid-cols-[6rem_1fr] gap-4 border-b border-mineral py-5 sm:grid-cols-[8rem_1fr]"
          >
            <VehicleImage
              image={listing.cover}
              ratio="4:3"
              sizes="8rem"
              alt=""
              illustrativeLabel="top"
            />
            <div className="min-w-0">
              <div className="flex flex-col gap-x-4 gap-y-1 sm:flex-row sm:items-baseline sm:justify-between">
                <TextLink href={sellingListingPath(listing.id)} className="font-semibold">
                  {listingTitle(listing)}
                </TextLink>
                <StatusLabel tone={state.tone}>{state.label}</StatusLabel>
              </div>
              <p className="mt-1 text-small text-graphite">{state.next}</p>
              {(auction || listing.settlement_id) && (
                <p className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-small">
                  {auction && (
                    <TextLink href={lotPath(auction.lot.slug)}>
                      {formatLot(auction.lot.lot_number)}
                    </TextLink>
                  )}
                  {auction && auction.pending_questions > 0 && (
                    <TextLink href={sellingListingQuestionsPath(listing.id)}>
                      {formatCount(auction.pending_questions, 'question')} to answer
                    </TextLink>
                  )}
                  {auction && auction.open_viewing_requests > 0 && (
                    <TextLink href={sellingListingViewingsPath(listing.id)}>
                      {formatCount(auction.open_viewing_requests, 'viewing request')}
                    </TextLink>
                  )}
                  {listing.settlement_id && (
                    <TextLink href={salePath(listing.settlement_id, 'seller')}>
                      Go to the sale
                    </TextLink>
                  )}
                </p>
              )}
            </div>
          </li>
        );
      })}
    </ul>
  );
}
