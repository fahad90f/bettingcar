// Side elevation of a double-cab pickup: a four-door cab on a ladder frame with
// a separate load bed behind it.

import { lerp, pt } from '../../lib/geom.js';
import { INK, LINE, LINE_FINE, MATERIAL } from '../../lib/style.js';
import {
  DRIVER_SIDE,
  NOSE_X,
  archOpening,
  bonnetAt,
  cabinSilhouettes,
  doorHandle,
  doorMirror,
  frontEnd,
  frontPanelLines,
  fuelDoor,
  glassStrip,
  headlamp,
  lowerBody,
  screenGeometry,
  screenSliver,
  sideShown,
  sideStep,
  wheelHousings,
  wheels,
} from './common.js';

const CAB_BED_GAP = 30;

function layout(s) {
  const screen = screenGeometry(s);
  const cabEnd = s.xr - 0.208 * s.wb;
  const bedTop = s.beltR + 20;
  return {
    screen,
    cabEnd,
    bedTop,
    bedFront: cabEnd + CAB_BED_GAP,
    bedEnd: s.L - 95,
    bedSill: s.sillTop,
    peakX: Math.max(s.peakX, screen.roofFrontX + 480),
    rearDoorX: cabEnd - 75,
    frontDoorSillX: s.xf + s.Ra + 85,
    belt: (x) => lerp(s.beltF, s.beltR, (x - screen.aBaseX) / (cabEnd - screen.aBaseX)),
  };
}

function outline(s, g) {
  const P = (x, y, r = 0) => pt(x, y, r * s.radius);
  const stepX = g.cabEnd + CAB_BED_GAP / 2;
  return [
    ...frontEnd(s),
    P(g.screen.roofFrontX, s.roofFrontH, 1000),
    P(g.peakX, s.H, 2500),
    P(g.cabEnd - 170, s.H - 10, 2000),
    P(g.cabEnd - 6, s.H - 22, 150),
    P(g.cabEnd, g.bedTop),
    P(g.bedEnd - 30, g.bedTop - 6, 30),
    P(g.bedEnd, g.bedTop - 44, 20),
    P(g.bedEnd, g.bedSill + 90, 24),
    P(g.bedEnd - 150, g.bedSill + 20, 40),
    ...archOpening(s, s.xr, g.bedSill + 20, g.bedSill),
    P(stepX, g.bedSill),
    P(stepX, s.gc),
    ...archOpening(s, s.xf, s.gc, s.chinH),
  ];
}

// What shows beneath the body of a ladder-frame truck: frame rail, spare wheel, mud flaps.
function chassis(sk, s, g) {
  const dark = { fill: MATERIAL.void, stroke: null };
  const railY = s.gc - 130;
  sk.shape(
    [pt(s.xf, railY), pt(g.cabEnd, railY), pt(g.cabEnd, s.gc + 40), pt(s.xf, s.gc + 40)],
    dark,
  );
  sk.shape(
    [
      pt(g.cabEnd - 40, railY),
      pt(s.xr, railY),
      pt(s.xr, g.bedSill + 30),
      pt(g.cabEnd - 40, g.bedSill + 30),
    ],
    dark,
  );
  sk.shape(
    [
      pt(s.xr + s.Ra, g.bedSill - 190, 40),
      pt(g.bedEnd - 190, g.bedSill - 190, 60),
      pt(g.bedEnd - 170, g.bedSill + 30),
      pt(s.xr + s.Ra, g.bedSill + 30),
    ],
    dark,
  );
}

function mudFlaps(sk, s, g) {
  const flap = { fill: MATERIAL.rubber, stroke: INK, width: LINE_FINE };
  const rearX = s.xr + s.Ra - 26;
  sk.shape(
    [
      pt(rearX, g.bedSill + 40),
      pt(rearX + 62, g.bedSill + 40),
      pt(rearX + 62, s.R - 60, 8),
      pt(rearX, s.R - 60, 8),
    ],
    flap,
  );
  const frontX = s.xf + s.Ra - 34;
  sk.shape(
    [
      pt(frontX, s.gc + 30),
      pt(frontX + 54, s.gc + 30),
      pt(frontX + 54, s.R - 60, 8),
      pt(frontX, s.R - 60, 8),
    ],
    flap,
  );
}

function rearBumper(sk, s, g) {
  sk.shape(
    [
      pt(g.bedEnd - 70, g.bedSill + 100, 20),
      pt(s.L, g.bedSill + 100, 34),
      pt(s.L, g.bedSill - 60, 44),
      pt(g.bedEnd - 110, g.bedSill - 84, 30),
      pt(g.bedEnd - 150, g.bedSill + 20, 20),
    ],
    { fill: MATERIAL.alloyShade, stroke: INK, width: LINE },
  );
}

function cabGlass(sk, s, g, paint) {
  const topFrontY = s.roofFrontH - s.roofRail + 2;
  const dlo = [
    pt(g.screen.aBaseX, s.beltF, 28),
    pt(g.screen.onA(topFrontY), topFrontY, 130),
    pt(g.peakX, s.H - s.roofRail - 6, 2500),
    pt(g.cabEnd - 195, s.H - s.roofRail - 16, 110),
    pt(g.cabEnd - 170, s.beltR, 36),
  ];
  sk.defineClip('dlo', dlo);
  sk.shape(dlo, { fill: MATERIAL.glass, stroke: null });
  cabinSilhouettes(sk, {
    headrests: [s.bPillarX - 150, g.rearDoorX - 250],
    wheelX: g.screen.aBaseX + 300,
    belt: s.beltF,
  });
  sk.shape(
    [
      pt(g.screen.aBaseX - 20, s.beltF - 10),
      pt(g.screen.aBaseX + 170, s.beltF - 10),
      pt(g.screen.onA(s.beltF + 120), s.beltF + 120),
    ],
    { fill: MATERIAL.void, stroke: null, clip: 'dlo' },
  );
  glassStrip(sk, s, s.bPillarX, 100, MATERIAL.void);
  sk.shape(dlo, { stroke: paint.dark ? paint.line : INK, width: LINE });
}

function panelLines(sk, s, g, paint, lamp) {
  const on = { stroke: paint.line, width: LINE_FINE };
  frontPanelLines(sk, s, paint, lamp, g.screen.aBaseX);
  const doorFoot = s.sillTop + 6;
  sk.line(
    [
      pt(g.screen.aBaseX - 78, s.beltF - 4),
      pt(g.frontDoorSillX - 18, s.beltF - 300, 220),
      pt(g.frontDoorSillX, doorFoot),
    ],
    on,
  );
  sk.line([pt(s.bPillarX, g.belt(s.bPillarX)), pt(s.bPillarX, doorFoot)], on);
  sk.line(
    [
      pt(g.rearDoorX, g.belt(g.rearDoorX)),
      pt(g.rearDoorX, doorFoot + 90, 90),
      pt(g.rearDoorX - 110, doorFoot),
    ],
    on,
  );
  sk.line([pt(g.frontDoorSillX, doorFoot), pt(g.rearDoorX - 110, doorFoot)], on);
  sk.line([pt(lamp.tip.x + 60, lamp.tip.y - 8), pt(g.cabEnd - 20, g.belt(g.cabEnd) - 96)], {
    ...on,
    opacity: 0.75,
  });

  // The gap between cab and bed, then the bed's rail and tailgate seams.
  sk.shape(
    [
      pt(g.cabEnd, g.bedTop - 4),
      pt(g.bedFront, g.bedTop - 4),
      pt(g.bedFront, g.bedSill - 20),
      pt(g.cabEnd, g.bedSill - 20),
    ],
    { fill: MATERIAL.void, stroke: INK, width: LINE_FINE },
  );
  sk.line([pt(g.bedFront, g.bedTop - 78), pt(g.bedEnd - 62, g.bedTop - 78)], on);
  sk.line([pt(g.bedEnd - 62, g.bedTop - 6), pt(g.bedEnd - 62, g.bedSill + 96)], on);
  sk.line([pt(g.bedFront, g.belt(g.cabEnd) - 96), pt(g.bedEnd - 130, g.belt(g.cabEnd) - 96)], {
    ...on,
    opacity: 0.75,
  });
}

function fittings(sk, s, g, paint) {
  const handleY = (x) => g.belt(x) - 102;
  doorHandle(sk, s.bPillarX - 190, handleY(s.bPillarX - 190), paint, {
    lock: sideShown(sk) === DRIVER_SIDE,
  });
  doorHandle(sk, g.rearDoorX - 180, handleY(g.rearDoorX - 180), paint);
  doorMirror(sk, g.screen.aBaseX + 40, s.beltF - 20, paint);
  fuelDoor(sk, s.xr - 0.72 * s.Ra, g.bedTop - 300, paint);
  sk.shape(
    [
      pt(g.bedEnd - 118, g.bedTop - 100, 14),
      pt(g.bedEnd + 40, g.bedTop - 100, 14),
      pt(g.bedEnd + 40, g.bedTop - 400, 14),
      pt(g.bedEnd - 118, g.bedTop - 400, 14),
    ],
    { fill: MATERIAL.lampRed, stroke: INK, width: LINE_FINE, clip: 'body' },
  );
  sideStep(sk, s, g.cabEnd - 60);
}

function anchors(s, g) {
  const doorMidY = (s.beltF + s.sillTop) / 2;
  const archTop = s.R + s.Ra;
  // Clear of any cladding, on the painted panel above the arch.
  const archClear = s.cladding ? s.cladding + 46 : 30;
  const bonnetX = lerp(NOSE_X, s.cowlX, 0.5);
  return {
    front_bumper: pt(70, s.bumperH + 30),
    front_bumper_lip: pt(120, s.chinH + 45),
    front_wing: pt(s.xf + 0.15 * s.Ra, archTop + 0.5 * (s.beltF - archTop)),
    front_door: pt((g.frontDoorSillX + s.bPillarX) / 2, doorMidY),
    rear_door: pt((s.bPillarX + g.rearDoorX) / 2, doorMidY),
    rear_quarter: pt(s.xr + 0.5 * s.Ra, archTop + 0.5 * (g.bedTop - archTop)),
    rear_arch: pt(s.xr, archTop + archClear),
    front_arch: pt(s.xf, archTop + archClear),
    sill: pt((s.xf + g.cabEnd) / 2, s.gc + 0.5 * (s.sillTop - s.gc)),
    front_wheel: pt(s.xf, s.R),
    rear_wheel: pt(s.xr, s.R),
    bonnet: pt(bonnetX, bonnetAt(s, bonnetX) - 30),
    roof: pt(g.peakX, s.H - 26),
    rear_bumper: pt(s.L - 50, g.bedSill + 20),
    load_bed: pt((g.bedFront + g.bedEnd) / 2, g.bedTop - 36),
    body: pt(s.bPillarX, doorMidY + 40),
    door_seal: pt(s.bPillarX - 430, g.belt(s.bPillarX - 430) - 2),
    cabin_floor_rear: pt(g.cabEnd - 420, s.sillTop + 190),
  };
}

/** Draws the side elevation into `sk` and returns named anchor points (mm). */
export function drawPickupSide(sk, s, paint) {
  const g = layout(s);
  const body = outline(s, g);

  wheelHousings(sk, s);
  chassis(sk, s, g);
  sk.defineClip('body', body);
  sk.shape(body, { fill: paint.base, stroke: null });
  lowerBody(sk, s, paint, paint.shade);
  screenSliver(sk, s, g.screen);
  const lamp = headlamp(sk, s, paint);
  cabGlass(sk, s, g, paint);
  panelLines(sk, s, g, paint, lamp);
  sk.shape(body, { stroke: INK, width: LINE });
  rearBumper(sk, s, g);
  fittings(sk, s, g, paint);
  mudFlaps(sk, s, g);
  wheels(sk, s);
  return anchors(s, g);
}
