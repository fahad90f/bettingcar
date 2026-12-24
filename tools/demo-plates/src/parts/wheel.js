// Road wheels seen square-on: tyre, rim and a spoke pattern per wheel style.
// Drawn large (the wheels plate, a kerb-rash detail) they gain a brake caliper,
// valve, wheel nuts and a second tyre line.

import { polar, pt, roundedPath } from '../lib/geom.js';
import { INK, LINE, LINE_FINE, MATERIAL } from '../lib/style.js';
import { circle, group, num, path } from '../lib/svg.js';

const SPOKES = {
  five: { count: 5, hub: 26, rim: 34 },
  six: { count: 6, hub: 30, rim: 40 },
  multi: { count: 10, hub: 13, rim: 17 },
  split: { count: 5, splay: 11 },
};
const SIDEWALL_LINE = '#454C4A';
const DETAIL_FROM_SCALE = 0.45;

const segment = (a, b) => `M${num(a.x)} ${num(a.y)}L${num(b.x)} ${num(b.y)}`;

function straightSpoke(cx, cy, angle, inner, outer, halfInner, halfOuter) {
  const a = polar(cx, cy, inner, angle);
  const b = polar(cx, cy, outer, angle);
  const nx = Math.cos(((angle + 90) * Math.PI) / 180);
  const ny = Math.sin(((angle + 90) * Math.PI) / 180);
  return roundedPath([
    pt(a.x + nx * halfInner, a.y + ny * halfInner),
    pt(b.x + nx * halfOuter, b.y + ny * halfOuter),
    pt(b.x - nx * halfOuter, b.y - ny * halfOuter),
    pt(a.x - nx * halfInner, a.y - ny * halfInner),
  ]);
}

// Split spokes leave the hub side by side and fan out towards the rim.
function splitSpoke(cx, cy, base, angle, inner, outer) {
  const root = angle < base ? [base - 7, base - 0.8] : [base + 0.8, base + 7];
  return roundedPath([
    polar(cx, cy, inner, root[0]),
    polar(cx, cy, outer, angle - 3.2),
    polar(cx, cy, outer, angle + 3.2),
    polar(cx, cy, inner, root[1]),
  ]);
}

function alloySpokes({ cx, cy, s, rimR, style, turn, fill }) {
  const spec = SPOKES[style] ?? SPOKES.five;
  const inner = rimR * 0.2 * s;
  const outer = (rimR - 26) * s;
  const out = [];
  for (let i = 0; i < spec.count; i += 1) {
    const base = turn + (360 / spec.count) * i;
    const angles = spec.splay ? [base - spec.splay, base + spec.splay] : [base];
    for (const angle of angles) {
      const d = spec.splay
        ? splitSpoke(cx, cy, base, angle, inner, outer)
        : straightSpoke(cx, cy, angle, inner, outer, spec.hub * s, spec.rim * s);
      out.push(path(d, { fill, stroke: INK, 'stroke-width': LINE_FINE }));
    }
  }
  return out;
}

// Pressed steel wheels and plastic wheel covers: a disc with a ring of vents.
function discVents({ cx, cy, s, rimR, style, turn }) {
  const cover = style === 'cap';
  const count = cover ? 9 : 6;
  const ring = rimR * (cover ? 0.66 : 0.6) * s;
  const out = [];
  for (let i = 0; i < count; i += 1) {
    const angle = turn + (360 / count) * i;
    out.push(
      path(
        segment(
          polar(cx, cy, ring - rimR * 0.1 * s, angle),
          polar(cx, cy, ring + rimR * 0.1 * s, angle),
        ),
        {
          stroke: MATERIAL.void,
          'stroke-width': Math.max(3, rimR * (cover ? 0.13 : 0.2) * s),
          'stroke-linecap': 'round',
        },
      ),
    );
  }
  return out;
}

function caliper({ cx, cy, s, rimR, turn }) {
  const radius = rimR * 0.5 * s;
  const a = polar(cx, cy, radius, turn - 118);
  const b = polar(cx, cy, radius, turn - 78);
  return path(
    `M${num(a.x)} ${num(a.y)}A${num(radius)} ${num(radius)} 0 0 1 ${num(b.x)} ${num(b.y)}`,
    {
      fill: 'none',
      stroke: MATERIAL.alloyShade,
      'stroke-width': rimR * 0.2 * s,
      'stroke-linecap': 'round',
    },
  );
}

function nutsAndValve({ cx, cy, s, rimR, turn }) {
  const fine = { stroke: INK, 'stroke-width': LINE_FINE };
  const valve = polar(cx, cy, (rimR - 30) * s, turn + 100);
  const out = [
    circle(valve.x, valve.y, 7 * s + 2, { fill: MATERIAL.rubber, stroke: INK, 'stroke-width': 1 }),
  ];
  for (let i = 0; i < 5; i += 1) {
    const nut = polar(cx, cy, rimR * 0.19 * s, turn + 36 + i * 72);
    out.push(circle(nut.x, nut.y, rimR * 0.035 * s, { fill: MATERIAL.alloyShade, ...fine }));
  }
  return out;
}

/**
 * @param {object} w
 * @param {number} w.cx,w.cy  centre in plate pixels
 * @param {number} w.s        pixels per millimetre
 * @param {number} w.R        tyre radius, mm
 * @param {number} w.rimR     rim radius, mm
 * @param {string} w.style    five | six | multi | split | steel | cap
 * @param {string} [w.alloy]  bright | dark
 * @param {number} [w.turn]   rotation in degrees, so wheels do not look stamped
 */
export function wheel({ cx, cy, s, R, rimR, style, alloy = 'bright', turn = 0 }) {
  const metal = alloy === 'dark' ? MATERIAL.alloyDark : MATERIAL.alloy;
  const disc = style === 'steel' || style === 'cap';
  const detailed = s > DETAIL_FROM_SCALE;
  const ink = { stroke: INK, 'stroke-width': LINE };
  const fine = { fill: 'none', stroke: INK, 'stroke-width': LINE_FINE };
  const tyreLine = { fill: 'none', stroke: SIDEWALL_LINE, 'stroke-width': LINE_FINE };
  const geometry = { cx, cy, s, rimR, style, turn };

  return group(
    null,
    circle(cx, cy, R * s, { fill: MATERIAL.tyre, ...ink }),
    detailed && circle(cx, cy, (R - 16) * s, tyreLine),
    circle(cx, cy, (rimR + (R - rimR) * 0.5) * s, tyreLine),
    circle(cx, cy, rimR * s, { fill: metal, ...ink }),
    disc
      ? [circle(cx, cy, (rimR - 22) * s, fine), ...discVents(geometry)]
      : [
          circle(cx, cy, (rimR - 20) * s, { fill: MATERIAL.void, ...fine }),
          circle(cx, cy, rimR * 0.6 * s, { fill: MATERIAL.brake, stroke: 'none' }),
          detailed && caliper(geometry),
          ...alloySpokes({ ...geometry, fill: metal }),
        ],
    circle(cx, cy, rimR * (disc ? 0.3 : 0.27) * s, { fill: metal, ...fine }),
    detailed && [circle(cx, cy, (rimR - 9) * s, fine), ...nutsAndValve(geometry)],
    circle(cx, cy, rimR * 0.1 * s, { fill: MATERIAL.alloyShade, ...fine }),
  );
}
