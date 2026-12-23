// Front elevation of roofed bodies (saloons, hatchbacks, crossovers, SUVs and
// the pickup's cab). Heights come from the same spec as the side elevation.

import { pt } from '../../lib/geom.js';
import { INK, LINE, LINE_FINE, MATERIAL } from '../../lib/style.js';
import {
  blankPlate,
  bodyOutline,
  headrests,
  mirrors,
  section,
  slats,
  trapezoid,
  tyres,
} from './common.js';

const LAMP_TOP = 6;
const LAMP_BOTTOM = 122;
/** Lateral position of the fog lamps as a fraction of body width, leaving the bumper corners plain. */
const FOG_LAMP_AT = 0.33;

export function underbody(sk, s, sec) {
  const half = sec.hw - s.tyreWidth - 70;
  sk.shape(trapezoid(s.chinH + 30, half, s.chinH - 70, half - 50), {
    fill: MATERIAL.void,
    stroke: null,
  });
  if (!s.offroad) return;
  sk.shape(trapezoid(s.chinH + 20, 340, s.chinH - 130, 260, 30), {
    fill: MATERIAL.alloyShade,
    stroke: INK,
    width: LINE_FINE,
  });
  for (const x of [-120, 0, 120]) {
    sk.line([pt(x, s.chinH - 40), pt(x, s.chinH - 95)], { stroke: INK, width: LINE_FINE });
  }
}

function windscreen(sk, s, sec) {
  const screen = trapezoid(s.roofFrontH - 22, sec.roof - 52, s.cowlH + 18, sec.belt - 78, 55);
  sk.defineClip('screen', screen);
  sk.shape(screen, { fill: MATERIAL.glass, stroke: null });
  headrests(sk, s, [-0.21 * s.W, 0.21 * s.W], 'screen');
  // Right-hand drive: the wheel shows on the viewer's left.
  sk.circle(-0.21 * s.W, s.cowlH + 50, 178, {
    stroke: MATERIAL.glassDeep,
    width: Math.max(LINE, sk.view.len(30)),
    clip: 'screen',
  });
  sk.shape(
    [
      pt(-115, s.roofFrontH - 60, 20),
      pt(115, s.roofFrontH - 60, 20),
      pt(105, s.roofFrontH - 128, 24),
      pt(-105, s.roofFrontH - 128, 24),
    ],
    { fill: MATERIAL.glassDeep, stroke: null, clip: 'screen' },
  );
  // Wipers park towards the passenger side on a right-hand-drive car.
  const baseY = s.cowlH + 34;
  const wiper = { stroke: MATERIAL.glassLine, width: LINE, clip: 'screen' };
  sk.line([pt(-(sec.belt - 170), baseY), pt(-(sec.belt - 170) + 0.36 * s.W, baseY + 64)], wiper);
  sk.line([pt(-30, baseY), pt(-30 + 0.33 * s.W, baseY + 58)], wiper);
  return screen;
}

function bonnet(sk, s, sec, paint) {
  const on = { stroke: paint.line, width: LINE_FINE };
  const edge = sec.hw - 50;
  sk.line(
    [
      pt(-edge, s.noseH - 30),
      pt(-(sec.hw - 210), s.noseH - 2, 200),
      pt(0, s.noseH + 8, 2000),
      pt(sec.hw - 210, s.noseH - 2, 200),
      pt(edge, s.noseH - 30),
    ],
    on,
  );
  for (const side of [-1, 1]) {
    sk.line([pt(side * edge, s.noseH - 30), pt(side * (sec.belt - 40), s.cowlH + 6)], on);
    sk.line([pt(side * 0.2 * s.W, s.noseH + 6), pt(side * 0.25 * s.W, s.cowlH + 12)], {
      ...on,
      opacity: 0.6,
    });
  }
}

export function modernFascia(sk, s, sec, paint) {
  const edge = { stroke: paint.dark ? paint.line : INK, width: LINE_FINE };
  const top = s.noseH - LAMP_TOP;
  const bottom = s.noseH - LAMP_BOTTOM;
  const inner = sec.hw * 0.54;
  const outer = sec.hw - 34;
  for (const side of [-1, 1]) {
    const X = (x) => side * x;
    sk.shape(
      [
        pt(X(inner), bottom + 12, 16),
        pt(X(inner - 14), top - 20, 16),
        pt(X(outer - 60), top, 40),
        pt(X(outer), top - 46, 30),
        pt(X(outer - 6), bottom, 24),
      ],
      { fill: MATERIAL.lampClear, ...edge },
    );
    sk.circle(X(inner + 0.42 * (outer - inner)), top - 62, 32, {
      fill: MATERIAL.lampLens,
      stroke: INK,
      width: LINE_FINE,
    });
    const fog = FOG_LAMP_AT * s.W;
    sk.shape(
      [
        pt(X(fog - 70), s.chinH + 150, 24),
        pt(X(fog + 70), s.chinH + 150, 24),
        pt(X(fog + 70), s.chinH + 66, 24),
        pt(X(fog - 70), s.chinH + 66, 24),
      ],
      {
        fill: MATERIAL.void,
        ...edge,
      },
    );
    sk.circle(X(fog), s.chinH + 108, 28, {
      fill: MATERIAL.lampClear,
      stroke: INK,
      width: LINE_FINE,
    });
  }

  const tall = s.body === 'suv' || s.body === 'pickup';
  const slim = s.fuel === 'hybrid' || s.body === 'convertible';
  const grilleTop = top - 12;
  const grilleBottom = s.noseH - (tall ? 300 : slim ? 110 : 185);
  const grille = trapezoid(grilleTop, inner - 36, grilleBottom, inner - 70, 26);
  sk.defineClip('grille', grille);
  sk.shape(grille, { fill: MATERIAL.void, ...edge });
  slats(sk, grilleTop, grilleBottom, () => inner, tall ? 5 : slim ? 1 : 3, 'grille');

  const intakeTop = s.bumperH - 85;
  const intake = trapezoid(intakeTop, 0.3 * s.W, s.chinH + 44, 0.25 * s.W, 30);
  sk.defineClip('intake', intake);
  sk.shape(intake, { fill: MATERIAL.void, ...edge });
  slats(sk, intakeTop, s.chinH + 44, () => 0.3 * s.W, 2, 'intake');
  blankPlate(sk, 0, s.bumperH + 6);
}

// Older designs: rectangular lamps, a slatted grille between them and a separate bumper bar.
function classicFascia(sk, s, sec) {
  const top = s.noseH - 38;
  const bottom = s.noseH - 200;
  for (const side of [-1, 1]) {
    const X = (x) => side * x;
    sk.shape(
      [
        pt(X(sec.hw - 310), top, 14),
        pt(X(sec.hw - 50), top, 14),
        pt(X(sec.hw - 50), bottom, 14),
        pt(X(sec.hw - 310), bottom, 14),
      ],
      {
        fill: MATERIAL.lampClear,
        stroke: INK,
        width: LINE_FINE,
      },
    );
    sk.circle(X(sec.hw - 180), (top + bottom) / 2, 56, {
      fill: MATERIAL.lampLens,
      stroke: INK,
      width: LINE_FINE,
    });
  }
  const grille = trapezoid(top - 6, sec.hw - 340, bottom, sec.hw - 340, 12);
  sk.defineClip('grille', grille);
  sk.shape(grille, { fill: MATERIAL.void, stroke: INK, width: LINE_FINE });
  slats(sk, top - 6, bottom, () => sec.hw, 4, 'grille');

  const barTop = s.chinH + 230;
  sk.shape(
    [
      pt(-(sec.hw + 14), barTop, 44),
      pt(sec.hw + 14, barTop, 44),
      pt(sec.hw + 14, s.chinH - 6, 44),
      pt(-(sec.hw + 14), s.chinH - 6, 44),
    ],
    {
      fill: MATERIAL.trim,
      stroke: INK,
      width: LINE,
    },
  );
  for (const side of [-1, 1]) {
    const x = side * (sec.hw - 150);
    sk.shape(
      [
        pt(x - 80, barTop - 50, 10),
        pt(x + 80, barTop - 50, 10),
        pt(x + 80, barTop - 110, 10),
        pt(x - 80, barTop - 110, 10),
      ],
      {
        fill: MATERIAL.lampAmber,
        stroke: INK,
        width: LINE_FINE,
      },
    );
  }
  blankPlate(sk, 0, s.chinH + 112);
}

function anchors(s, sec) {
  return {
    // The plain corner of the bumper, outboard of the fog lamp and below the headlamp.
    front_bumper: pt(-0.43 * s.W, (s.chinH + s.noseH - LAMP_BOTTOM) / 2),
    front_bumper_lip: pt(0.17 * s.W, s.chinH + 26),
    bonnet: pt(0.14 * s.W, (s.noseH + s.cowlH) / 2 + 10),
    windscreen: pt(0.06 * s.W, (s.cowlH + s.roofFrontH) / 2 + 20),
    // Upper passenger-side corner, beyond the reach of the wipers.
    windscreen_edge: pt(sec.roof * 0.82, s.roofFrontH - 74),
    windscreen_corner: pt(sec.belt - 250, s.cowlH + 96),
    skid_plate: pt(0, s.chinH - 55),
  };
}

/** Draws the front elevation into `sk` and returns named anchor points (mm). */
export function drawRoofedFront(sk, s, paint) {
  const sec = section(s);
  const outline = bodyOutline(s, sec, s.chinH);
  const classic = s.era === 'classic';

  tyres(sk, s, sec, Math.min(2 * s.R, s.chinH + 120));
  underbody(sk, s, sec);
  mirrors(sk, s, sec, paint, 'shell');
  sk.defineClip('body', outline);
  sk.shape(outline, { fill: paint.base, stroke: null });
  sk.shape([pt(-s.W, -200), pt(s.W, -200), pt(s.W, s.sillTop), pt(-s.W, s.sillTop)], {
    fill: s.cladding && !classic ? MATERIAL.trim : paint.shade,
    stroke: null,
    clip: 'body',
  });
  const screen = windscreen(sk, s, sec);
  bonnet(sk, s, sec, paint);
  if (!classic) modernFascia(sk, s, sec, paint);
  sk.shape(screen, { stroke: paint.dark ? paint.line : INK, width: LINE });
  sk.shape(outline, { stroke: INK, width: LINE });
  if (classic) classicFascia(sk, s, sec);
  if (s.roofRails) {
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
          stroke: INK,
          width: LINE_FINE,
        },
      );
    }
  }
  return anchors(s, sec);
}
