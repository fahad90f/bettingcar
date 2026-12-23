// Rear elevation of saloons and two-box cars (hatchbacks, crossovers, SUVs).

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

const LAMP_DEPTH = 172;

/** Heights and half-widths of the tail, taken from the same spec as the side view. */
export function rearLayout(s, sec) {
  const deck = s.tail.kind === 'deck';
  const glassTop = deck ? s.H - 74 : s.H - s.tail.roofEndDrop - 36;
  const glassFoot = deck ? s.tail.deckH + 34 : s.tail.breakH + 28;
  const lampTop = deck ? s.tail.deckH - 30 : s.tail.breakH - 26;
  return {
    deck,
    bottom: sec.rearBottom,
    glassTop,
    glassFoot,
    lampTop,
    lampInner: deck ? 0.2 * s.W : sec.hw - 250,
    gateHalf: deck ? sec.hw - 250 : sec.hw - 70,
    gateTop: deck ? s.tail.deckH - 8 : s.H - s.tail.roofEndDrop - 18,
    gateFoot: (deck ? 0.44 : 0.4) * s.H + 55,
  };
}

export function rearUnderbody(sk, s, sec, g) {
  const half = sec.hw - s.tyreWidth - 70;
  sk.shape(trapezoid(g.bottom + 30, half, g.bottom - 70, half - 50), {
    fill: MATERIAL.void,
    stroke: null,
  });
  if (!s.offroad) return;
  // Live rear axle with its differential housing.
  sk.tube([pt(-(sec.hw - 60), s.R), pt(sec.hw - 60, s.R)], { fill: MATERIAL.alloyDark, bore: 84 });
  sk.circle(50, s.R, 150, { fill: MATERIAL.alloyDark, stroke: INK, width: LINE });
  sk.circle(50, s.R, 70, { stroke: INK, width: LINE_FINE });
}

function rearGlass(sk, s, sec, g) {
  const glass = trapezoid(
    g.glassTop,
    sec.roof - (g.deck ? 60 : 48),
    g.glassFoot,
    sec.belt - (g.deck ? 110 : 66),
    50,
  );
  sk.defineClip('glass', glass);
  sk.shape(glass, { fill: MATERIAL.glass, stroke: null });
  headrests(sk, s, [-0.2 * s.W, 0.2 * s.W], 'glass', g.deck ? 60 : 20);
  const lines = 6;
  for (let i = 1; i <= lines; i += 1) {
    const y = g.glassFoot + ((g.glassTop - g.glassFoot) * i) / (lines + 1);
    sk.line([pt(-s.W, y), pt(s.W, y)], {
      stroke: MATERIAL.glassLine,
      width: LINE_FINE,
      opacity: 0.4,
      clip: 'glass',
    });
  }
  // High-mounted stop lamp: on the parcel shelf of a saloon, in the spoiler of a tailgate.
  const stopY = g.deck ? g.glassFoot + 40 : g.glassTop + 26;
  sk.line([pt(-150, stopY), pt(150, stopY)], {
    stroke: MATERIAL.lampRed,
    width: Math.max(LINE, sk.view.len(22)),
  });
  if (!g.deck) {
    sk.line([pt(20, g.glassFoot + 30), pt(0.2 * s.W, g.glassFoot + 0.09 * s.H)], {
      stroke: MATERIAL.glassLine,
      width: LINE,
      clip: 'glass',
    });
  }
  return glass;
}

export function rearLamps(sk, s, sec, g, paint) {
  const edge = { stroke: paint.dark ? paint.line : INK, width: LINE_FINE };
  const top = g.lampTop;
  const bottom = top - LAMP_DEPTH;
  const outer = sec.hw - 12;
  for (const side of [-1, 1]) {
    const X = (x) => side * x;
    if (s.era === 'classic') {
      const band = (from, to, fill) =>
        sk.shape(
          [
            pt(X(sec.hw - 210), top - from),
            pt(X(sec.hw - 24), top - from),
            pt(X(sec.hw - 24), top - to),
            pt(X(sec.hw - 210), top - to),
          ],
          {
            fill,
            stroke: INK,
            width: LINE_FINE,
          },
        );
      band(0, 70, MATERIAL.lampAmber);
      band(70, 175, MATERIAL.lampRed);
      band(175, 230, MATERIAL.lampClear);
      continue;
    }
    sk.shape(
      [
        pt(X(g.lampInner), top - 24, 14),
        pt(X(outer - 40), top, 30),
        pt(X(outer), top - 60, 30),
        pt(X(outer - 8), bottom, 24),
        pt(X(g.lampInner + 30), bottom + 26, 14),
      ],
      { fill: MATERIAL.lampRed, ...edge },
    );
    sk.line([pt(X(g.lampInner + 60), bottom + 58), pt(X(outer - 70), bottom + 44)], {
      stroke: MATERIAL.lampClear,
      width: Math.max(LINE_FINE, sk.view.len(24)),
    });
  }
}

/** The gate's shut line: a boot lid, or a tailgate that climbs the pillars to the roof. */
export function gateOutline(s, sec, g) {
  const shoulder = g.deck
    ? []
    : [
        pt(sec.roof - 34, g.gateTop),
        pt(sec.belt - 44, s.beltF + 10, 60),
        pt(g.gateHalf, s.beltF - 0.1 * s.H, 120),
      ];
  const right = [
    ...(g.deck ? [pt(g.gateHalf, g.gateTop)] : shoulder),
    pt(g.gateHalf, g.gateFoot, 70),
  ];
  return [...right.map((p) => pt(-p.x, p.y, p.r)), ...right.reverse()];
}

function closedGate(sk, s, sec, g, paint) {
  const on = { stroke: paint.line, width: LINE_FINE };
  const edge = { stroke: paint.dark ? paint.line : INK, width: LINE_FINE };
  sk.line(gateOutline(s, sec, g), { ...on, clip: 'body' });
  if (g.deck)
    sk.line([pt(-(sec.hw - 60), g.gateTop), pt(sec.hw - 60, g.gateTop)], { ...on, clip: 'body' });
  const plateY = g.lampTop - (g.deck ? 96 : 112);
  sk.shape(
    [
      pt(-260, plateY + 96, 12),
      pt(260, plateY + 96, 12),
      pt(250, plateY + 70, 12),
      pt(-250, plateY + 70, 12),
    ],
    {
      fill: MATERIAL.trim,
      ...edge,
    },
  );
  blankPlate(sk, 0, plateY - 6);
}

/** Everything on the bumper: its joint lines, valance, reflectors and tailpipe. */
export function bumperFurniture(sk, s, sec, g, paint) {
  const on = { stroke: paint.line, width: LINE_FINE };
  const edge = { stroke: paint.dark ? paint.line : INK, width: LINE_FINE };
  sk.line([pt(-(sec.hw - 8), g.gateFoot - 26), pt(-g.gateHalf, g.gateFoot - 26)], on);
  sk.line([pt(sec.hw - 8, g.gateFoot - 26), pt(g.gateHalf, g.gateFoot - 26)], on);
  if (s.era === 'classic') {
    sk.shape(
      [
        pt(-(sec.hw + 14), g.bottom + 200, 44),
        pt(sec.hw + 14, g.bottom + 200, 44),
        pt(sec.hw + 14, g.bottom - 6, 44),
        pt(-(sec.hw + 14), g.bottom - 6, 44),
      ],
      { fill: MATERIAL.trim, stroke: INK, width: LINE },
    );
    return;
  }
  sk.shape(trapezoid(g.bottom + 92, 0.27 * s.W, g.bottom - 30, 0.3 * s.W, 24), {
    fill: MATERIAL.trim,
    ...edge,
    clip: 'body',
  });
  for (const side of [-1, 1]) {
    const x = side * (sec.hw - 170);
    sk.shape(
      [
        pt(x - 76, g.bottom + 190, 10),
        pt(x + 76, g.bottom + 190, 10),
        pt(x + 76, g.bottom + 154, 10),
        pt(x - 76, g.bottom + 154, 10),
      ],
      {
        fill: MATERIAL.lampRed,
        ...edge,
      },
    );
  }
  if (s.fuel !== 'hybrid') {
    const x = 0.2 * s.W;
    sk.shape(
      [
        pt(x - 62, g.bottom + 52, 26),
        pt(x + 62, g.bottom + 52, 26),
        pt(x + 62, g.bottom - 4, 26),
        pt(x - 62, g.bottom - 4, 26),
      ],
      {
        fill: MATERIAL.alloyShade,
        stroke: INK,
        width: LINE_FINE,
      },
    );
    sk.shape(
      [
        pt(x - 40, g.bottom + 38, 16),
        pt(x + 40, g.bottom + 38, 16),
        pt(x + 40, g.bottom + 10, 16),
        pt(x - 40, g.bottom + 10, 16),
      ],
      {
        fill: MATERIAL.void,
        stroke: null,
      },
    );
  }
}

function roofFittings(sk, s, sec) {
  const fitting = { stroke: INK, width: LINE_FINE };
  if (s.era !== 'classic') {
    sk.shape([pt(-30, s.H - 6), pt(-13, s.H + 40, 10), pt(13, s.H + 40, 10), pt(30, s.H - 6)], {
      fill: MATERIAL.trim,
      ...fitting,
    });
  }
  if (!s.roofRails) return;
  for (const side of [-1, 1]) {
    const x = side * (sec.roof - 40);
    sk.shape(
      [
        pt(x - 26, s.H - 20),
        pt(x - 22, s.H + 34, 14),
        pt(x + 22, s.H + 34, 14),
        pt(x + 26, s.H - 30),
      ],
      {
        fill: MATERIAL.alloyShade,
        ...fitting,
      },
    );
  }
}

function anchors(s, sec, g) {
  const gateMid = (g.glassFoot + g.gateFoot) / 2;
  return {
    rear_bumper: pt(-0.24 * s.W, g.bottom + 150),
    rear_bumper_right: pt(sec.hw - 120, g.bottom + 120),
    tailgate: pt(0.17 * s.W, gateMid - 70),
    tailgate_lower_edge: pt(-0.12 * s.W, g.gateFoot + 34),
    rear_window: pt(0, (g.glassTop + g.glassFoot) / 2),
  };
}

/** Draws the rear elevation into `sk` and returns named anchor points (mm). */
export function drawRoofedRear(sk, s, paint) {
  const sec = section(s);
  const g = rearLayout(s, sec);
  const outline = bodyOutline(s, sec, g.bottom);
  const classic = s.era === 'classic';

  tyres(sk, s, sec, Math.min(2 * s.R, g.bottom + 120));
  rearUnderbody(sk, s, sec, g);
  mirrors(sk, s, sec, paint, 'glass');
  roofFittings(sk, s, sec);
  sk.defineClip('body', outline);
  sk.shape(outline, { fill: paint.base, stroke: null });
  sk.shape([pt(-s.W, -200), pt(s.W, -200), pt(s.W, s.sillTop), pt(-s.W, s.sillTop)], {
    fill: s.cladding && !classic ? MATERIAL.trim : paint.shade,
    stroke: null,
    clip: 'body',
  });
  const glass = rearGlass(sk, s, sec, g);
  rearLamps(sk, s, sec, g, paint);
  closedGate(sk, s, sec, g, paint);
  bumperFurniture(sk, s, sec, g, paint);
  sk.shape(glass, { stroke: paint.dark ? paint.line : INK, width: LINE });
  sk.shape(outline, { stroke: INK, width: LINE });
  return anchors(s, sec, g);
}
