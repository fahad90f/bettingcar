/*
 * The contract's enumerations in words, as the vehicle page prints them. A status
 * is always a word; none of these is ever shown as a bare code.
 */
import type { Schema } from '@/lib/api/types';

export const bodyTypeLabels: Record<Schema<'BodyType'>, string> = {
  sedan: 'Saloon',
  hatchback: 'Hatchback',
  suv: 'SUV',
  crossover: 'Crossover',
  pickup: 'Pickup',
  coupe: 'Coupé',
  convertible: 'Convertible',
  wagon: 'Estate',
  van: 'Van',
  other: 'Other',
};

export const fuelTypeLabels: Record<Schema<'FuelType'>, string> = {
  petrol: 'Petrol',
  diesel: 'Diesel',
  hybrid: 'Hybrid',
  plug_in_hybrid: 'Plug-in hybrid',
  electric: 'Electric',
  cng: 'CNG',
  lpg: 'LPG',
  other: 'Other',
};

export const transmissionLabels: Record<Schema<'Transmission'>, string> = {
  manual: 'Manual',
  automatic: 'Automatic',
  cvt: 'CVT',
  automated_manual: 'Automated manual',
  dual_clutch: 'Dual-clutch automatic',
};

export const drivetrainLabels: Record<Schema<'Drivetrain'>, string> = {
  fwd: 'Front-wheel drive',
  rwd: 'Rear-wheel drive',
  awd: 'All-wheel drive',
  '4wd': 'Four-wheel drive',
};

export const assemblyLabels: Record<Schema<'VehicleAssembly'>, string> = {
  local: 'Locally assembled',
  imported: 'Imported',
};

export const registrationStatusLabels: Record<Schema<'RegistrationStatus'>, string> = {
  registered: 'Registered',
  unregistered: 'Unregistered',
  applied_for: 'Registration applied for',
};

export const authorityToSellLabels: Record<Schema<'AuthorityToSell'>, string> = {
  registered_owner: 'Registered owner',
  authorised_agent: 'Authorised agent of the owner',
  dealer_stock: 'Dealer stock',
};

export const sellerTypeLabels: Record<Schema<'SellerType'>, string> = {
  individual: 'Private seller',
  dealer: 'Dealer',
};

export const severityLabels: Record<Schema<'FindingSeverity'>, string> = {
  info: 'For information',
  minor: 'Minor',
  moderate: 'Moderate',
  major: 'Major',
};

export const checklistResultLabels: Record<Schema<'ChecklistResult'>, string> = {
  pass: 'Pass',
  advisory: 'Advisory',
  fail: 'Fail',
  not_inspected: 'Not inspected',
};

export const disclosureKindLabels: Record<Schema<'DisclosureKind'>, string> = {
  accident: 'Accident',
  repair: 'Repair',
  repaint: 'Repaint',
  flood: 'Flood damage',
  modification: 'Modification',
  lien: 'Lien',
  import_history: 'Import history',
  other: 'Other',
};

/** Shown wherever a finding has no close-up. Never replaced by another picture. */
export const NO_PHOTOGRAPH = 'No photograph provided';
