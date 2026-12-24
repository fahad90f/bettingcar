import type { Metadata } from 'next';
import { PageHeader } from '@/components/layout/page-header';
import { ConditionIndex } from '@/components/lot/condition-index';
import { Disclosures } from '@/components/lot/disclosures';
import { InspectionSummary } from '@/components/lot/inspection-summary';
import { fuelTypeLabels, transmissionLabels } from '@/components/lot/labels';
import { LotGallery } from '@/components/lot/lot-gallery';
import { LotPageLayout } from '@/components/lot/lot-page-layout';
import { LotSection } from '@/components/lot/lot-section';
import type { LotNavItem } from '@/components/lot/lot-section-nav';
import { acceptsRequests, type LotViewer } from '@/components/lot/lot-viewer';
import { OwnershipHistory } from '@/components/lot/ownership-history';
import { SellerStatement } from '@/components/lot/seller-statement';
import { ServiceRecords } from '@/components/lot/service-records';
import { SpecificationTable } from '@/components/lot/specification-table';
import { VerificationLabels } from '@/components/lot/verification-labels';
import { Container } from '@/components/ui/container';
import { Panel } from '@/components/ui/panel';
import { TabNav } from '@/components/ui/tabs';
import { Eyebrow, Text } from '@/components/ui/typography';
import { formatDistance, formatLot } from '@/lib/format';
import { routes } from '@/lib/routes';
import { verificationLabelDefinitions } from '@/test/fixtures/lot-024';
import { lotVariants, type LotVariantName } from '@/test/fixtures/lot-variants';
import { PreviewCollection } from './_components/preview-collection';
import { PreviewQuestions } from './_components/preview-questions';

export const metadata: Metadata = {
  title: 'Lot page preview',
  alternates: { canonical: routes.devLot },
};

const sections: readonly LotNavItem[] = [
  { id: 'condition', label: 'Condition' },
  { id: 'specification', label: 'Specification' },
  { id: 'history', label: 'History' },
  { id: 'seller', label: 'Seller' },
  { id: 'verification', label: 'Verification' },
  { id: 'collection', label: 'Collection' },
  { id: 'questions', label: 'Questions' },
];

const viewers: Record<LotViewer, string> = {
  verified: 'Verified member',
  unverified: 'Email not verified',
  visitor: 'Not signed in',
};

const first = (value: string | string[] | undefined) => (Array.isArray(value) ? value[0] : value);

function previewPath(variant: LotVariantName, viewer: LotViewer): string {
  const query = new URLSearchParams();
  if (variant !== 'complete') query.set('variant', variant);
  if (viewer !== 'verified') query.set('viewer', viewer);
  const search = query.toString();
  return `${routes.devLot}${search ? `?${search}` : ''}${lotVariants[variant].hash ?? ''}`;
}

/**
 * The vehicle page as a whole, built from fixture data: the gallery, the Condition
 * index and every content section in the page layout, with placeholders where the
 * bidding panel and the bid bar go. The states listed across the top are the ones
 * the page has to survive.
 */
export default async function LotPreviewPage({
  searchParams,
}: {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  const params = await searchParams;
  const requested = first(params.variant);
  const variantName: LotVariantName =
    requested && requested in lotVariants ? (requested as LotVariantName) : 'complete';
  const requestedViewer = first(params.viewer);
  const viewer: LotViewer =
    requestedViewer && requestedViewer in viewers ? (requestedViewer as LotViewer) : 'verified';

  const { lot, questions } = lotVariants[variantName];
  const { vehicle, history, condition } = lot;
  const open = acceptsRequests(lot.state.phase);

  return (
    <>
      <Container as="aside" aria-label="Preview states" className="border-b border-mineral pt-6">
        <Eyebrow>Lot page preview · fixture data, no API</Eyebrow>
        <TabNav
          label="States of the lot"
          className="mt-2"
          items={(Object.keys(lotVariants) as LotVariantName[]).map((name) => ({
            href: previewPath(name, viewer),
            label: lotVariants[name].label,
            current: name === variantName,
          }))}
        />
        <TabNav
          label="Who is looking"
          items={(Object.keys(viewers) as LotViewer[]).map((name) => ({
            href: previewPath(variantName, name),
            label: viewers[name],
            current: name === viewer,
          }))}
        />
      </Container>

      <LotPageLayout
        header={
          <PageHeader
            breadcrumbs={[
              { label: 'Developer tools', href: routes.dev },
              { label: formatLot(lot.lot_number) },
            ]}
            // The photographs should be in the first screen, so the header is kept short.
            className="pt-6 pb-6 lg:pt-8 lg:pb-8"
            eyebrow={`${formatLot(lot.lot_number)} · ${vehicle.pickup_city}`}
            title={lot.title}
            lead={[
              formatDistance(vehicle.mileage_km),
              transmissionLabels[vehicle.transmission],
              fuelTypeLabels[vehicle.fuel_type],
              vehicle.registration_region
                ? `Registered in ${vehicle.registration_region}`
                : 'Registration region unknown',
            ].join(' · ')}
          />
        }
        gallery={<LotGallery media={lot.media} title={lot.title} />}
        bidding={
          <Panel className="min-h-80 border-dashed border-control">
            <Eyebrow>Bidding panel</Eyebrow>
            <Text tone="muted" className="mt-2">
              A placeholder. The price, the countdown and the bid form are another component and
              take this slot: four columns, in view while the page scrolls.
            </Text>
          </Panel>
        }
        bottomBar={
          <Text
            size="small"
            tone="muted"
            className="border-t border-control bg-surface px-margin py-3"
          >
            Bid bar placeholder: the current price and the bid action sit here on a small screen.
          </Text>
        }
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

        <VerificationLabels
          labels={lot.verification_labels}
          definitions={verificationLabelDefinitions}
        />

        <PreviewCollection
          lot={{
            auction_id: lot.auction_id,
            lot_number: lot.lot_number,
            slug: lot.slug,
            title: lot.title,
          }}
          pickupCity={vehicle.pickup_city}
          viewing={lot.viewing}
          viewer={viewer}
          open={open}
          returnTo={`${routes.devLot}#collection`}
        />

        <PreviewQuestions
          auctionId={lot.auction_id}
          questions={questions}
          total={lot.questions_count}
          viewer={viewer}
          open={open}
          returnTo={`${routes.devLot}#questions`}
        />
      </LotPageLayout>
    </>
  );
}
