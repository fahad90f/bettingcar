// Decides what is drawn for each lot and submission: the plate set, the file
// names, and how each condition finding maps onto a context plate and a
// close-up. Pure and deterministic; nothing here touches the disk.

import { interpretFinding } from './findings.js';
import { colourWord, vehicleName } from './inventory.js';
import { BASE_SET, FULL_SET_EXTRAS, PLATES } from './plates.js';
import { resolveSpec } from './vehicle/spec.js';
import { closeupPlate } from './views/closeups/index.js';

export const CREDIT_LICENSE = 'Original illustration created for this repository';

const NO_PHOTOGRAPHS = { lots: {}, submissions: {} };

const pad = (n, width) => String(n).padStart(width, '0');
const slugify = (text) =>
  text
    .toLowerCase()
    .replace(/'/g, '')
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-|-$/g, '');

/** Which wheel a kerb-rash finding names, as a corner of the wheels plate. */
function wheelCorner(area) {
  const lower = area.toLowerCase();
  const end = /\brear\b/.test(lower) ? 'rear' : 'front';
  return `${end}_${/\bright\b/.test(lower) ? 'right' : 'left'}`;
}

/** Plate kinds for an entry, in the order of the market's guided-capture slots. */
function plateKinds(entry, interpreted, slotOrder) {
  const kinds = new Set(BASE_SET);
  if (entry.featured) {
    for (const kind of FULL_SET_EXTRAS) {
      if (kind !== 'boot' || entry.vehicle.body_type !== 'pickup') kinds.add(kind);
    }
  }
  // A finding is located on the plate that shows its part, so that plate must exist.
  for (const finding of interpreted) kinds.add(finding.plate);

  const rank = (kind) =>
    PLATES[kind].slot ? slotOrder.indexOf(PLATES[kind].slot) : slotOrder.length;
  return [...kinds].sort((a, b) => rank(a) - rank(b));
}

function viewPlate(kind, number, entry, context) {
  const definition = PLATES[kind];
  return {
    kind,
    file: `${entry.dir}/${pad(number, 2)}-${definition.slug}.jpg`,
    slot: definition.slot,
    category: definition.category ?? null,
    alt: definition.alt(entry.vehicle),
    caption: definition.caption(entry.vehicle),
    render: () => definition.render(context),
  };
}

function faultPlate({ finding, seq, number, entry, context, contextKind, closeup }) {
  const { area } = finding;
  const what = finding.finding.toLowerCase();
  const car = `${colourWord(entry.vehicle)} ${vehicleName(entry.vehicle)}`;
  return {
    kind: 'fault',
    file: `${entry.dir}/${pad(number, 2)}-fault-${pad(seq, 2)}-${slugify(area)}.jpg`,
    slot: null,
    category: 'faults',
    alt: `Illustration: close-up on a ${car}. Area: ${area.toLowerCase()}. Finding: ${what}.`,
    caption: `${area}: ${what} (illustration)`,
    render: () =>
      closeupPlate({
        ...context,
        defect: closeup.defect,
        scene: PLATES[contextKind].zoom,
        anchor: closeup.anchor,
        area,
        depthMm: closeup.depthMm,
        seed: `${entry.dir}/finding-${seq}`,
      }),
  };
}

function planEntry(entry, slotOrder) {
  const { vehicle, findings } = entry;
  const interpreted = findings.map(interpretFinding);
  const context = {
    vehicle,
    spec: resolveSpec(vehicle),
    paint: vehicle.paint_hex,
    interior: vehicle.interior_color,
    mileage: vehicle.mileage_km,
    seed: entry.dir,
    kerbRash: findings
      .filter((_, i) => interpreted[i].closeup?.defect === 'kerb_rash')
      .map((finding) => wheelCorner(finding.area)),
  };

  const plates = plateKinds(entry, interpreted, slotOrder).map((kind, i) =>
    viewPlate(kind, i + 1, entry, context),
  );
  const byKind = new Map(plates.map((plate) => [plate.kind, plate]));

  // Close-ups follow the views, numbered on in the order of the findings.
  const plannedFindings = findings.map((finding, i) => {
    const { plate: contextKind, anchor, closeup } = interpreted[i];
    const seq = i + 1;
    const fault = closeup
      ? faultPlate({
          finding,
          seq,
          number: plates.length + 1,
          entry,
          context,
          contextKind,
          closeup,
        })
      : null;
    if (fault) plates.push(fault);
    return { seq, contextPlate: byKind.get(contextKind), anchor, closeupPlate: fault };
  });

  return { ...identity(entry), plates, findings: plannedFindings };
}

const identity = ({ group, key, dir, vehicle }) => ({ group, key, dir, vehicle });

function inventoryEntries(inventory) {
  return [
    ...inventory.lots.map((lot) => ({
      group: 'lots',
      key: String(lot.lot),
      dir: `lot-${pad(lot.lot, 3)}`,
      vehicle: lot.vehicle,
      findings: lot.findings ?? [],
      featured: lot.featured === true,
    })),
    ...inventory.submissions.map((submission) => ({
      group: 'submissions',
      key: submission.key,
      dir: `submission-${slugify(submission.key)}`,
      vehicle: submission.vehicle,
      findings: [],
      featured: false,
    })),
  ];
}

/**
 * @param {object} inventory seed/demo/inventory.json
 * @param {object} market    config/market.json (for the order of photo slots)
 * @param {object} [photographs] records from photographs.json; those entries are not drawn
 * @returns {Array} one plan per lot and submission, in inventory order
 */
export function buildPlan(inventory, market, photographs = NO_PHOTOGRAPHS) {
  const slotOrder = market.photo_slots.map((slot) => slot.code);
  return inventoryEntries(inventory).map((entry) => {
    const photographed = photographs[entry.group][entry.key];
    return photographed
      ? { ...identity(entry), photographed, plates: [], findings: [] }
      : planEntry(entry, slotOrder);
  });
}
