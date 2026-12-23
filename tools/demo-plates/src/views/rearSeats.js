// Rear seats plate: the bench seen from between the front seats, looking
// towards the back of the car. Seven-seaters show the third row's head
// restraints above the second row.
// Model space: x is millimetres from the centre line (positive to the viewer's
// right), y is millimetres above the cabin floor.

import { pt } from '../lib/geom.js';
import { CHARCOAL, DAYLIGHT, HEADLINER, interiorSet } from '../lib/interior.js';
import { plate } from '../lib/plate.js';
import { createView, Sketch } from '../lib/sketch.js';
import { INK, LINE, LINE_FINE, MATERIAL, PLATE_HEIGHT, PLATE_WIDTH } from '../lib/style.js';
import { mirrored, trapezoid } from '../vehicle/ends/common.js';
import { toFractions } from './side.js';

const BELT = 660;
const DOOR_DEPTH = 230;

function layout(spec) {
  const half = (spec.W - 300) / 2;
  const cabin = Math.max(1040, Math.min(1260, spec.H - spec.gc - 170));
  return {
    half,
    cabin,
    roofHalf: (spec.W * spec.roofRatio) / 2 - 50,
    saloon: spec.tail.kind === 'deck',
    thirdRow: spec.seats >= 7,
  };
}

function shell(sk, g, trim) {
  const outline = mirrored([
    pt(g.roofHalf * 0.6, g.cabin, 600),
    pt(g.roofHalf + 30, g.cabin - 70, 130),
    pt(g.half, BELT + 30, 60),
    pt(g.half, 0),
  ]);
  sk.defineClip('cabin', outline);
  sk.shape(outline, { fill: trim.light, stroke: null });
  sk.shape(
    [
      pt(-2000, g.cabin - 96),
      pt(2000, g.cabin - 96),
      pt(2000, g.cabin + 100),
      pt(-2000, g.cabin + 100),
    ],
    {
      fill: HEADLINER,
      stroke: null,
      clip: 'cabin',
    },
  );
  const glassFoot = g.saloon ? BELT + 150 : BELT + 40;
  const glass = trapezoid(g.cabin - 130, g.roofHalf - 110, glassFoot, g.half - 150, 50);
  sk.shape(glass, { fill: DAYLIGHT, stroke: INK, width: LINE_FINE });
  if (g.saloon) {
    sk.shape(
      [
        pt(-g.half, glassFoot + 6),
        pt(g.half, glassFoot + 6),
        pt(g.half, glassFoot - 60),
        pt(-g.half, glassFoot - 60),
      ],
      {
        fill: CHARCOAL.base,
        stroke: INK,
        width: LINE_FINE,
        clip: 'cabin',
      },
    );
  }
  sk.shape([pt(-g.half, 230), pt(g.half, 230), pt(g.half, -40), pt(-g.half, -40)], {
    fill: CHARCOAL.base,
    stroke: null,
  });
  sk.shape(mirrored([pt(120, 170, 50), pt(180, -40)]), {
    fill: CHARCOAL.shade,
    stroke: INK,
    width: LINE_FINE,
  });
  return outline;
}

function doors(sk, g, trim) {
  for (const side of [-1, 1]) {
    const X = (x) => side * x;
    const near = g.half + DOOR_DEPTH;
    sk.shape(
      [
        pt(X(g.half), BELT + 30),
        pt(X(near), BELT + 70),
        pt(X(near - 60), g.cabin - 150, 60),
        pt(X(g.roofHalf + 30), g.cabin - 70),
      ],
      {
        fill: DAYLIGHT,
        stroke: INK,
        width: LINE_FINE,
      },
    );
    sk.shape(
      [pt(X(g.half), BELT + 30), pt(X(near), BELT + 70), pt(X(near), -40, 30), pt(X(g.half), 40)],
      { fill: trim.base, stroke: INK, width: LINE },
    );
    sk.shape([pt(X(g.half), 420), pt(X(near), 450), pt(X(near), 350, 16), pt(X(g.half), 350)], {
      fill: trim.shade,
      stroke: INK,
      width: LINE_FINE,
    });
    sk.box(X(g.half + 130), 520, 110, 32, 16, {
      fill: MATERIAL.alloyShade,
      stroke: INK,
      width: LINE_FINE,
    });
  }
}

function headrest(sk, x, y, width, tone) {
  sk.line([pt(x - width * 0.2, y - 70), pt(x - width * 0.2, y)], { stroke: INK, width: LINE });
  sk.line([pt(x + width * 0.2, y - 70), pt(x + width * 0.2, y)], { stroke: INK, width: LINE });
  sk.box(x, y + 70, width, 150, 46, { fill: tone.fill, stroke: INK, width: LINE });
  sk.box(x, y + 70, width - 60, 96, 30, { stroke: tone.line, width: LINE_FINE, opacity: 0.7 });
}

function bench(sk, g, trim) {
  const tone = { fill: trim.base, line: trim.line };
  const top = 830;
  const half = g.half - 40;
  if (g.thirdRow) {
    for (const x of [-0.42 * half, 0.42 * half])
      headrest(sk, x, top + 30, 210, { fill: trim.shade, line: trim.line });
  }
  for (const x of [-0.62 * half, 0.62 * half]) headrest(sk, x, top - 10, 250, tone);
  headrest(sk, 0, top - 40, 200, tone);

  const back = mirrored([pt(half - 110, top, 90), pt(half, top - 90, 70), pt(half + 10, 400, 30)]);
  sk.shape(back, { fill: trim.base, stroke: INK, width: LINE });
  const seam = { stroke: trim.line, width: LINE_FINE };
  // 60/40 split and the fold-down centre armrest.
  sk.line([pt(-0.24 * half, top - 6), pt(-0.24 * half, 410)], seam);
  sk.box(0.05 * half, 620, 0.42 * half, 300, 30, { ...seam, opacity: 0.8 });
  for (const side of [-1, 1]) {
    sk.line([pt(side * (half - 70), top - 70), pt(side * (half - 90), 420, 200)], {
      ...seam,
      opacity: 0.7,
    });
    sk.line([pt(side * 0.62 * half - 140, 690), pt(side * 0.62 * half + 140, 690)], {
      ...seam,
      opacity: 0.6,
    });
  }

  const cushion = mirrored([
    pt(half + 10, 410, 40),
    pt(half + 60, 250, 80),
    pt(half + 20, 200, 60),
  ]);
  sk.shape(cushion, { fill: trim.base, stroke: INK, width: LINE });
  sk.shape(mirrored([pt(half + 40, 250, 60), pt(half + 20, 200, 60)]), {
    fill: trim.shade,
    stroke: INK,
    width: LINE_FINE,
  });
  for (const x of [-0.26 * half, 0.26 * half]) sk.line([pt(x, 404), pt(x * 1.12, 256)], seam);
  for (const side of [-1, 1])
    sk.line([pt(side * (half - 60), 404), pt(side * (half - 40), 262)], { ...seam, opacity: 0.7 });
  if (trim.stitch) {
    sk.line([pt(-half + 30, 268), pt(half - 30, 268)], {
      stroke: trim.stitch,
      width: LINE_FINE,
      dash: '6 8',
    });
  }
  // Belt buckles at the seat joint.
  for (const x of [-0.3 * half, 0.2 * half, 0.34 * half]) {
    sk.box(x, 430, 46, 70, 10, { fill: CHARCOAL.shade, stroke: INK, width: LINE_FINE });
    sk.box(x, 446, 26, 20, 4, { fill: '#B8392E', stroke: null });
  }
  return {
    rear_seat: pt(0.56 * half, 330),
    rear_backrest: pt(-0.6 * half, 640),
    third_row: pt(0.42 * half, top + 110),
  };
}

/** Draws the rear cabin into `sk` and returns named anchor points (model units). */
export function drawRearSeats(sk, { spec, interior }) {
  const g = layout(spec);
  const trim = interiorSet(interior);
  doors(sk, g, trim);
  const outline = shell(sk, g, trim);
  const anchors = bench(sk, g, trim);
  sk.shape(outline, { stroke: INK, width: LINE });
  return anchors;
}

export function rearSeatsFrame(spec) {
  const g = layout(spec);
  const scale = Math.min(1380 / (2 * (g.half + DOOR_DEPTH)), 900 / (g.cabin + 60));
  return createView({
    scale,
    originX: PLATE_WIDTH / 2,
    originY: PLATE_HEIGHT / 2 - 24 + ((g.cabin - 40) / 2) * scale,
  });
}

export function rearSeatsPlate({ spec, interior }) {
  const view = rearSeatsFrame(spec);
  const sk = new Sketch(view, 'rear-seats');
  const anchors = drawRearSeats(sk, { spec, interior });
  return {
    svg: plate({ content: sk.toString(), label: 'Rear seats' }),
    anchors: toFractions(anchors, view),
  };
}
