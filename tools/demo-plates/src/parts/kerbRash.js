// Kerb rash: the scuffed, gouged band a kerb leaves along the lip of an alloy rim.

import { polar } from '../lib/geom.js';
import { INK } from '../lib/style.js';
import { group, num, path } from '../lib/svg.js';

const RAW_ALLOY = '#EDEEE9';
const GOUGE = '#6F7573';

/**
 * @param {object} r
 * @param {number} r.cx,r.cy   wheel centre, plate pixels
 * @param {number} r.rim       rim radius, plate pixels
 * @param {number} r.at        centre of the damage, degrees (0 = right, 90 = down the plate)
 * @param {number} [r.span]    angular length of the damage, degrees
 * @param {Function} r.rng     seeded random source
 */
export function kerbRash({ cx, cy, rim, at, span = 58, rng }) {
  const from = at - span / 2;
  const steps = Math.round(span / 2);
  const outer = [];
  const inner = [];
  for (let i = 0; i <= steps; i += 1) {
    const t = i / steps;
    const angle = from + span * t;
    const depth = 0.018 + 0.07 * Math.sin(Math.PI * t) ** 0.7 * rng.between(0.55, 1);
    outer.push(polar(cx, cy, rim * 1.004, angle));
    inner.push(polar(cx, cy, rim * (1 - depth), angle));
  }
  const outline = [...outer, ...inner.reverse()]
    .map((p, i) => `${i ? 'L' : 'M'}${num(p.x)} ${num(p.y)}`)
    .join('');
  const gouges = [];
  for (let i = 0; i < 16; i += 1) {
    const angle = from + span * rng.between(0.06, 0.94);
    const a = polar(cx, cy, rim * rng.between(0.93, 0.97), angle - rng.between(1, 4));
    const b = polar(cx, cy, rim * 1.0, angle + rng.between(1, 4));
    gouges.push(
      path(`M${num(a.x)} ${num(a.y)}L${num(b.x)} ${num(b.y)}`, {
        stroke: GOUGE,
        'stroke-width': rng.between(1.2, 2.4),
        'stroke-linecap': 'round',
      }),
    );
  }
  return group(
    null,
    path(`${outline}Z`, {
      fill: RAW_ALLOY,
      stroke: INK,
      'stroke-width': 1.2,
      'stroke-linejoin': 'round',
    }),
    ...gouges,
  );
}
