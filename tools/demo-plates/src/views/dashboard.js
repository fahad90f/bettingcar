// Dashboard plate: the cockpit seen from the rear seat. These are right-hand
// drive cars, so the steering wheel and instruments sit on the right.
// Model space: x is millimetres from the car's centre line (positive towards
// the driver), y is millimetres above the lower edge of the dashboard.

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
import { mirrored, trapezoid } from '../vehicle/ends/common.js';
import { drawCluster } from './cluster.js';
import { toFractions } from './side.js';

const SCREEN_GLASS = '#161C1C';
const DASH_TOP = 430;
const SCREEN_FOOT = 520;
const DOOR_DEPTH = 250;

function layout(spec) {
  const half = (spec.W - 300) / 2;
  const screenTop = SCREEN_FOOT + 0.9 * (spec.roofFrontH - spec.cowlH);
  return {
    half,
    screenTop,
    screenTopHalf: (spec.W * spec.roofRatio) / 2 - 60,
    driverX: 0.52 * half,
    // Narrow cabins get a proportionally narrower centre stack and binnacle.
    tight: Math.min(1, half / 750),
    open: spec.body === 'convertible',
    display:
      spec.era === 'classic' || spec.year < 2012
        ? 'radio'
        : spec.year >= 2019
          ? 'tablet'
          : 'integrated',
    manual: spec.transmission === 'manual',
  };
}

function outlook(sk, g, paint, trim) {
  const screen = trapezoid(g.screenTop, g.screenTopHalf, SCREEN_FOOT, g.half - 10, 30);
  sk.defineClip('screen', screen);
  sk.shape(screen, { fill: DAYLIGHT, stroke: null });
  // The bonnet, in the car's paint, seen over the dashboard.
  sk.shape(
    mirrored([
      pt(g.half * 0.5, SCREEN_FOOT + 64, 900),
      pt(g.half, SCREEN_FOOT + 36),
      pt(g.half, SCREEN_FOOT - 20),
    ]),
    {
      fill: paint.base,
      stroke: INK,
      width: LINE_FINE,
      clip: 'screen',
    },
  );
  sk.shape(screen, { stroke: INK, width: LINE });

  for (const side of [-1, 1]) {
    const X = (x) => side * x;
    if (!g.open) {
      sk.shape(
        [
          pt(X(g.half + 96), SCREEN_FOOT + 20),
          pt(X(g.screenTopHalf + 84), g.screenTop + 6, 20),
          pt(X(g.half + DOOR_DEPTH), g.screenTop - 60, 30),
          pt(X(g.half + DOOR_DEPTH), SCREEN_FOOT + 20),
        ],
        { fill: DAYLIGHT, stroke: INK, width: LINE_FINE },
      );
    }
    sk.shape(
      [
        pt(X(g.half - 10), SCREEN_FOOT),
        pt(X(g.screenTopHalf), g.screenTop, 10),
        pt(X(g.screenTopHalf + 84), g.screenTop + 6, 10),
        pt(X(g.half + 96), SCREEN_FOOT),
      ],
      { fill: g.open ? paint.base : trim.light, stroke: INK, width: LINE_FINE },
    );
  }
}

function header(sk, g, paint) {
  const y = g.screenTop;
  if (g.open) {
    sk.shape(trapezoid(y + 34, g.screenTopHalf + 70, y - 14, g.screenTopHalf + 84, 16), {
      fill: paint.base,
      stroke: INK,
      width: LINE,
    });
  } else {
    sk.shape(
      mirrored([
        pt(g.screenTopHalf + 40, y + 104, 60),
        pt(g.screenTopHalf + 150, y + 30, 40),
        pt(g.screenTopHalf + 84, y - 4),
      ]),
      {
        fill: HEADLINER,
        stroke: INK,
        width: LINE,
      },
    );
    for (const side of [-1, 1]) {
      sk.box(side * g.screenTopHalf * 0.56, y + 26, 330, 92, 24, {
        fill: '#C3C6BF',
        stroke: INK,
        width: LINE_FINE,
      });
    }
  }
  sk.line([pt(0, y + 6), pt(0, y - 44)], { stroke: INK, width: LINE });
  sk.box(0, y - 74, 250, 68, 22, { fill: CHARCOAL.base, stroke: INK, width: LINE_FINE });
}

function doorCards(sk, g, trim) {
  const anchors = {};
  for (const side of [-1, 1]) {
    const X = (x) => side * x;
    const near = g.half + DOOR_DEPTH;
    sk.shape([pt(X(g.half), 470), pt(X(near), 540), pt(X(near), -180, 30), pt(X(g.half), 20)], {
      fill: trim.base,
      stroke: INK,
      width: LINE,
    });
    sk.shape([pt(X(g.half), 470), pt(X(near), 540), pt(X(near), 440), pt(X(g.half), 395)], {
      fill: CHARCOAL.base,
      stroke: INK,
      width: LINE_FINE,
    });
    sk.shape([pt(X(g.half), 205), pt(X(near), 250), pt(X(near), 150, 16), pt(X(g.half), 150)], {
      fill: trim.shade,
      stroke: INK,
      width: LINE_FINE,
    });
    sk.box(X(g.half + 150), 196, 120, 34, 12, {
      fill: CHARCOAL.shade,
      stroke: INK,
      width: LINE_FINE,
    });
    sk.box(X(g.half + 150), 330, 130, 34, 17, {
      fill: MATERIAL.alloyShade,
      stroke: INK,
      width: LINE_FINE,
    });
    sk.circle(X(g.half + 160), 10, 74, { fill: trim.shade, stroke: INK, width: LINE_FINE });
    sk.circle(X(g.half + 160), 10, 48, { stroke: trim.line, width: LINE_FINE, dash: '2 7' });
    if (side === 1) anchors.driver_door_card = pt(X(g.half + 150), 290);
  }
  return anchors;
}

function fascia(sk, g, trim) {
  const lower = trim.key === 'black' ? CHARCOAL.shade : trim.base;
  sk.shape(trapezoid(SCREEN_FOOT, g.half + 10, DASH_TOP, g.half), {
    fill: CHARCOAL.shade,
    stroke: INK,
    width: LINE_FINE,
  });
  sk.shape([pt(-g.half, DASH_TOP), pt(g.half, DASH_TOP), pt(g.half, 290), pt(-g.half, 290)], {
    fill: CHARCOAL.base,
    stroke: INK,
    width: LINE,
  });
  sk.shape(
    [pt(-g.half, 290), pt(g.half, 290), pt(g.half - 24, 140, 46), pt(-g.half + 24, 140, 46)],
    { fill: lower, stroke: INK, width: LINE },
  );
  sk.line([pt(-g.half, 290), pt(g.half, 290)], {
    stroke: MATERIAL.alloyShade,
    width: Math.max(LINE, sk.view.len(9)),
  });
  if (trim.stitch) {
    sk.line([pt(-g.half + 16, 306), pt(g.half - 16, 306)], {
      stroke: trim.stitch,
      width: LINE_FINE,
      dash: '7 8',
    });
  }
  for (const side of [-1, 1]) vent(sk, side * (g.half - 115), 372, 150, 66);
  // Glovebox on the passenger side.
  const gloveX = -0.5 * g.half - 30;
  sk.box(gloveX, 225, 0.72 * g.half, 118, 22, {
    stroke: trim.key === 'black' ? CHARCOAL.line : INK,
    width: LINE_FINE,
  });
  sk.box(gloveX, 262, 80, 20, 10, { fill: CHARCOAL.shade, stroke: INK, width: LINE_FINE });
}

function vent(sk, x, y, width, height) {
  sk.box(x, y, width, height, 14, { fill: MATERIAL.void, stroke: INK, width: LINE_FINE });
  for (const dy of [-height / 4, 0, height / 4]) {
    sk.line([pt(x - width / 2 + 12, y + dy), pt(x + width / 2 - 12, y + dy)], {
      stroke: MATERIAL.glassLine,
      width: LINE_FINE,
    });
  }
}

function centreStack(sk, g, spec) {
  const k = g.tight;
  const knob = (x, y, r = 32) => {
    sk.circle(x * k, y, r * k, { fill: CHARCOAL.light, stroke: INK, width: LINE_FINE });
    sk.line([pt(x * k, y + r * k * 0.35), pt(x * k, y + r * k * 0.9)], {
      stroke: CHARCOAL.line,
      width: LINE_FINE,
    });
  };
  const panel = (y, width, height, r, options) => sk.box(0, y, width * k, height, r, options);
  const bezel = { fill: CHARCOAL.shade, stroke: INK, width: LINE };
  const glass = { fill: SCREEN_GLASS, stroke: null };
  let screen;
  if (g.display === 'tablet') {
    screen = pt(0, 478);
    panel(395, 70, 40, 8, { ...bezel, width: LINE_FINE });
    panel(478, 330, 196, 18, bezel);
    panel(478, 300, 166, 10, glass);
    for (const side of [-1, 1]) vent(sk, side * 112 * k, 338, 180 * k, 52);
  } else if (g.display === 'integrated') {
    screen = pt(0, 362);
    panel(362, 310, 176, 16, bezel);
    panel(362, 280, 146, 8, glass);
    for (const side of [-1, 1]) vent(sk, side * 232 * k, 362, 112 * k, 130);
  } else {
    screen = pt(0, 338);
    for (const side of [-1, 1]) vent(sk, side * 98 * k, 398, 160 * k, 48);
    panel(338, 280, 78, 10, bezel);
    sk.box(0, 346, 150 * k, 28, 4, glass);
    knob(-112, 338, 22);
    knob(112, 338, 22);
  }
  panel(226, 320, 92, 18, { fill: CHARCOAL.base, stroke: INK, width: LINE_FINE });
  if (spec.year >= 2019 && g.display !== 'radio') {
    knob(-108, 226);
    knob(108, 226);
    panel(226, 96, 44, 8, { fill: SCREEN_GLASS, stroke: INK, width: LINE_FINE });
  } else {
    for (const x of [-104, 0, 104]) knob(x, 226);
  }
  return { infotainment: screen, climate: pt(0, 226) };
}

function console(sk, g, spec, trim) {
  const fill = trim.key === 'black' ? CHARCOAL.base : trim.shade;
  sk.shape([pt(-150, 172), pt(150, 172), pt(212, -180), pt(-212, -180)], {
    fill,
    stroke: INK,
    width: LINE,
  });
  if (g.manual) {
    sk.shape([pt(-62, -10, 18), pt(62, -10, 18), pt(30, 84, 10), pt(-30, 84, 10)], {
      fill: CHARCOAL.shade,
      stroke: INK,
      width: LINE_FINE,
    });
    for (const y of [20, 46])
      sk.line([pt(-44 + (y - 20) * 0.3, y), pt(44 - (y - 20) * 0.3, y)], {
        stroke: CHARCOAL.line,
        width: LINE_FINE,
        opacity: 0.6,
      });
    if (trim.stitch)
      sk.line([pt(-50, 0), pt(-26, 76)], { stroke: trim.stitch, width: LINE_FINE, dash: '6 7' });
    sk.circle(0, 104, 36, { fill: CHARCOAL.light, stroke: INK, width: LINE });
  } else {
    sk.box(0, 52, 96, 168, 30, { fill: CHARCOAL.shade, stroke: INK, width: LINE_FINE });
    sk.line([pt(0, 0), pt(0, 104)], { stroke: CHARCOAL.line, width: LINE_FINE });
    sk.box(0, 86, 74, 92, 28, { fill: CHARCOAL.light, stroke: INK, width: LINE });
  }
  for (const side of [-1, 1])
    sk.circle(side * 62, -104, 42, { fill: CHARCOAL.shade, stroke: INK, width: LINE_FINE });
  if (g.manual || spec.year < 2019) {
    sk.shape([pt(96, -30, 22), pt(148, -26, 22), pt(170, -168, 16), pt(112, -172, 16)], {
      fill: CHARCOAL.shade,
      stroke: INK,
      width: LINE_FINE,
    });
  } else {
    sk.box(126, 20, 46, 60, 10, { fill: CHARCOAL.shade, stroke: INK, width: LINE_FINE });
  }
}

function instruments(sk, g, spec, mileage) {
  const scale = 0.28 * g.tight;
  const centre = pt(g.driverX, 452);
  const mini = new Sketch(
    createView({
      scale: sk.view.scale * scale,
      originX: sk.view.x(centre.x),
      originY: sk.view.y(centre.y),
    }),
    'mini',
  );
  drawCluster(mini, { spec, mileage, detail: false });
  sk.add(mini.toString());
}

// A pair of spokes mirrored about the hub. Offsets are heights relative to the
// wheel centre: at the rim (lower, upper) and at the hub (lower, upper).
function spokePair(sk, centre, radius, hubX, { rim, hub }) {
  for (const side of [-1, 1]) {
    sk.shape(
      [
        pt(centre.x + side * radius, centre.y + rim[1]),
        pt(centre.x + side * hubX, centre.y + hub[1]),
        pt(centre.x + side * hubX, centre.y + hub[0]),
        pt(centre.x + side * radius, centre.y + rim[0]),
      ],
      { fill: CHARCOAL.base, stroke: INK, width: LINE_FINE },
    );
  }
}

function steeringWheel(sk, g, spec, trim) {
  const centre = pt(g.driverX, 318);
  const { x: cx, y: cy } = centre;
  const classic = spec.era === 'classic';
  const rim = classic ? 24 : 32;
  const radius = 192 - rim / 2;
  sk.box(cx, 300, 150, 120, 30, { fill: CHARCOAL.shade, stroke: INK, width: LINE_FINE });
  sk.tube([pt(cx - 110, 338), pt(cx - 236, 360)], { fill: CHARCOAL.base, bore: 18 });
  sk.tube([pt(cx + 110, 338), pt(cx + 236, 360)], { fill: CHARCOAL.base, bore: 18 });

  if (classic) {
    spokePair(sk, centre, radius, 40, { rim: [-54, -10], hub: [-46, 34] });
  } else {
    spokePair(sk, centre, radius, 50, { rim: [-24, 26], hub: [-34, 40] });
    sk.shape(
      [
        pt(cx - 34, cy - 40),
        pt(cx + 34, cy - 40),
        pt(cx + 26, cy - radius),
        pt(cx - 26, cy - radius),
      ],
      { fill: CHARCOAL.base, stroke: INK, width: LINE_FINE },
    );
    for (const side of [-1, 1]) {
      for (const dy of [-12, 14]) {
        sk.circle(cx + side * 112, cy + dy, 9, { fill: CHARCOAL.light, stroke: INK, width: 1 });
      }
    }
  }
  sk.shape(
    [
      pt(cx - 82, cy + 56, 44),
      pt(cx + 82, cy + 56, 44),
      pt(cx + 64, cy - 66, 56),
      pt(cx - 64, cy - 66, 56),
    ],
    { fill: CHARCOAL.base, stroke: INK, width: LINE },
  );
  const width = sk.view.len(rim);
  sk.circle(cx, cy, radius, { stroke: INK, width: width + 2 * LINE_FINE });
  sk.circle(cx, cy, radius, {
    stroke: trim.key === 'black' ? CHARCOAL.light : CHARCOAL.base,
    width,
  });
  if (trim.stitch) {
    sk.circle(cx, cy, radius - rim * 0.2, { stroke: trim.stitch, width: LINE_FINE, dash: '6 8' });
  }
  return centre;
}

/** Draws the dashboard into `sk` and returns named anchor points (model units). */
export function drawDashboard(sk, { spec, paint, interior, mileage }) {
  const g = layout(spec);
  const trim = interiorSet(interior);
  outlook(sk, g, paint, trim);
  header(sk, g, paint);
  const doors = doorCards(sk, g, trim);
  fascia(sk, g, trim);
  const stack = centreStack(sk, g, spec);
  console(sk, g, spec, trim);
  instruments(sk, g, spec, mileage);
  const steering = steeringWheel(sk, g, spec, trim);
  return { ...doors, ...stack, steering, gear_lever: pt(0, 70) };
}

export function dashboardFrame(spec) {
  const g = layout(spec);
  const width = 2 * (g.half + DOOR_DEPTH);
  const top = g.screenTop + (g.open ? 40 : 110);
  const scale = Math.min(1400 / width, 900 / (top + 180));
  return createView({
    scale,
    originX: PLATE_WIDTH / 2,
    originY: PLATE_HEIGHT / 2 - 26 + ((top - 180) / 2) * scale,
  });
}

export function dashboardPlate({ spec, paint, interior, mileage }) {
  const view = dashboardFrame(spec);
  const sk = new Sketch(view, 'dash');
  const anchors = drawDashboard(sk, { spec, paint: paintSet(paint), interior, mileage });
  return {
    svg: plate({ content: sk.toString(), label: 'Dashboard, right-hand drive' }),
    anchors: toFractions(anchors, view),
  };
}
