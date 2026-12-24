import type { Metadata } from 'next';
import type { ReactNode } from 'react';
import { AreaHeading } from '@/components/layout/area-heading';
import {
  DeleteDraftButton,
  RelistButton,
  WithdrawButton,
} from '@/components/selling/listing-actions';
import {
  factsOf,
  listingState,
  listingTitle,
  readOnlyReason,
} from '@/components/selling/listing-status.logic';
import {
  listingSteps,
  optionalContent,
  requestsFor,
  resumeStep,
  stepStates,
  stepStateWords,
} from '@/components/selling/listing-steps.logic';
import { ListingTimeline } from '@/components/selling/listing-timeline';
import { getListing, getRecentSales } from '@/components/selling/seller-data';
import { LinkButton, TextLink } from '@/components/ui/link';
import { StatusLabel } from '@/components/ui/status-label';
import { Heading, Text } from '@/components/ui/typography';
import type { Schema } from '@/lib/api/types';
import { formatCount } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import {
  lotPath,
  routes,
  sellingListingPath,
  sellingListingPreviewPath,
  sellingListingQuestionsPath,
  sellingListingStepPath,
  sellingListingViewingsPath,
} from '@/lib/routes';
import { requireUser } from '@/lib/session';

interface ListingPageProps {
  params: Promise<{ id: string }>;
}

export async function generateMetadata({ params }: ListingPageProps): Promise<Metadata> {
  await requireUser();
  const { id } = await params;
  const listing = await getListing(id);
  return pageMetadata({
    title: listingTitle(listing),
    path: sellingListingPath(id),
    noindex: true,
  });
}

/** What a published lot brings the seller: questions and viewing requests. */
function AtAuction({ listing }: { listing: Schema<'SellerListing'> }) {
  if (!listing.auction) return null;
  const { pending_questions, open_viewing_requests } = listing.auction;
  const entries = [
    {
      href: sellingListingQuestionsPath(listing.id),
      label: 'Questions',
      waiting: pending_questions,
      words:
        pending_questions > 0
          ? `${formatCount(pending_questions, 'question')} to answer`
          : 'None waiting',
    },
    {
      href: sellingListingViewingsPath(listing.id),
      label: 'Viewing requests',
      waiting: open_viewing_requests,
      words: open_viewing_requests > 0 ? `${open_viewing_requests} to reply to` : 'None waiting',
    },
  ];
  return (
    <section aria-labelledby="bidders-title">
      <Heading level={2} size="title-3" id="bidders-title">
        From bidders
      </Heading>
      <ul className="mt-3 border-t border-mineral">
        {entries.map((entry) => (
          <li
            key={entry.href}
            className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1 border-b border-mineral py-3"
          >
            <TextLink href={entry.href}>{entry.label}</TextLink>
            <span
              className={entry.waiting > 0 ? 'text-small text-amber' : 'text-small text-graphite'}
            >
              {entry.words}
            </span>
          </li>
        ))}
      </ul>
    </section>
  );
}

/** Every step of the form with its state, or the way to read it once it is closed. */
function Contents({ listing }: { listing: Schema<'SellerListing'> }) {
  const { edit } = listing.actions;
  const states = stepStates(listing.completeness, optionalContent(listing));
  // Nothing is submitted from a listing that is closed to changes.
  const steps = edit ? listingSteps : listingSteps.filter((step) => step.id !== 'review');
  return (
    <section aria-labelledby="contents-title">
      <Heading level={2} size="title-3" id="contents-title">
        {edit ? 'Your submission' : 'What you submitted'}
      </Heading>
      {!edit && (
        <Text size="small" tone="muted" className="mt-1">
          {readOnlyReason(listing.status)}
        </Text>
      )}
      <ul className="mt-3 border-t border-mineral">
        {steps.map((step) => {
          const requests = requestsFor(listing, step.id).length;
          return (
            <li
              key={step.id}
              className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1 border-b border-mineral py-2.5"
            >
              <TextLink href={sellingListingStepPath(listing.id, step.id)}>{step.label}</TextLink>
              {edit && (
                <span
                  className={requests > 0 ? 'text-small text-amber' : 'text-small text-graphite'}
                >
                  {requests > 0
                    ? `${formatCount(requests, 'change')} requested`
                    : stepStateWords(states[step.id])}
                </span>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}

/** The one thing to do now, if there is one. */
function mainAction(listing: Schema<'SellerListing'>): ReactNode {
  const { actions, completeness, id } = listing;
  if (actions.edit) {
    const ready = completeness.complete && listing.status === 'draft';
    return (
      <LinkButton href={sellingListingStepPath(id, ready ? 'review' : resumeStep(listing))}>
        {ready
          ? 'Review and submit'
          : listing.status === 'draft'
            ? 'Continue the submission'
            : 'Make the changes'}
      </LinkButton>
    );
  }
  if (actions.relist) return <RelistButton listingId={id} />;
  return null;
}

export default async function ListingPage({ params }: ListingPageProps) {
  await requireUser();
  const { id } = await params;
  const listing = await getListing(id);
  const sales = listing.settlement_id ? await getRecentSales() : [];
  const sale = sales.find((entry) => entry.id === listing.settlement_id) ?? null;
  const state = listingState(factsOf(listing));
  const title = listingTitle(listing);
  const { actions } = listing;
  return (
    <>
      <AreaHeading
        breadcrumbs={[{ label: 'Listings', href: routes.sellingListings }, { label: title }]}
        title={title}
        lead={state.next}
        actions={mainAction(listing)}
      />
      <p className="-mt-3 mb-8 flex flex-wrap items-center gap-x-6 gap-y-2">
        <StatusLabel tone={state.tone}>{state.label}</StatusLabel>
        {listing.auction ? (
          <TextLink href={lotPath(listing.auction.lot.slug)} className="text-small">
            Open the lot page
          </TextLink>
        ) : (
          <TextLink href={sellingListingPreviewPath(id)} className="text-small">
            Preview the lot page
          </TextLink>
        )}
      </p>
      <div className="grid grid-cols-1 gap-x-gutter gap-y-12 lg:grid-cols-10">
        <section aria-labelledby="progress-title" className="min-w-0 lg:col-span-6">
          <Heading level={2} size="title-3" id="progress-title" className="mb-5">
            Progress
          </Heading>
          <ListingTimeline listing={listing} sale={sale} />
        </section>
        <div className="flex min-w-0 flex-col gap-10 lg:col-span-4">
          <AtAuction listing={listing} />
          <Contents listing={listing} />
          {(actions.withdraw || actions.delete) && (
            <section aria-labelledby="end-title">
              <Heading level={2} size="title-3" id="end-title">
                {actions.delete ? 'Delete the draft' : 'Withdraw'}
              </Heading>
              <Text size="small" tone="muted" className="mt-1 mb-3">
                {actions.delete
                  ? 'You can delete it as long as it has not been submitted.'
                  : 'You can end the listing until its auction is published. After that only staff can cancel it.'}
              </Text>
              {actions.delete ? (
                <DeleteDraftButton listingId={id} />
              ) : (
                <WithdrawButton listingId={id} />
              )}
            </section>
          )}
        </div>
      </div>
    </>
  );
}
