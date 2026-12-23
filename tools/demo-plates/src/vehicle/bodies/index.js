// Dispatches a side elevation to the geometry for its body style.

import { drawClosedSide } from './closed.js';
import { drawPickupSide } from './pickup.js';
import { drawRoadsterSide } from './roadster.js';

const SIDE = {
  sedan: drawClosedSide,
  hatchback: drawClosedSide,
  suv: drawClosedSide,
  crossover: drawClosedSide,
  pickup: drawPickupSide,
  convertible: drawRoadsterSide,
};

/**
 * Draws the left side elevation into `sk` and returns anchor points in
 * millimetres. `options.roofUp` raises a convertible's soft top.
 */
export function drawSide(sk, spec, paint, options = {}) {
  const draw = SIDE[spec.body];
  if (!draw) throw new Error(`No side elevation for body style "${spec.body}"`);
  return draw(sk, spec, paint, options);
}
