// Fault close-ups: a circular detail view (the drafting convention for an
// enlarged part) of the affected panel in the lot's own colours, with the
// defect drawn plainly and ringed.

import { interiorSet } from '../../lib/interior.js';
import { loupe, plate } from '../../lib/plate.js';
import { createRng, seedFrom } from '../../lib/rng.js';
import { MATERIAL, PLATE_HEIGHT, PLATE_WIDTH, paintSet } from '../../lib/style.js';
import { blend } from '../../lib/color.js';
import { polar, pt, roundedPath } from '../../lib/geom.js';
import { circle, group, line, path } from '../../lib/svg.js';
import {
  bolsterWear,
  dent,
  edgeCorrosion,
  fabricWear,
  glassChip,
  hairline,
  paintChip,
  repaint,
  rust,
  scratch,
  scuff,
  stain,
  stoneChips,
  touchUp,
  trimLifting,
} from '../../parts/blemishes.js';
import { kerbRash } from '../../parts/kerbRash.js';
import { ringMarker } from '../../parts/marker.js';
import { loadBed, tornSeam, tyreTread } from './custom.js';
import { zoomScene } from './scenes.js';

const LOUPE = { cx: PLATE_WIDTH / 2, cy: PLATE_HEIGHT / 2 - 52, r: 436 };
const RASH_ANGLE = 118;

// A respray shows at the edges: paint mist on the window glass and seal, and
// the fine stipple of fresh lacquer on the panel below.
function respray({ cx, cy, paint, rng }) {
  const mist = paint.dark ? paint.shade : paint.base;
  const marks = [];
  for (let i = 0; i < 150; i += 1) {
    const p = polar(cx, cy + 96, 150 * Math.sqrt(rng()), rng.between(0, 360));
    marks.push(circle(p.x, p.y, rng.between(1, 2.2), { fill: paint.line, opacity: 0.5 }));
  }
  for (let i = 0; i < 70; i += 1) {
    marks.push(
      circle(cx + rng.between(-150, 150), cy - rng.between(4, 70) * rng(), rng.between(1.2, 3.2), {
        fill: mist,
        opacity: 0.9,
      }),
    );
  }
  const edge = [];
  for (let x = cx - 160; x <= cx + 160; x += 20) edge.push(pt(x, cy - rng.between(10, 26)));
  const band = roundedPath([pt(cx - 160, cy + 3), ...edge, pt(cx + 160, cy + 3)]);
  return group(null, ...marks, path(band, { fill: mist }));
}

// The etched maker's mark in the corner of a pane, drawn as blank strokes.
function glassMark({ cx, cy }) {
  const etch = { fill: 'none', stroke: '#CBD3D0', 'stroke-width': 2, 'stroke-linecap': 'round' };
  return group(
    etch,
    path(
      roundedPath([
        pt(cx - 58, cy - 34, 8),
        pt(cx + 58, cy - 34, 8),
        pt(cx + 58, cy + 34, 8),
        pt(cx - 58, cy + 34, 8),
      ]),
    ),
    circle(cx - 34, cy - 8, 12),
    line(cx - 10, cy - 14, cx + 42, cy - 14),
    line(cx - 10, cy - 2, cx + 30, cy - 2),
    line(cx - 44, cy + 18, cx + 42, cy + 18),
  );
}

// Kerb rash sits on the rim's lower edge, on the side of the wheel nearer the kerb.
function rimDamage({ cx, cy, rng, scale, scene, context }) {
  const rim = context.spec.rimR * scale;
  const at = scene === 'right' ? 180 - RASH_ANGLE : RASH_ANGLE;
  return { marks: kerbRash({ cx, cy, rim, at, rng }), focus: polar(cx, cy, rim * 0.97, at) };
}

// Dashed limit of the area the wipers clear, so a chip can be seen to lie outside it.
function wiperSweep({ view, context }) {
  const { spec } = context;
  const pivot = view.point(-30, spec.cowlH + 34);
  const sweep = circle(pivot.x, pivot.y, 0.335 * spec.W * view.scale, {
    fill: 'none',
    stroke: MATERIAL.glassLine,
    'stroke-width': 2,
    'stroke-dasharray': '10 9',
  });
  return group({ 'clip-path': 'url(#zoom-screen)' }, sweep);
}

/**
 * What each defect looks like. `scale` is plate pixels per model millimetre
 * for the zoom and `ring` the marker radius. `onBody` confines the marks to
 * the bodywork so they never spill onto the paper beside a panel. `lift`
 * raises the subject in the loupe to leave the ground in view. `scene` names
 * a custom scene where the detail is not a zoom of a wider plate.
 */
const DEFECTS = {
  stone_chips: { scale: 1.15, ring: 150, onBody: true, draw: (c) => stoneChips(c) },
  scratch: { scale: 1.2, ring: 112, onBody: true, draw: (c) => scratch({ ...c, length: 144 }) },
  dent: { scale: 1.0, ring: 124, onBody: true, draw: (c) => dent(c) },
  small_dent: { scale: 1.15, ring: 96, onBody: true, draw: (c) => dent({ ...c, rx: 54, ry: 38 }) },
  scuff: { scale: 1.2, ring: 136, onBody: true, draw: (c) => scuff(c) },
  repaint: { scale: 0.95, ring: 134, onBody: true, draw: (c) => repaint({ ...c, radius: 124 }) },
  respray: { scale: 1.1, ring: 176, onBody: true, draw: respray },
  touch_up: { scale: 1.3, ring: 78, onBody: true, draw: (c) => touchUp(c) },
  paint_chip: { scale: 1.05, ring: 64, onBody: true, draw: (c) => paintChip(c) },
  rust: {
    scale: 1.3,
    ring: 150,
    onBody: true,
    draw: (c) => rust({ ...c, width: 230, height: 46 }),
  },
  skid_plate_rust: { scale: 1.5, ring: 138, draw: (c) => rust({ ...c, width: 190, height: 70 }) },
  edge_corrosion: { scale: 1.2, ring: 158, onBody: true, draw: (c) => edgeCorrosion(c) },
  sound: { scale: 1.0, ring: 150, draw: () => '' },
  kerb_rash: { scale: 1.08, ring: 92, lift: 56, draw: rimDamage },
  glass_chip: { scale: 1.3, ring: 62, draw: (c) => wiperSweep(c) + glassChip(c) },
  glass_mark: { scale: 1.6, ring: 92, draw: glassMark },
  stain: {
    scale: 1.5,
    ring: 118,
    draw: (c) => stain({ ...c, tone: blend(c.trim.base, '#3D2F22', 0.7) }),
  },
  bolster_wear: { scale: 1.9, ring: 104, draw: (c) => bolsterWear(c) },
  hairline: { scale: 2.0, ring: 176, draw: (c) => hairline(c) },
  trim_lifting: { scale: 1.9, ring: 150, draw: (c) => trimLifting(c) },
  fabric_wear: { scale: 1.3, ring: 138, draw: (c) => fabricWear(c) },
  tyre_wear: { scene: tyreTread },
  torn_stitching: { scene: tornSeam },
  bed_scratches: { scene: loadBed },
};

export const DEFECT_KINDS = Object.keys(DEFECTS);

// A detail taken from a wider plate: the same drawing, enlarged about the anchor.
function zoomedDetail(kind, { scene, anchor, context, rng }) {
  const at = pt(LOUPE.cx, LOUPE.cy - (kind.lift ?? 0));
  const zoom = zoomScene({ scene, anchor, scale: kind.scale, cx: at.x, cy: at.y, context });
  const drawn = kind.draw({
    cx: at.x,
    cy: at.y,
    rng,
    scene,
    scale: kind.scale,
    view: zoom.view,
    context,
    paint: context.paint,
    trim: context.trim,
  });
  // Most defects sit on the anchor; one that does not says where its marks are.
  const { marks, focus = at } = typeof drawn === 'string' ? { marks: drawn } : drawn;
  const confined = kind.onBody ? group({ 'clip-path': 'url(#zoom-body)' }, marks) : marks;
  return { content: zoom.svg, overlay: confined + ringMarker(focus.x, focus.y, kind.ring) };
}

function customDetail(kind, { context, rng, depthMm }) {
  const { svg, focus, ring } = kind.scene({ ...LOUPE, context, rng, depthMm });
  return { content: svg, overlay: ringMarker(focus.x, focus.y, ring) };
}

/**
 * @param {object} c
 * @param {string} c.defect   one of DEFECT_KINDS
 * @param {string} c.scene    zoomable scene the detail is taken from
 * @param {string} c.anchor   anchor within that scene
 * @param {string} c.area     the finding's area, for the plate's label
 * @param {string} c.seed     makes the scatter of marks repeatable
 * @param {number} [c.depthMm] remaining tread depth, for tyre wear
 * @param {object} c.spec, c.paint, c.interior, c.mileage  the vehicle being drawn
 */
export function closeupPlate({ defect, scene, anchor, area, seed, depthMm = 3, ...vehicle }) {
  const kind = DEFECTS[defect];
  if (!kind) throw new Error(`Unknown defect "${defect}"`);
  const context = {
    spec: vehicle.spec,
    paint: paintSet(vehicle.paint),
    trim: interiorSet(vehicle.interior),
    interior: vehicle.interior,
    mileage: vehicle.mileage,
  };
  const detail = { scene, anchor, context, depthMm, rng: createRng(seedFrom(seed)) };
  const { content, overlay } = kind.scene ? customDetail(kind, detail) : zoomedDetail(kind, detail);
  return {
    svg: plate({ content: loupe({ ...LOUPE, content, overlay }), label: `Detail: ${area}` }),
    anchors: {},
  };
}
