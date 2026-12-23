// Side elevation of closed-roof bodies: saloons (boot deck) and two-box cars
// (hatchbacks, crossovers, SUVs). The tail geometry is the only structural
// difference; everything else is proportion, taken from the spec.

import { lerp, pt, rad } from '../../lib/geom.js';
import { INK, LINE, LINE_FINE, MATERIAL } from '../../lib/style.js';
import {
  DRIVER_SIDE,
  NOSE_X,
  archLips,
  aroundAxle,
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
  underside,
  wheelHousings,
  wheels,
} from './common.js';

/** Resolves the points every later step refers to. */
function layout(s) {
  const screen = screenGeometry(s);
  const { roofFrontX, onA, aBaseX } = screen;
  const deck = s.tail.kind === 'deck';

  // Rear glass (saloon) or tailgate glass (two-box): top and foot of its centre line.
  let glassTop;
  let glassFoot;
  if (deck) {
    const footX = s.L - s.tail.deckLen - 45;
    const topY = s.H - 48;
    const footY = s.tail.deckH + 6;
    glassFoot = pt(footX, footY);
    glassTop = pt(footX - (topY - footY) / Math.tan(rad(s.tail.rake)), topY);
  } else {
    glassTop = pt(s.L - s.tail.roofEnd, s.H - s.tail.roofEndDrop);
    glassFoot = pt(s.L - s.tail.breakBack, s.tail.breakH);
  }
  const rearSin = Math.sin(Math.atan2(glassTop.y - glassFoot.y, glassFoot.x - glassTop.x));

  const dloRear = deck
    ? {
        top: pt(glassTop.x - 30, glassTop.y - s.roofRail - 4),
        foot: pt(glassFoot.x - 140 / rearSin, s.beltR),
      }
    : {
        top: pt(glassTop.x - 105 / rearSin, glassTop.y - s.roofRail + 6),
        foot: pt(glassFoot.x - 130 / rearSin - 40, s.beltR),
      };
  return {
    k: s.radius,
    deck,
    screen,
    roofFrontX,
    // Keep the roof's high point clear of the header so the roofline stays one sweep.
    peakX: Math.max(s.peakX, roofFrontX + 480),
    hbR: s.chinH + 70,
    glassTop,
    glassFoot,
    rearSin,
    onA,
    dloRear,
    aBaseX,
    rearDoorX: s.xr - 0.035 * s.wb,
    frontDoorSillX: s.xf + s.Ra + 85,
    doorArchR: s.Ra + (s.cladding > 0 ? s.cladding + 28 : 75),
    belt: (x) => lerp(s.beltF, s.beltR, (x - aBaseX) / (dloRear.foot.x - aBaseX)),
  };
}

function roofAndTail(s, g) {
  const P = (x, y, r = 0) => pt(x, y, r * g.k);
  const header = [P(g.roofFrontX, s.roofFrontH, 1000), P(g.peakX, s.H, 2500)];
  const exit = [P(s.L - 45, g.hbR + 105, 90), P(s.L - 210, g.hbR + 22, 90)];
  if (g.deck) {
    const deckH = s.tail.deckH;
    return [
      ...header,
      P(lerp(g.peakX, g.glassTop.x, 0.6), s.H - 12, 2500),
      P(g.glassTop.x, g.glassTop.y, 1400),
      P(g.glassFoot.x, g.glassFoot.y, 120),
      P(s.L - 45, deckH - 4, 18),
      P(s.L - 62, deckH - 70, 40),
      P(s.L - 34, 0.615 * s.H, 90),
      P(s.L, 0.44 * s.H, 130),
      ...exit,
    ];
  }
  return [
    ...header,
    P(lerp(g.peakX, g.glassTop.x, 0.55), s.H - s.tail.roofEndDrop * 0.3, 2400),
    P(g.glassTop.x, g.glassTop.y, 40),
    P(g.glassFoot.x, g.glassFoot.y, 110),
    P(s.L - 14, s.tail.breakH - 0.11 * s.H, 90),
    P(s.L, 0.4 * s.H, 130),
    ...exit,
  ];
}

function sideGlass(sk, s, g, paint) {
  const P = (x, y, r = 0) => pt(x, y, r * g.k);
  const topFrontY = s.roofFrontH - s.roofRail + 2;
  const dlo = [
    P(g.aBaseX, s.beltF, 28),
    P(g.onA(topFrontY), topFrontY, 130),
    P(g.peakX, s.H - s.roofRail - 6, 2500),
    P(g.dloRear.top.x, g.dloRear.top.y, g.deck ? 400 : 90),
    ...(g.deck ? [P(g.dloRear.foot.x + 95, s.beltR + 62, 42)] : []),
    P(g.dloRear.foot.x, g.dloRear.foot.y, 36),
  ];
  sk.defineClip('dlo', dlo);
  sk.shape(dlo, { fill: MATERIAL.glass, stroke: null });
  cabinSilhouettes(sk, {
    headrests: [s.bPillarX - 150, g.rearDoorX - 300],
    wheelX: g.aBaseX + 300,
    belt: s.beltF,
  });

  // Mirror sail at the foot of the A-pillar.
  sk.shape(
    [
      pt(g.aBaseX - 20, s.beltF - 10),
      pt(g.aBaseX + 170, s.beltF - 10),
      pt(g.onA(s.beltF + 120), s.beltF + 120),
    ],
    {
      fill: MATERIAL.void,
      stroke: null,
      clip: 'dlo',
    },
  );
  const classic = s.era === 'classic';
  glassStrip(sk, s, s.bPillarX, classic ? 70 : 96, classic ? paint.base : MATERIAL.void);
  if (g.dloRear.foot.x - g.rearDoorX > 160) {
    const width = { sedan: 44, hatchback: 64, crossover: 84, suv: 112 }[s.body] ?? 64;
    const blackout = s.body === 'sedan' && !classic;
    glassStrip(sk, s, g.rearDoorX - width / 2 + 10, width, blackout ? MATERIAL.void : paint.base);
  }
  sk.shape(dlo, { stroke: paint.dark ? paint.line : INK, width: LINE });
}

function screens(sk, s, g) {
  screenSliver(sk, s, g.screen);
  const base = 58 / g.rearSin;
  const top = 30 / g.rearSin;
  sk.shape(
    [
      pt(g.glassTop.x + 14, g.glassTop.y - 6),
      pt(g.glassFoot.x + 6, g.glassFoot.y + 10),
      pt(g.glassFoot.x - base, g.glassFoot.y + 16),
      pt(g.glassTop.x - top, g.glassTop.y - 14),
    ],
    { fill: MATERIAL.glass, stroke: INK, width: LINE_FINE, clip: 'body' },
  );
}

function tailLamp(sk, s, g, paint) {
  const P = (x, y, r = 0) => pt(x, y, r * g.k);
  const edge = { stroke: paint.dark ? paint.line : INK, width: LINE_FINE, clip: 'body' };
  const top = g.deck ? s.tail.deckH - 30 : s.tail.breakH - 26;
  const reach = g.deck ? 0.42 * s.ro : Math.min(300, 0.36 * s.ro);
  const tip = pt(s.L - reach, top - 34);
  if (s.era === 'classic') {
    const x0 = s.L - 150;
    const band = (from, to, fill) =>
      sk.shape(
        [pt(x0, top - from), pt(s.L + 40, top - from), pt(s.L + 40, top - to), pt(x0, top - to)],
        { fill, ...edge },
      );
    band(0, 70, MATERIAL.lampAmber);
    band(70, 175, MATERIAL.lampRed);
    band(175, 230, MATERIAL.lampClear);
    return tip;
  }
  sk.shape(
    [
      P(s.L - 20, top + 6, 20),
      P(tip.x, tip.y, 12),
      P(s.L - reach * 0.62, top - 132, 30),
      P(s.L, top - 172, 30),
    ],
    {
      fill: MATERIAL.lampRed,
      ...edge,
    },
  );
  // Clear reversing-lamp strip inside the lens.
  sk.line([pt(s.L - reach * 0.56, top - 104), pt(s.L - 26, top - 138)], {
    stroke: MATERIAL.lampClear,
    width: Math.max(LINE_FINE, sk.view.len(24)),
    clip: 'body',
  });
  return tip;
}

// Bumper furniture: separate bars on older designs, an intake and a reflector on newer ones.
function bumpers(sk, s, g, paint) {
  const P = (x, y, r = 0) => pt(x, y, r * g.k);
  if (s.era === 'classic') {
    const bar = { fill: MATERIAL.trim, stroke: INK, width: LINE_FINE, clip: 'body' };
    const frontX = s.xf - s.Ra * 0.82;
    const rearX = s.xr + s.Ra * 0.86;
    sk.shape(
      [
        pt(-80, s.chinH - 60),
        pt(frontX, s.chinH - 60),
        pt(frontX, s.chinH + 230),
        pt(-80, s.chinH + 230),
      ],
      bar,
    );
    sk.shape(
      [
        pt(s.L + 80, g.hbR - 60),
        pt(rearX, g.hbR - 60),
        pt(rearX, g.hbR + 190),
        pt(s.L + 80, g.hbR + 190),
      ],
      bar,
    );
    return;
  }
  if (s.cladding) return;
  const edge = { stroke: paint.dark ? paint.line : INK, width: LINE_FINE, clip: 'body' };
  sk.shape(
    [
      P(12, s.chinH + 62, 18),
      P(150, s.chinH + 56, 18),
      P(164, s.chinH + 122, 20),
      P(6, s.chinH + 140, 18),
    ],
    {
      fill: MATERIAL.trim,
      ...edge,
    },
  );
  sk.shape(
    [
      P(s.L - 150, g.hbR + 148, 10),
      P(s.L - 4, g.hbR + 160, 10),
      P(s.L - 4, g.hbR + 196, 10),
      P(s.L - 150, g.hbR + 184, 10),
    ],
    {
      fill: MATERIAL.lampRed,
      ...edge,
    },
  );
}

function panelLines(sk, s, g, paint, lamp, tailTip) {
  const on = { stroke: paint.line, width: LINE_FINE };
  frontPanelLines(sk, s, paint, lamp, g.aBaseX);
  sk.line([aroundAxle(s, s.xr, s.Ra, 30), pt(tailTip.x + 40, tailTip.y - 96)], {
    ...on,
    clip: 'body',
  });

  // Door shuts. The rear door wraps the wheel arch before it meets the sill.
  const doorFoot = s.sillTop + 6;
  sk.line(
    [
      pt(g.aBaseX - 78, s.beltF - 4),
      pt(g.frontDoorSillX - 18, s.beltF - 300, 220),
      pt(g.frontDoorSillX, doorFoot),
    ],
    on,
  );
  sk.line([pt(s.bPillarX, g.belt(s.bPillarX)), pt(s.bPillarX, doorFoot)], on);
  const startDeg = (Math.acos((g.rearDoorX - s.xr) / g.doorArchR) * 180) / Math.PI;
  const endDeg = 180 - (Math.asin((doorFoot - s.R) / g.doorArchR) * 180) / Math.PI;
  const wrap = [];
  for (let a = startDeg; a < endDeg; a += 5) wrap.push(aroundAxle(s, s.xr, g.doorArchR, a));
  wrap.push(aroundAxle(s, s.xr, g.doorArchR, endDeg));
  sk.line([pt(g.rearDoorX, g.belt(g.rearDoorX)), ...wrap], on);
  sk.line([pt(g.frontDoorSillX, doorFoot), wrap.at(-1)], on);

  // Shoulder crease from lamp to lamp.
  sk.line([pt(lamp.tip.x + 60, lamp.tip.y - 8), pt(tailTip.x - 30, tailTip.y - 4)], {
    ...on,
    opacity: 0.75,
  });
  if (g.deck)
    sk.line([pt(g.glassFoot.x - 40, g.glassFoot.y - 2), pt(tailTip.x + 30, tailTip.y + 22)], on);
  if (!s.cladding) archLips(sk, s, paint);
}

function fittings(sk, s, g, paint) {
  const handleY = (x) => g.belt(x) - 102;
  doorHandle(sk, s.bPillarX - 190, handleY(s.bPillarX - 190), paint, {
    lock: sideShown(sk) === DRIVER_SIDE,
  });
  if (s.variant !== 'coupe') doorHandle(sk, g.rearDoorX - 185, handleY(g.rearDoorX - 185), paint);
  doorMirror(sk, g.aBaseX + 40, s.beltF - 20, paint);
  fuelDoor(sk, s.xr + 0.6 * s.Ra, s.R + s.Ra + 0.42 * (s.beltR - s.R - s.Ra), paint);

  const accessory = { stroke: INK, width: LINE_FINE };
  if (s.roofRails) {
    const x0 = g.roofFrontX + 260;
    const x1 = g.glassTop.x - 120;
    const y1 = g.glassTop.y + 34;
    sk.shape(
      [
        pt(x0, s.H - 10, 8),
        pt(x0 + 80, s.H + 30, 30),
        pt(x1 - 80, y1 + 18, 30),
        pt(x1, y1 - 14, 8),
      ],
      {
        fill: MATERIAL.alloyShade,
        ...accessory,
      },
    );
  }
  if (s.steps) sideStep(sk, s);
  if (s.era !== 'classic') {
    const finX = g.deck ? g.glassTop.x - 250 : g.glassTop.x - 380;
    const finY = g.deck ? s.H - 22 : s.H - s.tail.roofEndDrop * 0.42;
    sk.shape(
      [
        pt(finX - 80, finY - 6),
        pt(finX - 4, finY + 44, 22),
        pt(finX + 38, finY + 38, 10),
        pt(finX + 50, finY - 10),
      ],
      {
        fill: MATERIAL.trim,
        ...accessory,
      },
    );
  }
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
    rear_door: pt((s.bPillarX + g.rearDoorX) / 2 - 40, doorMidY),
    rear_quarter: pt(s.xr + 0.3 * s.Ra, archTop + 0.5 * (s.beltR - archTop)),
    rear_arch: pt(s.xr, archTop + archClear),
    front_arch: pt(s.xf, archTop + archClear),
    sill: pt((s.xf + s.xr) / 2, s.gc + 0.5 * (s.sillTop - s.gc)),
    front_wheel: pt(s.xf, s.R),
    rear_wheel: pt(s.xr, s.R),
    bonnet: pt(bonnetX, bonnetAt(s, bonnetX) - 30),
    roof: pt(g.peakX, s.H - 26),
    rear_bumper: pt(s.L - 70, 0.4 * s.H),
    body: pt(s.bPillarX, doorMidY + 40),
    door_seal: pt(s.bPillarX - 430, g.belt(s.bPillarX - 430) - 2),
    cabin_floor_rear: pt(s.xr - 0.2 * s.wb, s.sillTop + 190),
    third_row: pt(s.xr + 0.12 * s.ro, s.beltR + 120),
  };
}

/** Draws the side elevation into `sk` and returns named anchor points (mm). */
export function drawClosedSide(sk, s, paint) {
  const g = layout(s);
  const outline = [...frontEnd(s), ...roofAndTail(s, g), ...underside(s, g.hbR)];

  wheelHousings(sk, s);
  sk.defineClip('body', outline);
  sk.shape(outline, { fill: paint.base, stroke: null });
  lowerBody(sk, s, paint);
  screens(sk, s, g);
  const lamp = headlamp(sk, s, paint);
  const tailTip = tailLamp(sk, s, g, paint);
  bumpers(sk, s, g, paint);
  sideGlass(sk, s, g, paint);
  panelLines(sk, s, g, paint, lamp, tailTip);
  sk.shape(outline, { stroke: INK, width: LINE });
  fittings(sk, s, g, paint);
  wheels(sk, s);
  return anchors(s, g);
}
