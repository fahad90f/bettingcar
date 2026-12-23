/*
 * Lot 024 in the states the vehicle page has to survive: no photographs, a finding
 * without evidence or without a marker, missing facts, no independent inspection and
 * long text. Each is derived from the acceptance lot, so the same checks apply: no
 * reserve, no full identifier, no contact details.
 */
import type { Schema } from '@/lib/api/types';
import { lot024, lot024Questions } from './lot-024';

type LotDetail = Schema<'LotDetail'>;
type PublicQuestion = Schema<'PublicQuestion'>;

export interface LotVariant {
  /** Shown in the preview's list of states. */
  label: string;
  /** A fragment to open the state on, where one finding is the point of it. */
  hash?: string;
  lot: LotDetail;
  questions: PublicQuestion[];
}

const withoutPhotographs: LotDetail = {
  ...lot024,
  media: { cover: null, groups: [], total: 0 },
  condition: {
    ...lot024.condition,
    findings: lot024.condition.findings.map((finding) => ({
      ...finding,
      evidence_status: 'not_provided',
      closeup: null,
      context: null,
      marker: null,
    })),
  },
};

const withUnmarkedFinding: LotDetail = {
  ...lot024,
  condition: {
    ...lot024.condition,
    findings: [
      ...lot024.condition.findings,
      {
        seq: 8,
        area: 'Second key',
        finding: 'Remote does not respond',
        severity: 'info',
        description:
          'The seller reports that the second key starts the car but no longer locks or unlocks it remotely.',
        source: 'seller_statement',
        evidence_status: 'not_provided',
        closeup: null,
        context: null,
        marker: null,
      },
    ],
  },
};

const withMissingFacts: LotDetail = {
  ...lot024,
  vehicle: {
    ...lot024.vehicle,
    trim: null,
    drivetrain: null,
    engine_cc: null,
    interior_color: null,
    seats: null,
    assembly: null,
    registration_region: null,
    registration_year: null,
    registration_status: 'applied_for',
    chassis_number_masked: null,
  },
  history: {
    authority_to_sell: 'authorised_agent',
    owners_count: null,
    ownership_notes: null,
    accident_history: 'unknown',
    lien_status: 'unknown',
    service_history_summary: null,
  },
  seller: { seller_type: 'dealer', statement: null, known_faults_summary: null },
  condition: {
    // No third party has examined this car, so every finding is the seller's.
    findings: lot024.condition.findings.map((finding) => ({
      ...finding,
      description: null,
      source: 'seller_statement',
    })),
    inspection: {
      source: 'seller_provided',
      inspector_org: null,
      inspected_on: '2026-11-28',
      summary: null,
      overall_grade: null,
      checklist: [],
    },
    disclosures: [],
    service_records: [],
  },
  verification_labels: [],
  viewing: { available: true, notes: null },
  questions_count: 0,
};

const withoutInspection: LotDetail = {
  ...lot024,
  condition: {
    ...lot024.condition,
    findings: lot024.condition.findings.map((finding) => ({
      ...finding,
      source: 'seller_statement',
    })),
    inspection: null,
    disclosures: lot024.condition.disclosures.filter(
      (disclosure) => disclosure.source !== 'independent_inspection',
    ),
  },
  verification_labels: lot024.verification_labels.filter(
    (label) => label.code !== 'independent_inspection',
  ),
  viewing: { available: false, notes: null },
};

const longDescription =
  'The corrosion starts at the drain slot, where a strip of paint about the length of a hand has lifted from the lower edge of the door, and runs back towards the rear wheel arch behind the sill moulding, which has to be unclipped to see all of it. The metal is pitted but not perforated anywhere the inspector could reach, and the inner seam is dry. It will spread if it is left, and a proper repair means removing the door trim, treating the seam and refinishing the lower third of the panel.';

const withLongText: LotDetail = {
  ...lot024,
  title: '2019 Mercedes-Benz E 300 de 4MATIC Estate AMG Line Premium Plus Night Edition',
  vehicle: {
    ...lot024.vehicle,
    make: 'Mercedes-Benz',
    model: 'E 300 de 4MATIC Estate',
    trim: 'AMG Line Premium Plus Night Edition with the Driving Assistance Plus package',
    year: 2019,
    body_type: 'wagon',
    fuel_type: 'plug_in_hybrid',
    transmission: 'automatic',
    drivetrain: 'awd',
    engine_cc: 1950,
    exterior_color: 'Designo Selenite Grey Magno, a matt finish applied by the factory',
    interior_color:
      'Macchiato beige and espresso brown Nappa leather with open-pore grey ash wood trim',
    assembly: 'imported',
    mileage_km: 128450,
    registration_region: 'Islamabad Capital Territory',
    registration_year: 2021,
    pickup_city: 'Rawalpindi',
  },
  history: {
    ...lot024.history,
    owners_count: 3,
    ownership_notes:
      'Imported used from Japan in 2021 by the first owner here, sold in 2023 to a family in Rawalpindi who used it for long motorway journeys, and bought by the present seller in early 2025.\n\nThe seller has the import documents and the auction sheet from the Japanese sale and will hand both over with the car.',
    service_history_summary:
      'Serviced on time since it arrived in the country, first by the importing dealer and from 2023 by an independent specialist in Islamabad, with the high-voltage battery checked at each visit. Invoices exist for every service except the first, which the importing dealer carried out before the car was registered.',
  },
  seller: {
    seller_type: 'dealer',
    statement:
      'This is the long-wheelbase estate with the diesel plug-in hybrid drivetrain, which is rare here and suits anyone who covers long distances on the motorway and short ones in town.\n\nWe have owned it since early 2025 and used it as a demonstrator. In that time it has had a full service, four new tyres and a replacement auxiliary battery. The transmission was serviced with the manufacturer’s own kit (listed as NINE-SPEED-TRANSMISSION-SERVICE-KIT-WITH-FILTER-GASKET-AND-SEALING-PLUGS), and the invoice lists every item.\n\nIt is not a perfect car. The lower edge of the front passenger door has started to corrode, the charging flap sticks in cold weather and the panoramic roof blind is slow to close. All three are in the Condition index with photographs where we could take them.',
    known_faults_summary:
      'Surface corrosion on the lower edge of the front passenger door; charging flap that sticks in cold weather and sometimes has to be pressed twice; panoramic roof blind that closes slowly and stops short by about two centimetres; a faint rattle from the load cover on rough roads that we have not been able to trace.',
  },
  condition: {
    ...lot024.condition,
    findings: lot024.condition.findings.map((finding) =>
      finding.seq === 3
        ? {
            ...finding,
            area: 'Front passenger door, lower edge, behind the sill moulding',
            finding: 'Surface corrosion beginning where the paint has lifted from the seam',
            severity: 'major',
            description: longDescription,
          }
        : finding.seq === 7
          ? {
              ...finding,
              area: 'Load compartment, under the floor, beside the high-voltage battery cover',
              finding: 'Charging cable for domestic sockets missing from its storage bag',
              description:
                'The bag and the cable for public charging points are present. The seller says the domestic cable was never supplied with the car when it was imported.',
            }
          : finding,
    ),
    inspection: lot024.condition.inspection && {
      ...lot024.condition.inspection,
      inspector_org:
        'Rawalpindi and Islamabad Independent Vehicle Inspection and Appraisal Services (demo)',
      summary:
        'Mechanically sound for its mileage, with a complete service record and no stored fault codes in the engine, transmission or high-voltage systems.\n\nThe bodywork lets it down: one door is corroding along its lower seam and the rear bumper has been refinished. Neither affects how the car drives, and both will cost money to put right.',
      overall_grade: '7.1 / 10 (body 5.5, mechanical 8.5, interior 8.0, documents 9.0)',
      checklist: [
        ...lot024.condition.inspection.checklist,
        {
          section: 'High-voltage system and charging',
          item: 'Battery state of health, read from the battery management system',
          result: 'advisory',
          note: 'Reported at 86% of the original usable capacity. That is in line with the age of the car, and the reading depends on the temperature of the pack when it is taken, so it should be treated as an indication and not a measurement.',
        },
        {
          section: 'High-voltage system and charging',
          item: 'Charging from a public alternating-current charging point',
          result: 'not_inspected',
          note: 'No charging point was available at the inspection site.',
        },
      ],
    },
    disclosures: [
      {
        kind: 'import_history',
        occurred_on: '2021-03-22',
        description:
          'Imported used from Japan. The Japanese auction sheet grades the car 4 for the exterior and B for the interior, and records a replaced front bumper, which is consistent with the paint readings taken at the inspection.',
        source: 'document_seen',
      },
      ...lot024.condition.disclosures,
    ],
    service_records: [
      {
        serviced_on: '2026-10-03',
        odometer_km: 126900,
        provider: 'Independent Mercedes-Benz and hybrid vehicle specialist, Islamabad',
        summary:
          'Full service with engine oil and filter, fuel filter, cabin filter and brake fluid; transmission oil, filter and gasket replaced; auxiliary battery replaced; high-voltage battery coolant level checked and topped up.',
        source: 'document_seen',
      },
      ...lot024.condition.service_records,
    ],
  },
  viewing: {
    available: true,
    notes:
      'Monday to Thursday between ten in the morning and four in the afternoon, and on Saturday mornings by arrangement at least a day ahead. The car is kept indoors, so it can be seen in any weather, and there is a lift if you would like to bring a mechanic and look underneath.',
  },
};

const longQuestions: PublicQuestion[] = [
  {
    id: '3e8b1f72-6c4d-4b9a-a1e5-7d2c9f0b6a21',
    body: 'When the transmission was serviced, was the software also updated, and was the adaptation reset afterwards? I ask because on these cars an oil change without the reset can leave the first and second gear changes harsh for several hundred kilometres, and I would like to know what to expect on a test drive before I decide how much to bid.',
    asked_by: 'Bidder 11',
    asked_at: '2026-12-22T06:15:40Z',
    answer: {
      body: 'Yes to both. The specialist’s invoice lists the oil, filter and gasket, the software update and the adaptation reset as separate lines, and the car has covered about 1,500 km since.\n\nThe gear changes are smooth when it is cold and when it is warm. You are welcome to drive it at a viewing.',
      answered_by_role: 'seller',
      answered_at: '2026-12-22T09:48:02Z',
    },
  },
  ...lot024Questions,
];

export type LotVariantName =
  'complete' | 'no-photographs' | 'no-evidence' | 'missing-facts' | 'no-inspection' | 'long-text';

export const lotVariants: Record<LotVariantName, LotVariant> = {
  complete: { label: 'Lot 024', lot: lot024, questions: lot024Questions },
  'no-photographs': {
    label: 'No photographs',
    lot: { ...withoutPhotographs, questions_count: 0 },
    questions: [],
  },
  'no-evidence': {
    label: 'Finding without evidence',
    hash: '#finding-07',
    lot: withUnmarkedFinding,
    questions: lot024Questions,
  },
  'missing-facts': { label: 'Missing facts', lot: withMissingFacts, questions: [] },
  'no-inspection': {
    label: 'No independent inspection',
    lot: withoutInspection,
    questions: lot024Questions.slice(2),
  },
  'long-text': {
    label: 'Long text',
    lot: { ...withLongText, questions_count: longQuestions.length },
    questions: longQuestions,
  },
};
