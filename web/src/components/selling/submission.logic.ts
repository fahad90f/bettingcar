/* What stops a listing from being submitted, and where each thing is corrected. */
import type { ApiError } from '@/lib/api/errors';
import { sellingListingStepPath } from '@/lib/routes';
import {
  listingSteps,
  missingByStep,
  stepOf,
  type Completeness,
  type ListingStep,
  type MissingItem,
} from './listing-steps.logic';

/** The address of a field of the form, named as in a validation error. */
export function fieldPath(listingId: string, section: string, field: string): string {
  const path = sellingListingStepPath(listingId, stepOf(section, field));
  // Entries of a list have no address of their own.
  return field.includes('.') || field === 'uploads' ? path : `${path}#${section}-${field}`;
}

export interface StepGap {
  step: ListingStep;
  items: MissingItem[];
}

/** The steps that still lack something, in the order of the form. */
export function gaps(completeness: Completeness): StepGap[] {
  const missing = missingByStep(completeness);
  return listingSteps
    .map((step) => ({ step, items: missing[step.id] }))
    .filter((gap) => gap.items.length > 0);
}

export interface Correction {
  message: string;
  href: string;
}

/** The corrections a refused submission asks for, each with the way to its field. */
export function corrections(listingId: string, error: ApiError): Correction[] {
  return error.fieldErrors
    .filter((entry) => entry.field.includes('.'))
    .map((entry) => {
      const [section = '', ...field] = entry.field.split('.');
      return { message: entry.message, href: fieldPath(listingId, section, field.join('.')) };
    });
}
