import { adminAccess } from '@/components/admin/access';
import { discrepancyLabels } from '@/components/admin/labels';
import { pageNumber, type SearchParams } from '@/components/admin/list-query.logic';
import { RecordList } from '@/components/admin/record-list';
import { RecordStatus } from '@/components/admin/record-status';
import { ReconcileSettlement } from '@/components/admin/settlement-actions';
import { Since } from '@/components/admin/since';
import { humanise } from '@/components/admin/status';
import { AreaHeading } from '@/components/layout/area-heading';
import type { DataTableColumn } from '@/components/ui/data-table';
import { TextLink } from '@/components/ui/link';
import { Money } from '@/components/ui/money';
import { serverApi, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { formatLot } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { adminRecordPath, routes, withQuery } from '@/lib/routes';
import { requireStaff } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Reconciliation',
  path: routes.adminReconciliation,
  noindex: true,
});

const columns: readonly DataTableColumn<Schema<'AdminPaymentDiscrepancy'>>[] = [
  {
    id: 'sale',
    header: 'Sale',
    lead: true,
    cell: ({ auction, order }) => (
      <span className="inline-flex min-w-0 flex-col">
        <TextLink
          href={adminRecordPath('settlement', order.settlement_id)}
          className="self-start tabular"
        >
          {formatLot(auction.lot_number)}
        </TextLink>
        <span className="text-small text-graphite">{auction.title}</span>
      </span>
    ),
  },
  {
    id: 'difference',
    header: 'Difference',
    cell: ({ kind, detail }) => (
      <span className="inline-flex flex-col">
        <span>{discrepancyLabels[kind]}</span>
        <span className="max-w-prose text-small text-graphite">{detail}</span>
      </span>
    ),
  },
  {
    id: 'ours',
    header: 'Our record',
    cell: ({ order }) => (
      <span className="inline-flex flex-col max-md:items-end">
        <RecordStatus kind="payment_order" value={order.status} />
        <span className="text-small text-graphite">
          <Money value={order.amount} />
        </span>
      </span>
    ),
  },
  {
    id: 'theirs',
    header: 'The provider’s',
    cell: ({ provider_status: status }) =>
      status ? humanise(status) : <span className="text-graphite">It has never answered</span>,
  },
  { id: 'since', header: 'Found', cell: (row) => <Since value={row.detected_at} /> },
  {
    id: 'compare',
    header: 'Compare again',
    cell: ({ auction, order }) => (
      <ReconcileSettlement
        settlementId={order.settlement_id}
        label="Compare"
        labelFor={`Compare the payments of ${formatLot(auction.lot_number)} with the provider`}
      />
    ),
  },
];

export default async function ReconciliationPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  await requireStaff(...adminAccess.reconciliation);
  const query = await searchParams;
  const api = await serverApi();
  const list = await unwrap(
    api.GET('/v1/admin/payments/reconciliation', {
      params: { query: { page: pageNumber(query) } },
    }),
  );
  return (
    <>
      <AreaHeading
        title="Reconciliation"
        lead={
          <>
            Payments on which the provider’s record and ours disagree. One leaves the list only when
            a later comparison finds that the two agree. Each has a{' '}
            <TextLink href={withQuery(routes.adminCases, { type: 'settlement_exception' })}>
              case
            </TextLink>
            , where it is decided what to do.
          </>
        }
      />
      <RecordList
        caption="Differences"
        noun="difference"
        order="Longest-standing first"
        columns={columns}
        list={list}
        rowKey={({ order }) => order.id}
        pathname={routes.adminReconciliation}
        searchParams={query}
        empty={{
          title: 'The two records agree',
          text: 'Our payment orders are compared with the provider’s record regularly. Anything that differs appears here.',
        }}
      />
    </>
  );
}
