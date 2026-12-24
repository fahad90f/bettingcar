import { adminAccess } from '@/components/admin/access';
import { Email } from '@/components/admin/email';
import {
  ALL,
  choice,
  pageNumber,
  searchText,
  type SearchParams,
} from '@/components/admin/list-query.logic';
import { ListToolbar } from '@/components/admin/list-toolbar';
import { RecordList } from '@/components/admin/record-list';
import { RecordStatus } from '@/components/admin/record-status';
import { Since } from '@/components/admin/since';
import { statusOptions } from '@/components/admin/status';
import { AreaHeading } from '@/components/layout/area-heading';
import type { DataTableColumn } from '@/components/ui/data-table';
import { TextLink } from '@/components/ui/link';
import { serverApi, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { formatCount, formatDistance, formatLot } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { can } from '@/lib/permissions';
import { adminRecordPath, routes } from '@/lib/routes';
import { requireStaff } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Listings',
  path: routes.adminListings,
  noindex: true,
});

const statuses = [
  'submitted',
  'changes_requested',
  'approved',
  'in_auction',
  'completed',
  'withdrawn',
  'rejected',
  'cancelled',
  ALL,
] as const;

const columns: readonly DataTableColumn<Schema<'AdminListingSummary'>>[] = [
  {
    id: 'vehicle',
    header: 'Vehicle',
    lead: true,
    cell: (listing) => (
      <span className="inline-flex flex-col">
        <TextLink href={adminRecordPath('listing', listing.id)}>{listing.title}</TextLink>
        <span className="text-small text-graphite">
          {formatDistance(listing.mileage_km)}
          {listing.pickup_city && `, ${listing.pickup_city}`}
          {listing.lot_number !== null && `, ${formatLot(listing.lot_number)}`}
        </span>
      </span>
    ),
  },
  {
    id: 'seller',
    header: 'Seller',
    cell: ({ seller }) => (
      <span className="inline-flex flex-col">
        {seller.display_name}
        <Email address={seller.email} />
      </span>
    ),
  },
  {
    id: 'status',
    header: 'Status',
    cell: (listing) => <RecordStatus kind="listing" value={listing.status} />,
  },
  {
    id: 'attention',
    header: 'To look at',
    cell: (listing) => {
      const notes = [
        listing.duplicate_vehicle ? 'Same vehicle on another listing' : null,
        listing.media_awaiting_redaction_review > 0
          ? `${formatCount(listing.media_awaiting_redaction_review, 'photograph')} to check`
          : null,
        listing.revision > 1 ? `Submitted ${listing.revision} times` : null,
      ].filter((note) => note !== null);
      return notes.length > 0 ? (
        <span className="inline-flex flex-col text-small">
          {notes.map((note) => (
            <span key={note}>{note}</span>
          ))}
        </span>
      ) : (
        <span className="text-small text-graphite">Nothing in particular</span>
      );
    },
  },
  {
    id: 'submitted',
    header: 'Submitted',
    cell: (listing) => <Since value={listing.submitted_at} />,
  },
];

export default async function ListingsPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  const session = await requireStaff(...adminAccess.listings);
  const query = await searchParams;
  // Reviewers start from their queue; the others look listings up.
  const fallback = can(session, 'listings.review')
    ? 'submitted'
    : can(session, 'auctions.manage')
      ? 'approved'
      : ALL;
  const status = choice(query, 'status', statuses, fallback);
  const q = searchText(query);
  const api = await serverApi();
  const list = await unwrap(
    api.GET('/v1/admin/listings', {
      params: {
        query: {
          status: status === ALL ? undefined : status,
          q: q || undefined,
          page: pageNumber(query),
        },
      },
    }),
  );
  const queue = status === 'submitted' && !q;

  return (
    <>
      <AreaHeading
        title="Listings"
        lead="One listing is one seller’s submission of one vehicle. An auction can be drafted once a listing has been approved."
      />
      <ListToolbar
        filters={[
          {
            name: 'status',
            label: 'Show',
            fallback,
            options: [
              ...statusOptions('listing', ['draft']),
              { value: ALL, label: 'Every submitted listing' },
            ],
          },
        ]}
        search={{ label: 'Search', placeholder: 'Make, model, seller or email' }}
      />
      <RecordList
        caption="Listings"
        noun="listing"
        order={status === 'submitted' ? 'Oldest first' : 'Last changed first'}
        columns={columns}
        list={list}
        rowKey={(listing) => listing.id}
        pathname={routes.adminListings}
        searchParams={query}
        empty={{
          title: queue ? 'No listing is waiting' : 'No listing matches',
          text: queue
            ? 'New submissions appear here as soon as sellers send them.'
            : 'Try another status or a shorter search.',
        }}
      />
    </>
  );
}
