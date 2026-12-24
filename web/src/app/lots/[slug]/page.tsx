import type { Metadata } from 'next';
import { notFound, permanentRedirect } from 'next/navigation';
import { cache } from 'react';
import { BidBar } from '@/components/bidding/bid-bar';
import { BidHistory } from '@/components/bidding/bid-history';
import { BidPanel } from '@/components/bidding/bid-panel';
import { BiddingProvider } from '@/components/bidding/bidding-provider';
import { WatchButton } from '@/components/catalogue/watch-button';
import { PageHeader } from '@/components/layout/page-header';
import { ConditionIndex } from '@/components/lot/condition-index';
import { Disclosures } from '@/components/lot/disclosures';
import { InspectionSummary } from '@/components/lot/inspection-summary';
import { fuelTypeLabels, transmissionLabels } from '@/components/lot/labels';
import { LotGallery } from '@/components/lot/lot-gallery';
import { LotPageLayout } from '@/components/lot/lot-page-layout';
import { LotSection } from '@/components/lot/lot-section';
import type { LotNavItem } from '@/components/lot/lot-section-nav';
import { acceptsRequests, lotViewer } from '@/components/lot/lot-viewer';
import { OwnershipHistory } from '@/components/lot/ownership-history';
import { SellerStatement } from '@/components/lot/seller-statement';
import { ServiceRecords } from '@/components/lot/service-records';
import { SpecificationTable } from '@/components/lot/specification-table';
import { VehicleTitle } from '@/components/lot/vehicle-title';
import { VerificationLabels } from '@/components/lot/verification-labels';
import { verificationLabels } from '@/config/market';
import { serverApi, unwrap, unwrapOrNotFound } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { formatDistance, formatLot } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { requestTime } from '@/lib/request-time';
import { lotPath, routes } from '@/lib/routes';
import { getSession } from '@/lib/session';
import { LotCollection, LotQuestions } from './_components/lot-forms';
import { ReportLot } from './_components/report-lot';

interface LotPageProps {
  params: Promise<{ slug: string }>;
}

const sections: readonly LotNavItem[] = [
  { id: 'condition', label: 'Condition' },
  { id: 'specification', label: 'Specification' },
  { id: 'history', label: 'History' },
  { id: 'seller', label: 'Seller' },
  { id: 'verification', label: 'Verification' },
  { id: 'collection', label: 'Collection' },
  { id: 'bids', label: 'Bids' },
  { id: 'questions', label: 'Questions' },
];

const labelDefinitions = verificationLabels.map((label) => ({
  ...label,
  code: label.code as Schema<'VerificationCode'>,
}));

/** `/lots/024-2022-honda-civic-rs` and `/lots/24` both name lot 24. */
function lotNumber(slug: string): number {
  const digits = /^(\d{1,9})(?:-|$)/.exec(decodeURIComponent(slug))?.[1];
  if (!digits || Number(digits) === 0) notFound();
  return Number(digits);
}

/** One read for the page and its metadata. Never cached between requests: it has a price. */
const getLot = cache(async (number: number): Promise<Schema<'LotDetail'>> => {
  const api = await serverApi();
  return unwrapOrNotFound(
    api.GET('/v1/lots/{lot_number}', { params: { path: { lot_number: number } } }),
  );
});

export async function generateMetadata({ params }: LotPageProps): Promise<Metadata> {
  const lot = await getLot(lotNumber((await params).slug));
  const { vehicle } = lot;
  const cover = lot.media.cover?.sources[0];
  return pageMetadata({
    title: `${lot.title}, ${formatLot(lot.lot_number)}`,
    description: `${lot.title} in ${vehicle.pickup_city}, ${formatDistance(vehicle.mileage_km)}. Photographs, condition findings, inspection and full bidding costs.`,
    path: lot.canonical_path,
    // A cancelled lot stays readable for those who followed it, and out of search results.
    noindex: lot.state.phase === 'cancelled',
    image:
      cover && lot.media.cover
        ? { url: cover.url, width: cover.width, height: cover.height, alt: lot.media.cover.alt }
        : undefined,
  });
}

export default async function LotPage({ params }: LotPageProps) {
  const { slug } = await params;
  const lot = await getLot(lotNumber(slug));
  if (lotPath(slug) !== lot.canonical_path) permanentRedirect(lot.canonical_path);

  const session = await getSession();
  const signedIn = session.state === 'signed_in';
  const api = await serverApi();
  const byAuction = { params: { path: { auction_id: lot.auction_id } } };
  const [questions, bids, standing] = await Promise.all([
    unwrap(api.GET('/v1/auctions/{auction_id}/questions', byAuction)),
    unwrap(api.GET('/v1/auctions/{auction_id}/bids', byAuction)),
    signedIn ? unwrap(api.GET('/v1/auctions/{auction_id}/me', byAuction)) : null,
  ]);

  const { vehicle, history, condition, state } = lot;
  const viewer = lotViewer(session);
  const open = acceptsRequests(state.phase);
  const returnTo = lot.canonical_path;
  const results = state.phase === 'closed' || state.phase === 'cancelled';

  return (
    <BiddingProvider
      lot={{
        auction_id: lot.auction_id,
        lot_number: lot.lot_number,
        slug: lot.slug,
        title: lot.title,
        city: vehicle.pickup_city,
        mileage_km: vehicle.mileage_km,
      }}
      initialState={state}
      buyerTerms={lot.buyer_terms}
      signedIn={signedIn}
      initialStanding={standing}
      now={requestTime()}
    >
      <LotPageLayout
        header={
          <PageHeader
            breadcrumbs={[
              results
                ? { label: 'Results', href: routes.results }
                : { label: 'Auctions', href: routes.auctions },
              { label: formatLot(lot.lot_number) },
            ]}
            className="pt-6 pb-6 lg:pt-8 lg:pb-8"
            eyebrow={`${formatLot(lot.lot_number)} · ${vehicle.pickup_city}`}
            title={<VehicleTitle>{lot.title}</VehicleTitle>}
            lead={[
              formatDistance(vehicle.mileage_km),
              transmissionLabels[vehicle.transmission],
              fuelTypeLabels[vehicle.fuel_type],
              vehicle.registration_region
                ? `Registered in ${vehicle.registration_region}`
                : 'Registration region unknown',
            ].join(' · ')}
            actions={
              <WatchButton
                auctionId={lot.auction_id}
                title={lot.title}
                watching={standing ? standing.watching : null}
                returnTo={returnTo}
                variant="button"
              />
            }
          />
        }
        gallery={<LotGallery media={lot.media} title={lot.title} />}
        bidding={<BidPanel />}
        bottomBar={<BidBar />}
        sections={sections}
      >
        <LotSection id="condition" title="Condition index">
          <ConditionIndex findings={condition.findings} />
          <InspectionSummary inspection={condition.inspection} />
        </LotSection>

        <SpecificationTable vehicle={vehicle} verificationLabels={lot.verification_labels} />

        <LotSection
          id="history"
          title="History"
          lead="What the seller declared about the car’s past, and the records that were seen for it."
        >
          <OwnershipHistory history={history} verificationLabels={lot.verification_labels} />
          <ServiceRecords
            records={condition.service_records}
            summary={history.service_history_summary}
          />
          <Disclosures
            disclosures={condition.disclosures}
            accidentHistory={history.accident_history}
          />
        </LotSection>

        <SellerStatement seller={lot.seller} />

        <VerificationLabels labels={lot.verification_labels} definitions={labelDefinitions} />

        <LotCollection
          auctionId={lot.auction_id}
          lotTitle={lot.title}
          pickupCity={vehicle.pickup_city}
          viewing={lot.viewing}
          viewer={viewer}
          open={open}
          returnTo={`${returnTo}#collection`}
        />

        <LotSection id="bids" title="Bids">
          <BidHistory initialBids={bids} headingLevel={3} />
        </LotSection>

        <LotQuestions
          auctionId={lot.auction_id}
          questions={questions.items}
          total={lot.questions_count}
          viewer={viewer}
          open={open}
          returnTo={`${returnTo}#questions`}
        />

        <div className="border-t border-mineral pt-4">
          <ReportLot auctionId={lot.auction_id} signedIn={signedIn} />
        </div>
      </LotPageLayout>
    </BiddingProvider>
  );
}
