/*
 * What a reviewer can see to be in the way of an approval before trying it, and what
 * each verification label rests on. The API makes the same checks, and one more on the
 * seller's texts, when a listing is approved; its answer is the one that counts.
 */
import type { PhotoSlot } from '@/config/market';
import type { Schema } from '@/lib/api/types';
import { formatCount } from '@/lib/format';

type Listing = Schema<'AdminListing'>;
type Asset = Schema<'AdminMediaAsset'>;
type Code = Schema<'VerificationCode'>;

export interface ListingCheck {
  key: string;
  text: string;
  /** The photograph concerned, or the first of several. */
  assetId: string | null;
}

const inFlight = (asset: Pick<Asset, 'status'>) =>
  asset.status === 'quarantined' || asset.status === 'processing';

const usable = (asset: Pick<Asset, 'status'>) =>
  asset.status === 'ready' || asset.status === 'published';

/** Photographs and papers meant for the public page, in gallery order. */
export const isPublicMedia = (asset: Pick<Asset, 'visibility'>) =>
  asset.visibility === 'public_after_review';

/** A photograph by the slot it fills: "Front three-quarter", or "Extra photograph 2". */
export function photographName(
  asset: Pick<Asset, 'id' | 'slot'>,
  all: readonly Pick<Asset, 'id' | 'slot'>[],
  slots: readonly Pick<PhotoSlot, 'code' | 'label'>[],
): string {
  const slot = slots.find(({ code }) => code === asset.slot);
  if (slot) return slot.label;
  const extras = all.filter(({ slot: code }) => !slots.some((known) => known.code === code));
  return `Extra photograph ${extras.findIndex(({ id }) => id === asset.id) + 1}`;
}

/** Still waits for somebody to look at it for number plates and personal details. */
export const awaitsRedactionReview = (
  asset: Pick<Asset, 'visibility' | 'status' | 'redaction_status'>,
) =>
  isPublicMedia(asset) &&
  asset.status === 'ready' &&
  (asset.redaction_status === 'not_reviewed' || asset.redaction_status === 'required');

const ACTIVE: readonly Schema<'ListingStatus'>[] = [
  'submitted',
  'changes_requested',
  'approved',
  'in_auction',
];

export function approvalChecks(
  listing: Pick<
    Listing,
    'seller' | 'media' | 'duplicate_vehicles' | 'verifications' | 'inspections'
  >,
  slots: readonly PhotoSlot[],
): ListingCheck[] {
  const checks: ListingCheck[] = [];
  const add = (key: string, text: string, assetId: string | null = null) =>
    checks.push({ key, text, assetId });

  if (listing.seller.seller_status !== 'verified') {
    add('seller', 'The seller has not been verified.');
  }
  const photographs = listing.media.filter(isPublicMedia);
  const unseen = photographs.filter(
    (asset) => asset.status === 'ready' && asset.redaction_status === 'not_reviewed',
  );
  if (unseen[0]) {
    add(
      'unseen',
      unseen.length === 1
        ? `${photographName(unseen[0], photographs, slots)}: not checked for number plates and personal details.`
        : `${formatCount(unseen.length, 'photograph')} have not been checked for number plates and personal details.`,
      unseen[0].id,
    );
  }
  for (const asset of photographs) {
    const name = photographName(asset, photographs, slots);
    if (inFlight(asset)) add(asset.id, `${name}: still being processed.`, asset.id);
    else if (asset.status === 'ready' && asset.redaction_status === 'required') {
      add(asset.id, `${name}: something in it still has to be covered.`, asset.id);
    }
  }
  for (const slot of slots) {
    const filled = listing.media.some(
      (asset) => asset.purpose === 'listing_photo' && asset.slot === slot.code && usable(asset),
    );
    if (slot.required && !filled) add(`slot-${slot.code}`, `${slot.label}: no usable photograph.`);
  }
  if (listing.duplicate_vehicles.some(({ status }) => ACTIVE.includes(status))) {
    add('duplicate', 'Another active listing is of the same vehicle.');
  }
  for (const { code } of listing.verifications) {
    const evidence = labelEvidence(
      code,
      listing,
      listing.verifications.map((label) => label.code),
    );
    if (!evidence.met)
      add(`label-${code}`, `A verification label lost its evidence: ${evidence.text}`);
  }
  return checks;
}

/** The facts of a listing that verification labels rest on. */
export interface EvidenceFacts {
  seller: Pick<Listing['seller'], 'seller_status'>;
  media: readonly Pick<Asset, 'purpose' | 'status'>[];
  inspections: readonly Pick<Listing['inspections'][number], 'source'>[];
}

export interface LabelEvidence {
  met: boolean;
  /** What is on record, or what is missing. */
  text: string;
}

/** What a verification label rests on, and whether that is on record for this listing. */
export function labelEvidence(
  code: Code,
  listing: EvidenceFacts,
  chosen: readonly Code[],
): LabelEvidence {
  switch (code) {
    case 'seller_identity_checked':
      return listing.seller.seller_status === 'verified'
        ? { met: true, text: 'The seller profile is verified.' }
        : { met: false, text: 'The seller profile is not verified.' };
    case 'ownership_document_seen': {
      const document = listing.media.some(
        (asset) => asset.purpose === 'ownership_document' && usable(asset),
      );
      return document
        ? { met: true, text: 'An ownership document is on file and passed its checks.' }
        : { met: false, text: 'No ownership document that passed its checks is on file.' };
    }
    case 'chassis_number_matched':
      return chosen.includes('ownership_document_seen')
        ? { met: true, text: 'Rests on “Ownership document seen”.' }
        : { met: false, text: 'It needs the label “Ownership document seen” as well.' };
    case 'independent_inspection':
      return listing.inspections.some(({ source }) => source === 'independent')
        ? { met: true, text: 'An independent inspection is on record.' }
        : { met: false, text: 'No independent inspection is on record.' };
    case 'registration_checked':
      return {
        met: true,
        text: 'Made outside this platform. Your note, saying what was looked up and where, is its only record.',
      };
  }
}
