// The thin ring that singles out a defect in a detail view.

import { MATERIAL, PAPER } from '../lib/style.js';
import { circle, group } from '../lib/svg.js';

/** A ring in the marker colour, cased in paper so it shows on any paint. */
export function ringMarker(cx, cy, r) {
  return group(
    { fill: 'none' },
    circle(cx, cy, r, { stroke: PAPER, 'stroke-width': 8, opacity: 0.85 }),
    circle(cx, cy, r, { stroke: MATERIAL.marker, 'stroke-width': 3 }),
  );
}
