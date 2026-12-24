import { parsePage, type SearchParams } from '@/components/catalogue/catalogue-query.logic';
import { AreaHeading } from '@/components/layout/area-heading';
import { listingTitle } from '@/components/selling/listing-status.logic';
import { getListingIfOwn } from '@/components/selling/seller-data';
import { ViewingResponse } from '@/components/selling/viewing-response';
import { DateTime } from '@/components/ui/date-time';
import { EmptyState } from '@/components/ui/empty-state';
import { TextLink } from '@/components/ui/link';
import { Pagination } from '@/components/ui/pagination';
import { StatusLabel, type StatusTone } from '@/components/ui/status-label';
import { serverApi, unwrapOrNotFound } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { formatLot } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import {
  lotPath,
  routes,
  sellingListingPath,
  sellingListingStepPath,
  sellingListingViewingsPath,
} from '@/lib/routes';
import { requireUser } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Viewing requests',
  path: routes.sellingListings,
  noindex: true,
});

const statuses: Record<Schema<'ViewingRequestStatus'>, { tone: StatusTone; label: string }> = {
  requested: { tone: 'attention', label: 'Waiting for you' },
  confirmed: { tone: 'positive', label: 'Confirmed' },
  declined: { tone: 'inactive', label: 'Declined' },
  cancelled: { tone: 'inactive', label: 'Cancelled' },
};

function Request({ request }: { request: Schema<'SellerViewingRequest'> }) {
  const status = statuses[request.status];
  return (
    <li className="border-b border-mineral py-6">
      <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
        <p className="font-medium break-words">{request.preferred_window}</p>
        <StatusLabel tone={status.tone}>{status.label}</StatusLabel>
      </div>
      <p className="mt-1 text-small text-graphite">
        {request.requested_by} asked on <DateTime value={request.created_at} hideWeekday />
      </p>
      {request.message && (
        <p className="mt-3 max-w-2xl break-words whitespace-pre-line">{request.message}</p>
      )}
      {request.response_note && (
        <div className="mt-4 border-l-2 border-control pl-4">
          <p className="max-w-2xl break-words whitespace-pre-line">{request.response_note}</p>
          <p className="mt-1 text-small text-graphite">
            Your reply
            {request.responded_at && (
              <>
                {' · '}
                <DateTime value={request.responded_at} hideWeekday />
              </>
            )}
          </p>
        </div>
      )}
      {request.status === 'requested' && (
        <div className="mt-4 flex flex-wrap gap-3">
          <ViewingResponse
            requestId={request.id}
            reply="confirmed"
            subject={request.requested_by}
          />
          <ViewingResponse requestId={request.id} reply="declined" subject={request.requested_by} />
        </div>
      )}
      {request.status === 'confirmed' && (
        <div className="mt-4">
          <ViewingResponse
            requestId={request.id}
            reply="cancelled"
            subject={request.requested_by}
          />
        </div>
      )}
    </li>
  );
}

export default async function ViewingRequestsPage({
  params,
  searchParams,
}: {
  params: Promise<{ id: string }>;
  searchParams: Promise<SearchParams>;
}) {
  await requireUser();
  const [{ id }, query] = await Promise.all([params, searchParams]);
  const api = await serverApi();
  const [requests, listing] = await Promise.all([
    unwrapOrNotFound(
      api.GET('/v1/seller/listings/{id}/viewing-requests', {
        params: { path: { id }, query: { page: parsePage(query), page_size: 20 } },
      }),
    ),
    getListingIfOwn(id),
  ]);
  const lot = listing?.auction?.lot ?? requests.items[0]?.lot;
  return (
    <>
      <AreaHeading
        breadcrumbs={
          listing
            ? [
                { label: 'Listings', href: routes.sellingListings },
                { label: listingTitle(listing), href: sellingListingPath(id) },
                { label: 'Viewing requests' },
              ]
            : undefined
        }
        title="Viewing requests"
        lead="You decide on each. Agree when and where to meet in your reply: only the person who asked, you and staff can read it."
      />
      {lot && (
        <p className="-mt-3 mb-6 text-small">
          <TextLink href={lotPath(lot.slug)}>
            {lot.title}, {formatLot(lot.lot_number)}
          </TextLink>
        </p>
      )}
      {requests.items.length > 0 ? (
        <ul aria-label="Requests to see this car" className="border-t border-mineral">
          {requests.items.map((request) => (
            <Request key={request.id} request={request} />
          ))}
        </ul>
      ) : (
        <EmptyState title="No viewing requests yet">
          {listing && !listing.collection.viewing_available ? (
            <>
              This listing does not offer viewings. See{' '}
              <TextLink href={sellingListingStepPath(id, 'collection')}>
                Collection and viewing
              </TextLink>
              .
            </>
          ) : !listing ? (
            'Requests to see this car appear here.'
          ) : listing.auction ? (
            'New requests arrive here, and we notify you of each.'
          ) : (
            'Approved bidders can ask once the auction is published.'
          )}
        </EmptyState>
      )}
      <Pagination
        page={requests.page.page}
        totalPages={requests.page.total_pages}
        pathname={sellingListingViewingsPath(id)}
        searchParams={query}
        label="Viewing requests"
        className="mt-10"
      />
    </>
  );
}
