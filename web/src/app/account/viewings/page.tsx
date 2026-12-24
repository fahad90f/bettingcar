import { AreaHeading } from '@/components/layout/area-heading';
import { DateTime } from '@/components/ui/date-time';
import { EmptyState } from '@/components/ui/empty-state';
import { TextLink } from '@/components/ui/link';
import { StatusLabel, type StatusTone } from '@/components/ui/status-label';
import { serverApi, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { formatLot, lotPath } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';
import { requireUser } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Viewings',
  path: routes.accountViewings,
  noindex: true,
});

const statuses: Record<Schema<'ViewingRequestStatus'>, { tone: StatusTone; label: string }> = {
  requested: { tone: 'attention', label: 'Waiting for the seller' },
  confirmed: { tone: 'positive', label: 'Confirmed' },
  declined: { tone: 'inactive', label: 'Declined' },
  cancelled: { tone: 'inactive', label: 'Cancelled' },
};

export default async function ViewingsPage() {
  await requireUser();
  const api = await serverApi();
  const { items } = await unwrap(
    api.GET('/v1/me/viewing-requests', { params: { query: { page: 1, page_size: 60 } } }),
  );
  return (
    <>
      <AreaHeading title="Viewings" lead="Requests to see a car before its auction closes." />
      {items.length === 0 ? (
        <EmptyState title="No viewing requests">
          Where a seller offers viewings, you can request one from the lot page.
        </EmptyState>
      ) : (
        <ul className="border-t border-mineral">
          {items.map((request) => (
            <li key={request.id} className="border-b border-mineral py-5">
              <div className="flex flex-wrap items-baseline justify-between gap-3">
                <TextLink href={lotPath(request.lot.slug)} className="font-semibold">
                  {request.lot.title}, {formatLot(request.lot.lot_number)}
                </TextLink>
                <StatusLabel tone={statuses[request.status].tone}>
                  {statuses[request.status].label}
                </StatusLabel>
              </div>
              <p className="mt-1 text-small text-graphite">
                Asked for {request.preferred_window}, on{' '}
                <DateTime value={request.created_at} format="date" />
              </p>
              {request.response_note && (
                <p className="mt-3 border-l-2 border-mineral pl-4">{request.response_note}</p>
              )}
            </li>
          ))}
        </ul>
      )}
    </>
  );
}
