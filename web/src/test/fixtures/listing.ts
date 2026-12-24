/* A seller's draft of the car of lot 024, for the tests of the listing form. */
import type { Schema } from '@/lib/api/types';

export const LISTING_ID = '5d2c8e1a-9f47-4b36-a0c5-3e7b1d9f6a42';

const complete = { complete: true, missing: [] };

export function completeness(
  missing: Partial<Record<keyof Schema<'ListingCompleteness'>['sections'], string[]>> = {},
): Schema<'ListingCompleteness'> {
  const sections = {
    authority: complete,
    identification: complete,
    specification: complete,
    history: complete,
    photos: complete,
    condition: complete,
    collection: complete,
    reserve: complete,
    ...Object.fromEntries(
      Object.entries(missing).map(([section, fields]) => [
        section,
        { complete: fields.length === 0, missing: fields },
      ]),
    ),
  };
  return { complete: Object.values(sections).every((section) => section.complete), sections };
}

export function listing(changes: Partial<Schema<'SellerListing'>> = {}): Schema<'SellerListing'> {
  return {
    id: LISTING_ID,
    status: 'draft',
    revision: 0,
    version: 6,
    draft_step: null,
    title: '2022 Honda Civic RS',
    is_demo: false,
    authority: { authority_to_sell: 'registered_owner', owners_count: 1, ownership_notes: null },
    identification: {
      chassis_number_masked: '******204531',
      registration_number_masked: '****234',
      registration_region: 'Punjab',
      registration_year: 2022,
      registration_status: 'registered',
    },
    specification: {
      make: 'Honda',
      model: 'Civic',
      trim: 'RS',
      year: 2022,
      body_type: 'sedan',
      fuel_type: 'petrol',
      transmission: 'cvt',
      drivetrain: 'fwd',
      engine_cc: 1498,
      exterior_color: 'Meteoroid Grey',
      interior_color: null,
      seats: 5,
      assembly: 'local',
      mileage_km: 38_400,
    },
    history: {
      accident_history: 'none_declared',
      lien_status: 'none_declared',
      service_history_summary: null,
      seller_description: 'Used for the daily commute.',
      known_faults_summary: null,
    },
    collection: {
      pickup_city: 'Lahore',
      pickup_address: 'House 27, Street 4, Phase 5',
      viewing_available: false,
      viewing_notes: null,
    },
    reserve: {
      reserve_choice: 'no_reserve',
      reserve: null,
      proposed_opening_bid: null,
      proposed_start_at: null,
      proposed_duration_days: null,
      estimate_sale_price: null,
    },
    terms: {
      current: {
        kind: 'seller_terms',
        version: '0.1-draft',
        title: 'Seller Terms',
        needs_legal_review: true,
      },
      accepted_version: null,
      accepted_at: null,
    },
    findings: [
      {
        id: '8d2a5f1c-3e79-4b06-9c4d-6a1f7e3b5c28',
        seq: 1,
        area: 'Boot',
        finding: 'Tool kit incomplete',
        severity: 'info',
        description: null,
        source: 'seller_statement',
        closeup_asset_id: null,
        context_asset_id: null,
        marker: null,
        editable: true,
      },
    ],
    service_records: [],
    disclosures: [],
    completeness: completeness(),
    reviews: [],
    auction: null,
    settlement_id: null,
    relisted_from_listing_id: null,
    actions: {
      edit: true,
      delete: true,
      submit: true,
      resubmit: false,
      withdraw: false,
      relist: false,
    },
    closed_reason: null,
    created_at: '2026-12-09T15:20:00Z',
    updated_at: '2026-12-10T08:31:17Z',
    submitted_at: null,
    approved_at: null,
    frozen_at: null,
    ...changes,
  };
}

export function asset(changes: Partial<Schema<'MediaAsset'>> = {}): Schema<'MediaAsset'> {
  return {
    id: '7a1d2c3b-4e5f-4a6b-8c7d-9e0f1a2b3c01',
    purpose: 'listing_photo',
    visibility: 'public_after_review',
    listing_id: LISTING_ID,
    settlement_id: null,
    category: 'exterior',
    slot: 'front_three_quarter',
    status: 'ready',
    reject_reason: null,
    removed_reason: null,
    scan_status: 'clean',
    redaction_status: 'not_reviewed',
    redaction_boxes: [],
    original_filename: 'IMG_2041.jpg',
    content_type: 'image/jpeg',
    byte_size: 4_183_220,
    width: 1600,
    height: 1200,
    alt_text: null,
    caption: null,
    sort_order: 0,
    preview: null,
    editable: true,
    created_at: '2026-12-10T08:15:02Z',
    updated_at: '2026-12-10T08:15:02Z',
    published_at: null,
    ...changes,
  };
}

export function listingMedia(
  changes: Partial<Schema<'SellerListingMedia'>> = {},
): Schema<'SellerListingMedia'> {
  return {
    slots: [
      {
        slot: {
          code: 'front_three_quarter',
          label: 'Front three-quarter',
          category: 'exterior',
          required: true,
          guidance: 'Keep the whole car inside the frame.',
        },
        assets: [asset()],
      },
    ],
    other_photos: [],
    documents: [],
    ...changes,
  };
}
