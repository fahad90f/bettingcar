import { adminAccess } from '@/components/admin/access';
import {
  ALL,
  choice,
  pageNumber,
  searchText,
  type SearchParams,
} from '@/components/admin/list-query.logic';
import { ListToolbar } from '@/components/admin/list-toolbar';
import { LotRef } from '@/components/admin/lot-ref';
import { RecordList } from '@/components/admin/record-list';
import { RecordStatus } from '@/components/admin/record-status';
import { statusOptions } from '@/components/admin/status';
import { Withheld } from '@/components/admin/withheld';
import { AreaHeading } from '@/components/layout/area-heading';
import type { DataTableColumn } from '@/components/ui/data-table';
import { DateTime } from '@/components/ui/date-time';
import { LinkButton } from '@/components/ui/link';
import { Money } from '@/components/ui/money';
import { serverApi, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { formatCount } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { can } from '@/lib/permissions';
import { routes } from '@/lib/routes';
import { requireStaff } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Auctions',
  path: routes.adminAuctions,
  noindex: true,
});

const statuses = ['draft', 'scheduled', 'live', 'closed', 'cancelled', ALL] as const;

const columns: readonly DataTableColumn<Schema<'AdminAuctionSummary'>>[] = [
  { id: 'lot', header: 'Lot', lead: true, cell: (auction) => <LotRef auction={auction} /> },
  {
    id: 'status',
    header: 'Status',
    cell: (auction) => (
      <span className="inline-flex flex-col">
        {auction.phase === 'confirming' ? (
          <span className="text-small font-medium">Confirming the result</span>
        ) : auction.status === 'closed' && auction.result ? (
          <RecordStatus kind="result" value={auction.result} />
        ) : (
          <RecordStatus kind="auction" value={auction.status} />
        )}
        {auction.pending_cancellation && (
          <span className="text-small text-graphite">Cancellation requested</span>
        )}
        {auction.open_flags > 0 && (
          <span className="text-small text-graphite">
            {formatCount(auction.open_flags, 'flag')} to review
          </span>
        )}
        {auction.featured_rank !== null && (
          <span className="text-small text-graphite">Featured, rank {auction.featured_rank}</span>
        )}
      </span>
    ),
  },
  {
    id: 'bid',
    header: 'Highest bid',
    numeric: true,
    cell: (auction) => (
      <span className="inline-flex flex-col md:items-end">
        <Money value={auction.current_bid} fallback="No bids" />
        <span className="text-small text-graphite">
          {auction.bid_count > 0 ? (
            formatCount(auction.bid_count, 'bid')
          ) : (
            <>
              Opens at <Money value={auction.opening_bid} />
            </>
          )}
        </span>
      </span>
    ),
  },
  {
    id: 'reserve',
    header: 'Reserve',
    numeric: true,
    cell: (auction) =>
      auction.reserve_status === 'no_reserve' ? (
        'No reserve'
      ) : (
        <span className="inline-flex flex-col md:items-end">
          {auction.withheld.includes('reserve') ? <Withheld /> : <Money value={auction.reserve} />}
          {auction.bid_count > 0 && (
            <span className="text-small text-graphite">
              {auction.reserve_status === 'reserve_met' ? 'Met' : 'Not met'}
            </span>
          )}
        </span>
      ),
  },
  {
    id: 'ends',
    header: 'Ends',
    className: 'md:w-44',
    cell: (auction) => (
      <span className="inline-flex flex-col">
        <DateTime value={auction.ends_at} hideWeekday />
        <span className="text-small text-graphite">
          Opens <DateTime value={auction.starts_at} hideWeekday />
        </span>
        {auction.extension_count > 0 && (
          <span className="text-small text-graphite">
            Extended {formatCount(auction.extension_count, 'time')}
          </span>
        )}
      </span>
    ),
  },
];

export default async function AuctionsPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  const session = await requireStaff(...adminAccess.auctions);
  const query = await searchParams;
  const status = choice(query, 'status', statuses, ALL);
  const q = searchText(query);
  const api = await serverApi();
  const list = await unwrap(
    api.GET('/v1/admin/auctions', {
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
        title="Auctions"
        lead="Draft an auction, publish it, watch it. Once a lot is published nobody can change its bids, its deadline or its winner."
        actions={
          can(session, ...adminAccess.newAuction) && (
            <LinkButton href={routes.adminNewAuction}>Draft an auction</LinkButton>
          )
        }
      />
      <ListToolbar
        filters={[
          {
            name: 'status',
            label: 'Show',
            fallback: ALL,
            options: [{ value: ALL, label: 'Every auction' }, ...statusOptions('auction')],
          },
        ]}
        search={{ label: 'Search', placeholder: 'Lot number, make or model' }}
      />
      <RecordList
        caption="Auctions"
        noun="auction"
        order="Newest lot first"
        columns={columns}
        list={list}
        rowKey={(auction) => auction.auction_id}
        pathname={routes.adminAuctions}
        searchParams={query}
        empty={{
          title: status === 'draft' ? 'No draft is waiting' : 'No auction matches',
          text:
            status === 'draft'
              ? 'A draft is made from an approved listing.'
              : 'Try another status or a shorter search.',
        }}
      />
    </>
  );
}
