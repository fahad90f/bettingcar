import { adminAccess } from '@/components/admin/access';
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
import { statusOptions } from '@/components/admin/status';
import { AreaHeading } from '@/components/layout/area-heading';
import type { DataTableColumn } from '@/components/ui/data-table';
import { DateTime } from '@/components/ui/date-time';
import { TextLink } from '@/components/ui/link';
import { Money } from '@/components/ui/money';
import { serverApi, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { formatCount, formatLot } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { adminRecordPath, routes } from '@/lib/routes';
import { requireStaff } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Settlements',
  path: routes.adminSettlements,
  noindex: true,
});

type Settlement = Schema<'AdminSettlementSummary'>;

const statuses = [
  'awaiting_payment',
  'payment_pending',
  'paid',
  'in_handover',
  'completed',
  'default_review',
  'disputed',
  'cancelled',
  'refunded',
] as const;
const payouts = ['not_due', 'due', 'held', 'released'] as const;

const columns: readonly DataTableColumn<Settlement>[] = [
  {
    id: 'lot',
    header: 'Sale',
    lead: true,
    cell: (sale) => (
      <span className="inline-flex min-w-0 flex-col">
        <TextLink href={adminRecordPath('settlement', sale.id)} className="tabular">
          {formatLot(sale.auction.lot_number)}
        </TextLink>
        <span className="text-small text-graphite">{sale.auction.title}</span>
      </span>
    ),
  },
  {
    id: 'parties',
    header: 'Buyer and seller',
    cell: (sale) => (
      <span className="inline-flex flex-col">
        <span>{sale.buyer.display_name}</span>
        <span className="text-small text-graphite">from {sale.seller.display_name}</span>
      </span>
    ),
  },
  {
    id: 'status',
    header: 'Status',
    cell: (sale) => (
      <span className="inline-flex flex-col max-md:items-end">
        <RecordStatus kind="settlement" value={sale.status} />
        {sale.open_cases > 0 && (
          <span className="text-small text-graphite">
            {formatCount(sale.open_cases, 'open case')}
          </span>
        )}
      </span>
    ),
  },
  {
    id: 'total',
    header: 'Buyer pays',
    numeric: true,
    cell: (sale) => <Money value={sale.buyer_total} />,
  },
  {
    id: 'payment',
    header: 'Payment',
    cell: (sale) => (
      <span className="inline-flex flex-col">
        <span className="text-small text-graphite">{sale.paid_at ? 'Confirmed' : 'Due by'}</span>
        <DateTime value={sale.paid_at ?? sale.payment_due_at} hideWeekday />
      </span>
    ),
  },
  {
    id: 'payout',
    header: 'Payout to the seller',
    cell: (sale) => (
      <span className="inline-flex flex-col max-md:items-end">
        <RecordStatus kind="payout" value={sale.payout_status} />
        <span className="text-small text-graphite">
          <Money value={sale.seller_net_proceeds} />
        </span>
      </span>
    ),
  },
];

export default async function SettlementsPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  await requireStaff(...adminAccess.settlements);
  const query = await searchParams;
  const status = choice(query, 'status', statuses, ALL);
  const payout = choice(query, 'payout', payouts, ALL);
  const api = await serverApi();
  const list = await unwrap(
    api.GET('/v1/admin/settlements', {
      params: {
        query: {
          status: status === ALL ? undefined : status,
          payout_status: payout === ALL ? undefined : payout,
          q: searchText(query),
          page: pageNumber(query),
        },
      },
    }),
  );
  return (
    <>
      <AreaHeading
        title="Settlements"
        lead="One for every lot that sold: the payment, the handover and the seller’s payout."
      />
      <ListToolbar
        filters={[
          {
            name: 'status',
            label: 'Status',
            fallback: ALL,
            options: [{ value: ALL, label: 'Every status' }, ...statusOptions('settlement')],
          },
          {
            name: 'payout',
            label: 'Payout',
            fallback: ALL,
            options: [{ value: ALL, label: 'Every payout' }, ...statusOptions('payout')],
          },
        ]}
        search={{ label: 'Search', placeholder: 'Lot, invoice number, name or email' }}
      />
      <RecordList
        caption="Settlements"
        noun="settlement"
        order="Earliest payment deadline first"
        columns={columns}
        list={list}
        rowKey={(sale) => sale.id}
        pathname={routes.adminSettlements}
        searchParams={query}
        empty={{
          title: 'No settlement matches',
          text: 'A settlement is opened by itself when a lot closes with a winning bid.',
        }}
      />
    </>
  );
}
