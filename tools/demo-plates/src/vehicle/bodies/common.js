// Geometry and parts shared by every body style's side elevation.
// Model space: x runs from the front bumper (0) to the tail (L), y is height
// above the ground, both in millimetres.

import { arcPoints, lerp, pt, rad } from '../../lib/geom.js';
import { INK, LINE, LINE_FINE, MATERIAL } from '../../lib/style.js';
import { wheel } from '../../parts/wheel.js';

/** x of the bonnet's leading edge. */
export const NOSE_X = 85;

/**
 * Which side of the car a side elevation shows. The geometry is written for
 * the left side; the right side is the same outline mirrored, with the parts
 * that exist on one side only decided by this.
 */
export const sideShown = (sk) => (sk.view.mirror ? 'right' : 'left');

/** Every demo car is right-hand drive, so the driver's door is on the right. */
export const DRIVER_SIDE = 'right';

/** The fuel filler is on the left of every demo car; the right side has none. */
export const FUEL_FILLER_SIDE = 'left';

const deg = (radians) => (radians * 180) / Math.PI;

/** Half-width of a wheel arch where it meets a horizontal line at height `h`. */
export const archReach = (spec, h) => Math.sqrt(Math.max(0, spec.Ra ** 2 - (h - spec.R) ** 2));

/**
 * Wheel-arch opening as outline points, running from the rear edge at height
 * `rearH` over the wheel to the front edge at height `frontH`.
 */
export function archOpening(spec, axleX, rearH, frontH) {
  const from = deg(Math.asin((rearH - spec.R) / spec.Ra));
  const to = 180 - deg(Math.asin((frontH - spec.R) / spec.Ra));
  return arcPoints(axleX, spec.R, spec.Ra, from, to, 4);
}

/** Underside of the body: rear arch, sill and front arch, tail to nose. */
export function underside(spec, rearH, frontH = spec.chinH) {
  return [
    ...archOpening(spec, spec.xr, rearH, spec.gc),
    ...archOpening(spec, spec.xf, spec.gc, frontH),
  ];
}

/** Point on a circle concentric with a wheel arch; 0° points rearwards, 90° up. */
export const aroundAxle = (spec, axleX, radius, angle) =>
  pt(
    axleX + radius * Math.cos((angle * Math.PI) / 180),
    spec.R + radius * Math.sin((angle * Math.PI) / 180),
  );

// The bonnet rises quickly behind its leading edge and then runs flatter to
// the cowl: two straight runs meeting at a crown that is rounded off.
const BONNET_CROWN = { at: 0.3, lift: 0.34, radius: 1400 };

function bonnetProfile(spec) {
  const rise = spec.cowlH - spec.noseH;
  const crown = pt(
    lerp(NOSE_X, spec.cowlX, BONNET_CROWN.at),
    spec.noseH + rise * (BONNET_CROWN.at + BONNET_CROWN.lift),
  );
  const slopeIn = (crown.y - spec.noseH) / (crown.x - NOSE_X);
  const slopeOut = (spec.cowlH - crown.y) / (spec.cowlX - crown.x);
  const half = (Math.atan(slopeIn) - Math.atan(slopeOut)) / 2;
  const tangent = Math.min(
    BONNET_CROWN.radius * spec.radius * Math.tan(half),
    Math.hypot(crown.x - NOSE_X, crown.y - spec.noseH) / 2,
    Math.hypot(spec.cowlX - crown.x, spec.cowlH - crown.y) / 2,
  );
  // How far the rounded crown sits below the corner of the two runs.
  const drop = (tangent / Math.tan(half)) * (1 / Math.cos(half) - 1);
  return { crown, slopeIn, slopeOut, drop };
}

/** Height of the bonnet surface at `x`, between its leading edge and the cowl. */
export function bonnetAt(spec, x) {
  const { crown, slopeIn, slopeOut, drop } = bonnetProfile(spec);
  const front = crown.y + slopeIn * (x - crown.x);
  const rear = crown.y + slopeOut * (x - crown.x);
  // Smooth minimum of the two runs, matching the fillet at the crown.
  return (front + rear - Math.hypot(front - rear, 2 * drop)) / 2;
}

/** Outline of the front end, from the chin up over the bonnet to the cowl. */
export function frontEnd(spec) {
  const P = (x, y, r = 0) => pt(x, y, r * spec.radius);
  const { crown } = bonnetProfile(spec);
  return [
    P(190, spec.chinH, 60),
    P(40, spec.chinH + 40, 55),
    P(0, spec.bumperH, 140),
    P(22, spec.noseH - 0.09 * spec.H, 80),
    P(NOSE_X, spec.noseH, 95),
    P(crown.x, crown.y, BONNET_CROWN.radius),
    P(spec.cowlX, spec.cowlH, 70),
  ];
}

/**
 * Windscreen seen from the side. The glass is visible edge-on as a sliver
 * between the centre-line profile and the A-pillar, which stands further back.
 */
export function screenGeometry(spec) {
  const sinRake = Math.sin(rad(spec.screenRake));
  const roofFrontX = spec.cowlX + (spec.roofFrontH - spec.cowlH) / Math.tan(rad(spec.screenRake));
  const sliver = { base: 74 / sinRake, top: 36 / sinRake };
  const pillar = 56 / sinRake;
  const foot = pt(spec.cowlX + sliver.base + pillar, spec.cowlH + 14);
  const head = pt(roofFrontX + sliver.top + pillar * 0.9, spec.roofFrontH - 14);
  const onA = (y) => lerp(foot.x, head.x, (y - foot.y) / (head.y - foot.y));
  return { roofFrontX, sliver, pillar, onA, aBaseX: onA(spec.beltF) };
}

/** The windscreen sliver itself, clipped to the body outline when one is given. */
export function screenSliver(sk, spec, screen, clip = 'body') {
  sk.shape(
    [
      pt(spec.cowlX + 12, spec.cowlH + 4),
      pt(screen.roofFrontX - 12, spec.roofFrontH - 4),
      pt(screen.roofFrontX + screen.sliver.top, spec.roofFrontH - 14),
      pt(spec.cowlX + screen.sliver.base, spec.cowlH + 14),
    ],
    { fill: MATERIAL.glass, stroke: INK, width: LINE_FINE, clip },
  );
}

/**
 * Fills the lower body band (rocker and bumper valances) and wheel-arch
 * cladding. `band` forces the band's material where it differs from the arches.
 */
export function lowerBody(sk, spec, paint, band) {
  const clad = spec.cladding > 0;
  sk.shape(
    [
      pt(-200, -200),
      pt(spec.L + 200, -200),
      pt(spec.L + 200, spec.sillTop),
      pt(-200, spec.sillTop),
    ],
    { fill: band ?? (clad ? MATERIAL.trim : paint.shade), stroke: null, clip: 'body' },
  );
  if (!clad) return;
  for (const axleX of [spec.xf, spec.xr]) {
    sk.circle(axleX, spec.R, spec.Ra + spec.cladding, {
      fill: MATERIAL.trim,
      stroke: paint.line,
      width: LINE_FINE,
      clip: 'body',
    });
  }
}

/**
 * Headlamp at the front corner. Returns the points that panel joints start
 * from: `tip` on the wing and `rear`, the lamp's lower rear corner.
 */
export function headlamp(sk, spec, paint) {
  const P = (x, y, r = 0) => pt(x, y, r * spec.radius);
  const edge = { stroke: paint.dark ? paint.line : INK, width: LINE_FINE, clip: 'body' };
  const tipX = NOSE_X + 0.29 * (spec.cowlX - NOSE_X);
  const tip = pt(tipX, bonnetAt(spec, tipX) - 46);
  const classic = spec.era === 'classic';
  const rear = classic ? pt(176, spec.noseH - 200) : pt(tipX - 60, spec.noseH - 126);
  const lens = classic
    ? [
        P(10, spec.noseH - 38, 14),
        P(176, spec.noseH - 30, 14),
        P(176, spec.noseH - 200, 14),
        P(8, spec.noseH - 200, 14),
      ]
    : [
        P(14, spec.noseH - 44, 20),
        P(NOSE_X + 40, spec.noseH - 4, 30),
        P(tip.x, tip.y, 12),
        P(rear.x, rear.y, 24),
        P(10, spec.noseH - 128, 20),
      ];
  sk.shape(lens, { fill: MATERIAL.lampClear, ...edge });
  sk.circle(classic ? 96 : NOSE_X + 62, spec.noseH - (classic ? 116 : 70), classic ? 52 : 30, {
    fill: MATERIAL.lampLens,
    stroke: INK,
    width: LINE_FINE,
    clip: 'body',
  });
  return { tip, rear };
}

/** Bonnet edge and the bumper-to-wing joint, both starting at the headlamp. */
export function frontPanelLines(sk, spec, paint, lamp, pillarFootX) {
  const on = { stroke: paint.line, width: LINE_FINE };
  const edge = [0.06, 0.2, 0.4, 0.65, 0.9].map((t) => {
    const x = lerp(NOSE_X, spec.cowlX, t);
    return pt(x, bonnetAt(spec, x) - 26, 600);
  });
  sk.line([...edge, pt(pillarFootX - 60, spec.cowlH - 8)], on);
  sk.line([aroundAxle(spec, spec.xf, spec.Ra, 142), pt(lamp.rear.x + 6, lamp.rear.y + 4)], {
    ...on,
    clip: 'body',
  });
}

/** Fine lip line just outside each wheel arch. */
export function archLips(sk, spec, paint) {
  for (const axleX of [spec.xf, spec.xr]) {
    sk.line(arcPoints(axleX, spec.R, spec.Ra + 22, 8, 172, 4), {
      stroke: paint.line,
      width: LINE_FINE,
      opacity: 0.75,
      clip: 'body',
    });
  }
}

export function wheels(sk, spec) {
  const { view } = sk;
  [spec.xf, spec.xr].forEach((axleX, i) => {
    sk.add(
      wheel({
        cx: view.x(axleX),
        cy: view.y(spec.R),
        s: view.scale,
        R: spec.R,
        rimR: spec.rimR,
        style: spec.wheels,
        alloy: spec.alloy,
        turn: (view.mirror ? -1 : 1) * (i === 0 ? -14 : 22),
      }),
    );
  });
}

/** Dark wheel housings, drawn behind the body so the arch gaps read as depth. */
export function wheelHousings(sk, spec) {
  for (const axleX of [spec.xf, spec.xr]) {
    sk.circle(axleX, spec.R, spec.Ra + 12, { fill: MATERIAL.void, stroke: null });
  }
}

/**
 * Flush door handle centred on (x, y). With `lock` the door also carries the
 * key cylinder, just behind the handle: only the driver's door has one.
 */
export function doorHandle(sk, x, y, paint, { lock = false } = {}) {
  sk.shape(
    [
      pt(x - 88, y - 17, 17),
      pt(x + 88, y - 17, 17),
      pt(x + 88, y + 17, 17),
      pt(x - 88, y + 17, 17),
    ],
    {
      fill: paint.shade,
      stroke: paint.line,
      width: LINE_FINE,
    },
  );
  if (lock) {
    sk.circle(x + 124, y, 15, { fill: MATERIAL.chrome, stroke: INK, width: LINE_FINE });
  }
}

/** Door mirror housing seen from the side, anchored at its mounting point. */
export function doorMirror(sk, x, y, paint) {
  sk.shape(
    [
      pt(x - 150, y + 38, 30),
      pt(x - 120, y + 118, 45),
      pt(x + 62, y + 124, 40),
      pt(x + 84, y + 26, 30),
      pt(x - 30, y - 6, 30),
    ],
    { fill: paint.base, stroke: paint.dark ? paint.line : INK, width: LINE },
  );
  sk.line([pt(x - 104, y + 52), pt(x + 40, y + 52)], { stroke: paint.line, width: LINE_FINE });
}

/** Fuel filler flap centred on (x, y), drawn only on the side that has it. */
export function fuelDoor(sk, x, y, paint) {
  if (sideShown(sk) !== FUEL_FILLER_SIDE) return;
  sk.shape(
    [
      pt(x - 78, y - 72, 26),
      pt(x + 78, y - 72, 26),
      pt(x + 78, y + 72, 26),
      pt(x - 78, y + 72, 26),
    ],
    {
      fill: paint.base,
      stroke: paint.line,
      width: LINE_FINE,
    },
  );
}

/** Side step under the doors of tall ladder-frame vehicles. */
export function sideStep(sk, spec, x1 = spec.xr - spec.Ra - 70) {
  const x0 = spec.xf + spec.Ra + 70;
  sk.shape(
    [
      pt(x0, spec.gc - 62, 22),
      pt(x0, spec.gc + 4, 22),
      pt(x1, spec.gc + 4, 22),
      pt(x1, spec.gc - 62, 22),
    ],
    {
      fill: MATERIAL.trim,
      stroke: INK,
      width: LINE_FINE,
    },
  );
}

/** Seats and the steering wheel as faint silhouettes behind the side glass. */
export function cabinSilhouettes(sk, { headrests, wheelX, belt }) {
  for (const x of headrests) {
    sk.shape(
      [
        pt(x - 82, belt + 40, 45),
        pt(x - 70, belt + 270, 55),
        pt(x + 78, belt + 270, 55),
        pt(x + 70, belt + 40, 45),
      ],
      {
        fill: MATERIAL.glassDeep,
        stroke: null,
        clip: 'dlo',
      },
    );
  }
  sk.line([pt(wheelX, belt - 60), pt(wheelX + 78, belt + 215)], {
    stroke: MATERIAL.glassDeep,
    width: Math.max(LINE, sk.view.len(34)),
    clip: 'dlo',
  });
}

/** B-pillar or window divider: a vertical strip confined to the side glass. */
export function glassStrip(sk, spec, x, width, fill) {
  sk.shape(
    [
      pt(x - width / 2, spec.beltF - 80),
      pt(x + width / 2, spec.beltF - 80),
      pt(x + width / 2, spec.H),
      pt(x - width / 2, spec.H),
    ],
    {
      fill,
      stroke: fill === MATERIAL.void ? MATERIAL.glassLine : INK,
      width: LINE_FINE,
      clip: 'dlo',
    },
  );
}
