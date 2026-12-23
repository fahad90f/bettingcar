// Decides what is drawn for each lot and submission: the plate set, the file
// names, and how each condition finding maps onto a context plate and a
// close-up. Pure and deterministic; nothing here touches the disk.

import { interpretFinding } from './findings.js';
import { colourWord, vehicleName } from './inventory.js';
import { BASE_SET, DRAFT_SET, FULL_SET_EXTRAS, OUT_OF_FOCUS, PLATES } from './plates.js';
import { resolveSpec } from './vehicle/spec.js';
import { closeupPlate } from './views/closeups/index.js';

export const CREDIT_LICENSE = 'Original illustration created for this repository';

/** Display order of the categories within an entry, after the cover. */
export const CATEGORY_ORDER = ['exterior', 'interior', 'mechanical', 'documents', 'faults'];

/** The kind that is always an entry's first image. */
export const COVER = 'cover';

const NO_PHOTOGRAPHS = { lots: {}, submissions: {} };

const pad = (n, width) => String(n).padStart(width, '0');
const slugify = (text) =>
  text
    .toLowerCase()
    .replace(/'/g, '')
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-|-$/g, '');

/** Slot codes the market requires before a listing can be approved, in capture order. */
export const requiredSlots = (market) =>
  market.photo_slots.filter((slot) => slot.required).map((slot) => slot.code);

/** A draft is still being filled in by its seller; every other entry has been submitted. */
export const isDraft = (submission) => submission.status === 'draft';

/** Which wheel a kerb-rash finding names, as a corner of the wheels plate. */
function wheelCorner(area) {
  const lower = area.toLowerCase();
  const end = /\brear\b/.test(lower) ? 'rear' : 'front';
  return `${end}_${/\bright\b/.test(lower) ? 'right' : 'left'}`;
}

/** What the slots of the market look like to the planner: their order and categories. */
function slotIndex(market) {
  const order = market.photo_slots.map((slot) => slot.code);
  const categories = new Map(market.photo_slots.map((slot) => [slot.code, slot.category]));
  const categoryOf = (kind) => PLATES[kind].category ?? categories.get(PLATES[kind].slot);
  // The cover leads. The rest follow by category and, within one, in capture
  // order, with a plate outside the guided set after the slotted ones.
  const rank = (kind) => {
    if (kind === COVER) return [0, 0, 0];
    const at = order.indexOf(PLATES[kind].slot);
    return [1, CATEGORY_ORDER.indexOf(categoryOf(kind)), at < 0 ? order.length : at];
  };
  const compare = (a, b) => {
    const [ra, rb] = [rank(a), rank(b)];
    return ra[0] - rb[0] || ra[1] - rb[1] || ra[2] - rb[2];
  };
  return { categoryOf, compare, required: requiredSlots(market) };
}

const RETAKE_WORDING = /out of focus|blurred|not sharp/i;

/**
 * Slots a reviewer has sent back as out of focus. The wording comes from the
 * entry's review notes; a note that asks for a retake this tool cannot draw
 * is an error rather than a guess.
 */
function slotsToRetake(entry, market) {
  const slots = [];
  for (const item of entry.reviewItems) {
    if (item.section !== 'photos' || !RETAKE_WORDING.test(item.message)) continue;
    const message = item.message.toLowerCase();
    // The longest label named wins, so "front seats" is not taken for "front".
    const [slot] = market.photo_slots
      .filter((candidate) => message.includes(candidate.label.toLowerCase()))
      .sort((a, b) => b.label.length - a.label.length);
    if (!slot) {
      throw new Error(
        `The review note "${item.message}" of ${entry.dir} asks for a retake but names no photo slot of config/market.json.`,
      );
    }
    if (!OUT_OF_FOCUS[slot.code]) {
      throw new Error(
        `No out-of-focus plate for the ${slot.code} slot, which the review note "${item.message}" of ${entry.dir} sends back. Add one to OUT_OF_FOCUS in tools/demo-plates/src/plates.js.`,
      );
    }
    slots.push(slot.code);
  }
  return slots;
}

/** Plate kinds for an entry, in display order. */
function plateKinds(entry, interpreted, retake, slots) {
  if (entry.draft) return [...DRAFT_SET].sort(slots.compare);

  const kinds = new Set(BASE_SET);
  if (entry.featured) {
    for (const kind of FULL_SET_EXTRAS) {
      if (kind !== 'boot' || entry.vehicle.body_type !== 'pickup') kinds.add(kind);
    }
  }
  // A finding is located on the plate that shows its part, so that plate must exist.
  for (const finding of interpreted) kinds.add(finding.plate);
  for (const slot of retake) {
    kinds.delete(OUT_OF_FOCUS[slot].instead);
    kinds.add(OUT_OF_FOCUS[slot].soft);
  }
  return [...kinds].sort(slots.compare);
}

function viewPlate(kind, name, entry, context, slots) {
  const definition = PLATES[kind];
  return {
    kind,
    file: `${entry.dir}/${name}.jpg`,
    slot: definition.slot,
    category: slots.categoryOf(kind),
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

function planEntry(entry, market, slots) {
  const { vehicle, findings } = entry;
  const interpreted = findings.map(interpretFinding);
  const retake = slotsToRetake(entry, market);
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

  // Files are numbered in display order, so a directory listing reads like the gallery.
  const numbered = (kind, number) => `${pad(number, 2)}-${PLATES[kind].slug}`;
  const plates = plateKinds(entry, interpreted, retake, slots).map((kind, i) =>
    viewPlate(kind, numbered(kind, i + 1), entry, context, slots),
  );
  const byKind = new Map(plates.map((plate) => [plate.kind, plate]));

  // A retake is kept out of the gallery: it carries the number of the plate it
  // replaces and is listed beside it, for the demo of a resubmission.
  const replacements = retake.map((slot) => {
    const replaced = byKind.get(OUT_OF_FOCUS[slot].soft);
    const kind = OUT_OF_FOCUS[slot].retake;
    const number = plates.indexOf(replaced) + 1;
    return {
      replaces: replaced,
      plate: viewPlate(kind, numbered(kind, number), entry, context, slots),
    };
  });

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

  const filled = new Set(plates.map((plate) => plate.slot));
  const missingRequiredSlots = slots.required.filter((slot) => !filled.has(slot));
  if (missingRequiredSlots.length && !entry.draft) {
    throw new Error(
      `${entry.dir} has no plate for the required slot(s) ${missingRequiredSlots.join(', ')}. Add a kind that fills them to BASE_SET in tools/demo-plates/src/plates.js.`,
    );
  }
  return {
    ...identity(entry),
    plates,
    findings: plannedFindings,
    replacements,
    missingRequiredSlots,
  };
}

const identity = ({ group, key, dir, vehicle, draft }) => ({ group, key, dir, vehicle, draft });

function inventoryEntries(inventory) {
  return [
    ...inventory.lots.map((lot) => ({
      group: 'lots',
      key: String(lot.lot),
      dir: `lot-${pad(lot.lot, 3)}`,
      vehicle: lot.vehicle,
      findings: lot.findings ?? [],
      reviewItems: [],
      featured: lot.featured === true,
      draft: false,
    })),
    ...inventory.submissions.map((submission) => ({
      group: 'submissions',
      key: submission.key,
      dir: `submission-${slugify(submission.key)}`,
      vehicle: submission.vehicle,
      findings: [],
      reviewItems: submission.review_items ?? [],
      featured: false,
      draft: isDraft(submission),
    })),
  ];
}

/**
 * @param {object} inventory seed/demo/inventory.json
 * @param {object} market    config/market.json (photo slots: order, categories, which are required)
 * @param {object} [photographs] records from photographs.json; those entries are not drawn
 * @returns {Array} one plan per lot and submission, in inventory order. `plates`
 *   are the entry's images in display order; `replacements` are plates kept
 *   beside the images they supersede; `missingRequiredSlots` is empty except
 *   for a draft.
 */
export function buildPlan(inventory, market, photographs = NO_PHOTOGRAPHS) {
  const slots = slotIndex(market);
  return inventoryEntries(inventory).map((entry) => {
    const photographed = photographs[entry.group][entry.key];
    return photographed
      ? {
          ...identity(entry),
          photographed,
          plates: [],
          findings: [],
          replacements: [],
          missingRequiredSlots: [],
        }
      : planEntry(entry, market, slots);
  });
}
