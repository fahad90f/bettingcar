// Interprets a condition finding from the inventory: which plate shows the
// affected part in context, where on it the marker belongs, and what the
// close-up should draw. Rules are matched in order against the finding's
// wording; an unrecognised finding is an error rather than a guess.

/** Where a part is seen. `side` is resolved to the left or right elevation from the wording. */
const AREAS = [
  [/front bumper.*lower lip/, { plate: 'front', anchor: 'front_bumper_lip' }],
  [/front bumper/, { plate: 'front', anchor: 'front_bumper' }],
  [/rear bumper.*right/, { plate: 'rear', anchor: 'rear_bumper_right' }],
  [/rear bumper/, { plate: 'rear', anchor: 'rear_bumper' }],
  [/bonnet/, { plate: 'front', anchor: 'bonnet' }],
  [/windscreen/, { plate: 'front', anchor: 'windscreen' }],
  [/tailgate.*lower edge/, { plate: 'rear', anchor: 'tailgate_lower_edge' }],
  [/tailgate/, { plate: 'rear', anchor: 'tailgate' }],
  [/underbody/, { plate: 'front', anchor: 'skid_plate' }],
  [/(rear (left|right)|(left|right) rear) door/, { plate: 'side', anchor: 'rear_door' }],
  [/(front (left|right)|(left|right) front) door/, { plate: 'side', anchor: 'front_door' }],
  [/front wing/, { plate: 'side', anchor: 'front_wing' }],
  [/rear quarter/, { plate: 'side', anchor: 'rear_quarter' }],
  [/rear (wheel )?arch/, { plate: 'side', anchor: 'rear_arch' }],
  [/front (wheel )?arch/, { plate: 'side', anchor: 'front_arch' }],
  [/sill/, { plate: 'side', anchor: 'sill' }],
  [
    /(front (left|right)|(left|right) front) (alloy wheel|wheel|tyre)/,
    { plate: 'side', anchor: 'front_wheel' },
  ],
  [
    /(rear (left|right)|(left|right) rear) (alloy wheel|wheel|tyre)/,
    { plate: 'side', anchor: 'rear_wheel' },
  ],
  [/load bed/, { plate: 'side', anchor: 'load_bed' }],
  [/soft top/, { plate: 'left_roof_up', anchor: 'soft_top' }],
  [/whole body/, { plate: 'side', anchor: 'body' }],
  [/hybrid battery/, { plate: 'side', anchor: 'cabin_floor_rear' }],
  [/roof/, { plate: 'side', anchor: 'roof' }],
  [/driver's seat/, { plate: 'front_seats', anchor: 'driver_seat_bolster' }],
  [/third-row seat/, { plate: 'rear_seats', anchor: 'third_row' }],
  [/rear seat/, { plate: 'rear_seats', anchor: 'rear_seat' }],
  [/door card/, { plate: 'dashboard', anchor: 'driver_door_card' }],
  [/infotainment/, { plate: 'dashboard', anchor: 'infotainment' }],
  [/air conditioning/, { plate: 'dashboard', anchor: 'climate' }],
  [/odometer/, { plate: 'odometer', anchor: 'odometer' }],
  [/gearbox/, { plate: 'engine_bay', anchor: 'gearbox' }],
  [/^boot$/, { plate: 'boot', anchor: 'tool_kit' }],
];

/**
 * What the close-up draws. `anchor` places the detail more precisely than the
 * area alone; with `pinpoints` the context marker moves there too, otherwise
 * the marker stays on the area and only the detail looks elsewhere (a respray
 * concerns the whole body but shows at a window seal).
 */
const DEFECTS = [
  [/scratches from use/, { defect: 'bed_scratches' }],
  [/hairline scratch/, { defect: 'hairline' }],
  [/scratch/, { defect: 'scratch' }],
  [/stone chips/, { defect: 'stone_chips' }],
  [
    /chip outside the wiper sweep/,
    { defect: 'glass_chip', anchor: 'windscreen_edge', pinpoints: true },
  ],
  [/non-original glass/, { defect: 'glass_mark', anchor: 'windscreen_corner', pinpoints: true }],
  [/paint chip/, { defect: 'paint_chip' }],
  [/small dent/, { defect: 'small_dent' }],
  [/dent/, { defect: 'dent' }],
  [/kerb rash/, { defect: 'kerb_rash' }],
  [/resprayed/, { defect: 'respray', anchor: 'door_seal' }],
  [/repainted/, { defect: 'repaint' }],
  [/touch-up/, { defect: 'touch_up' }],
  [/scuff/, { defect: 'scuff' }],
  [/no corrosion found/, { defect: 'sound' }],
  [/corrosion on skid plate/, { defect: 'skid_plate_rust' }],
  [/surface rust/, { defect: 'rust' }],
  [/corrosion/, { defect: 'edge_corrosion' }],
  [/worn to about (\d+(?:\.\d+)?) mm/, { defect: 'tyre_wear' }],
  [/staining/, { defect: 'stain' }],
  [/wear at the fold line/, { defect: 'fabric_wear' }],
  [/bolster wear|light wear/, { defect: 'bolster_wear' }],
  [/torn stitching/, { defect: 'torn_stitching' }],
  [/trim lifting/, { defect: 'trim_lifting' }],
];

const firstMatch = (rules, text) => {
  for (const [pattern, result] of rules) {
    const match = pattern.exec(text);
    if (match) return { match, result };
  }
  return null;
};

/** True when the seller or inspector supplied no photograph for the finding. */
export const hasEvidence = (finding) => finding.evidence !== 'none';

/**
 * @param {{area: string, finding: string, evidence?: string}} finding
 * @returns {{plate: string, anchor: string, closeup: null | {defect: string, anchor: string, depthMm?: number}}}
 *   `plate` is a plate kind; `side` has already become `cover` or `right_side`.
 */
export function interpretFinding(finding) {
  const area = finding.area.toLowerCase();
  const where = firstMatch(AREAS, area);
  if (!where) {
    throw new Error(
      `No drawing rule for the area "${finding.area}". Add one to AREAS in tools/demo-plates/src/findings.js.`,
    );
  }
  let { plate } = where.result;
  if (plate === 'side') plate = /\bright\b/.test(area) ? 'right_side' : 'cover';
  const context = { plate, anchor: where.result.anchor };
  if (!hasEvidence(finding)) return { ...context, closeup: null };

  const what = firstMatch(DEFECTS, finding.finding.toLowerCase());
  if (!what) {
    throw new Error(
      `No drawing rule for the finding "${finding.finding}". Add one to DEFECTS in tools/demo-plates/src/findings.js.`,
    );
  }
  const closeup = { defect: what.result.defect, anchor: what.result.anchor ?? context.anchor };
  if (closeup.defect === 'tyre_wear') closeup.depthMm = Number(what.match[1]);
  if (what.result.pinpoints) context.anchor = closeup.anchor;
  return { ...context, closeup };
}
