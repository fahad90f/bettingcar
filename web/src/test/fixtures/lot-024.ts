/*
 * Lot 024, the acceptance lot, as GET /v1/lots/24 would return it. The vehicle, its
 * findings and its images follow seed/demo/inventory.json and
 * seed/demo/media/manifest.json (lot-024.test.ts compares them); the remaining text
 * follows the example in api/src/catalogue.yaml. Everything here is demo data.
 *
 * The inventory also records the seller's reserve. It is confidential and is
 * deliberately not part of this file: only `reserve_status` is public.
 */
import { market, verificationLabels as publishedLabels } from '@/config/market';
import type { Schema } from '@/lib/api/types';
import { devLotMediaPath } from '@/lib/routes';

type MediaImage = Schema<'MediaImage'>;
type MediaCategory = Schema<'MediaCategory'>;
type ConditionFinding = Schema<'ConditionFinding'>;
type VerificationCode = Schema<'VerificationCode'>;

const money = (amount: string): Schema<'Money'> => ({ amount, currency: market.currency });

/** Every plate is 1600 by 1200; the preview route also serves these narrower renditions. */
const PLATE = { width: 1600, height: 1200 } as const;
const RENDITION_WIDTHS = [480, 960] as const;

/** The paper tone the plates are drawn on, which is their dominant colour. */
const PLATE_COLOR = '#F0F1EB';

const CREDIT: Schema<'MediaCredit'> = {
  author: 'Alder demo illustration',
  license: 'Original illustration created for this repository',
  source_url: null,
};

function plate(
  order: number,
  name: string,
  category: MediaCategory,
  slot: string | null,
  alt: string,
  caption: string,
): MediaImage {
  // The path of the plate inside seed/demo/media.
  const file = `lot-024/${name}.jpg`;
  return {
    id: `7a1d2c3b-4e5f-4a6b-8c7d-9e0f1a2b3c${String(order).padStart(2, '0')}`,
    alt,
    caption,
    category,
    slot,
    ...PLATE,
    placeholder_color: PLATE_COLOR,
    is_illustrative: true,
    credit: { ...CREDIT },
    sources: [
      ...RENDITION_WIDTHS.map((width) => ({
        url: devLotMediaPath(file, width),
        width,
        height: (width * PLATE.height) / PLATE.width,
      })),
      { url: devLotMediaPath(file), ...PLATE },
    ],
  };
}

const car = 'a grey 2022 Honda Civic RS';

const cover = plate(
  1,
  '01-cover',
  'exterior',
  'left_side',
  `Illustration: left side of ${car}`,
  'Left side (illustration)',
);
const frontAndLeftSide = plate(
  2,
  '02-front-and-left-side',
  'exterior',
  'front_three_quarter',
  `Illustration: front and left side of ${car}, drawn as two elevations side by side in place of a front three-quarter view; the number plate is blank`,
  'Front and left side, two elevations (illustration)',
);
const rearAndRightSide = plate(
  3,
  '03-rear-and-right-side',
  'exterior',
  'rear_three_quarter',
  `Illustration: rear and right side of ${car}, drawn as two elevations side by side in place of a rear three-quarter view; the number plate is blank`,
  'Rear and right side, two elevations (illustration)',
);
const rightSide = plate(
  4,
  '04-right-side',
  'exterior',
  'right_side',
  `Illustration: right side of ${car}`,
  'Right side (illustration)',
);
const front = plate(
  5,
  '05-front',
  'exterior',
  'front',
  `Illustration: front of ${car} with a blank number plate`,
  'Front (illustration)',
);
const rear = plate(
  6,
  '06-rear',
  'exterior',
  'rear',
  `Illustration: rear of ${car} with a blank number plate`,
  'Rear (illustration)',
);
const dashboard = plate(
  7,
  '07-dashboard',
  'interior',
  'dashboard',
  'Illustration: right-hand-drive dashboard of a 2022 Honda Civic RS, interior in black with red stitching',
  'Dashboard (illustration)',
);
const odometer = plate(
  8,
  '08-odometer',
  'interior',
  'odometer',
  'Illustration: instrument cluster of a 2022 Honda Civic RS with the odometer reading 38,400 km',
  'Odometer reading 38,400 km (illustration)',
);
const frontSeats = plate(
  9,
  '09-front-seats',
  'interior',
  'front_seats',
  "Illustration: front seats of a 2022 Honda Civic RS seen through the open driver's door",
  'Front seats (illustration)',
);
const rearSeats = plate(
  10,
  '10-rear-seats',
  'interior',
  'rear_seats',
  'Illustration: rear seats of a 2022 Honda Civic RS',
  'Rear seats (illustration)',
);
const boot = plate(
  11,
  '11-boot',
  'interior',
  'boot',
  `Illustration: open boot of ${car} showing the spare wheel and tool tray`,
  'Boot (illustration)',
);
const engineBay = plate(
  12,
  '12-engine-bay',
  'mechanical',
  'engine_bay',
  'Illustration: engine bay of a 2022 Honda Civic RS seen from above, petrol layout',
  'Engine bay (illustration)',
);
const wheelsTyres = plate(
  13,
  '13-wheels-tyres',
  'mechanical',
  'wheels_tyres',
  'Illustration: the four wheels and tyres of a 2022 Honda Civic RS',
  'Wheels and tyres (illustration)',
);
const documents = plate(
  14,
  '14-documents',
  'documents',
  null,
  'Illustration: registration book pages for a 2022 Honda Civic RS with every personal detail covered by a redaction bar',
  'Published with personal details redacted',
);

function faultPlate(order: number, name: string, area: string, finding: string): MediaImage {
  const sentence = (text: string) => `${text.charAt(0).toLowerCase()}${text.slice(1)}`;
  return plate(
    order,
    name,
    'faults',
    null,
    `Illustration: close-up on ${car}. Area: ${sentence(area)}. Finding: ${sentence(finding)}.`,
    `${area}: ${sentence(finding)} (illustration)`,
  );
}

interface FindingSeed extends Pick<
  ConditionFinding,
  'area' | 'finding' | 'severity' | 'source' | 'description'
> {
  /** File name of the close-up, or null where the inventory says no evidence was provided. */
  closeup: string | null;
  context: MediaImage;
  marker: Schema<'FindingMarker'>;
}

const findingSeeds: readonly FindingSeed[] = [
  {
    area: 'Front bumper, lower lip',
    finding: 'Stone chips',
    severity: 'minor',
    source: 'seller_statement',
    description: null,
    closeup: '15-fault-01-front-bumper-lower-lip',
    context: front,
    marker: { x: 0.5708, y: 0.6431 },
  },
  {
    area: 'Windscreen',
    finding: 'Small chip outside the wiper sweep',
    severity: 'minor',
    source: 'independent_inspection',
    description: null,
    closeup: '16-fault-02-windscreen',
    context: front,
    marker: { x: 0.6229, y: 0.3064 },
  },
  {
    area: 'Left rear door',
    finding: 'Paint scratch',
    severity: 'minor',
    source: 'independent_inspection',
    description: 'About 12 cm, through the clear coat, not to metal.',
    closeup: '17-fault-03-left-rear-door',
    context: cover,
    marker: { x: 0.6001, y: 0.5101 },
  },
  {
    area: 'Right front alloy wheel',
    finding: 'Kerb rash',
    severity: 'minor',
    source: 'seller_statement',
    description: null,
    closeup: '18-fault-04-right-front-alloy-wheel',
    context: rightSide,
    marker: { x: 0.7102, y: 0.5692 },
  },
  {
    area: "Driver's seat bolster",
    finding: 'Light wear',
    severity: 'info',
    source: 'independent_inspection',
    description: null,
    closeup: '19-fault-05-drivers-seat-bolster',
    context: frontSeats,
    marker: { x: 0.3603, y: 0.4905 },
  },
  {
    area: 'Rear bumper, right corner',
    finding: 'Repainted',
    severity: 'moderate',
    source: 'independent_inspection',
    description:
      'Paint depth reading consistent with a refinished panel. Seller states a parking scrape was repaired in 2024.',
    closeup: '20-fault-06-rear-bumper-right-corner',
    context: rear,
    marker: { x: 0.6804, y: 0.5925 },
  },
  {
    area: 'Boot',
    finding: 'Tool kit incomplete',
    severity: 'info',
    source: 'seller_statement',
    description: null,
    closeup: null,
    context: boot,
    marker: { x: 0.587, y: 0.5093 },
  },
];

const findings: ConditionFinding[] = findingSeeds.map((seed, index) => {
  const closeup = seed.closeup
    ? faultPlate(14 + index, seed.closeup, seed.area, seed.finding)
    : null;
  return {
    seq: index + 1,
    area: seed.area,
    finding: seed.finding,
    severity: seed.severity,
    description: seed.description,
    source: seed.source,
    evidence_status: closeup ? 'photographed' : 'not_provided',
    closeup,
    context: seed.context,
    marker: seed.marker,
  };
});

const faultImages = findings.flatMap((finding) => (finding.closeup ? [finding.closeup] : []));

const groups: Schema<'MediaGroup'>[] = [
  {
    category: 'exterior',
    label: 'Exterior',
    images: [cover, frontAndLeftSide, rearAndRightSide, rightSide, front, rear],
  },
  {
    category: 'interior',
    label: 'Interior',
    images: [dashboard, odometer, frontSeats, rearSeats, boot],
  },
  { category: 'mechanical', label: 'Mechanical', images: [engineBay, wheelsTyres] },
  { category: 'documents', label: 'Documents', images: [documents] },
  { category: 'faults', label: 'Faults', images: faultImages },
];

/** Every label a lot can carry, as GET /v1/meta lists them. */
export const verificationLabelDefinitions: Schema<'VerificationLabelDefinition'>[] =
  publishedLabels.map((label) => ({ ...label, code: label.code as VerificationCode }));

function completedLabel(code: VerificationCode, verifiedAt: string): Schema<'VerificationLabel'> {
  const definition = verificationLabelDefinitions.find((label) => label.code === code);
  if (!definition) throw new Error(`config/market.json does not define the label ${code}`);
  return { ...definition, verified_at: verifiedAt };
}

const AUCTION_ID = '0b9f6c1e-7d3a-4c58-9e21-4a6f0d2b8c24';

export const lot024: Schema<'LotDetail'> = {
  auction_id: AUCTION_ID,
  lot_number: 24,
  slug: '024-2022-honda-civic-rs',
  title: '2022 Honda Civic RS',
  is_demo: true,
  vehicle: {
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
    interior_color: 'Black with red stitching',
    seats: 5,
    assembly: 'local',
    mileage_km: 38400,
    registration_region: 'Punjab',
    registration_year: 2022,
    registration_status: 'registered',
    chassis_number_masked: '******204531',
    pickup_city: 'Lahore',
  },
  history: {
    authority_to_sell: 'registered_owner',
    owners_count: 1,
    ownership_notes: 'Bought new by the seller in 2022.',
    accident_history: 'declared',
    lien_status: 'none_declared',
    service_history_summary:
      'Serviced by the authorised dealer every 10,000 km. Last service at 36,900 km.',
  },
  seller: {
    seller_type: 'individual',
    statement:
      'Used for the daily commute and garaged at night. Selling because I am moving abroad.',
    known_faults_summary:
      'Stone chips on the front bumper, kerb rash on one wheel and an incomplete tool kit.',
  },
  media: {
    cover,
    groups,
    total: groups.reduce((count, group) => count + group.images.length, 0),
  },
  condition: {
    findings,
    inspection: {
      source: 'independent',
      inspector_org: 'Lahore Vehicle Inspection Services (demo)',
      inspected_on: '2026-12-10',
      summary:
        'Sound mechanically. Cosmetic marks consistent with the mileage and one refinished panel.',
      overall_grade: '8.4 / 10',
      checklist: [
        {
          section: 'Body',
          item: 'Paint depth, rear bumper',
          result: 'advisory',
          note: 'Reading consistent with a refinished panel.',
        },
        { section: 'Body', item: 'Paint depth, all other panels', result: 'pass', note: null },
        {
          section: 'Body',
          item: 'Windscreen',
          result: 'advisory',
          note: 'Small chip outside the wiper sweep.',
        },
        { section: 'Engine', item: 'Oil leaks', result: 'pass', note: null },
        { section: 'Engine', item: 'Cold start and idle', result: 'pass', note: null },
        {
          section: 'Transmission',
          item: 'Operation on a road test',
          result: 'pass',
          note: null,
        },
        {
          section: 'Brakes and suspension',
          item: 'Front brake pads',
          result: 'pass',
          note: 'About 60% of the friction material remains.',
        },
        {
          section: 'Brakes and suspension',
          item: 'Underbody',
          result: 'not_inspected',
          note: 'No lift was available at the inspection site.',
        },
        {
          section: 'Interior',
          item: "Driver's seat",
          result: 'advisory',
          note: 'Light wear on the outer bolster.',
        },
        { section: 'Electrical', item: 'Stored fault codes', result: 'pass', note: null },
      ],
    },
    disclosures: [
      {
        kind: 'accident',
        occurred_on: '2024-08-17',
        description: 'Low-speed parking scrape to the rear bumper. No other panel was damaged.',
        source: 'seller_statement',
      },
      {
        kind: 'repaint',
        occurred_on: null,
        description: 'Rear bumper, right corner, refinished after a parking scrape in 2024.',
        source: 'seller_statement',
      },
      {
        kind: 'repaint',
        occurred_on: null,
        description:
          'Paint depth on the rear bumper is consistent with one refinished panel. Every other panel reads as original paint.',
        source: 'independent_inspection',
      },
    ],
    service_records: [
      {
        serviced_on: '2026-09-14',
        odometer_km: 36900,
        provider: 'Authorised Honda dealer, Lahore',
        summary: 'Scheduled service with engine oil, oil filter and cabin filter.',
        source: 'document_seen',
      },
      {
        serviced_on: '2025-12-06',
        odometer_km: 30100,
        provider: 'Authorised Honda dealer, Lahore',
        summary: 'Scheduled service. Transmission fluid checked and brake fluid replaced.',
        source: 'document_seen',
      },
      {
        serviced_on: '2025-01-18',
        odometer_km: 20050,
        provider: 'Authorised Honda dealer, Lahore',
        summary: 'Scheduled service with engine oil and oil filter.',
        source: 'document_seen',
      },
      {
        serviced_on: null,
        odometer_km: null,
        provider: null,
        summary: 'First scheduled service at about 10,000 km. The invoice was not kept.',
        source: 'seller_statement',
      },
    ],
  },
  verification_labels: [
    completedLabel('seller_identity_checked', '2026-12-12T07:15:00Z'),
    completedLabel('independent_inspection', '2026-12-11T10:40:00Z'),
  ],
  viewing: {
    available: true,
    notes: 'Weekday evenings in Lahore, by appointment.',
  },
  state: {
    auction_id: AUCTION_ID,
    lot_number: 24,
    version: 17,
    status: 'live',
    phase: 'live',
    currency: market.currency,
    opening_bid: money('7900000.00'),
    current_bid: money('8450000.00'),
    bid_count: 14,
    min_next_bid: money('8475000.00'),
    increment: money('25000.00'),
    bid_unit: money('1.00'),
    reserve_status: 'reserve_met',
    starts_at: '2026-12-17T13:00:00Z',
    ends_at: '2026-12-24T13:00:00Z',
    scheduled_ends_at: '2026-12-24T13:00:00Z',
    extended: false,
    extension_count: 0,
    extension_window_seconds: 120,
    extension_seconds: 120,
    leader_alias: 'Bidder 3',
    last_bid: {
      seq: 14,
      alias: 'Bidder 3',
      amount: money('8450000.00'),
      accepted_at: '2026-12-23T09:42:17Z',
      extended: false,
    },
    result: null,
    final_amount: null,
    closed_at: null,
    server_time: '2026-12-23T11:00:00Z',
  },
  terms: {
    fee_schedule: {
      code: 'PK-SAMPLE',
      version: 1,
      label: 'Sample fee schedule (demo)',
      is_sample: true,
      currency: market.currency,
      buyer_fee_rate_bps: 100,
      buyer_fee_description: '1% of the winning bid',
      taxes: [],
      rounding: { mode: 'half_up', unit: money('1.00') },
      payment_window_hours: 72,
      excluded_costs: [
        'Transfer fee, token tax and any registration charges payable to the provincial excise authority',
        'Transport or delivery from the pickup city',
        'Insurance',
        'Any tax the buyer or seller owes directly to a tax authority',
      ],
      deposit: { enabled: false, amount: null, rules_markdown: null },
    },
  },
  buyer_terms: {
    kind: 'buyer_terms',
    version: '0.1-draft',
    title: 'Buyer Terms',
    needs_legal_review: true,
  },
  questions_count: 4,
  canonical_path: '/lots/024-2022-honda-civic-rs',
};

/** The first page of GET /v1/auctions/{auction_id}/questions for the lot, newest first. */
export const lot024Questions: Schema<'PublicQuestion'>[] = [
  {
    id: '3e8b1f72-6c4d-4b9a-a1e5-7d2c9f0b6a16',
    body: 'Were the tyres replaced at any point, and if so when?',
    asked_by: 'Bidder 5',
    asked_at: '2026-12-22T17:31:05Z',
    answer: null,
  },
  {
    id: '3e8b1f72-6c4d-4b9a-a1e5-7d2c9f0b6a15',
    body: 'Can the full inspection report be read somewhere?',
    asked_by: 'Bidder',
    asked_at: '2026-12-21T09:12:44Z',
    answer: {
      body: 'The summary and checklist on this page are the whole report as the inspector submitted it. Nothing was left out.',
      answered_by_role: 'staff',
      answered_at: '2026-12-21T11:05:10Z',
    },
  },
  {
    id: '3e8b1f72-6c4d-4b9a-a1e5-7d2c9f0b6a14',
    body: 'Are both keys included?',
    asked_by: 'Member',
    asked_at: '2026-12-20T13:48:27Z',
    answer: {
      body: 'Yes. Both keys and the service booklet come with the car.',
      answered_by_role: 'seller',
      answered_at: '2026-12-20T16:02:51Z',
    },
  },
  {
    id: '3e8b1f72-6c4d-4b9a-a1e5-7d2c9f0b6a13',
    body: 'Has the timing chain ever been inspected or replaced?',
    asked_by: 'Bidder 2',
    asked_at: '2026-12-19T15:04:11Z',
    answer: {
      body: 'It was checked at the 30,000 km service and needed no work. The invoice is in the service records.',
      answered_by_role: 'seller',
      answered_at: '2026-12-19T18:22:40Z',
    },
  },
];
