import { Checklist, ChecklistItem } from '@/components/ui/checklist';
import { DateTime } from '@/components/ui/date-time';
import { LinkButton, TextLink } from '@/components/ui/link';
import type { Schema } from '@/lib/api/types';
import { salePath, sellingListingStepPath } from '@/lib/routes';
import { listingSteps, stepOfSection } from './listing-steps.logic';
import { listingTimeline, type TimelineEntry, type TimelineSale } from './listing-timeline.logic';

const labels = Object.fromEntries(listingSteps.map((step) => [step.id, step.label]));

function EntryLink({ entry, listing }: { entry: TimelineEntry; listing: Schema<'SellerListing'> }) {
  if (entry.link === 'edit') {
    return (
      <LinkButton size="sm" variant="secondary" href={sellingListingStepPath(listing.id, 'review')}>
        Review and send back
      </LinkButton>
    );
  }
  if (entry.link === 'sale' && listing.settlement_id) {
    return (
      <LinkButton size="sm" href={salePath(listing.settlement_id, 'seller')}>
        Go to the sale
      </LinkButton>
    );
  }
  return null;
}

/** The life of a listing, from the draft to the handover, with what can be done now. */
export function ListingTimeline({
  listing,
  sale,
}: {
  listing: Schema<'SellerListing'>;
  sale: TimelineSale | null;
}) {
  return (
    <Checklist aria-label="What has happened and what comes next">
      {listingTimeline(listing, sale).map((entry) => (
        <ChecklistItem
          key={entry.id}
          state={entry.state}
          stateLabel={entry.stateLabel}
          title={entry.title}
          meta={entry.at && <DateTime value={entry.at} />}
          action={entry.link && <EntryLink entry={entry} listing={listing} />}
        >
          {(entry.text || entry.requests?.length) && (
            <>
              {entry.text && <p className="whitespace-pre-line">{entry.text}</p>}
              {entry.requests && entry.requests.length > 0 && (
                <dl className="mt-3 border-t border-mineral">
                  {entry.requests.map((request) => {
                    const step = stepOfSection(request.section);
                    return (
                      <div
                        key={`${request.section} ${request.message}`}
                        className="grid gap-x-6 gap-y-0.5 border-b border-mineral py-2.5 sm:grid-cols-[11rem_minmax(0,1fr)]"
                      >
                        <dt>
                          <TextLink href={sellingListingStepPath(listing.id, step)}>
                            {labels[step]}
                          </TextLink>
                        </dt>
                        <dd>{request.message}</dd>
                      </div>
                    );
                  })}
                </dl>
              )}
            </>
          )}
        </ChecklistItem>
      ))}
    </Checklist>
  );
}
