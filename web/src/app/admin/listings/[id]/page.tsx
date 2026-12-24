import type { Metadata } from 'next';
import { notFound } from 'next/navigation';
import { cache } from 'react';
import { adminAccess, mayOpenDocument } from '@/components/admin/access';
import { photographAnchor } from '@/components/admin/blocker-list';
import { FindingsEditor } from '@/components/admin/findings-editor';
import { InspectionForm } from '@/components/admin/inspection-form';
import { isRecordId } from '@/components/admin/list-query.logic';
import { ListingDecision } from '@/components/admin/listing-decision';
import {
  approvalChecks,
  awaitsRedactionReview,
  isPublicMedia,
  photographName,
  type ListingCheck,
} from '@/components/admin/listing-checks.logic';
import { PhotographReview } from '@/components/admin/photograph-review';
import { readRecord } from '@/components/admin/read';
import { AsideGroup, RecordLayout } from '@/components/admin/record-layout';
import { RecordSection } from '@/components/admin/record-section';
import { RecordStatus } from '@/components/admin/record-status';
import { VerificationEditor } from '@/components/admin/verification-editor';
import { AreaHeading } from '@/components/layout/area-heading';
import { DateTime } from '@/components/ui/date-time';
import { LinkButton, TextLink } from '@/components/ui/link';
import { Text } from '@/components/ui/typography';
import { photoSlots, verificationLabels } from '@/config/market';
import { serverApi } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { formatLot, toMarketDateInput } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { can } from '@/lib/permissions';
import { requestTime } from '@/lib/request-time';
import { adminRecordPath, routes, withQuery } from '@/lib/routes';
import { requireStaff } from '@/lib/session';
import {
  Documents,
  Duplicates,
  Findings,
  Inspections,
  ReviewHistory,
  ServiceAndDisclosures,
  Verifications,
} from './_sections/evidence-sections';
import {
  Collection,
  History,
  Identification,
  ReserveAndSchedule,
  SellerAndAuthority,
  Specification,
} from './_sections/seller-sections';

interface ListingPageProps {
  params: Promise<{ id: string }>;
}

const getListing = cache(async (id: string) => {
  if (!isRecordId(id)) notFound();
  const api = await serverApi();
  return readRecord(api.GET('/v1/admin/listings/{id}', { params: { path: { id } } }));
});

const sections = [
  ['authority', 'Seller and authority'],
  ['identification', 'Identification'],
  ['specification', 'Specification'],
  ['history', 'History and description'],
  ['collection', 'Collection and viewing'],
  ['reserve', 'Reserve and schedule'],
  ['photographs', 'Photographs'],
  ['documents', 'Documents'],
  ['condition', 'Condition index'],
  ['records', 'Service records and disclosures'],
  ['inspections', 'Inspections'],
  ['verification', 'Verification labels'],
  ['reviews', 'Earlier reviews'],
] as const;

export async function generateMetadata({ params }: ListingPageProps): Promise<Metadata> {
  await requireStaff(...adminAccess.listings);
  const { id } = await params;
  const listing = await getListing(id);
  return pageMetadata({
    title: `Listing: ${listing.title}`,
    path: adminRecordPath('listing', id),
    noindex: true,
  });
}

export default async function ListingPage({ params }: ListingPageProps) {
  const session = await requireStaff(...adminAccess.listings);
  const listing = await getListing((await params).id);

  const reviews = can(session, 'listings.review');
  const open =
    listing.status === 'submitted' ||
    listing.status === 'changes_requested' ||
    listing.status === 'approved';
  const edits = reviews && open;
  const mayOpen = (purpose: Schema<'MediaPurpose'>) => mayOpenDocument(session, purpose);

  const publicMedia = listing.media.filter(isPublicMedia);
  const photographs = publicMedia
    .filter((asset) => asset.status !== 'removed' && asset.status !== 'pending_upload')
    .map((asset) => ({ asset, name: photographName(asset, publicMedia, photoSlots) }));
  const checks = approvalChecks(listing, photoSlots);

  return (
    <>
      <AreaHeading
        breadcrumbs={[{ label: 'Listings', href: routes.adminListings }, { label: listing.title }]}
        title={listing.title}
        lead={<RecordStatus kind="listing" value={listing.status} />}
      />
      <Duplicates listing={listing} />
      <RecordLayout
        aside={
          <>
            <DecisionGroup
              listing={listing}
              reviews={reviews}
              checks={checks}
              ownId={session.user.id}
            />
            <AuctionGroup
              listing={listing}
              mayOpenAuction={can(session, ...adminAccess.auctions)}
              mayDraft={can(session, 'auctions.manage')}
            />
            <AsideGroup title="On this page">
              <ul className="flex flex-col gap-1 text-small">
                {sections.map(([id, title]) => (
                  <li key={id}>
                    <TextLink href={`#${id}`}>{title}</TextLink>
                  </li>
                ))}
              </ul>
            </AsideGroup>
          </>
        }
      >
        <SellerAndAuthority listing={listing} linkSeller={can(session, ...adminAccess.sellers)} />
        <Identification listing={listing} />
        <Specification listing={listing} />
        <History listing={listing} />
        <Collection listing={listing} />
        <ReserveAndSchedule listing={listing} />

        <RecordSection
          id="photographs"
          title="Photographs"
          lead={
            listing.frozen_at
              ? 'The auction is published, so these are the pictures buyers bid on. One that turns out to show something private can still be taken down.'
              : 'Every photograph is checked for number plates, faces and papers before it can be published.'
          }
        >
          {photographs.length === 0 ? (
            <Text tone="muted">No photograph has been uploaded.</Text>
          ) : (
            <PhotographReview
              mode={
                !can(session, 'media.review') ? 'read' : listing.frozen_at ? 'frozen' : 'review'
              }
              photographs={photographs.map(({ asset, name }) => ({
                id: asset.id,
                name,
                status: asset.status,
                redactionStatus: asset.redaction_status,
                boxes: asset.redaction_boxes,
                image: asset.preview,
                caption: asset.caption,
                reason: asset.reject_reason ?? asset.removed_reason,
                waiting: awaitsRedactionReview(asset),
              }))}
            />
          )}
        </RecordSection>

        <Documents listing={listing} mayOpen={mayOpen} />

        <Findings
          listing={listing}
          actions={
            edits && (
              <FindingsEditor
                listingId={listing.id}
                findings={listing.findings.filter(
                  ({ source }) => source === 'independent_inspection',
                )}
                photographs={photographs
                  .filter(({ asset }) => asset.status === 'ready' || asset.status === 'published')
                  .map(({ asset, name }) => ({ id: asset.id, name, image: asset.preview }))}
                hasIndependentInspection={listing.inspections.some(
                  ({ source }) => source === 'independent',
                )}
              />
            )
          }
        />

        <ServiceAndDisclosures listing={listing} mayOpen={mayOpen} />

        <Inspections
          listing={listing}
          mayOpen={mayOpen}
          actions={
            edits && (
              <InspectionForm
                listingId={listing.id}
                reports={listing.media
                  .filter(
                    (asset) =>
                      asset.purpose === 'inspection_report' &&
                      (asset.status === 'ready' || asset.status === 'published'),
                  )
                  .map((asset, index) => ({
                    id: asset.id,
                    name: asset.original_filename ?? `Report ${index + 1}`,
                  }))}
                today={toMarketDateInput(requestTime())}
              />
            )
          }
        />

        <Verifications
          listing={listing}
          actions={
            edits && (
              <VerificationEditor
                listingId={listing.id}
                definitions={verificationLabels}
                facts={{
                  seller: { seller_status: listing.seller.seller_status },
                  media: listing.media.map(({ purpose, status }) => ({ purpose, status })),
                  inspections: listing.inspections.map(({ source }) => ({ source })),
                }}
                current={listing.verifications.map(({ code, note }) => ({ code, note }))}
              />
            )
          }
        />

        <ReviewHistory listing={listing} />
      </RecordLayout>
    </>
  );
}

function DecisionGroup({
  listing,
  reviews,
  checks,
  ownId,
}: {
  listing: Schema<'AdminListing'>;
  reviews: boolean;
  checks: readonly ListingCheck[];
  ownId: string;
}) {
  if (listing.status !== 'submitted') {
    return (
      <AsideGroup title="Decision">
        <Text size="small" tone="muted">
          {
            {
              draft: 'The seller has not submitted this listing.',
              changes_requested:
                'Changes were requested. The seller can correct the listing and submit it again.',
              approved: 'Approved. Nothing is left to decide.',
              in_auction: 'Its auction is published, so the listing cannot change any more.',
              completed: 'Its auction is over.',
              withdrawn: 'The seller withdrew this listing.',
              rejected: 'Rejected. The seller cannot submit it again.',
              cancelled: 'Cancelled.',
            }[listing.status]
          }
        </Text>
        {listing.closed_reason && <Text size="small">Reason: {listing.closed_reason}</Text>}
        {listing.approved_by && listing.approved_at && (
          <Text size="small" tone="muted">
            Approved by {listing.approved_by.display_name}, <DateTime value={listing.approved_at} />
          </Text>
        )}
      </AsideGroup>
    );
  }
  if (!reviews) {
    return (
      <AsideGroup title="Decision">
        <Text size="small" tone="muted">
          Waits for a reviewer. Your role reads listings and does not decide about them.
        </Text>
      </AsideGroup>
    );
  }
  return (
    <AsideGroup title="Decide">
      {listing.submitted_at && (
        <Text size="small" tone="muted">
          Submission {listing.revision}, <DateTime value={listing.submitted_at} />
        </Text>
      )}
      {checks.length > 0 ? (
        <div>
          <Text size="small" className="font-semibold">
            In the way of an approval
          </Text>
          <ul className="mt-2 flex list-disc flex-col gap-1 pl-5 text-small">
            {checks.map((check) => (
              <li key={check.key}>
                {check.assetId ? (
                  <TextLink href={`#${photographAnchor(check.assetId)}`}>{check.text}</TextLink>
                ) : (
                  check.text
                )}
              </li>
            ))}
          </ul>
        </div>
      ) : (
        <Text size="small">Every check that can be made from this page has passed.</Text>
      )}
      <Text size="small" tone="muted">
        Telephone numbers, addresses and web links in the seller’s texts are looked for when you
        approve, and named one by one if there are any.
      </Text>
      {listing.seller.user.id === ownId ? (
        <Text size="small" tone="muted">
          This is your own listing. Somebody else has to decide.
        </Text>
      ) : (
        <ListingDecision listingId={listing.id} checks={checks.length} />
      )}
    </AsideGroup>
  );
}

function AuctionGroup({
  listing,
  mayOpenAuction,
  mayDraft,
}: {
  listing: Schema<'AdminListing'>;
  mayOpenAuction: boolean;
  mayDraft: boolean;
}) {
  const { auction } = listing;
  if (!auction && listing.status !== 'approved') return null;
  return (
    <AsideGroup title="Auction">
      {auction ? (
        <>
          <Text size="small">
            {mayOpenAuction ? (
              <TextLink href={adminRecordPath('auction', auction.auction_id)}>
                {formatLot(auction.lot_number)}
              </TextLink>
            ) : (
              formatLot(auction.lot_number)
            )}
          </Text>
          <RecordStatus kind="auction" value={auction.status} />
        </>
      ) : mayDraft ? (
        <LinkButton href={withQuery(routes.adminNewAuction, { listing: listing.id })}>
          Draft an auction
        </LinkButton>
      ) : (
        <Text size="small" tone="muted">
          An auction manager can now draft an auction from it.
        </Text>
      )}
    </AsideGroup>
  );
}
