// Two-view plate: the rear and right side elevations at one scale on a common
// ground line. It stands in for the rear three-quarter photograph, which a
// flat elevation cannot honestly imitate.

import { groundShadow, plate } from '../lib/plate.js';
import { createView, Sketch } from '../lib/sketch.js';
import { FONT_FAMILY, INK, PLATE_HEIGHT, PLATE_WIDTH, paintSet } from '../lib/style.js';
import { line, text } from '../lib/svg.js';
import { drawSide } from '../vehicle/bodies/index.js';
import { drawRear } from '../vehicle/ends/index.js';
import { toFractions } from './side.js';

const MARGIN = 96;
const GAP_MM = 620;
const MIRROR_REACH_MM = 200;

export function twoViewPlate({ spec, paint }) {
  const rearSpan = spec.W + 2 * MIRROR_REACH_MM;
  const scale = (PLATE_WIDTH - 2 * MARGIN) / (rearSpan + GAP_MM + spec.L);
  const groundY = PLATE_HEIGHT / 2 - 20 + (spec.H * scale) / 2;
  const colours = paintSet(paint);

  const rearView = createView({
    scale,
    originX: MARGIN + (rearSpan / 2) * scale,
    originY: groundY,
  });
  const rear = new Sketch(rearView, 'rear');
  const rearAnchors = drawRear(rear, spec, colours);

  const sideX = MARGIN + (rearSpan + GAP_MM) * scale;
  const sideView = createView({
    scale,
    originX: sideX,
    originY: groundY,
    mirror: true,
    span: spec.L,
  });
  const side = new Sketch(sideView, 'side');
  const sideAnchors = drawSide(side, spec, colours);

  const caption = (x, label) =>
    text(x, groundY + 74, label, {
      'font-family': FONT_FAMILY,
      'font-size': 21,
      'font-weight': 500,
      'text-anchor': 'middle',
      fill: INK,
      opacity: 0.72,
    });
  const content = [
    groundShadow(rearView.x(-spec.W / 2), rearView.x(spec.W / 2), groundY),
    groundShadow(sideX + 10, sideX + spec.L * scale - 10, groundY),
    line(MARGIN - 20, groundY, PLATE_WIDTH - MARGIN + 20, groundY, {
      stroke: INK,
      'stroke-width': 1.5,
      opacity: 0.45,
    }),
    rear.toString(),
    side.toString(),
    caption(rearView.x(0), 'Rear'),
    caption(sideX + (spec.L * scale) / 2, 'Right side'),
  ].join('');

  const prefixed = (anchors, view, prefix) =>
    Object.fromEntries(
      Object.entries(toFractions(anchors, view)).map(([name, at]) => [`${prefix}.${name}`, at]),
    );
  return {
    svg: plate({ content, label: 'Rear and right side, two views' }),
    anchors: {
      ...prefixed(rearAnchors, rearView, 'rear'),
      ...prefixed(sideAnchors, sideView, 'side'),
    },
  };
}
