import type { ReactNode } from 'react';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { Heading } from '@/components/ui/typography';
import type { Schema } from '@/lib/api/types';
import { cn } from '@/lib/cn';
import { formatDistance, formatNumber } from '@/lib/format';
import {
  assemblyLabels,
  bodyTypeLabels,
  drivetrainLabels,
  fuelTypeLabels,
  registrationStatusLabels,
  transmissionLabels,
} from './labels';
import { LotSection } from './lot-section';
import { SourceLabel } from './source-label';

type VehicleSpecs = Schema<'VehicleSpecs'>;
type VerificationCode = Schema<'VerificationCode'>;

interface Row {
  label: string;
  /** Null, undefined and "" are printed as "Unknown" by the list. */
  value: ReactNode;
  note?: ReactNode;
}

function engine(vehicle: VehicleSpecs): string | null {
  if (vehicle.engine_cc !== null) return `${formatNumber(vehicle.engine_cc)} cc`;
  // A battery car has no engine to measure, which is different from not knowing.
  return vehicle.fuel_type === 'electric' ? 'Not applicable' : null;
}

function chassisNote(vehicle: VehicleSpecs, checked: ReadonlySet<VerificationCode>): ReactNode {
  const published = vehicle.chassis_number_masked !== null;
  const matched = checked.has('chassis_number_matched');
  if (!published && !matched) return undefined;
  return (
    <>
      {published && 'Only the last characters are published. The full number is never shown here.'}
      {matched && (
        <span className={cn('block', published && 'mt-1.5')}>
          <SourceLabel kind="staff">Matched to the ownership document</SourceLabel>
        </span>
      )}
    </>
  );
}

function groups(vehicle: VehicleSpecs, checked: ReadonlySet<VerificationCode>) {
  const vehicleRows: Row[] = [
    { label: 'Make', value: vehicle.make },
    { label: 'Model', value: vehicle.model },
    { label: 'Variant', value: vehicle.trim },
    { label: 'Model year', value: vehicle.year },
    {
      label: 'Mileage',
      value: formatDistance(vehicle.mileage_km),
      note: 'The odometer reading the seller entered.',
    },
    { label: 'Body', value: bodyTypeLabels[vehicle.body_type] },
    { label: 'Seats', value: vehicle.seats },
    { label: 'Exterior colour', value: vehicle.exterior_color },
    { label: 'Interior colour', value: vehicle.interior_color },
  ];
  const drivelineRows: Row[] = [
    { label: 'Fuel', value: fuelTypeLabels[vehicle.fuel_type] },
    { label: 'Engine', value: engine(vehicle) },
    { label: 'Transmission', value: transmissionLabels[vehicle.transmission] },
    { label: 'Driven wheels', value: vehicle.drivetrain && drivetrainLabels[vehicle.drivetrain] },
  ];
  const registrationRows: Row[] = [
    {
      label: 'Registered in',
      value: vehicle.registration_region,
      note: checked.has('registration_checked') && (
        <SourceLabel kind="staff">Registration record checked</SourceLabel>
      ),
    },
    { label: 'Registration year', value: vehicle.registration_year },
    {
      label: 'Registration status',
      value: registrationStatusLabels[vehicle.registration_status],
    },
    { label: 'Assembly', value: vehicle.assembly && assemblyLabels[vehicle.assembly] },
    {
      label: 'Chassis number',
      value: vehicle.chassis_number_masked && (
        <span className="tabular">{vehicle.chassis_number_masked}</span>
      ),
      note: chassisNote(vehicle, checked),
    },
  ];
  return [
    { title: 'Vehicle', rows: vehicleRows },
    { title: 'Engine and transmission', rows: drivelineRows },
    { title: 'Registration and identity', rows: registrationRows },
  ];
}

export interface SpecificationTableProps {
  vehicle: VehicleSpecs;
  /** The checks completed for this lot. A row that one of them covers says so. */
  verificationLabels?: readonly Pick<Schema<'VerificationLabel'>, 'code'>[];
  id?: string;
  headingLevel?: 2 | 3;
  className?: string;
}

/**
 * Every published specification of the vehicle, in three groups. A fact the seller
 * could not establish is printed as "Unknown": no row is ever left out or left blank.
 */
export function SpecificationTable({
  vehicle,
  verificationLabels = [],
  id = 'specification',
  headingLevel = 2,
  className,
}: SpecificationTableProps) {
  const checked = new Set(verificationLabels.map((label) => label.code));
  const groupLevel = headingLevel === 2 ? 3 : 4;

  return (
    <LotSection
      id={id}
      title="Specification"
      level={headingLevel}
      aside={<SourceLabel kind="seller_statement" />}
      lead="Entered by the seller when the car was listed. Where staff compared a row with a document or a record, the row says so."
      className={className}
    >
      <div className="flex flex-col gap-10">
        {groups(vehicle, checked).map((group) => (
          <div key={group.title}>
            <Heading level={groupLevel} size="subheading" className="mb-3 eyebrow text-graphite">
              {group.title}
            </Heading>
            <DescriptionList columns={2}>
              {group.rows.map((row) => (
                <DescriptionItem key={row.label} label={row.label} note={row.note || undefined}>
                  {row.value}
                </DescriptionItem>
              ))}
            </DescriptionList>
          </div>
        ))}
      </div>
    </LotSection>
  );
}
