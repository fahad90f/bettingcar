// Two-view sheets: an end elevation and the adjoining side elevation at one
// scale on a common ground line. They stand in for the three-quarter
// photographs, which a flat elevation cannot honestly imitate: the front with
// the left side for the front three-quarter slot, the rear with the right side
// for the rear three-quarter slot. In both the end view is on the left and the
// side view turns that end towards it, as the two faces meet at the corner a
// photographer would stand at.

import { groundShadow, plate } from '../lib/plate.js';
import { createView, Sketch } from '../lib/sketch.js';
import { FONT_FAMILY, INK, PLATE_HEIGHT, PLATE_WIDTH, paintSet } from '../lib/style.js';
import { line, text } from '../lib/svg.js';
import { drawSide } from '../vehicle/bodies/index.js';
import { drawFront, drawRear } from '../vehicle/ends/index.js';
import { toFractions } from './side.js';

const MARGIN = 64;
const GAP_MM = 460;
const MIRROR_REACH_MM = 200;
/** Large enough to stay legible when the sheet is shown as a 400 pixel thumbnail. */
const VIEW_LABEL_PX = 34;

const SHEETS = {
  front: {
    drawEnd: drawFront,
    endLabel: 'Front',
    side: 'left',
    sideLabel: 'Left side',
    label: 'Front and left side, two elevations',
  },
  rear: {
    drawEnd: drawRear,
    endLabel: 'Rear',
    side: 'right',
    sideLabel: 'Right side',
    label: 'Rear and right side, two elevations',
  },
};

/** Pixels per millimetre shared by both views of a sheet. */
export function twoViewScale(spec) {
  const endSpan = spec.W + 2 * MIRROR_REACH_MM;
  return (PLATE_WIDTH - 2 * MARGIN) / (endSpan + GAP_MM + spec.L);
}

/**
 * @param {object} c
 * @param {'front'|'rear'} c.end  which end is drawn beside its adjoining side
 * @returns the plate and its anchors, prefixed `end.` and `side.`
 */
export function twoViewPlate({ spec, paint, end }) {
  const sheet = SHEETS[end];
  if (!sheet) throw new Error(`Unknown two-view sheet "${end}"`);
  const endSpan = spec.W + 2 * MIRROR_REACH_MM;
  const scale = twoViewScale(spec);
  const groundY = PLATE_HEIGHT / 2 - 30 + (spec.H * scale) / 2;
  const colours = paintSet(paint);

  const endView = createView({
    scale,
    originX: MARGIN + (endSpan / 2) * scale,
    originY: groundY,
  });
  const endSketch = new Sketch(endView, 'end');
  const endAnchors = sheet.drawEnd(endSketch, spec, colours);

  const sideX = MARGIN + (endSpan + GAP_MM) * scale;
  const sideView = createView({
    scale,
    originX: sideX,
    originY: groundY,
    mirror: sheet.side === 'right',
    span: spec.L,
  });
  const sideSketch = new Sketch(sideView, 'side');
  const sideAnchors = drawSide(sideSketch, spec, colours);

  const viewLabel = (x, label) =>
    text(x, groundY + 96, label, {
      'font-family': FONT_FAMILY,
      'font-size': VIEW_LABEL_PX,
      'font-weight': 500,
      'text-anchor': 'middle',
      fill: INK,
      opacity: 0.8,
    });
  const content = [
    groundShadow(endView.x(-spec.W / 2), endView.x(spec.W / 2), groundY),
    groundShadow(sideX + 10, sideX + spec.L * scale - 10, groundY),
    line(MARGIN - 20, groundY, PLATE_WIDTH - MARGIN + 20, groundY, {
      stroke: INK,
      'stroke-width': 1.5,
      opacity: 0.45,
    }),
    endSketch.toString(),
    sideSketch.toString(),
    viewLabel(endView.x(0), sheet.endLabel),
    viewLabel(sideX + (spec.L * scale) / 2, sheet.sideLabel),
  ].join('');

  const prefixed = (anchors, view, prefix) =>
    Object.fromEntries(
      Object.entries(toFractions(anchors, view)).map(([name, at]) => [`${prefix}.${name}`, at]),
    );
  return {
    svg: plate({ content, label: sheet.label }),
    anchors: {
      ...prefixed(endAnchors, endView, 'end'),
      ...prefixed(sideAnchors, sideView, 'side'),
    },
  };
}
