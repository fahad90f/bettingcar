// Geometry and parts shared by the front and rear elevations.
// Model space: x is the distance from the car's centre line (positive towards
// the viewer's right), y is height above the ground, both in millimetres.

import { pt } from '../../lib/geom.js';
import { INK, LINE, LINE_FINE, MATERIAL } from '../../lib/style.js';

/** Mirrors a right-hand half outline about the centre line into a closed outline. */
export const mirrored = (right) => [...right, ...right.map((p) => pt(-p.x, p.y, p.r)).reverse()];

/** Half-widths of the body cross-section at the heights the end views use. */
export function section(s) {
  const hw = s.W / 2;
  return { hw, roof: hw * s.roofRatio, belt: hw - 54, rearBottom: s.chinH + 70 };
}

/** The widest cross-section of a roofed body, from the roof down to `bottom`. */
export function bodyOutline(s, sec, bottom) {
  const P = (x, y, r = 0) => pt(x, y, r * s.radius);
  return mirrored([
    P(sec.roof * 0.5, s.H, 1500),
    P(sec.roof, s.H - 62, 130),
    P(sec.belt, s.beltF + 20, 90),
    // The body is widest over the wheel arches and tucks in again towards the sill.
    P(sec.hw - 6, s.beltF - 0.12 * s.H, 320),
    P(sec.hw, s.R + 0.45 * s.Ra, 400),
    P(sec.hw - 40, bottom + 84, 120),
    P(sec.hw - 180, bottom, 80),
  ]);
}

/** Tyres standing on the ground, seen tread-on, up to height `top`. */
export function tyres(sk, s, sec, top) {
  for (const side of [-1, 1]) {
    const outer = side * (sec.hw - 18);
    const inner = side * (sec.hw - 18 - s.tyreWidth);
    sk.shape([pt(inner, top), pt(outer, top), pt(outer, 0, 42), pt(inner, 0, 42)], {
      fill: MATERIAL.tyre,
      stroke: INK,
      width: LINE,
    });
    for (const t of [0.3, 0.5, 0.7]) {
      const x = inner + (outer - inner) * t;
      sk.line([pt(x, 8), pt(x, top)], { stroke: '#454C4A', width: LINE_FINE });
    }
  }
}

/** Door mirrors standing proud of the body. `face` is what the viewer sees of them. */
export function mirrors(sk, s, sec, paint, face) {
  const y = s.beltF + 44;
  for (const side of [-1, 1]) {
    const X = (x) => side * x;
    sk.shape(
      [
        pt(X(sec.hw - 96), y - 18),
        pt(X(sec.hw + 34), y + 62, 30),
        pt(X(sec.hw + 190), y + 66, 40),
        pt(X(sec.hw + 198), y - 40, 40),
        pt(X(sec.hw + 56), y - 60, 30),
      ],
      { fill: paint.base, stroke: INK, width: LINE },
    );
    if (face === 'glass') {
      sk.shape(
        [
          pt(X(sec.hw + 58), y + 44, 20),
          pt(X(sec.hw + 172), y + 46, 26),
          pt(X(sec.hw + 178), y - 28, 26),
          pt(X(sec.hw + 70), y - 40, 20),
        ],
        { fill: MATERIAL.mirrorGlass, stroke: INK, width: LINE_FINE },
      );
    }
  }
}

/** A blank registration plate: no characters are ever drawn. */
export function blankPlate(sk, x, y, width = 440, height = 130) {
  const hw = width / 2;
  const hh = height / 2;
  sk.shape(
    [
      pt(x - hw, y - hh, 14),
      pt(x + hw, y - hh, 14),
      pt(x + hw, y + hh, 14),
      pt(x - hw, y + hh, 14),
    ],
    {
      fill: MATERIAL.plate,
      stroke: INK,
      width: LINE_FINE,
    },
  );
}

/** A trapezoid symmetric about the centre line, widest edge first. */
export const trapezoid = (topY, topHalf, bottomY, bottomHalf, r = 0) => [
  pt(-topHalf, topY, r),
  pt(topHalf, topY, r),
  pt(bottomHalf, bottomY, r),
  pt(-bottomHalf, bottomY, r),
];

/** Horizontal slats across a symmetric opening, as fine lines. */
export function slats(sk, topY, bottomY, halfAt, count, clip) {
  for (let i = 1; i <= count; i += 1) {
    const y = topY + ((bottomY - topY) * i) / (count + 1);
    const half = halfAt(y);
    sk.line([pt(-half, y), pt(half, y)], { stroke: MATERIAL.glassLine, width: LINE_FINE, clip });
  }
}

/** Head restraints seen through a screen, as silhouettes at lateral offsets `xs`. */
export function headrests(sk, s, xs, clip, lift = 0) {
  for (const x of xs) {
    sk.shape(
      [
        pt(x - 105, s.beltF + lift - 40),
        pt(x - 92, s.beltF + lift + 250, 60),
        pt(x + 92, s.beltF + lift + 250, 60),
        pt(x + 105, s.beltF + lift - 40),
      ],
      { fill: MATERIAL.glassDeep, stroke: null, clip },
    );
  }
}
