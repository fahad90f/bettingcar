// Boot plate: the luggage space seen from behind with the lid or tailgate
// raised and the floor board lifted to show the spare wheel and tool kit.
// Model space is the rear elevation's: x from the centre line, y above ground.

import { pt } from '../lib/geom.js';
import { CHARCOAL, DAYLIGHT } from '../lib/interior.js';
import { groundShadow, plate } from '../lib/plate.js';
import { Sketch } from '../lib/sketch.js';
import { INK, LINE, LINE_FINE, MATERIAL, paintSet } from '../lib/style.js';
import {
  bodyOutline,
  headrests,
  mirrors,
  section,
  trapezoid,
  tyres,
} from '../vehicle/ends/common.js';
import {
  bumperFurniture,
  gateOutline,
  rearLamps,
  rearLayout,
  rearUnderbody,
} from '../vehicle/ends/rear.js';
import { endFrame } from './ends.js';
import { toFractions } from './side.js';

const CARPET = '#3B4142';

function interiorOfBoot(sk, s, g, half) {
  const floorFar = g.gateFoot + 250;
  const wallTop = g.deck ? g.gateTop - 30 : s.beltF + 40;
  const inside = { stroke: INK, width: LINE_FINE, clip: 'boot' };
  if (!g.deck) {
    // Through the cabin to the windscreen, over the rear seat backs.
    sk.shape(trapezoid(s.H - 150, half * 0.62, wallTop, half * 0.8, 40), {
      fill: DAYLIGHT,
      ...inside,
    });
    headrests(sk, s, [-0.2 * s.W, 0.2 * s.W], 'boot', 30);
  }
  sk.shape(trapezoid(wallTop, half - 110, floorFar, half - 150), {
    fill: CHARCOAL.light,
    ...inside,
  });
  sk.shape(trapezoid(floorFar, half - 150, g.gateFoot - 20, half + 20), {
    fill: CARPET,
    ...inside,
  });
  // Floor board lifted and propped against the seat backs.
  sk.shape(trapezoid(floorFar + 170, half - 270, floorFar + 10, half - 220, 16), {
    fill: CHARCOAL.base,
    ...inside,
  });

  const well = trapezoid(floorFar - 16, half - 215, g.gateFoot + 44, half - 110, 44);
  sk.shape(well, { fill: MATERIAL.void, ...inside });
  const wheel = pt(-0.2 * half, (floorFar + g.gateFoot) / 2 + 16);
  sk.ellipse(wheel.x, wheel.y, 262, 82, { fill: MATERIAL.tyre, ...inside });
  sk.ellipse(wheel.x, wheel.y, 168, 52, { fill: MATERIAL.alloyShade, ...inside });
  sk.ellipse(wheel.x, wheel.y, 52, 17, { fill: MATERIAL.alloyDark, ...inside });

  // Tool tray beside the wheel: jack, wheel brace and one empty recess.
  const tray = pt(0.52 * half, wheel.y + 6);
  sk.shape(
    trapezoid(tray.y + 62, 150, tray.y - 62, 170, 14).map((p) => pt(p.x + tray.x, p.y, p.r)),
    { fill: CARPET, ...inside },
  );
  sk.shape(
    [
      pt(tray.x - 120, tray.y + 4),
      pt(tray.x - 70, tray.y + 38, 8),
      pt(tray.x - 20, tray.y + 4),
      pt(tray.x - 70, tray.y - 30, 8),
    ],
    {
      fill: MATERIAL.alloyDark,
      ...inside,
    },
  );
  sk.line(
    [pt(tray.x + 10, tray.y + 34), pt(tray.x + 120, tray.y + 34, 14), pt(tray.x + 130, tray.y + 6)],
    { stroke: MATERIAL.alloyShade, width: LINE + 1, clip: 'boot' },
  );
  sk.box(tray.x + 66, tray.y - 26, 120, 26, 10, {
    stroke: MATERIAL.glassLine,
    width: LINE_FINE,
    dash: '7 6',
    clip: 'boot',
  });
  return {
    tool_kit: pt(tray.x + 10, tray.y),
    spare_wheel: wheel,
    boot_floor: pt(0, floorFar - 30),
  };
}

function raisedLid(sk, s, sec, g, paint) {
  const strut = { fill: MATERIAL.alloyShade, bore: 20 };
  if (g.deck) {
    for (const side of [-1, 1]) {
      sk.tube(
        [
          pt(side * (g.gateHalf - 16), g.gateTop - 70),
          pt(side * (g.gateHalf - 70), g.gateTop + 250),
        ],
        strut,
      );
    }
    const lid = trapezoid(g.gateTop + 540, g.gateHalf, g.gateTop + 26, g.gateHalf - 34, 60);
    sk.shape(lid, { fill: paint.shade, stroke: INK, width: LINE });
    sk.shape(trapezoid(g.gateTop + 480, g.gateHalf - 70, g.gateTop + 90, g.gateHalf - 100, 44), {
      fill: CHARCOAL.base,
      stroke: INK,
      width: LINE_FINE,
    });
    sk.box(0, g.gateTop + 506, 90, 30, 8, {
      fill: MATERIAL.alloyShade,
      stroke: INK,
      width: LINE_FINE,
    });
    return;
  }
  for (const side of [-1, 1]) {
    sk.tube([pt(side * (sec.roof - 50), s.H - 190), pt(side * (sec.roof - 10), s.H + 110)], strut);
  }
  const gate = trapezoid(s.H + 210, sec.roof + 70, s.H - 14, sec.roof - 20, 44);
  sk.shape(gate, { fill: CHARCOAL.base, stroke: INK, width: LINE });
  sk.shape(trapezoid(s.H + 120, sec.roof - 30, s.H + 10, sec.roof - 80, 30), {
    fill: MATERIAL.glass,
    stroke: INK,
    width: LINE_FINE,
  });
}

/** Draws the open boot into `sk` and returns named anchor points (mm). */
export function drawBoot(sk, { spec: s, paint }) {
  if (s.body === 'pickup')
    throw new Error('A pickup has a load bed, not a boot: no boot plate is drawn for it');
  const sec = section(s);
  const g = rearLayout(s, sec);
  const outline = bodyOutline(s, sec, g.bottom);

  tyres(sk, s, sec, Math.min(2 * s.R, g.bottom + 120));
  rearUnderbody(sk, s, sec, g);
  mirrors(sk, s, sec, paint, 'glass');
  sk.defineClip('body', outline);
  sk.shape(outline, { fill: paint.base, stroke: null });
  sk.shape([pt(-s.W, -200), pt(s.W, -200), pt(s.W, s.sillTop), pt(-s.W, s.sillTop)], {
    fill: s.cladding && s.era !== 'classic' ? MATERIAL.trim : paint.shade,
    stroke: null,
    clip: 'body',
  });
  rearLamps(sk, s, sec, g, paint);
  bumperFurniture(sk, s, sec, g, paint);

  const aperture = g.deck
    ? [
        pt(-g.gateHalf, g.gateTop + 4, 30),
        pt(g.gateHalf, g.gateTop + 4, 30),
        pt(g.gateHalf, g.gateFoot, 70),
        pt(-g.gateHalf, g.gateFoot, 70),
      ]
    : gateOutline(s, sec, g);
  sk.defineClip('boot', aperture);
  sk.shape(aperture, { fill: '#2B3031', stroke: null });
  const anchors = interiorOfBoot(sk, s, g, g.gateHalf);
  sk.shape(aperture, { stroke: MATERIAL.rubber, width: Math.max(LINE, sk.view.len(22)) });
  sk.shape(aperture, { stroke: INK, width: LINE_FINE });
  sk.shape(outline, { stroke: INK, width: LINE });
  raisedLid(sk, s, sec, g, paint);
  return anchors;
}

export function bootPlate({ spec, paint }) {
  const view = endFrame(spec, 0.4, 70);
  const sk = new Sketch(view, 'boot');
  const anchors = drawBoot(sk, { spec, paint: paintSet(paint) });
  const reach = (spec.W / 2 + 40) * view.scale;
  const shadow = groundShadow(view.x(0) - reach, view.x(0) + reach, view.y(0));
  const label = spec.tail.kind === 'deck' ? 'Boot, lid raised' : 'Boot, tailgate raised';
  return {
    svg: plate({ content: shadow + sk.toString(), label }),
    anchors: toFractions(anchors, view),
  };
}
