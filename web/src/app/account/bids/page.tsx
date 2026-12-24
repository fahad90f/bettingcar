import { parsePage, type SearchParams } from '@/components/catalogue/catalogue-query.logic';
import { AreaHeading } from '@/components/layout/area-heading';
import { Countdown } from '@/components/ui/countdown';
import { DateTime } from '@/components/ui/date-time';
import { EmptyState } from '@/components/ui/empty-state';
import { LinkButton, TextLink } from '@/components/ui/link';
import { Money } from '@/components/ui/money';
import { Pagination } from '@/components/ui/pagination';
import { StatusLabel, type StatusTone } from '@/components/ui/status-label';
import { TabNav } from '@/components/ui/tabs';
import { VehicleImage } from '@/components/ui/vehicle-image';
import { serverApi, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { formatCount, formatLot, lotPath } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { requestTime } from '@/lib/request-time';
import { routes, salePath } from '@/lib/routes';
import { requireUser } from '@/lib/session';

export const metadata = pageMetadata({ title: 'Bids', path: routes.accountBids, noindex: true });

const standings: Record<Schema<'MyBidStanding'>, { tone: StatusTone; label: string }> = {
  leading: { tone: 'positive', label: 'You’re leading' },
  outbid: { tone: 'attention', label: 'You’ve been outbid' },
  won: { tone: 'positive', label: 'You won' },
  lost: { tone: 'inactive', label: 'Not won' },
  closed_unsold: { tone: 'inactive', label: 'Not sold' },
  cancelled: { tone: 'inactive', label: 'Auction cancelled' },
};

export default async function BidsPage({ searchParams }: { searchParams: Promise<SearchParams> }) {
  await requireUser();
  const params = await searchParams;
  const filter = params.filter === 'past' ? 'past' : 'active';
  const api = await serverApi();
  const bids = await unwrap(
    api.GET('/v1/me/bids', {
      params: { query: { filter, page: parsePage(params), page_size: 20 } },
    }),
  );
  const now = requestTime();
  return (
    <>
      <AreaHeading title="Bids" lead="Every lot you have bid on, with your highest bid." />
      <TabNav
        label="Bids"
        items={[
          { href: routes.accountBids, label: 'Active', current: filter === 'active' },
          { href: `${routes.accountBids}?filter=past`, label: 'Past', current: filter === 'past' },
        ]}
      />
      {bids.items.length === 0 ? (
        <EmptyState
          title={filter === 'active' ? 'You have no active bids' : 'No past bids'}
          className="mt-8"
          action={
            <LinkButton href={routes.auctions} variant="secondary">
              View live auctions
            </LinkButton>
          }
        >
          {filter === 'active'
            ? 'When you bid, the lot is listed here until it closes.'
            : 'Lots move here when their auction has closed.'}
        </EmptyState>
      ) : (
        <ul className="mt-6 border-t border-mineral">
          {bids.items.map((bid) => {
            const { lot } = bid;
            const standing = standings[bid.standing];
            return (
              <li
                key={lot.auction_id}
                className="grid grid-cols-[6rem_1fr] gap-4 border-b border-mineral py-5 sm:grid-cols-[8rem_1fr_auto]"
              >
                <VehicleImage image={lot.cover} ratio="4:3" sizes="8rem" alt="" />
                <div className="min-w-0">
                  <p className="eyebrow text-graphite tabular">
                    {formatLot(lot.lot_number)} · {lot.city}
                  </p>
                  <TextLink href={lotPath(lot.slug)} className="font-semibold">
                    {lot.title}
                  </TextLink>
                  <p className="mt-2">
                    <StatusLabel tone={standing.tone}>{standing.label}</StatusLabel>
                  </p>
                  {bid.settlement_id && (
                    <p className="mt-2">
                      <TextLink href={salePath(bid.settlement_id)}>Go to the sale</TextLink>
                    </p>
                  )}
                </div>
                <dl className="col-span-2 grid grid-cols-2 gap-x-6 gap-y-1 text-small tabular sm:col-span-1 sm:block sm:text-right">
                  <div className="sm:mb-1">
                    <dt className="inline text-graphite">Your highest bid </dt>
                    <dd className="inline font-semibold">
                      <Money value={bid.my_highest_bid} />
                    </dd>
                  </div>
                  <div className="sm:mb-1">
                    <dt className="inline text-graphite">
                      {lot.phase === 'closed'
                        ? lot.result === 'sold'
                          ? 'Sold for '
                          : 'Final offer '
                        : 'Current bid '}
                    </dt>
                    <dd className="inline">
                      <Money value={lot.display_price.amount} fallback="No bids" />
                    </dd>
                  </div>
                  <div className="sm:mb-1">
                    <dt className="inline text-graphite">
                      {lot.phase === 'live' ? 'Time left ' : 'Closed '}
                    </dt>
                    <dd className="inline">
                      {lot.phase === 'live' ? (
                        <Countdown endsAt={lot.ends_at} now={now} />
                      ) : lot.phase === 'confirming' ? (
                        'Confirming result'
                      ) : (
                        <DateTime value={lot.closed_at ?? lot.ends_at} hideWeekday />
                      )}
                    </dd>
                  </div>
                  <div>
                    <dt className="sr-only">Your bids</dt>
                    <dd className="text-graphite">
                      {formatCount(bid.my_bid_count, 'bid')} as {bid.my_alias}
                    </dd>
                  </div>
                </dl>
              </li>
            );
          })}
        </ul>
      )}
      <Pagination
        page={bids.page.page}
        totalPages={bids.page.total_pages}
        pathname={routes.accountBids}
        searchParams={params}
        label="Bids"
        className="mt-10"
      />
    </>
  );
}
