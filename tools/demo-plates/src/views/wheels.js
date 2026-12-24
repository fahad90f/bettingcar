// Wheels and tyres plate: all four wheels square-on, laid out as they sit on
// the car (fronts above, left-hand wheels on the left).

import { groundShadow, plate } from '../lib/plate.js';
import { createRng, seedFrom } from '../lib/rng.js';
import { FONT_FAMILY, INK, PLATE_HEIGHT, PLATE_WIDTH } from '../lib/style.js';
import { text } from '../lib/svg.js';
import { kerbRash } from '../parts/kerbRash.js';
import { wheel } from '../parts/wheel.js';

const TYRE_RADIUS_PX = 172;
const CORNERS = [
  { key: 'front_left', label: 'Front left', col: 0, row: 0, turn: -14 },
  { key: 'front_right', label: 'Front right', col: 1, row: 0, turn: 31 },
  { key: 'rear_left', label: 'Rear left', col: 0, row: 1, turn: 22 },
  { key: 'rear_right', label: 'Rear right', col: 1, row: 1, turn: -40 },
];

/**
 * @param {object} w
 * @param {object} w.spec
 * @param {string[]} [w.kerbRash] corners with kerb damage, e.g. ['front_right']
 * @param {string} [w.seed]       keeps the scuffs identical between runs and plates
 */
export function wheelsPlate({ spec, kerbRash: damaged = [], seed = 'wheels' }) {
  const s = TYRE_RADIUS_PX / spec.R;
  const anchors = {};
  const content = CORNERS.map(({ key, label, col, row, turn }) => {
    const cx = PLATE_WIDTH / 2 + (col ? 1 : -1) * 290;
    const cy = PLATE_HEIGHT / 2 - 44 + (row ? 1 : -1) * 242;
    anchors[key] = { x: cx / PLATE_WIDTH, y: cy / PLATE_HEIGHT };
    const rash = damaged.includes(key)
      ? kerbRash({
          cx,
          cy,
          rim: spec.rimR * s,
          at: 118,
          rng: createRng(seedFrom(`${seed}/${key}`)),
        })
      : '';
    return [
      groundShadow(cx - TYRE_RADIUS_PX * 0.8, cx + TYRE_RADIUS_PX * 0.8, cy + TYRE_RADIUS_PX, {
        depth: 9,
      }),
      wheel({ cx, cy, s, R: spec.R, rimR: spec.rimR, style: spec.wheels, alloy: spec.alloy, turn }),
      rash,
      text(cx, cy + TYRE_RADIUS_PX + 44, label, {
        'font-family': FONT_FAMILY,
        'font-size': 21,
        'font-weight': 500,
        'text-anchor': 'middle',
        fill: INK,
        opacity: 0.72,
      }),
    ].join('');
  }).join('');
  return { svg: plate({ content, label: 'Wheels and tyres' }), anchors };
}
