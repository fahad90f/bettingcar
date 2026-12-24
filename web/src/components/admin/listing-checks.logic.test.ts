import { describe, expect, it } from 'vitest';
import { photoSlots } from '@/config/market';
import type { Schema } from '@/lib/api/types';
import {
  approvalChecks,
  awaitsRedactionReview,
  labelEvidence,
  photographName,
} from './listing-checks.logic';

type Asset = Schema<'AdminMediaAsset'>;
type Listing = Parameters<typeof approvalChecks>[0];

const asset = (overrides: Partial<Asset>): Asset =>
  ({
    id: overrides.slot ?? 'asset',
    purpose: 'listing_photo',
    visibility: 'public_after_review',
    slot: null,
    status: 'ready',
    redaction_status: 'not_required',
    ...overrides,
  }) as Asset;

const required = photoSlots.filter((slot) => slot.required);

const listing = (overrides: Partial<Listing> = {}): Listing =>
  ({
    seller: { seller_status: 'verified' },
    media: required.map((slot) => asset({ slot: slot.code })),
    duplicate_vehicles: [],
    verifications: [],
    inspections: [],
    ...overrides,
  }) as unknown as Listing;

const texts = (value: Listing) => approvalChecks(value, photoSlots).map((check) => check.text);

describe('approvalChecks', () => {
  it('finds nothing in the way of a complete listing', () => {
    expect(texts(listing())).toEqual([]);
  });

  it('names each photograph that still needs work, and points at it', () => {
    const media = required.map((slot) => asset({ slot: slot.code }));
    media[0] = asset({ id: 'a', slot: required[0]!.code, redaction_status: 'not_reviewed' });
    media[1] = asset({ id: 'b', slot: required[1]!.code, redaction_status: 'required' });
    media.push(asset({ id: 'c', status: 'processing' }));
    const checks = approvalChecks(listing({ media }), photoSlots);
    expect(checks.map((check) => check.assetId)).toEqual(['a', 'b', 'c']);
    expect(checks[0]!.text).toContain(required[0]!.label);
    expect(checks[2]!.text).toBe('Extra photograph 1: still being processed.');
  });

  it('counts the photographs nobody has looked at in one line', () => {
    const media = required.map((slot) =>
      asset({ slot: slot.code, redaction_status: 'not_reviewed' }),
    );
    expect(texts(listing({ media }))).toEqual([
      `${media.length} photographs have not been checked for number plates and personal details.`,
    ]);
  });

  it('misses a required photograph that was rejected', () => {
    const media = required.map((slot, index) =>
      asset({ slot: slot.code, status: index === 0 ? 'rejected' : 'ready' }),
    );
    expect(texts(listing({ media }))).toEqual([`${required[0]!.label}: no usable photograph.`]);
  });

  it('stops for an unverified seller and for an active listing of the same vehicle', () => {
    const duplicate = (status: string) => [{ status }] as unknown as Listing['duplicate_vehicles'];
    expect(
      texts(
        listing({
          seller: { seller_status: 'pending' } as Listing['seller'],
          duplicate_vehicles: duplicate('in_auction'),
        }),
      ),
    ).toHaveLength(2);
    // An earlier listing that ended is worth a look, and stops nothing.
    expect(texts(listing({ duplicate_vehicles: duplicate('cancelled') }))).toEqual([]);
  });

  it('notices a label whose evidence is gone', () => {
    const verifications = [{ code: 'independent_inspection' }] as Listing['verifications'];
    expect(texts(listing({ verifications }))[0]).toContain('No independent inspection');
  });
});

describe('labelEvidence', () => {
  it('ties the chassis label to the document label of the same request', () => {
    expect(labelEvidence('chassis_number_matched', listing(), []).met).toBe(false);
    expect(
      labelEvidence('chassis_number_matched', listing(), ['ownership_document_seen']).met,
    ).toBe(true);
  });

  it('wants an ownership document that passed its checks', () => {
    const paper = (status: Asset['status']) =>
      listing({ media: [asset({ purpose: 'ownership_document', visibility: 'private', status })] });
    expect(labelEvidence('ownership_document_seen', paper('ready'), []).met).toBe(true);
    expect(labelEvidence('ownership_document_seen', paper('quarantined'), []).met).toBe(false);
    expect(labelEvidence('ownership_document_seen', paper('rejected'), []).met).toBe(false);
  });
});

describe('photographs', () => {
  it('are named by their slot, and numbered when they have none', () => {
    const all = [asset({ id: 'x' }), asset({ id: 'front', slot: 'front' }), asset({ id: 'y' })];
    expect(photographName(all[1]!, all, photoSlots)).toBe('Front');
    expect(photographName(all[2]!, all, photoSlots)).toBe('Extra photograph 2');
  });

  it('wait for a review only once they are processed', () => {
    expect(awaitsRedactionReview(asset({ redaction_status: 'not_reviewed' }))).toBe(true);
    expect(
      awaitsRedactionReview(asset({ redaction_status: 'not_reviewed', status: 'processing' })),
    ).toBe(false);
    expect(awaitsRedactionReview(asset({ redaction_status: 'redacted' }))).toBe(false);
  });
});
