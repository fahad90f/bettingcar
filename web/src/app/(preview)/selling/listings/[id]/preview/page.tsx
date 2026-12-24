import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { cache } from 'react';
import { PageHeader } from '@/components/layout/page-header';
import { CollectionAndViewing } from '@/components/lot/collection-and-viewing';
import { ConditionIndex } from '@/components/lot/condition-index';
import { Disclosures } from '@/components/lot/disclosures';
import { InspectionSummary } from '@/components/lot/inspection-summary';
import { fuelTypeLabels, transmissionLabels } from '@/components/lot/labels';
import { LotGallery } from '@/components/lot/lot-gallery';
import { LotPageLayout } from '@/components/lot/lot-page-layout';
import { LotSection } from '@/components/lot/lot-section';
import type { LotNavItem } from '@/components/lot/lot-section-nav';
import { OwnershipHistory } from '@/components/lot/ownership-history';
import { Questions } from '@/components/lot/questions';
import { SellerStatement } from '@/components/lot/seller-statement';
import { ServiceRecords } from '@/components/lot/service-records';
import { SpecificationTable } from '@/components/lot/specification-table';
import { VehicleTitle } from '@/components/lot/vehicle-title';
import { VerificationLabels } from '@/components/lot/verification-labels';
import { AreaHeading } from '@/components/layout/area-heading';
import { listingTitle } from '@/components/selling/listing-status.logic';
import type { Completeness } from '@/components/selling/listing-steps.logic';
import { getListing } from '@/components/selling/seller-data';
import { fieldPath, gaps } from '@/components/selling/submission.logic';
import { Container } from '@/components/ui/container';
import { LinkButton, TextLink } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { Heading, Text } from '@/components/ui/typography';
import { verificationLabels } from '@/config/market';
import { isApiError, serverApi, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { formatCount, formatDistance } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import {
  routes,
  sellingListingPath,
  sellingListingPreviewPath,
  sellingListingStepPath,
} from '@/lib/routes';
import { requireUser } from '@/lib/session';

/*
 * Outside the folder of the selling area on purpose: a preview has the width of the
 * lot page it stands for, not that of a page beside the area's navigation.
 */

interface PreviewPageProps {
  params: Promise<{ id: string }>;
}

const sections: readonly LotNavItem[] = [
  { id: 'condition', label: 'Condition' },
  { id: 'specification', label: 'Specification' },
  { id: 'history', label: 'History' },
  { id: 'seller', label: 'Seller' },
  { id: 'verification', label: 'Verification' },
  { id: 'collection', label: 'Collection' },
  { id: 'questions', label: 'Questions' },
];

const labelDefinitions = verificationLabels.map((label) => ({
  ...label,
  code: label.code as Schema<'VerificationCode'>,
}));

type Preview =
  | { kind: 'ready'; preview: Schema<'SellerListingPreview'> }
  /** The public page needs something the draft does not have yet. */
  | { kind: 'incomplete'; completeness: Completeness };

const getPreview = cache(async (id: string): Promise<Preview> => {
  const api = await serverApi();
  try {
    const preview = await unwrap(
      api.GET('/v1/seller/listings/{id}/preview', { params: { path: { id } } }),
    );
    return { kind: 'ready', preview };
  } catch (error) {
    if (isApiError(error, 'listing_incomplete')) {
      return { kind: 'incomplete', completeness: error.problem.completeness as Completeness };
    }
    if (isApiError(error) && error.status === 404) notFound();
    throw error;
  }
});

export async function generateMetadata({ params }: PreviewPageProps): Promise<Metadata> {
  await requireUser();
  const { id } = await params;
  const listing = await getListing(id);
  return pageMetadata({
    title: `Preview, ${listingTitle(listing)}`,
    path: sellingListingPreviewPath(id),
    noindex: true,
  });
}

/** Stands where the bidding panel will be, and says what will be in it. */
function BiddingLater({ published, noReserve }: { published: string | null; noReserve: boolean }) {
  return (
    <section
      aria-labelledby="bidding-later"
      className="rounded-lg border border-mineral bg-surface p-5"
    >
      <Heading level={2} size="heading" id="bidding-later">
        Bidding
      </Heading>
      {published ? (
        <>
          <Text tone="muted" className="mt-2">
            The auction is published. The price, the time left and the bids are on the lot page.
          </Text>
          <LinkButton href={published} className="mt-4">
            Open the lot page
          </LinkButton>
        </>
      ) : (
        <Text tone="muted" className="mt-2">
          The current bid, the time left and the way to bid stand here once staff publish the
          auction.{' '}
          {noReserve
            ? 'The page says that the car sells without a reserve.'
            : 'Your reserve is never shown: bidders see only whether it has been met.'}
        </Text>
      )}
    </section>
  );
}

export default async function ListingPreviewPage({ params }: PreviewPageProps) {
  await requireUser();
  const { id } = await params;
  const [listing, result] = await Promise.all([getListing(id), getPreview(id)]);
  const title = listingTitle(listing);
  const breadcrumbs = [
    { label: 'Listings', href: routes.sellingListings },
    { label: title, href: sellingListingPath(id) },
    { label: 'Preview' },
  ];
  if (result.kind === 'incomplete') {
    return (
      <Container className="pt-6 pb-section lg:pt-10">
        <AreaHeading
          breadcrumbs={breadcrumbs}
          title="There is nothing to preview yet"
          lead="The lot page needs these facts before it can be drawn."
          actions={
            <LinkButton href={sellingListingStepPath(id, 'review')} variant="secondary">
              See everything that is missing
            </LinkButton>
          }
        />
        <ul className="max-w-2xl border-t border-mineral">
          {gaps(result.completeness)
            .filter(({ step }) => !['documents', 'photographs', 'reserve'].includes(step.id))
            .flatMap(({ step, items }) =>
              items.map((item) => (
                <li
                  key={`${item.section}.${item.field}`}
                  className="flex flex-wrap justify-between gap-x-4 border-b border-mineral py-3"
                >
                  <TextLink href={fieldPath(id, item.section, item.field)}>{item.label}</TextLink>
                  <span className="text-small text-graphite">{step.label}</span>
                </li>
              )),
            )}
        </ul>
      </Container>
    );
  }

  const { preview } = result;
  const { vehicle, history, condition } = preview;
  const waiting = preview.images_awaiting_review;
  const back = listing.actions.edit
    ? { href: sellingListingStepPath(id, 'review'), label: 'Back to the form' }
    : { href: sellingListingPath(id), label: 'Back to the listing' };
  return (
    <div data-preview>
      <Container className="pt-6">
        <Notice
          tone="attention"
          title="This is a preview. Only you can see it."
          actions={
            <LinkButton size="sm" variant="secondary" href={back.href}>
              {back.label}
            </LinkButton>
          }
        >
          {waiting > 0
            ? `${formatCount(waiting, 'photograph')} still ${waiting === 1 ? 'awaits' : 'await'} review. Buyers see ${waiting === 1 ? 'it' : 'them'} only after staff have checked ${waiting === 1 ? 'it' : 'them'} and hidden number plates and personal details.`
            : 'Everything else is as bidders see it.'}
        </Notice>
      </Container>
      <LotPageLayout
        header={
          <PageHeader
            breadcrumbs={breadcrumbs}
            className="pt-6 pb-6 lg:pt-8 lg:pb-8"
            eyebrow={vehicle.pickup_city}
            title={<VehicleTitle>{preview.title}</VehicleTitle>}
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
        gallery={<LotGallery media={preview.media} title={preview.title} />}
        bidding={
          <BiddingLater
            published={preview.canonical_path}
            noReserve={listing.reserve.reserve_choice === 'no_reserve'}
          />
        }
        sections={sections}
      >
        <LotSection id="condition" title="Condition index">
          <ConditionIndex findings={condition.findings} />
          <InspectionSummary inspection={condition.inspection} />
        </LotSection>
        <SpecificationTable vehicle={vehicle} verificationLabels={preview.verification_labels} />
        <LotSection
          id="history"
          title="History"
          lead="What the seller declared about the car’s past, and the records that were seen for it."
        >
          <OwnershipHistory history={history} verificationLabels={preview.verification_labels} />
          <ServiceRecords
            records={condition.service_records}
            summary={history.service_history_summary}
          />
          <Disclosures
            disclosures={condition.disclosures}
            accidentHistory={history.accident_history}
          />
        </LotSection>
        <SellerStatement seller={preview.seller} />
        <VerificationLabels labels={preview.verification_labels} definitions={labelDefinitions} />
        <CollectionAndViewing
          pickupCity={vehicle.pickup_city}
          viewing={preview.viewing}
          lotTitle={preview.title}
          viewer="verified"
          open
          returnTo={sellingListingPreviewPath(id)}
        />
        <Questions
          questions={[]}
          total={0}
          viewer="verified"
          open
          returnTo={sellingListingPreviewPath(id)}
        />
      </LotPageLayout>
    </div>
  );
}
