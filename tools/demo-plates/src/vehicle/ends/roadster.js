// Front and rear elevations of the open two-seater. With the roof folded there
// is no greenhouse: the windscreen frame stands alone and the seats and roll
// hoops show above the body.

import { pt } from '../../lib/geom.js';
import { INK, LINE, LINE_FINE, MATERIAL } from '../../lib/style.js';
import { blankPlate, mirrored, mirrors, section, trapezoid, tyres } from './common.js';
import { modernFascia, underbody } from './front.js';

const FABRIC = '#2C2E2D';
const SEAT = '#323736';
const SEAT_OFFSET = 0.2;

function bodyOutline(s, sec, topY, bottom) {
  return mirrored([
    pt(sec.hw - 200, topY + 6, 500),
    pt(sec.hw - 24, topY - 66, 150),
    pt(sec.hw, s.beltF - 0.22 * s.H, 220),
    pt(sec.hw, s.R + 0.2 * s.Ra, 200),
    pt(sec.hw - 26, bottom + 70, 90),
    pt(sec.hw - 150, bottom, 70),
  ]);
}

function screenFrame(sk, s, sec, paint) {
  const frame = trapezoid(s.roofFrontH, sec.roof - 10, s.cowlH - 40, sec.hw - 150, 56);
  const glass = trapezoid(s.roofFrontH - 36, sec.roof - 46, s.cowlH - 40, sec.hw - 188, 34);
  sk.shape(frame, { fill: paint.base, stroke: INK, width: LINE });
  sk.defineClip('screen', glass);
  sk.shape(glass, { fill: MATERIAL.glass, stroke: INK, width: LINE_FINE });
  sk.shape(
    [
      pt(-105, s.roofFrontH - 70, 20),
      pt(105, s.roofFrontH - 70, 20),
      pt(96, s.roofFrontH - 132, 22),
      pt(-96, s.roofFrontH - 132, 22),
    ],
    {
      fill: MATERIAL.glassDeep,
      stroke: null,
      clip: 'screen',
    },
  );
}

function seatsAndHoops(sk, s, { through }) {
  const top = s.beltF + 296;
  for (const side of [-1, 1]) {
    const x = side * SEAT_OFFSET * s.W;
    sk.shape(
      [
        pt(x - 190, s.beltF - 80),
        pt(x - 150, top, 70),
        pt(x + 150, top, 70),
        pt(x + 190, s.beltF - 80),
      ],
      {
        fill: through ? MATERIAL.glassDeep : SEAT,
        stroke: through ? null : INK,
        width: LINE_FINE,
        clip: through ? 'screen' : undefined,
      },
    );
    const hoop = [
      pt(x - 150, s.beltF - 60),
      pt(x - 140, s.beltF + 214, 70),
      pt(x + 140, s.beltF + 214, 70),
      pt(x + 150, s.beltF - 60),
    ];
    if (through) sk.line(hoop, { stroke: MATERIAL.glassLine, width: LINE, clip: 'screen' });
    else sk.tube(hoop, { fill: MATERIAL.alloyShade, bore: 30 });
  }
}

/** Draws the front elevation into `sk` and returns named anchor points (mm). */
export function drawRoadsterFront(sk, s, paint) {
  const sec = section(s);
  const outline = bodyOutline(s, sec, s.cowlH, s.chinH);

  tyres(sk, s, sec, Math.min(2 * s.R, s.chinH + 120));
  underbody(sk, s, sec);
  mirrors(sk, s, sec, paint, 'shell');
  screenFrame(sk, s, sec, paint);
  seatsAndHoops(sk, s, { through: true });
  sk.circle(-SEAT_OFFSET * s.W, s.cowlH + 20, 172, {
    stroke: MATERIAL.glassDeep,
    width: Math.max(LINE, sk.view.len(30)),
    clip: 'screen',
  });
  const baseY = s.cowlH + 6;
  const wiper = { stroke: MATERIAL.glassLine, width: LINE, clip: 'screen' };
  sk.line([pt(-(sec.hw - 260), baseY), pt(-(sec.hw - 260) + 0.34 * s.W, baseY + 60)], wiper);
  sk.line([pt(-30, baseY), pt(-30 + 0.31 * s.W, baseY + 54)], wiper);

  sk.defineClip('body', outline);
  sk.shape(outline, { fill: paint.base, stroke: null });
  sk.shape([pt(-s.W, -200), pt(s.W, -200), pt(s.W, s.sillTop), pt(-s.W, s.sillTop)], {
    fill: paint.shade,
    stroke: null,
    clip: 'body',
  });
  const on = { stroke: paint.line, width: LINE_FINE };
  sk.line(
    [
      pt(-(sec.hw - 60), s.noseH - 30),
      pt(-(sec.hw - 220), s.noseH - 2, 200),
      pt(0, s.noseH + 8, 2000),
      pt(sec.hw - 220, s.noseH - 2, 200),
      pt(sec.hw - 60, s.noseH - 30),
    ],
    on,
  );
  for (const side of [-1, 1])
    sk.line([pt(side * (sec.hw - 60), s.noseH - 30), pt(side * (sec.hw - 170), s.cowlH - 6)], on);
  modernFascia(sk, s, sec, paint);
  sk.shape(outline, { stroke: INK, width: LINE });
  return {
    front_bumper: pt(-0.43 * s.W, (s.chinH + s.noseH - 122) / 2),
    front_bumper_lip: pt(0.17 * s.W, s.chinH + 26),
    bonnet: pt(0.14 * s.W, (s.noseH + s.cowlH) / 2 + 10),
    windscreen: pt(0.06 * s.W, (s.cowlH + s.roofFrontH) / 2),
    windscreen_edge: pt(sec.roof * 0.74, s.roofFrontH - 84),
    windscreen_corner: pt(sec.hw - 400, s.cowlH + 40),
    skid_plate: pt(0, s.chinH - 55),
  };
}

function rearLamps(sk, s, sec, deckH, paint) {
  const edge = { stroke: paint.dark ? paint.line : INK, width: LINE_FINE };
  for (const side of [-1, 1]) {
    const X = (x) => side * x;
    sk.shape(
      [
        pt(X(sec.hw - 330), deckH - 116, 40),
        pt(X(sec.hw - 40), deckH - 108, 54),
        pt(X(sec.hw - 16), 0.5 * s.H + 16, 40),
        pt(X(sec.hw - 300), 0.5 * s.H, 40),
      ],
      {
        fill: MATERIAL.lampRed,
        ...edge,
      },
    );
    sk.circle(X(sec.hw - 150), deckH - 168, 34, { fill: MATERIAL.lampClear, ...edge });
  }
}

/** Draws the rear elevation into `sk` and returns named anchor points (mm). */
export function drawRoadsterRear(sk, s, paint) {
  const sec = section(s);
  const deckH = s.beltR + 22;
  const bottom = sec.rearBottom;
  const outline = bodyOutline(s, sec, deckH, bottom);
  const edge = { stroke: paint.dark ? paint.line : INK, width: LINE_FINE };

  tyres(sk, s, sec, Math.min(2 * s.R, bottom + 120));
  sk.shape(
    trapezoid(bottom + 30, sec.hw - s.tyreWidth - 70, bottom - 70, sec.hw - s.tyreWidth - 120),
    { fill: MATERIAL.void, stroke: null },
  );
  mirrors(sk, s, sec, paint, 'glass');
  screenFrame(sk, s, sec, paint);
  seatsAndHoops(sk, s, { through: false });
  sk.shape(
    [
      pt(-(sec.hw - 200), deckH + 78, 40),
      pt(sec.hw - 200, deckH + 78, 40),
      pt(sec.hw - 170, deckH - 30),
      pt(-(sec.hw - 170), deckH - 30),
    ],
    {
      fill: FABRIC,
      stroke: INK,
      width: LINE_FINE,
    },
  );

  sk.defineClip('body', outline);
  sk.shape(outline, { fill: paint.base, stroke: null });
  rearLamps(sk, s, sec, deckH, paint);
  const lidFoot = 0.42 * s.H + 40;
  sk.line(
    [
      pt(-(sec.hw - 340), deckH - 20),
      pt(-(sec.hw - 340), lidFoot, 80),
      pt(sec.hw - 340, lidFoot, 80),
      pt(sec.hw - 340, deckH - 20),
    ],
    {
      stroke: paint.line,
      width: LINE_FINE,
    },
  );
  blankPlate(sk, 0, lidFoot - 110);
  sk.shape(trapezoid(bottom + 92, 0.27 * s.W, bottom - 30, 0.3 * s.W, 24), {
    fill: MATERIAL.trim,
    ...edge,
    clip: 'body',
  });
  for (const side of [-1, 1]) {
    sk.circle(side * 0.19 * s.W, bottom + 40, 44, {
      fill: MATERIAL.alloyShade,
      stroke: INK,
      width: LINE_FINE,
    });
    sk.circle(side * 0.19 * s.W, bottom + 40, 28, { fill: MATERIAL.void, stroke: null });
  }
  sk.shape(outline, { stroke: INK, width: LINE });
  return {
    rear_bumper: pt(-0.24 * s.W, bottom + 150),
    rear_bumper_right: pt(sec.hw - 120, bottom + 120),
    tailgate: pt(0.16 * s.W, deckH - 60),
    tailgate_lower_edge: pt(-0.12 * s.W, lidFoot + 30),
    soft_top: pt(0.1 * s.W, deckH + 40),
    rear_window: pt(0, deckH + 200),
  };
}
