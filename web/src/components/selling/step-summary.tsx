import type { ReactNode } from 'react';
import { CalendarDate } from '@/components/lot/calendar-date';
import {
  assemblyLabels,
  authorityToSellLabels,
  bodyTypeLabels,
  disclosureKindLabels,
  drivetrainLabels,
  fuelTypeLabels,
  registrationStatusLabels,
  severityLabels,
  transmissionLabels,
} from '@/components/lot/labels';
import { SourceLabel } from '@/components/lot/source-label';
import { EvidenceLink } from '@/components/settlement/evidence-link';
import { DateTime } from '@/components/ui/date-time';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { LinkButton, TextLink } from '@/components/ui/link';
import { Money } from '@/components/ui/money';
import { Heading, Text } from '@/components/ui/typography';
import { VehicleImage } from '@/components/ui/vehicle-image';
import type { Schema } from '@/lib/api/types';
import { formatCount, formatDistance, formatNumber } from '@/lib/format';
import { legalPath, sellingListingPreviewPath } from '@/lib/routes';
import { declarationLabels } from './conflict.logic';
import type { StepId } from './listing-steps.logic';
import { photoGroups } from './photo-order.logic';

const NONE = 'None';

function Long({ children }: { children: string | null }) {
  return children ? <span className="whitespace-pre-line">{children}</span> : NONE;
}

function Entries({
  title,
  empty,
  children,
}: {
  title: string;
  empty: string;
  children: ReactNode[];
}) {
  return (
    <section className="mt-8">
      <Heading level={2} size="heading">
        {title}
      </Heading>
      {children.length === 0 ? (
        <Text tone="muted" className="mt-1">
          {empty}
        </Text>
      ) : (
        <ul className="mt-3 border-t border-mineral">{children}</ul>
      )}
    </section>
  );
}

function Photographs({ media }: { media: Schema<'SellerListingMedia'> }) {
  const groups = [
    {
      title: 'Guided photographs',
      photographs: media.slots.flatMap(({ slot, assets }) =>
        assets.map((asset) => ({ asset, label: slot.label })),
      ),
    },
    ...photoGroups(media.other_photos, {}).map((group) => ({
      title: group.label,
      photographs: group.assets.map((asset) => ({
        asset,
        label: asset.caption ?? asset.alt_text ?? asset.preview?.alt ?? 'Photograph',
      })),
    })),
  ].filter((group) => group.photographs.length > 0);
  if (groups.length === 0) return <Text tone="muted">There are no photographs.</Text>;
  return (
    <div className="flex flex-col gap-8">
      {groups.map((group) => (
        <section key={group.title}>
          <Heading level={2} size="heading" className="mb-3">
            {group.title}
          </Heading>
          <ul className="grid grid-cols-2 gap-4 sm:grid-cols-3">
            {group.photographs.map(({ asset, label }) => (
              <li key={asset.id}>
                <VehicleImage image={asset.preview} ratio="4:3" sizes="16rem" />
                <p className="mt-1.5 text-small break-words text-graphite">{label}</p>
              </li>
            ))}
          </ul>
        </section>
      ))}
    </div>
  );
}

function Documents({ media }: { media: Schema<'SellerListingMedia'> }) {
  const titles: Partial<Record<Schema<'MediaPurpose'>, string>> = {
    ownership_document: 'Ownership document',
    authority_document: 'The owner’s written authority',
    inspection_report: 'Inspection report',
    service_evidence: 'Service evidence',
  };
  if (media.documents.length === 0) return <Text tone="muted">There are no documents.</Text>;
  return (
    <ul className="border-t border-mineral">
      {media.documents.map((asset) => (
        <li
          key={asset.id}
          className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 border-b border-mineral py-3"
        >
          <div className="min-w-0">
            <p className="font-medium">{titles[asset.purpose] ?? 'Document'}</p>
            <p className="text-small break-words text-graphite">{asset.original_filename}</p>
          </div>
          {asset.status === 'ready' && (
            <EvidenceLink
              assetId={asset.id}
            >{`Open ${asset.original_filename ?? 'the file'}`}</EvidenceLink>
          )}
        </li>
      ))}
    </ul>
  );
}

/** What was entered in one step, for a listing that can no longer be changed. */
export function StepSummary({
  step,
  listing,
  media,
}: {
  step: StepId;
  listing: Schema<'SellerListing'>;
  media: Schema<'SellerListingMedia'>;
}) {
  const { authority, identification, specification, history, collection, reserve, terms } = listing;
  switch (step) {
    case 'authority':
      return (
        <DescriptionList>
          <DescriptionItem label="Who sells">
            {authority.authority_to_sell && authorityToSellLabels[authority.authority_to_sell]}
          </DescriptionItem>
          <DescriptionItem label="Owners so far">
            {authority.owners_count === null ? null : formatNumber(authority.owners_count)}
          </DescriptionItem>
          <DescriptionItem label="About the ownership">
            <Long>{authority.ownership_notes}</Long>
          </DescriptionItem>
        </DescriptionList>
      );
    case 'identification':
      return (
        <DescriptionList>
          <DescriptionItem label="Chassis number">
            <span className="tabular">{identification.chassis_number_masked ?? NONE}</span>
          </DescriptionItem>
          <DescriptionItem label="Registration">
            {identification.registration_status &&
              registrationStatusLabels[identification.registration_status]}
          </DescriptionItem>
          <DescriptionItem label="Registration number">
            <span className="tabular">{identification.registration_number_masked ?? NONE}</span>
          </DescriptionItem>
          <DescriptionItem label="Registered in">
            {identification.registration_region}
          </DescriptionItem>
          <DescriptionItem label="Registration year">
            {identification.registration_year}
          </DescriptionItem>
        </DescriptionList>
      );
    case 'specification':
      return (
        <DescriptionList>
          <DescriptionItem label="Make">{specification.make}</DescriptionItem>
          <DescriptionItem label="Model">{specification.model}</DescriptionItem>
          <DescriptionItem label="Trim">{specification.trim}</DescriptionItem>
          <DescriptionItem label="Model year">{specification.year}</DescriptionItem>
          <DescriptionItem label="Body type">
            {specification.body_type && bodyTypeLabels[specification.body_type]}
          </DescriptionItem>
          <DescriptionItem label="Odometer">
            {specification.mileage_km === null ? null : formatDistance(specification.mileage_km)}
          </DescriptionItem>
          <DescriptionItem label="Fuel type">
            {specification.fuel_type && fuelTypeLabels[specification.fuel_type]}
          </DescriptionItem>
          <DescriptionItem label="Transmission">
            {specification.transmission && transmissionLabels[specification.transmission]}
          </DescriptionItem>
          <DescriptionItem label="Drivetrain">
            {specification.drivetrain && drivetrainLabels[specification.drivetrain]}
          </DescriptionItem>
          <DescriptionItem label="Engine">
            {specification.engine_cc === null
              ? null
              : `${formatNumber(specification.engine_cc)} cc`}
          </DescriptionItem>
          <DescriptionItem label="Assembly">
            {specification.assembly && assemblyLabels[specification.assembly]}
          </DescriptionItem>
          <DescriptionItem label="Exterior colour">{specification.exterior_color}</DescriptionItem>
          <DescriptionItem label="Interior colour">{specification.interior_color}</DescriptionItem>
          <DescriptionItem label="Seats">{specification.seats}</DescriptionItem>
        </DescriptionList>
      );
    case 'history':
      return (
        <>
          <DescriptionList>
            <DescriptionItem label="Accidents">
              {history.accident_history && declarationLabels[history.accident_history]}
            </DescriptionItem>
            <DescriptionItem label="Liens">
              {history.lien_status && declarationLabels[history.lien_status]}
            </DescriptionItem>
            <DescriptionItem label="Your description">
              <Long>{history.seller_description}</Long>
            </DescriptionItem>
          </DescriptionList>
          <Entries title="Disclosures" empty="None were made.">
            {listing.disclosures.map((entry) => (
              <li key={entry.id} className="border-b border-mineral py-3">
                <p className="flex flex-wrap items-center gap-x-3 font-medium">
                  {disclosureKindLabels[entry.kind]}
                  <SourceLabel kind={entry.source} />
                </p>
                <p className="mt-0.5 whitespace-pre-line">{entry.description}</p>
                {entry.occurred_on && (
                  <p className="mt-0.5 text-small text-graphite">
                    <CalendarDate value={entry.occurred_on} />
                  </p>
                )}
              </li>
            ))}
          </Entries>
        </>
      );
    case 'faults':
      return (
        <>
          <DescriptionList>
            <DescriptionItem label="In one sentence">
              <Long>{history.known_faults_summary}</Long>
            </DescriptionItem>
          </DescriptionList>
          <Entries title="Faults" empty="None were listed.">
            {listing.findings.map((entry) => (
              <li key={entry.id} className="border-b border-mineral py-3">
                <p className="flex flex-wrap items-center gap-x-3 font-medium">
                  <span className="text-graphite tabular">{entry.seq}</span>
                  {entry.finding}
                  <SourceLabel kind={entry.source} />
                </p>
                <p className="mt-0.5 text-small text-graphite">
                  {entry.area} · {severityLabels[entry.severity]}
                </p>
                {entry.description && <p className="mt-1">{entry.description}</p>}
              </li>
            ))}
          </Entries>
        </>
      );
    case 'service':
      return (
        <>
          <DescriptionList>
            <DescriptionItem label="Service history">
              <Long>{history.service_history_summary}</Long>
            </DescriptionItem>
          </DescriptionList>
          <Entries title="Service records" empty="None were given.">
            {listing.service_records.map((entry) => (
              <li key={entry.id} className="border-b border-mineral py-3">
                <p className="flex flex-wrap items-center gap-x-3 font-medium">
                  {entry.summary}
                  <SourceLabel kind={entry.source} />
                </p>
                <p className="mt-0.5 text-small text-graphite">
                  <CalendarDate value={entry.serviced_on} />
                  {entry.odometer_km !== null && ` · ${formatDistance(entry.odometer_km)}`}
                  {entry.provider && ` · ${entry.provider}`}
                </p>
              </li>
            ))}
          </Entries>
        </>
      );
    case 'photographs':
      return <Photographs media={media} />;
    case 'documents':
      return <Documents media={media} />;
    case 'collection':
      return (
        <DescriptionList>
          <DescriptionItem label="City">{collection.pickup_city}</DescriptionItem>
          <DescriptionItem label="Pickup address" note="Private until the buyer has paid.">
            <Long>{collection.pickup_address}</Long>
          </DescriptionItem>
          <DescriptionItem label="Viewing before the auction ends">
            {collection.viewing_available ? 'Offered' : 'Not offered'}
          </DescriptionItem>
          {collection.viewing_available && (
            <DescriptionItem label="When">
              <Long>{collection.viewing_notes}</Long>
            </DescriptionItem>
          )}
        </DescriptionList>
      );
    case 'reserve':
      return (
        <DescriptionList>
          <DescriptionItem label="Reserve" note="Confidential.">
            {reserve.reserve ? <Money value={reserve.reserve} /> : 'No reserve'}
          </DescriptionItem>
          <DescriptionItem label="Opening bid you suggested">
            {reserve.proposed_opening_bid ? (
              <Money value={reserve.proposed_opening_bid} />
            ) : (
              'Left to staff'
            )}
          </DescriptionItem>
          <DescriptionItem label="Preferred start">
            {reserve.proposed_start_at ? (
              <DateTime value={reserve.proposed_start_at} />
            ) : (
              'Left to staff'
            )}
          </DescriptionItem>
          <DescriptionItem label="Length of the auction">
            {reserve.proposed_duration_days
              ? formatCount(reserve.proposed_duration_days, 'day')
              : 'Left to staff'}
          </DescriptionItem>
        </DescriptionList>
      );
    case 'review':
      return (
        <>
          <DescriptionList>
            <DescriptionItem label="Submitted">
              {listing.submitted_at ? <DateTime value={listing.submitted_at} /> : 'Never submitted'}
            </DescriptionItem>
            {terms.accepted_version && (
              <DescriptionItem label="Terms accepted">
                <TextLink href={legalPath('seller_terms', terms.accepted_version)}>
                  {terms.current.title}, version {terms.accepted_version}
                </TextLink>
              </DescriptionItem>
            )}
          </DescriptionList>
          <LinkButton
            href={sellingListingPreviewPath(listing.id)}
            variant="secondary"
            className="mt-6"
          >
            Open the preview
          </LinkButton>
        </>
      );
  }
}
