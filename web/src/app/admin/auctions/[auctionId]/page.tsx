import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { cache } from 'react';
import { adminAccess } from '@/components/admin/access';
import {
  CancelAuction,
  ChangeTerms,
  FeaturedRank,
  PublishAuction,
} from '@/components/admin/auction-actions';
import { wholeUnits } from '@/components/admin/auction-terms.logic';
import { BlockerList } from '@/components/admin/blocker-list';
import { isRecordId } from '@/components/admin/list-query.logic';
import { readRecord } from '@/components/admin/read';
import { AsideGroup, RecordLayout } from '@/components/admin/record-layout';
import { RecordStatus } from '@/components/admin/record-status';
import { AreaHeading } from '@/components/layout/area-heading';
import { TextLink } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { Text } from '@/components/ui/typography';
import { serverApi } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { formatDateTime, formatLot, toMarketInput } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { can } from '@/lib/permissions';
import { requestTime } from '@/lib/request-time';
import { adminRecordPath, lotPath, routes } from '@/lib/routes';
import { requireStaff } from '@/lib/session';
import {
  Bidders,
  Events,
  Flags,
  Ledger,
  Outcome,
  PublicState,
  Terms,
} from './_sections/auction-sections';

type Auction = Schema<'AdminAuction'>;
type Holder = { permissions: readonly string[] };

interface AuctionPageProps {
  params: Promise<{ auctionId: string }>;
}

const getAuction = cache(async (auctionId: string) => {
  if (!isRecordId(auctionId)) notFound();
  const api = await serverApi();
  return readRecord(
    api.GET('/v1/admin/auctions/{auction_id}', { params: { path: { auction_id: auctionId } } }),
  );
});

export async function generateMetadata({ params }: AuctionPageProps): Promise<Metadata> {
  await requireStaff(...adminAccess.auctions);
  const { auctionId } = await params;
  const auction = await getAuction(auctionId);
  return pageMetadata({
    title: `${formatLot(auction.lot_number)}: ${auction.title}`,
    path: adminRecordPath('auction', auctionId),
    noindex: true,
  });
}

export default async function AuctionPage({ params }: AuctionPageProps) {
  const session = await requireStaff(...adminAccess.auctions);
  const auction = await getAuction((await params).auctionId);
  const draft = auction.status === 'draft';

  return (
    <>
      <AreaHeading
        breadcrumbs={[
          { label: 'Auctions', href: routes.adminAuctions },
          { label: formatLot(auction.lot_number) },
        ]}
        title={`${formatLot(auction.lot_number)}: ${auction.title}`}
        lead={<RecordStatus kind="auction" value={auction.status} />}
      />
      <Notice title="Bids, the deadline and the winner cannot be edited" className="mb-8">
        No member of staff can change or remove a bid, enter one for the house, move the deadline or
        choose another winner. Only an accepted late bid moves the deadline, and the ledger alone
        decides the outcome.
      </Notice>
      <RecordLayout
        aside={
          <>
            {draft && <DraftGroup auction={auction} holder={session} />}
            <CancellationGroup auction={auction} holder={session} />
            {!draft && auction.status !== 'cancelled' && can(session, 'auctions.manage') && (
              <AsideGroup title="Home page">
                <Text size="small">
                  {auction.featured_rank === null
                    ? 'Not featured.'
                    : `Featured with rank ${auction.featured_rank}.`}
                </Text>
                <FeaturedRank auctionId={auction.auction_id} rank={auction.featured_rank} />
              </AsideGroup>
            )}
            <AsideGroup title="Related">
              <ul className="flex flex-col gap-1 text-small">
                {can(session, ...adminAccess.listings) && (
                  <li>
                    <TextLink href={adminRecordPath('listing', auction.listing_id)}>
                      The listing
                    </TextLink>
                  </li>
                )}
                {auction.phase !== null && (
                  <li>
                    <TextLink href={lotPath(auction.slug)}>The public lot page</TextLink>
                  </li>
                )}
                {auction.settlement_id && can(session, ...adminAccess.settlements) && (
                  <li>
                    <TextLink href={adminRecordPath('settlement', auction.settlement_id)}>
                      The settlement
                    </TextLink>
                  </li>
                )}
                <li>
                  Seller:{' '}
                  {can(session, ...adminAccess.users) ? (
                    <TextLink href={adminRecordPath('user', auction.seller.id)}>
                      {auction.seller.display_name}
                    </TextLink>
                  ) : (
                    auction.seller.display_name
                  )}
                </li>
              </ul>
            </AsideGroup>
          </>
        }
      >
        {auction.state && <PublicState state={auction.state} />}
        <Outcome
          auction={auction}
          linkSettlement={can(session, ...adminAccess.settlements)}
          linkApproval={can(session, ...adminAccess.approvals)}
        />
        <Terms auction={auction} />
        {!draft && (
          <>
            <Ledger auction={auction} />
            <Bidders auction={auction} />
            <Flags auction={auction} />
            <Events auction={auction} />
          </>
        )}
      </RecordLayout>
    </>
  );
}

async function DraftGroup({ auction, holder }: { auction: Auction; holder: Holder }) {
  if (!can(holder, 'auctions.manage')) {
    return (
      <AsideGroup title="Publication">
        <Text size="small" tone="muted">
          A draft that is not public. An auction manager publishes it.
        </Text>
      </AsideGroup>
    );
  }
  const api = await serverApi();
  const listing = await readRecord(
    api.GET('/v1/admin/listings/{id}', { params: { path: { id: auction.listing_id } } }),
  );
  const { terms, publish_blockers: blockers } = auction;
  return (
    <AsideGroup title="Publication">
      {blockers.length > 0 ? (
        <div className="text-small">
          <p className="mb-2 font-semibold">In the way of publication</p>
          <BlockerList blockers={blockers} />
          {blockers.some(({ asset_id: asset }) => asset !== null) && (
            <p className="mt-2">
              <TextLink href={`${adminRecordPath('listing', auction.listing_id)}#photographs`}>
                Open the photographs
              </TextLink>
            </p>
          )}
        </div>
      ) : (
        <Text size="small">Nothing stands in the way.</Text>
      )}
      <div className="flex flex-wrap gap-2">
        {blockers.length === 0 && (
          <PublishAuction auctionId={auction.auction_id} opens={formatDateTime(terms.starts_at)} />
        )}
        <ChangeTerms
          auctionId={auction.auction_id}
          recordedReserve={listing.reserve.reserve?.amount ?? null}
          current={{
            opening: wholeUnits(terms.opening_bid.amount),
            increment: wholeUnits(terms.increment.amount),
            reserve: terms.reserve ? wholeUnits(terms.reserve.amount) : '',
            reserveChoice: terms.reserve ? 'reserve' : 'no_reserve',
            starts: toMarketInput(terms.starts_at),
            ends: toMarketInput(terms.scheduled_ends_at),
          }}
        />
      </div>
    </AsideGroup>
  );
}

function CancellationGroup({ auction, holder }: { auction: Auction; holder: Holder }) {
  if (auction.status === 'closed' || auction.status === 'cancelled') return null;
  const { pending_cancellation: pending } = auction;
  const opened = auction.status !== 'draft' && Date.parse(auction.terms.starts_at) <= requestTime();

  if (pending) {
    return (
      <AsideGroup title="Cancellation">
        <Text size="small">
          A cancellation has been requested. It waits for a second authorised person, and bidding
          goes on until then.
        </Text>
        <RecordStatus kind="approval" value={pending.status} />
        {can(holder, ...adminAccess.approvals) && (
          <TextLink href={adminRecordPath('approval', pending.id)}>Open the request</TextLink>
        )}
      </AsideGroup>
    );
  }
  if (auction.phase === 'confirming') {
    return (
      <AsideGroup title="Cancellation">
        <Text size="small" tone="muted">
          The deadline has passed, so the lot can no longer be cancelled. A problem found now is
          dealt with in the settlement.
        </Text>
      </AsideGroup>
    );
  }
  const allowed = can(holder, opened ? 'auctions.request_live_cancellation' : 'auctions.manage');
  return (
    <AsideGroup title="Cancellation">
      <Text size="small" tone="muted">
        {opened
          ? 'Bidding has opened, so this takes two people: one asks and another approves.'
          : 'Until bidding opens, one auction manager can cancel it.'}
      </Text>
      {allowed && (
        <CancelAuction
          auctionId={auction.auction_id}
          stage={opened ? 'opened' : auction.status === 'draft' ? 'draft' : 'scheduled'}
        />
      )}
    </AsideGroup>
  );
}
