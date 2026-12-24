/*
 * What a person needs to know to choose between two versions of a listing: each thing
 * they changed here, with the value it has here and the one it has now.
 */
import {
  assemblyLabels,
  authorityToSellLabels,
  bodyTypeLabels,
  drivetrainLabels,
  fuelTypeLabels,
  registrationStatusLabels,
  transmissionLabels,
} from '@/components/lot/labels';
import type { Schema } from '@/lib/api/types';
import { formatCount, formatDateTime, fromMarketInput } from '@/lib/format';
import type { DraftSnapshot, ListName, PatchSection } from './listing-draft';
import { storedInput } from './listing-fields.logic';

const fieldLabels: Record<string, string> = {
  authority_to_sell: 'Authority to sell',
  owners_count: 'Number of owners',
  ownership_notes: 'Ownership notes',
  chassis_number: 'Chassis number',
  registration_number: 'Registration number',
  registration_region: 'Registration region',
  registration_year: 'Registration year',
  registration_status: 'Registration',
  make: 'Make',
  model: 'Model',
  trim: 'Trim',
  year: 'Model year',
  body_type: 'Body type',
  fuel_type: 'Fuel',
  transmission: 'Transmission',
  drivetrain: 'Drivetrain',
  engine_cc: 'Engine size',
  exterior_color: 'Exterior colour',
  interior_color: 'Interior colour',
  seats: 'Seats',
  assembly: 'Assembly',
  mileage_km: 'Odometer reading',
  accident_history: 'Accidents',
  lien_status: 'Liens',
  service_history_summary: 'Service history',
  seller_description: 'Description',
  known_faults_summary: 'Summary of faults',
  pickup_city: 'Pickup city',
  pickup_address: 'Pickup address',
  viewing_available: 'Viewings',
  viewing_notes: 'Viewing notes',
  reserve_choice: 'Reserve or no reserve',
  reserve: 'Reserve',
  proposed_opening_bid: 'Proposed opening bid',
  proposed_start_at: 'Proposed start',
  proposed_duration_days: 'Proposed length',
  estimate_sale_price: 'Sale price of the estimate',
};

const listLabels: Record<ListName, string> = {
  findings: 'Known faults',
  service_records: 'Service records',
  disclosures: 'Disclosures',
};

export const declarationLabels: Record<Schema<'DeclarationStatus'>, string> = {
  none_declared: 'None',
  declared: 'Yes, described below',
  unknown: 'I do not know',
};

const valueLabels: Record<string, string> = {
  ...authorityToSellLabels,
  ...registrationStatusLabels,
  ...bodyTypeLabels,
  ...fuelTypeLabels,
  ...transmissionLabels,
  ...drivetrainLabels,
  ...assemblyLabels,
  ...declarationLabels,
  no_reserve: 'No reserve',
  reserve: 'With a reserve',
};

export interface Difference {
  path: string;
  label: string;
  mine: string;
  theirs: string;
}

const EMPTY = 'Empty';

function inWords(value: unknown): string {
  if (typeof value === 'boolean') return value ? 'Yes' : 'No';
  if (typeof value !== 'string' || value === '') return EMPTY;
  // A date: typed in market time here, an instant when it comes from the API.
  if (/^\d{4}-\d{2}-\d{2}T/.test(value)) return formatDateTime(fromMarketInput(value) ?? value);
  return valueLabels[value] ?? value;
}

/** What was changed here and not saved, beside what the listing holds now. */
export function differences(
  state: Pick<DraftSnapshot, 'inputs' | 'rows'>,
  unsaved: { paths: readonly string[]; lists: readonly ListName[] },
  current: Schema<'SellerListing'>,
): Difference[] {
  const fields = unsaved.paths.map((path): Difference => {
    const [section, field] = path.split('.') as [PatchSection, string];
    // The API never returns these two, so only their stored ending can be compared.
    const masked =
      field === 'chassis_number'
        ? current.identification.chassis_number_masked
        : field === 'registration_number'
          ? current.identification.registration_number_masked
          : undefined;
    return {
      path,
      label: fieldLabels[field] ?? field,
      mine: inWords(state.inputs[path]),
      theirs:
        masked === undefined ? inWords(storedInput(current, section, field)) : (masked ?? EMPTY),
    };
  });
  const lists = unsaved.lists.map((name): Difference => {
    const theirs = current[name].filter((entry) => entry.source === 'seller_statement');
    return {
      path: name,
      label: listLabels[name],
      mine: formatCount(state.rows[name].length, 'entry', 'entries'),
      theirs: formatCount(theirs.length, 'entry', 'entries'),
    };
  });
  return [...fields, ...lists];
}
