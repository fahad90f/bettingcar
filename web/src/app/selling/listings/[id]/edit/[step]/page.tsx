import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import type { ReactNode } from 'react';
import { AreaHeading } from '@/components/layout/area-heading';
import { ListingEditor } from '@/components/selling/listing-editor';
import { listingTitle, readOnlyReason } from '@/components/selling/listing-status.logic';
import {
  findStep,
  requestsFor,
  stepWords,
  type StepId,
} from '@/components/selling/listing-steps.logic';
import { getListing, getListingMedia, getSellerProfile } from '@/components/selling/seller-data';
import { StepSummary } from '@/components/selling/step-summary';
import { AuthorityStep } from '@/components/selling/steps/authority-step';
import { CollectionStep } from '@/components/selling/steps/collection-step';
import { DocumentsStep } from '@/components/selling/steps/documents-step';
import { FaultsStep } from '@/components/selling/steps/faults-step';
import { HistoryStep } from '@/components/selling/steps/history-step';
import { IdentificationStep } from '@/components/selling/steps/identification-step';
import { PhotographsStep } from '@/components/selling/steps/photographs-step';
import { ReserveStep } from '@/components/selling/steps/reserve-step';
import { ReviewStep } from '@/components/selling/steps/review-step';
import { ServiceStep } from '@/components/selling/steps/service-step';
import { SpecificationStep } from '@/components/selling/steps/specification-step';
import { LinkButton } from '@/components/ui/link';
import { Notice } from '@/components/ui/notice';
import { pageMetadata } from '@/lib/metadata';
import { routes, sellingListingPath, sellingListingStepPath } from '@/lib/routes';
import { requireUser } from '@/lib/session';

interface StepPageProps {
  params: Promise<{ id: string; step: string }>;
}

const steps: Record<Exclude<StepId, 'review'>, ReactNode> = {
  authority: <AuthorityStep />,
  identification: <IdentificationStep />,
  specification: <SpecificationStep />,
  history: <HistoryStep />,
  faults: <FaultsStep />,
  service: <ServiceStep />,
  photographs: <PhotographsStep />,
  documents: <DocumentsStep />,
  collection: <CollectionStep />,
  reserve: <ReserveStep />,
};

export async function generateMetadata({ params }: StepPageProps): Promise<Metadata> {
  await requireUser();
  const { id, step: slug } = await params;
  const step = findStep(slug);
  if (!step) notFound();
  const listing = await getListing(id);
  const { label } = stepWords(step, !listing.actions.edit);
  return pageMetadata({
    title: `${label}, ${listingTitle(listing)}`,
    path: sellingListingStepPath(id, step.id),
    noindex: true,
  });
}

export default async function ListingStepPage({ params }: StepPageProps) {
  const session = await requireUser();
  const { id, step: slug } = await params;
  const step = findStep(slug);
  if (!step) notFound();
  const [listing, media, profile] = await Promise.all([
    getListing(id),
    getListingMedia(id),
    getSellerProfile(),
  ]);
  const reason = listing.actions.edit ? null : readOnlyReason(listing.status);
  const requests = requestsFor(listing, step.id);
  const { label, lead } = stepWords(step, reason !== null);
  return (
    <>
      <AreaHeading
        breadcrumbs={[
          { label: 'Listings', href: routes.sellingListings },
          { label: listingTitle(listing), href: sellingListingPath(id) },
          { label },
        ]}
        title={label}
        lead={lead}
      />
      <ListingEditor key={id} listing={listing} media={media} step={step.id} readOnly={!!reason}>
        {reason && (
          <Notice
            className="mb-8"
            title="For reading only"
            actions={
              <LinkButton size="sm" variant="secondary" href={sellingListingPath(id)}>
                Back to the listing
              </LinkButton>
            }
          >
            {reason}
          </Notice>
        )}
        {!reason && requests.length > 0 && (
          <Notice tone="attention" title="What the reviewer asked for" className="mb-8">
            <ul className="flex flex-col gap-1">
              {requests.map((message) => (
                <li key={message}>{message}</li>
              ))}
            </ul>
          </Notice>
        )}
        {reason ? (
          <StepSummary step={step.id} listing={listing} media={media} />
        ) : step.id === 'review' ? (
          <ReviewStep
            readiness={{
              contactVerified: session.email_verified && session.phone_verified,
              profileSent: profile.status !== 'draft',
            }}
          />
        ) : (
          steps[step.id]
        )}
      </ListingEditor>
    </>
  );
}
