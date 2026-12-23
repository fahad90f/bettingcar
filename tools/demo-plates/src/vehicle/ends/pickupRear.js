// Rear elevation of a double-cab pickup: tailgate and step bumper in front,
// the cab rising behind the load bed, and the live axle showing underneath.

import { pt } from '../../lib/geom.js';
import { INK, LINE, LINE_FINE, MATERIAL } from '../../lib/style.js';
import {
  blankPlate,
  bodyOutline,
  headrests,
  mirrors,
  section,
  trapezoid,
  tyres,
} from './common.js';

function runningGear(sk, s, sec, bedSill) {
  sk.ellipse(0, bedSill - 130, 340, 74, { fill: MATERIAL.tyre, stroke: INK, width: LINE_FINE });
  sk.tube([pt(-(sec.hw - 60), s.R), pt(sec.hw - 60, s.R)], { fill: MATERIAL.alloyDark, bore: 84 });
  sk.circle(50, s.R, 150, { fill: MATERIAL.alloyDark, stroke: INK, width: LINE });
  sk.circle(50, s.R, 70, { stroke: INK, width: LINE_FINE });
}

function cab(sk, s, sec, paint, bedTop) {
  const outline = bodyOutline(s, sec, bedTop - 80);
  sk.shape(outline, { fill: paint.base, stroke: INK, width: LINE });
  const glass = trapezoid(s.H - 90, sec.roof - 72, bedTop + 76, sec.belt - 104, 44);
  sk.defineClip('glass', glass);
  sk.shape(glass, { fill: MATERIAL.glass, stroke: null });
  headrests(sk, s, [-0.2 * s.W, 0.2 * s.W], 'glass', 80);
  sk.shape(glass, { stroke: paint.dark ? paint.line : INK, width: LINE });
  sk.line([pt(-130, s.H - 60), pt(130, s.H - 60)], {
    stroke: MATERIAL.lampRed,
    width: Math.max(LINE, sk.view.len(20)),
  });
}

function tailgate(sk, s, sec, paint, bedTop, bedSill) {
  const on = { stroke: paint.line, width: LINE_FINE };
  const body = [
    pt(-sec.hw, bedTop, 34),
    pt(sec.hw, bedTop, 34),
    pt(sec.hw, bedSill + 20, 20),
    pt(-sec.hw, bedSill + 20, 20),
  ];
  sk.defineClip('body', body);
  sk.shape(body, { fill: paint.base, stroke: INK, width: LINE });
  const gateHalf = sec.hw - 150;
  sk.line(
    [
      pt(-gateHalf, bedTop),
      pt(-gateHalf, bedSill + 90, 20),
      pt(gateHalf, bedSill + 90, 20),
      pt(gateHalf, bedTop),
    ],
    on,
  );
  sk.shape(
    [
      pt(-(gateHalf - 90), bedTop - 150, 34),
      pt(gateHalf - 90, bedTop - 150, 34),
      pt(gateHalf - 90, bedSill + 160, 34),
      pt(-(gateHalf - 90), bedSill + 160, 34),
    ],
    {
      ...on,
      opacity: 0.7,
    },
  );
  sk.shape(
    [
      pt(-120, bedTop - 46, 18),
      pt(120, bedTop - 46, 18),
      pt(120, bedTop - 104, 18),
      pt(-120, bedTop - 104, 18),
    ],
    {
      fill: MATERIAL.trim,
      stroke: INK,
      width: LINE_FINE,
    },
  );
  for (const side of [-1, 1]) {
    const X = (x) => side * x;
    const lens = (from, to, fill) =>
      sk.shape(
        [
          pt(X(sec.hw - 132), bedTop - from, 10),
          pt(X(sec.hw - 16), bedTop - from, 10),
          pt(X(sec.hw - 16), bedTop - to, 10),
          pt(X(sec.hw - 132), bedTop - to, 10),
        ],
        {
          fill,
          stroke: INK,
          width: LINE_FINE,
        },
      );
    lens(100, 290, MATERIAL.lampRed);
    lens(290, 345, MATERIAL.lampAmber);
    lens(345, 400, MATERIAL.lampClear);
  }
}

function stepBumper(sk, sec, bedSill) {
  sk.shape(
    [
      pt(-(sec.hw + 6), bedSill + 100, 34),
      pt(sec.hw + 6, bedSill + 100, 34),
      pt(sec.hw + 6, bedSill - 84, 40),
      pt(-(sec.hw + 6), bedSill - 84, 40),
    ],
    {
      fill: MATERIAL.alloyShade,
      stroke: INK,
      width: LINE,
    },
  );
  sk.shape(
    [
      pt(-330, bedSill + 100),
      pt(330, bedSill + 100),
      pt(310, bedSill + 64, 10),
      pt(-310, bedSill + 64, 10),
    ],
    {
      fill: MATERIAL.trim,
      stroke: INK,
      width: LINE_FINE,
    },
  );
  blankPlate(sk, 0, bedSill - 8, 420, 120);
}

/** Draws the rear elevation into `sk` and returns named anchor points (mm). */
export function drawPickupRear(sk, s, paint) {
  const sec = section(s);
  const bedTop = s.beltR + 20;
  const bedSill = s.sillTop;

  tyres(sk, s, sec, bedSill + 60);
  runningGear(sk, s, sec, bedSill);
  mirrors(sk, s, sec, paint, 'glass');
  cab(sk, s, sec, paint, bedTop);
  tailgate(sk, s, sec, paint, bedTop, bedSill);
  stepBumper(sk, sec, bedSill);
  return {
    rear_bumper: pt(-0.3 * s.W, bedSill + 10),
    rear_bumper_right: pt(sec.hw - 120, bedSill + 10),
    tailgate: pt(0.14 * s.W, (bedTop + bedSill) / 2 + 30),
    tailgate_lower_edge: pt(-0.1 * s.W, bedSill + 120),
    load_bed: pt(0, bedTop - 14),
    rear_window: pt(0, (s.H + bedTop) / 2),
  };
}
