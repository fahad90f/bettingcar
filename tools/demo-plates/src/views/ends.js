// Front and rear elevation plates.

import { groundShadow, plate } from '../lib/plate.js';
import { createView, Sketch } from '../lib/sketch.js';
import { PLATE_HEIGHT, PLATE_WIDTH, paintSet } from '../lib/style.js';
import { drawFront, drawRear } from '../vehicle/ends/index.js';
import { toFractions } from './side.js';

/** Pixels per millimetre for end-on views; one scale so small cars look small. */
export const END_SCALE = 0.37;

/** `drop` lowers the car in the frame, for views with something raised above the roof. */
export function endFrame(spec, scale = END_SCALE, drop = 0) {
  return createView({
    scale,
    originX: PLATE_WIDTH / 2,
    originY: PLATE_HEIGHT / 2 - 12 + drop + (spec.H * scale) / 2,
  });
}

function endPlate(draw, label, { spec, paint }) {
  const view = endFrame(spec);
  const sk = new Sketch(view, 'end');
  const anchors = draw(sk, spec, paintSet(paint));
  const reach = (spec.W / 2 + 40) * view.scale;
  const shadow = groundShadow(view.x(0) - reach, view.x(0) + reach, view.y(0));
  return {
    svg: plate({ content: shadow + sk.toString(), label }),
    anchors: toFractions(anchors, view),
  };
}

export const frontPlate = (vehicle) => endPlate(drawFront, 'Front', vehicle);

export const rearPlate = (vehicle) => endPlate(drawRear, 'Rear', vehicle);
