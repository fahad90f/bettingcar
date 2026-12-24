// Dispatches end-on elevations to the geometry for the body style.

import { drawRoofedFront } from './front.js';
import { drawPickupRear } from './pickupRear.js';
import { drawRoofedRear } from './rear.js';
import { drawRoadsterFront, drawRoadsterRear } from './roadster.js';

/** Draws the front elevation into `sk`; returns anchor points in millimetres. */
export function drawFront(sk, spec, paint) {
  return spec.body === 'convertible'
    ? drawRoadsterFront(sk, spec, paint)
    : drawRoofedFront(sk, spec, paint);
}

/** Draws the rear elevation into `sk`; returns anchor points in millimetres. */
export function drawRear(sk, spec, paint) {
  if (spec.body === 'convertible') return drawRoadsterRear(sk, spec, paint);
  if (spec.body === 'pickup') return drawPickupRear(sk, spec, paint);
  return drawRoofedRear(sk, spec, paint);
}
