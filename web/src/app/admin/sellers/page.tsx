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
import { sellerTypeLabels } from '@/components/lot/labels';
import type { DataTableColumn } from '@/components/ui/data-table';
import { TextLink } from '@/components/ui/link';
import { serverApi, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { UNKNOWN } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { adminRecordPath, routes } from '@/lib/routes';
import { requireStaff } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Sellers',
  path: routes.adminSellers,
  noindex: true,
});

const statuses = ['pending', 'verified', 'rejected', 'suspended', ALL] as const;

const columns: readonly DataTableColumn<Schema<'AdminSellerProfileSummary'>>[] = [
  {
    id: 'seller',
    header: 'Seller',
    lead: true,
    cell: ({ user, legal_name, business_name }) => (
      <span className="inline-flex flex-col">
        <TextLink href={adminRecordPath('seller', user.id)}>
          {business_name ?? legal_name ?? user.display_name}
        </TextLink>
        <Email address={user.email} />
      </span>
    ),
  },
  { id: 'type', header: 'Type', cell: (seller) => sellerTypeLabels[seller.seller_type] },
  { id: 'city', header: 'City', cell: (seller) => seller.city ?? UNKNOWN },
  {
    id: 'status',
    header: 'Status',
    cell: (seller) => <RecordStatus kind="seller" value={seller.status} />,
  },
  {
    id: 'submitted',
    header: 'Submitted',
    cell: (seller) => <Since value={seller.submitted_at} />,
  },
];

export default async function SellersPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  await requireStaff(...adminAccess.sellers);
  const query = await searchParams;
  const status = choice(query, 'status', statuses, 'pending');
  const q = searchText(query);
  const api = await serverApi();
  const list = await unwrap(
    api.GET('/v1/admin/seller-profiles', {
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
        title="Sellers"
        lead="A seller’s listings can be approved only once the seller has been verified."
      />
      <ListToolbar
        filters={[
          {
            name: 'status',
            label: 'Show',
            fallback: 'pending',
            options: [
              ...statusOptions('seller', ['draft']),
              { value: ALL, label: 'Every submitted profile' },
            ],
          },
        ]}
        search={{ label: 'Search', placeholder: 'Name, business or email' }}
      />
      <RecordList
        caption="Seller profiles"
        noun="seller"
        order={status === 'pending' ? 'Oldest first' : 'Newest first'}
        columns={columns}
        list={list}
        rowKey={(seller) => seller.user.id}
        pathname={routes.adminSellers}
        searchParams={query}
        empty={{
          title: status === 'pending' && !q ? 'No seller is waiting' : 'No seller matches',
          text:
            status === 'pending' && !q
              ? 'New profiles appear here as soon as sellers submit them.'
              : 'Try another status or a shorter search.',
        }}
      />
    </>
  );
}
