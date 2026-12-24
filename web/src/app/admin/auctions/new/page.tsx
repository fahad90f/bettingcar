import { notFound } from 'next/navigation';
import { adminAccess } from '@/components/admin/access';
import {
  proposedSchedule,
  suggestedIncrement,
  wholeUnits,
} from '@/components/admin/auction-terms.logic';
import { DraftAuctionForm } from '@/components/admin/draft-auction-form';
import {
  isRecordId,
  pageNumber,
  param,
  type SearchParams,
} from '@/components/admin/list-query.logic';
import { readRecord } from '@/components/admin/read';
import { AsideGroup, RecordLayout } from '@/components/admin/record-layout';
import { RecordList } from '@/components/admin/record-list';
import { Since } from '@/components/admin/since';
import { AreaHeading } from '@/components/layout/area-heading';
import { DateTime } from '@/components/ui/date-time';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { LinkButton, TextLink } from '@/components/ui/link';
import { Money } from '@/components/ui/money';
import { Notice } from '@/components/ui/notice';
import { bidding } from '@/config/market';
import { serverApi, unwrap } from '@/lib/api/server';
import { formatCount, toMarketInput } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { requestTime } from '@/lib/request-time';
import { adminRecordPath, routes, withQuery } from '@/lib/routes';
import { requireStaff } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Draft an auction',
  path: routes.adminNewAuction,
  noindex: true,
});

const crumbs = [{ label: 'Auctions', href: routes.adminAuctions }, { label: 'Draft an auction' }];

export default async function NewAuctionPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  await requireStaff(...adminAccess.newAuction);
  const query = await searchParams;
  const listingId = param(query, 'listing');
  return listingId ? <Draft listingId={listingId} /> : <ChooseListing query={query} />;
}

/** Every auction starts from an approved listing, so that is the first question. */
async function ChooseListing({ query }: { query: SearchParams }) {
  const api = await serverApi();
  const list = await unwrap(
    api.GET('/v1/admin/listings', {
      params: { query: { status: 'approved', page: pageNumber(query) } },
    }),
  );
  return (
    <>
      <AreaHeading
        breadcrumbs={crumbs}
        title="Draft an auction"
        lead="Choose the approved listing to put up for auction. Listings that already have an auction are not shown."
      />
      <RecordList
        caption="Approved listings"
        noun="approved listing"
        order="Last changed first"
        columns={[
          {
            id: 'vehicle',
            header: 'Vehicle',
            lead: true,
            cell: (listing) => (
              <TextLink href={adminRecordPath('listing', listing.id)}>{listing.title}</TextLink>
            ),
          },
          { id: 'seller', header: 'Seller', cell: (listing) => listing.seller.display_name },
          {
            id: 'submitted',
            header: 'Submitted',
            cell: (listing) => <Since value={listing.submitted_at} />,
          },
          {
            id: 'draft',
            header: 'Draft',
            hideHeader: true,
            numeric: true,
            cell: (listing) => (
              <LinkButton
                size="sm"
                variant="secondary"
                href={withQuery(routes.adminNewAuction, { listing: listing.id })}
                aria-label={`Set the terms for ${listing.title}`}
              >
                Set the terms
              </LinkButton>
            ),
          },
        ]}
        list={list}
        rowKey={(listing) => listing.id}
        pathname={routes.adminNewAuction}
        searchParams={query}
        empty={{
          title: 'No approved listing is waiting',
          text: 'Listings appear here once a reviewer has approved them.',
        }}
      />
    </>
  );
}

async function Draft({ listingId }: { listingId: string }) {
  if (!isRecordId(listingId)) notFound();
  const api = await serverApi();
  const listing = await readRecord(
    api.GET('/v1/admin/listings/{id}', { params: { path: { id: listingId } } }),
  );
  const { reserve } = listing;
  const opening = reserve.proposed_opening_bid
    ? wholeUnits(reserve.proposed_opening_bid.amount)
    : '';
  const schedule = proposedSchedule(
    { startAt: reserve.proposed_start_at, days: reserve.proposed_duration_days },
    requestTime(),
  );

  return (
    <>
      <AreaHeading
        breadcrumbs={crumbs}
        title={`Draft an auction: ${listing.title}`}
        lead="A draft is not public and binds nobody. It becomes an auction when you publish it."
      />
      {listing.auction || listing.status !== 'approved' ? (
        <Notice
          tone="attention"
          title={
            listing.auction ? 'This listing already has an auction' : 'This listing is not approved'
          }
        >
          {listing.auction ? (
            <TextLink href={adminRecordPath('auction', listing.auction.auction_id)}>
              Open the auction
            </TextLink>
          ) : (
            <>
              An auction can be drafted only from an approved listing.{' '}
              <TextLink href={adminRecordPath('listing', listing.id)}>Open the listing</TextLink>
            </>
          )}
        </Notice>
      ) : (
        <RecordLayout
          aside={
            <AsideGroup title="What the seller recorded">
              <DescriptionList className="w-full">
                <DescriptionItem label="Reserve">
                  {reserve.reserve_choice === 'no_reserve' ? (
                    'No reserve'
                  ) : (
                    <Money value={reserve.reserve} />
                  )}
                </DescriptionItem>
                <DescriptionItem label="Proposed opening bid">
                  <Money value={reserve.proposed_opening_bid} fallback="None proposed" />
                </DescriptionItem>
                <DescriptionItem label="Proposed start">
                  {reserve.proposed_start_at ? (
                    <DateTime value={reserve.proposed_start_at} />
                  ) : (
                    'None proposed'
                  )}
                </DescriptionItem>
                <DescriptionItem label="Proposed length">
                  {reserve.proposed_duration_days === null
                    ? 'None proposed'
                    : formatCount(reserve.proposed_duration_days, 'day')}
                </DescriptionItem>
              </DescriptionList>
              <TextLink href={adminRecordPath('listing', listing.id)}>Open the listing</TextLink>
            </AsideGroup>
          }
        >
          <DraftAuctionForm
            listingId={listing.id}
            recordedReserve={reserve.reserve?.amount ?? null}
            initial={{
              opening,
              increment: suggestedIncrement(opening, bidding.default_increment_ladder),
              reserve: '',
              reserveChoice: '',
              starts: toMarketInput(schedule.starts),
              ends: toMarketInput(schedule.ends),
            }}
          />
        </RecordLayout>
      )}
    </>
  );
}
