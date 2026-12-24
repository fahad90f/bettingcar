// Side elevation plates. The left side doubles as the cover: the car sits in
// the middle band of the frame so that landscape crops keep all of it.

import { groundShadow, plate } from '../lib/plate.js';
import { createView, Sketch } from '../lib/sketch.js';
import { PLATE_HEIGHT, PLATE_WIDTH, paintSet } from '../lib/style.js';
import { drawSide } from '../vehicle/bodies/index.js';

const LONGEST_MM = 5330;
const LONGEST_PX = 1180;

/** Pixels per millimetre: longer cars are drawn larger, but less than in proportion. */
export function sideScale(spec) {
  return (LONGEST_PX * Math.sqrt(spec.L / LONGEST_MM)) / spec.L;
}

export function sideFrame(spec, { mirror = false } = {}) {
  const scale = sideScale(spec);
  const lengthPx = spec.L * scale;
  return createView({
    scale,
    originX: (PLATE_WIDTH - lengthPx) / 2,
    originY: PLATE_HEIGHT / 2 - 8 + (spec.H * scale) / 2,
    mirror,
    span: spec.L,
  });
}

/** Converts model anchors to fractions of the plate, the manifest's marker space. */
export function toFractions(anchors, view) {
  const out = {};
  for (const [name, p] of Object.entries(anchors)) {
    out[name] = { x: view.x(p.x) / PLATE_WIDTH, y: view.y(p.y) / PLATE_HEIGHT };
  }
  return out;
}

export function sidePlate({ spec, paint, side = 'left', roofUp = false }) {
  const view = sideFrame(spec, { mirror: side === 'right' });
  const sk = new Sketch(view, 'side');
  const anchors = drawSide(sk, spec, paintSet(paint), { roofUp });
  const x0 = view.x(side === 'right' ? spec.L : 0);
  const shadow = groundShadow(x0 + 10, x0 + spec.L * view.scale - 10, view.y(0));
  const label = `${side === 'right' ? 'Right' : 'Left'} side${roofUp ? ', roof raised' : ''}`;
  return {
    svg: plate({ content: shadow + sk.toString(), label }),
    anchors: toFractions(anchors, view),
  };
}
