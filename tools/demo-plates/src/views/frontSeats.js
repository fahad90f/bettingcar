// Front seats plate: the cabin seen through the open driver's door. On a
// right-hand-drive car that door is on the right, so the dashboard and the
// steering wheel are at the right of the picture.
// Model space: x is millimetres forward of the B-pillar, y is millimetres
// above the cabin floor.

import { pt } from '../lib/geom.js';
import { CHARCOAL, DAYLIGHT, HEADLINER, interiorSet } from '../lib/interior.js';
import { plate } from '../lib/plate.js';
import { createView, Sketch } from '../lib/sketch.js';
import {
  INK,
  LINE,
  LINE_FINE,
  MATERIAL,
  PLATE_HEIGHT,
  PLATE_WIDTH,
  paintSet,
} from '../lib/style.js';
import { toFractions } from './side.js';

const SILL = 60;
const BELT = 640;
const FRONT_EDGE = 1230;

function layout(spec) {
  const cabin = Math.max(1040, Math.min(1260, spec.H - spec.gc - 170));
  return { cabin, lift: (cabin - 1070) * 0.45, open: spec.body === 'convertible' };
}

/** Door aperture: B-pillar at the left, roof rail above, raked A-pillar and hinge post at the right. */
function aperture(g, grow = 0) {
  const top = g.cabin + grow;
  return [
    pt(-grow, SILL - grow, 50 + grow),
    pt(-grow, top - 60, 110 + grow),
    pt(520, top + 20, 420),
    pt(980 + grow * 0.4, top - 150, 260),
    pt(FRONT_EDGE + grow, BELT + 60 + grow * 0.6, 90 + grow),
    pt(FRONT_EDGE - 60 + grow, SILL - grow, 60 + grow),
  ];
}

function surround(sk, g, paint) {
  const outer = aperture(g, 92);
  if (g.open) {
    // Roof folded: only the body below the waist and the windscreen frame remain.
    sk.defineClip('waist', [
      pt(-400, -400),
      pt(1700, -400),
      pt(1700, BELT + 70),
      pt(-400, BELT + 70),
    ]);
    sk.shape(outer, { fill: paint.base, stroke: INK, width: LINE, clip: 'waist' });
    sk.line([pt(-92, BELT + 70), pt(0, BELT + 70)], { stroke: INK, width: LINE });
    sk.shape(
      [
        pt(FRONT_EDGE + 20, BELT + 40),
        pt(1010, g.cabin - 40, 20),
        pt(1085, g.cabin - 30, 30),
        pt(FRONT_EDGE + 100, BELT + 70),
      ],
      {
        fill: paint.base,
        stroke: INK,
        width: LINE,
      },
    );
  } else {
    sk.shape(outer, { fill: paint.base, stroke: INK, width: LINE });
  }
  for (const y of [250, 540])
    sk.box(FRONT_EDGE + 30, y, 70, 96, 12, {
      fill: MATERIAL.alloyDark,
      stroke: INK,
      width: LINE_FINE,
    });
}

function backdrop(sk, g, trim) {
  // With the roof folded the cabin is open to the sky above the waist.
  const inner = g.open
    ? [
        pt(0, SILL, 50),
        pt(0, 1700),
        pt(FRONT_EDGE + 300, 1700),
        pt(FRONT_EDGE, BELT + 60),
        pt(FRONT_EDGE - 60, SILL, 60),
      ]
    : aperture(g);
  sk.defineClip('cabin', inner);
  const band = (from, to, fill) =>
    sk.shape([pt(-200, to), pt(1500, to), pt(1500, from), pt(-200, from)], {
      fill,
      stroke: null,
      clip: 'cabin',
    });
  if (!g.open) {
    band(BELT, g.cabin - 90, DAYLIGHT);
    band(g.cabin - 90, g.cabin + 80, HEADLINER);
  }
  band(190, BELT, trim.base);
  band(-100, 190, CHARCOAL.base);
  const far = { stroke: INK, width: LINE_FINE, clip: 'cabin' };
  sk.line([pt(-200, BELT), pt(1500, BELT)], far);
  sk.shape([pt(-200, 470), pt(1500, 470), pt(1500, 410), pt(-200, 410)], {
    fill: trim.shade,
    ...far,
  });
  if (!g.open) {
    sk.shape(
      [pt(-40, BELT - 20), pt(100, BELT - 20), pt(120, g.cabin + 80), pt(-40, g.cabin + 80)],
      { fill: trim.light, ...far },
    );
    sk.shape(
      [pt(1250, BELT - 20), pt(900, g.cabin - 60), pt(990, g.cabin - 60), pt(1400, BELT - 20)],
      { fill: trim.light, ...far },
    );
  }
}

function dashboard(sk, g, trim) {
  const y = g.lift;
  const lower = trim.key === 'black' ? CHARCOAL.shade : trim.base;
  sk.shape(
    [
      pt(1500, 700 + y),
      pt(840, 706 + y, 30),
      pt(800, 640 + y, 40),
      pt(850, 420 + y, 120),
      pt(1500, 380 + y),
    ],
    { fill: CHARCOAL.base, stroke: INK, width: LINE, clip: 'cabin' },
  );
  sk.shape(
    [pt(852, 430 + y), pt(900, 300 + y, 80), pt(1010, 130, 60), pt(1500, 110), pt(1500, 400 + y)],
    {
      fill: lower,
      stroke: INK,
      width: LINE,
      clip: 'cabin',
    },
  );
  sk.box(905, 560 + y, 60, 90, 14, { fill: MATERIAL.void, stroke: INK, width: LINE_FINE });
  // Pedals in the footwell.
  for (const [x, top] of [
    [1010, 300],
    [1070, 250],
  ]) {
    sk.line([pt(x + 60, top + 150), pt(x + 10, top)], { stroke: INK, width: LINE, clip: 'cabin' });
    sk.shape(
      [
        pt(x - 22, top + 34, 8),
        pt(x + 26, top + 46, 8),
        pt(x + 44, top - 30, 8),
        pt(x - 4, top - 42, 8),
      ],
      {
        fill: MATERIAL.alloyDark,
        stroke: INK,
        width: LINE_FINE,
      },
    );
  }
}

function steeringWheel(sk, g, trim) {
  const centre = pt(690, 668 + g.lift);
  sk.tube([pt(centre.x + 10, centre.y - 4), pt(centre.x + 150, centre.y - 62)], {
    fill: CHARCOAL.shade,
    bore: 64,
  });
  sk.tube([pt(centre.x + 60, centre.y + 30), pt(centre.x + 76, centre.y + 150)], {
    fill: CHARCOAL.base,
    bore: 16,
  });
  sk.ellipse(centre.x, centre.y, 24, 192, {
    fill: trim.key === 'black' ? CHARCOAL.light : CHARCOAL.base,
    stroke: INK,
    width: LINE,
    rotate: -22,
  });
  sk.ellipse(centre.x + 14, centre.y - 6, 30, 70, {
    fill: CHARCOAL.base,
    stroke: INK,
    width: LINE_FINE,
    rotate: -22,
  });
  return centre;
}

/**
 * One front seat in profile, its base at (dx, dy) from the reference position.
 * `tone` picks the colours so the far seat can sit back in a darker shade.
 */
function seat(sk, g, dx, dy, tone, stitch) {
  const P = (x, y, r = 0) => pt(x + dx, y + dy + g.lift, r);
  const fill = { fill: tone.fill, stroke: INK, width: LINE, clip: 'cabin' };
  seatBase(sk, P);

  sk.line([P(150, 840), P(158, 900)], { stroke: INK, width: LINE, clip: 'cabin' });
  sk.line([P(110, 846), P(116, 904)], { stroke: INK, width: LINE, clip: 'cabin' });
  sk.shape([P(180, 884, 30), P(206, 1004, 54), P(94, 1020, 54), P(60, 896, 30)], fill);
  const backrest = [
    P(270, 318, 30),
    P(302, 430, 120),
    P(234, 832, 70),
    P(118, 852, 60),
    P(92, 700, 200),
    P(148, 316, 60),
  ];
  const cushion = [
    P(650, 334, 64),
    P(612, 394, 80),
    P(226, 354, 40),
    P(196, 262, 30),
    P(606, 232, 44),
  ];
  sk.shape(backrest, fill);
  sk.shape(cushion, fill);
  bolsters(sk, P, tone, stitch);
  sk.shape(backrest, { stroke: INK, width: LINE, clip: 'cabin' });
  sk.shape(cushion, { stroke: INK, width: LINE, clip: 'cabin' });
  return { backrest_bolster: P(270, 520), cushion_bolster: P(470, 350) };
}

// Runner, side shield and recline knob beneath the cushion.
function seatBase(sk, P) {
  const part = { stroke: INK, clip: 'cabin' };
  sk.tube([P(200, 112), P(650, 112)], { fill: MATERIAL.alloyDark, bore: 26, clip: 'cabin' });
  sk.shape([P(182, 280, 20), P(628, 250, 30), P(606, 168, 34), P(236, 150, 44)], {
    ...part,
    fill: CHARCOAL.shade,
    width: LINE,
  });
  const knob = P(250, 226);
  sk.circle(knob.x, knob.y, 30, { ...part, fill: CHARCOAL.base, width: LINE_FINE });
}

// Side bolsters: the raised edges that hold the occupant, picked out along their seams.
function bolsters(sk, P, tone, stitch) {
  const seam = { stroke: tone.line, width: LINE_FINE, clip: 'cabin' };
  const raised = { fill: tone.raised, ...seam };
  sk.shape(
    [
      P(266, 334, 16),
      P(296, 432, 110),
      P(252, 760, 40),
      P(214, 760, 16),
      P(262, 440, 100),
      P(244, 348, 16),
    ],
    raised,
  );
  sk.shape(
    [P(240, 352, 16), P(600, 390, 60), P(640, 338, 30), P(616, 304, 20), P(244, 312, 16)],
    raised,
  );
  sk.line([P(206, 790), P(186, 842)], { ...seam, opacity: 0.7 });
  sk.line([P(128, 730), P(142, 846)], { ...seam, opacity: 0.5 });
  if (!stitch) return;
  const thread = { stroke: stitch, width: LINE_FINE, dash: '6 8', clip: 'cabin' };
  sk.line([P(248, 356), P(266, 440, 100), P(220, 752)], thread);
  sk.line([P(252, 318), P(610, 310)], thread);
}

/** Draws the scene into `sk` and returns named anchor points (model units). */
export function drawFrontSeats(sk, { spec, paint, interior }) {
  const g = layout(spec);
  const trim = interiorSet(interior);
  const dark = trim.key === 'black';
  surround(sk, g, paint);
  backdrop(sk, g, trim);
  dashboard(sk, g, trim);

  const farTone = { fill: trim.shade, raised: trim.shade, line: dark ? CHARCOAL.line : INK };
  seat(sk, g, 86, 22, farTone, null);
  // Centre console and gear lever, between the seats.
  sk.shape(
    [
      pt(300, 400 + g.lift, 30),
      pt(620, 420 + g.lift, 30),
      pt(820, 380 + g.lift, 40),
      pt(860, 250),
      pt(300, 250),
    ],
    {
      fill: dark ? CHARCOAL.base : trim.shade,
      stroke: INK,
      width: LINE,
    },
  );
  sk.line([pt(690, 410 + g.lift), pt(676, 520 + g.lift)], { stroke: INK, width: LINE });
  sk.circle(674, 536 + g.lift, 30, { fill: CHARCOAL.light, stroke: INK, width: LINE_FINE });

  const wheel = steeringWheel(sk, g, trim);
  const nearTone = { fill: trim.base, raised: trim.light, line: trim.line };
  const anchors = seat(sk, g, 0, 0, nearTone, trim.stitch);

  // Sill plate and door seal.
  sk.shape(
    [
      pt(40, SILL + 6),
      pt(FRONT_EDGE - 110, SILL + 6),
      pt(FRONT_EDGE - 120, SILL + 44, 10),
      pt(50, SILL + 44, 10),
    ],
    {
      fill: MATERIAL.alloyShade,
      stroke: INK,
      width: LINE_FINE,
    },
  );
  if (!g.open) {
    sk.line([pt(36, 990), pt(40, 300)], {
      stroke: CHARCOAL.shade,
      width: Math.max(LINE, sk.view.len(44)),
      clip: 'cabin',
    });
    sk.shape(aperture(g), { stroke: MATERIAL.rubber, width: Math.max(LINE, sk.view.len(16)) });
    sk.shape(aperture(g), { stroke: INK, width: LINE_FINE });
  }
  return {
    driver_seat_bolster: anchors.backrest_bolster,
    driver_seat: anchors.cushion_bolster,
    steering: wheel,
  };
}

export function frontSeatsFrame(spec) {
  const g = layout(spec);
  const scale = Math.min(0.72, 880 / (g.cabin + 190));
  const height = g.cabin + 190;
  return createView({
    scale,
    originX: PLATE_WIDTH / 2 - 590 * scale,
    originY: PLATE_HEIGHT / 2 - 24 + ((height - 2 * 92) / 2) * scale,
  });
}

export function frontSeatsPlate({ spec, paint, interior }) {
  const view = frontSeatsFrame(spec);
  const sk = new Sketch(view, 'seats');
  const anchors = drawFrontSeats(sk, { spec, paint: paintSet(paint), interior });
  return {
    svg: plate({ content: sk.toString(), label: "Front seats, through the driver's door" }),
    anchors: toFractions(anchors, view),
  };
}
