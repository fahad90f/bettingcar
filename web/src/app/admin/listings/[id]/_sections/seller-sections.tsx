import { Email } from '@/components/admin/email';
import { declarationLabels } from '@/components/admin/labels';
import { RecordSection } from '@/components/admin/record-section';
import { RecordStatus } from '@/components/admin/record-status';
import { Statement } from '@/components/admin/statement';
import { Withheld } from '@/components/admin/withheld';
import {
  assemblyLabels,
  authorityToSellLabels,
  bodyTypeLabels,
  drivetrainLabels,
  fuelTypeLabels,
  registrationStatusLabels,
  sellerTypeLabels,
  transmissionLabels,
} from '@/components/lot/labels';
import { DateTime } from '@/components/ui/date-time';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { TextLink } from '@/components/ui/link';
import { Money } from '@/components/ui/money';
import type { Schema } from '@/lib/api/types';
import { formatCount, formatDistance, formatNumber } from '@/lib/format';
import { adminRecordPath } from '@/lib/routes';

type Listing = Schema<'AdminListing'>;

const word = <Key extends string>(labels: Readonly<Record<Key, string>>, value: Key | null) =>
  value === null ? null : labels[value];

/** Who is selling, and by what right. */
export function SellerAndAuthority({
  listing,
  linkSeller,
}: {
  listing: Listing;
  /** The person may open seller profiles. */
  linkSeller: boolean;
}) {
  const { seller, authority } = listing;
  return (
    <RecordSection id="authority" title="Seller and authority">
      <DescriptionList>
        <DescriptionItem label="Seller" note={<Email address={seller.user.email} />}>
          {linkSeller ? (
            <TextLink href={adminRecordPath('seller', seller.user.id)}>
              {seller.business_name ?? seller.legal_name ?? seller.user.display_name}
            </TextLink>
          ) : (
            (seller.business_name ?? seller.legal_name ?? seller.user.display_name)
          )}
        </DescriptionItem>
        <DescriptionItem label="Seller profile">
          <RecordStatus kind="seller" value={seller.seller_status} />
        </DescriptionItem>
        <DescriptionItem label="Type and city">
          {[sellerTypeLabels[seller.seller_type], seller.city].filter(Boolean).join(', ')}
        </DescriptionItem>
        <DescriptionItem label="Sells as">
          {word(authorityToSellLabels, authority.authority_to_sell)}
        </DescriptionItem>
        <DescriptionItem label="Owners so far">
          {authority.owners_count === null ? null : formatNumber(authority.owners_count)}
        </DescriptionItem>
      </DescriptionList>
      <div className="mt-5">
        <Statement label="Ownership, in the seller’s words">{authority.ownership_notes}</Statement>
      </div>
    </RecordSection>
  );
}

function Confidential({
  full,
  masked,
  withheld,
}: {
  full: string | null;
  masked: string | null;
  withheld: boolean;
}) {
  if (withheld) {
    return (
      <>
        {masked && <span className="block tabular">{masked}</span>}
        <span className="text-small">
          The full number: <Withheld />
        </span>
      </>
    );
  }
  return full ? <span className="wrap-anywhere tabular">{full}</span> : null;
}

/** How the vehicle is identified. The full numbers are for reviewers only. */
export function Identification({ listing }: { listing: Listing }) {
  const { identification, withheld } = listing;
  return (
    <RecordSection
      id="identification"
      title="Identification"
      lead="Compare the numbers with the ownership document and the photographs. The lot page shows the chassis number masked and no part of the registration number."
    >
      <DescriptionList>
        <DescriptionItem label="Chassis number">
          {identification.chassis_number === null &&
          identification.chassis_number_masked === null ? null : (
            <Confidential
              full={identification.chassis_number}
              masked={identification.chassis_number_masked}
              withheld={withheld.includes('chassis_number')}
            />
          )}
        </DescriptionItem>
        <DescriptionItem label="Registration number">
          {identification.registration_number === null &&
          identification.registration_number_masked === null ? (
            'None given'
          ) : (
            <Confidential
              full={identification.registration_number}
              masked={identification.registration_number_masked}
              withheld={withheld.includes('registration_number')}
            />
          )}
        </DescriptionItem>
        <DescriptionItem label="Registration">
          {word(registrationStatusLabels, identification.registration_status)}
        </DescriptionItem>
        <DescriptionItem label="Region and year">
          {[identification.registration_region, identification.registration_year]
            .filter((part) => part !== null)
            .join(', ')}
        </DescriptionItem>
      </DescriptionList>
    </RecordSection>
  );
}

export function Specification({ listing }: { listing: Listing }) {
  const { specification: car } = listing;
  return (
    <RecordSection id="specification" title="Specification">
      <DescriptionList columns={2}>
        <DescriptionItem label="Make">{car.make}</DescriptionItem>
        <DescriptionItem label="Model">{car.model}</DescriptionItem>
        <DescriptionItem label="Variant">{car.trim}</DescriptionItem>
        <DescriptionItem label="Year">{car.year}</DescriptionItem>
        <DescriptionItem label="Mileage">{formatDistance(car.mileage_km)}</DescriptionItem>
        <DescriptionItem label="Body">{word(bodyTypeLabels, car.body_type)}</DescriptionItem>
        <DescriptionItem label="Fuel">{word(fuelTypeLabels, car.fuel_type)}</DescriptionItem>
        <DescriptionItem label="Engine">
          {car.engine_cc === null ? null : `${formatNumber(car.engine_cc)} cc`}
        </DescriptionItem>
        <DescriptionItem label="Transmission">
          {word(transmissionLabels, car.transmission)}
        </DescriptionItem>
        <DescriptionItem label="Drivetrain">
          {word(drivetrainLabels, car.drivetrain)}
        </DescriptionItem>
        <DescriptionItem label="Exterior">{car.exterior_color}</DescriptionItem>
        <DescriptionItem label="Interior">{car.interior_color}</DescriptionItem>
        <DescriptionItem label="Seats">{car.seats}</DescriptionItem>
        <DescriptionItem label="Assembly">{word(assemblyLabels, car.assembly)}</DescriptionItem>
      </DescriptionList>
    </RecordSection>
  );
}

/** What the seller declared, and wrote for buyers to read. */
export function History({ listing }: { listing: Listing }) {
  const { history } = listing;
  return (
    <RecordSection
      id="history"
      title="History and description"
      lead="Published exactly as written. Look for telephone numbers, addresses and web links: none may be published."
    >
      <DescriptionList>
        <DescriptionItem label="Accidents">
          {word(declarationLabels, history.accident_history)}
        </DescriptionItem>
        <DescriptionItem label="Liens">
          {word(declarationLabels, history.lien_status)}
        </DescriptionItem>
      </DescriptionList>
      <div className="mt-5 flex flex-col gap-5">
        <Statement label="Description, in the seller’s words">
          {history.seller_description}
        </Statement>
        <Statement label="Known faults, in the seller’s words">
          {history.known_faults_summary}
        </Statement>
        <Statement label="Service history, in the seller’s words">
          {history.service_history_summary}
        </Statement>
      </div>
    </RecordSection>
  );
}

export function Collection({ listing }: { listing: Listing }) {
  const { collection, withheld } = listing;
  return (
    <RecordSection id="collection" title="Collection and viewing">
      <DescriptionList>
        <DescriptionItem label="City">{collection.pickup_city}</DescriptionItem>
        <DescriptionItem
          label="Pickup address"
          note="Never published. The buyer learns it after paying."
        >
          {withheld.includes('pickup_address') ? <Withheld /> : collection.pickup_address}
        </DescriptionItem>
        <DescriptionItem label="Viewing">
          {collection.viewing_available ? 'By appointment' : 'Not offered'}
        </DescriptionItem>
      </DescriptionList>
      <div className="mt-5">
        <Statement label="Viewing, in the seller’s words">{collection.viewing_notes}</Statement>
      </div>
    </RecordSection>
  );
}

export function ReserveAndSchedule({ listing }: { listing: Listing }) {
  const { reserve, withheld, terms } = listing;
  return (
    <RecordSection
      id="reserve"
      title="Reserve and schedule"
      lead="What the seller asked for. The reserve is the seller’s decision and is never published."
    >
      <DescriptionList>
        <DescriptionItem label="Reserve">
          {reserve.reserve_choice === null ? null : reserve.reserve_choice === 'no_reserve' ? (
            'No reserve'
          ) : withheld.includes('reserve') ? (
            <>
              There is one. The amount: <Withheld />
            </>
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
        <DescriptionItem label="Seller terms accepted">
          {terms.accepted_at ? (
            <>
              Version {terms.accepted_version}, <DateTime value={terms.accepted_at} />
            </>
          ) : (
            'Not yet'
          )}
        </DescriptionItem>
      </DescriptionList>
    </RecordSection>
  );
}
