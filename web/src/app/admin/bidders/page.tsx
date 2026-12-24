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
import { Money } from '@/components/ui/money';
import { serverApi, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { UNKNOWN } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { adminRecordPath, routes } from '@/lib/routes';
import { requireStaff } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Bidders',
  path: routes.adminBidders,
  noindex: true,
});

const statuses = ['pending', 'approved', 'rejected', 'suspended', ALL] as const;

const columns: readonly DataTableColumn<Schema<'AdminBidderProfileSummary'>>[] = [
  {
    id: 'bidder',
    header: 'Bidder',
    lead: true,
    cell: ({ user, legal_name }) => (
      <span className="inline-flex flex-col">
        <TextLink href={adminRecordPath('bidder', user.id)}>
          {legal_name ?? user.display_name}
        </TextLink>
        <Email address={user.email} />
      </span>
    ),
  },
  { id: 'city', header: 'City', cell: (bidder) => bidder.city ?? UNKNOWN },
  {
    id: 'status',
    header: 'Status',
    cell: (bidder) => <RecordStatus kind="bidder" value={bidder.status} />,
  },
  {
    id: 'limit',
    header: 'Bid limit',
    numeric: true,
    cell: (bidder) =>
      bidder.status === 'approved' ? (
        <Money value={bidder.bid_limit} fallback="No limit" />
      ) : (
        <span className="text-graphite">Cannot bid</span>
      ),
  },
  {
    id: 'submitted',
    header: 'Submitted',
    cell: (bidder) => <Since value={bidder.submitted_at} />,
  },
];

export default async function BiddersPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  await requireStaff(...adminAccess.bidders);
  const query = await searchParams;
  const status = choice(query, 'status', statuses, 'pending');
  const q = searchText(query);
  const api = await serverApi();
  const list = await unwrap(
    api.GET('/v1/admin/bidder-profiles', {
      params: {
        query: {
          status: status === ALL ? undefined : status,
          q: q || undefined,
          page: pageNumber(query),
        },
      },
    }),
  );

  return (
    <>
      <AreaHeading
        title="Bidders"
        lead="Only an account whose bidder profile has been approved can bid."
      />
      <ListToolbar
        filters={[
          {
            name: 'status',
            label: 'Show',
            fallback: 'pending',
            options: [
              ...statusOptions('bidder', ['draft']),
              { value: ALL, label: 'Every submitted profile' },
            ],
          },
        ]}
        search={{ label: 'Search', placeholder: 'Name or email' }}
      />
      <RecordList
        caption="Bidder profiles"
        noun="bidder"
        order={status === 'pending' ? 'Oldest first' : 'Newest first'}
        columns={columns}
        list={list}
        rowKey={(bidder) => bidder.user.id}
        pathname={routes.adminBidders}
        searchParams={query}
        empty={{
          title: status === 'pending' && !q ? 'No bidder is waiting' : 'No bidder matches',
          text:
            status === 'pending' && !q
              ? 'New applications appear here as soon as they are submitted.'
              : 'Try another status or a shorter search.',
        }}
      />
    </>
  );
}
