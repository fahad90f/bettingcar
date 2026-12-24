/*
 * The listing form in steps. The API judges completeness by section; two of its
 * sections cover more than one step here, so each missing item is assigned to the step
 * that has its field.
 */
import { photoSlots } from '@/config/market';
import type { Schema } from '@/lib/api/types';

export type Completeness = Schema<'ListingCompleteness'>;

export const listingSteps = [
  {
    id: 'authority',
    label: 'Authority to sell',
    lead: 'Who is selling this car, and by what right.',
  },
  {
    id: 'identification',
    label: 'Identification',
    lead: 'The numbers that tell this car from every other. They are encrypted and never published in full.',
  },
  {
    id: 'specification',
    label: 'Specification',
    lead: 'What the car is. Leave out what you do not know: it is published as unknown, never guessed.',
  },
  {
    id: 'history',
    label: 'History',
    lead: 'What has happened to the car. Everything here is published as your own statement.',
  },
  {
    id: 'faults',
    label: 'Known faults',
    lead: 'List what a buyer would find by looking closely. Each fault is published with its photographs.',
  },
  {
    id: 'service',
    label: 'Service records',
    lead: 'What was done to the car, when and by whom. An invoice supports a record and stays private.',
  },
  {
    id: 'photographs',
    label: 'Photographs',
    lead: 'Take them in daylight, with the car clean and dry. Staff review every photograph before it is published.',
  },
  {
    id: 'documents',
    label: 'Private documents',
    lead: 'Only staff who review listings open these. They are never published or shown to a buyer.',
  },
  {
    id: 'collection',
    label: 'Collection and viewing',
    lead: 'Where the buyer collects the car, and whether it can be seen before the auction ends.',
  },
  {
    id: 'reserve',
    label: 'Reserve and dates',
    lead: 'The lowest price you accept, and when you would like the auction to run.',
  },
  {
    id: 'review',
    label: 'Review and submit',
    lead: 'What is still missing, how buyers will see the car, and the terms you accept by submitting.',
  },
] as const;

export type ListingStep = (typeof listingSteps)[number];
export type StepId = ListingStep['id'];

export function findStep(id: string): ListingStep | undefined {
  return listingSteps.find((step) => step.id === id);
}

/** The steps before and after one, for the links at the foot of the form. */
export function neighbours(id: StepId): { previous?: ListingStep; next?: ListingStep } {
  const index = listingSteps.findIndex((step) => step.id === id);
  return { previous: listingSteps[index - 1], next: listingSteps[index + 1] };
}

/**
 * What a step is called. In a listing that is closed to changes there is nothing left to
 * submit: the last step is the record of the submission.
 */
export function stepWords(step: ListingStep, closed: boolean): { label: string; lead: string } {
  return closed && step.id === 'review'
    ? { label: 'Submission', lead: 'When you sent it to staff, and the terms you accepted.' }
    : { label: step.label, lead: step.lead };
}

/** The step that holds the field which a missing item, or a validation error, names. */
export function stepOf(section: string, field: string): StepId {
  switch (section) {
    case 'authority':
      return field === 'ownership_document' || field === 'authority_document'
        ? 'documents'
        : 'authority';
    case 'history':
      if (field === 'service_history_summary') return 'service';
      return field === 'known_faults_summary' ? 'faults' : 'history';
    case 'condition':
      return 'faults';
    case 'photos':
      return 'photographs';
    case 'identification':
    case 'specification':
    case 'collection':
    case 'reserve':
      return section;
    default:
      return 'review';
  }
}

/** The step a reviewer's request refers to. Reviewers name sections, not fields. */
export function stepOfSection(section: Schema<'ListingSection'>): StepId {
  return stepOf(section, '');
}

/** What a reviewer asked for in one step, while the listing is back with the seller. */
export function requestsFor(
  listing: Pick<Schema<'SellerListing'>, 'status' | 'reviews'>,
  step: StepId,
): string[] {
  if (listing.status !== 'changes_requested') return [];
  return (listing.reviews[0]?.items ?? [])
    .filter((item) => stepOfSection(item.section) === step)
    .map((item) => item.message);
}

const words: Record<string, string> = {
  'authority.authority_to_sell': 'In what capacity you are selling',
  'authority.ownership_notes': 'Ownership notes without contact details',
  'authority.ownership_document': 'The ownership document',
  'authority.authority_document': 'The owner’s written authority',
  'identification.chassis_number': 'The chassis number',
  'identification.registration_status': 'Whether the car is registered',
  'identification.registration_number': 'The registration number',
  'specification.make': 'Make',
  'specification.model': 'Model',
  'specification.year': 'Model year',
  'specification.body_type': 'Body type',
  'specification.fuel_type': 'Fuel type',
  'specification.transmission': 'Transmission',
  'specification.exterior_color': 'Exterior colour',
  'specification.mileage_km': 'Odometer reading',
  'history.accident_history': 'Your declaration about accidents',
  'history.disclosures.accident': 'A description of the accident you declared',
  'history.lien_status': 'Your declaration about liens',
  'history.disclosures.lien': 'A description of the lien you declared',
  'history.service_history_summary': 'A service history without contact details',
  'history.seller_description': 'A description without contact details',
  'history.known_faults_summary': 'A summary of faults without contact details',
  'photos.uploads': 'A file that is still being checked',
  'collection.pickup_city': 'The city where the car is collected',
  'collection.pickup_address': 'The pickup address',
  'collection.viewing_notes': 'Viewing notes without contact details',
  'reserve.reserve_choice': 'Whether the car sells with a reserve',
  'reserve.reserve': 'A reserve that is not below your opening bid',
};

/** One missing item in words. */
export function missingWords(section: string, field: string): string {
  const known = words[`${section}.${field}`];
  if (known) return known;
  if (section === 'photos') {
    return `Photograph: ${photoSlots.find((slot) => slot.code === field)?.label ?? field}`;
  }
  const finding = /^findings\.(\d+)\./.exec(field);
  if (finding) return `A usable photograph for fault ${Number(finding[1]) + 1}`;
  return field.replaceAll('_', ' ');
}

export interface MissingItem {
  section: string;
  field: string;
  label: string;
}

/** Everything a listing still needs, by the step that has the field for it. */
export function missingByStep(completeness: Completeness): Record<StepId, MissingItem[]> {
  const result = Object.fromEntries(
    listingSteps.map((step) => [step.id, [] as MissingItem[]]),
  ) as Record<StepId, MissingItem[]>;
  for (const [section, state] of Object.entries(completeness.sections)) {
    for (const field of state.missing) {
      result[stepOf(section, field)].push({ section, field, label: missingWords(section, field) });
    }
  }
  return result;
}

export type StepState =
  /** Nothing the listing must have is missing. */
  | { kind: 'complete' }
  | { kind: 'missing'; count: number }
  /** The step asks for nothing, and nothing has been entered. */
  | { kind: 'empty' };

/** What a step can hold without asking for it, to tell "complete" from "left empty". */
export interface OptionalContent {
  findings: number;
  known_faults_summary: string | null;
  service_records: number;
  service_history_summary: string | null;
}

export function stepStates(
  completeness: Completeness,
  content: OptionalContent,
): Record<StepId, StepState> {
  const missing = missingByStep(completeness);
  const empty: Partial<Record<StepId, boolean>> = {
    faults: content.findings === 0 && !content.known_faults_summary,
    service: content.service_records === 0 && !content.service_history_summary,
  };
  return Object.fromEntries(
    listingSteps.map(({ id }): [StepId, StepState] => {
      const count = id === 'review' ? Object.values(missing).flat().length : missing[id].length;
      if (count > 0) return [id, { kind: 'missing', count }];
      return [id, { kind: empty[id] ? 'empty' : 'complete' }];
    }),
  ) as Record<StepId, StepState>;
}

/** The state of a step in words. */
export function stepStateWords(state: StepState): string {
  switch (state.kind) {
    case 'complete':
      return 'Complete';
    case 'missing':
      return `${state.count} to complete`;
    case 'empty':
      return 'Nothing entered';
  }
}

export function optionalContent(
  listing: Pick<Schema<'SellerListing'>, 'findings' | 'history' | 'service_records'>,
): OptionalContent {
  return {
    findings: listing.findings.length,
    known_faults_summary: listing.history.known_faults_summary,
    service_records: listing.service_records.length,
    service_history_summary: listing.history.service_history_summary,
  };
}

/** Where to go on with a draft: the step last worked on, or the first that lacks something. */
export function resumeStep(
  listing: Pick<Schema<'SellerListing'>, 'draft_step' | 'completeness'>,
): StepId {
  const reached = listing.draft_step ? findStep(listing.draft_step) : undefined;
  if (reached) return reached.id;
  const missing = missingByStep(listing.completeness);
  return listingSteps.find((step) => missing[step.id].length > 0)?.id ?? 'review';
}
