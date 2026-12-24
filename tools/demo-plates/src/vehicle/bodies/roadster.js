// Side elevation of a two-seat convertible roadster: long bonnet, cabin set
// well back, short tail. Drawn roof-down by default; `roofUp` raises the
// fabric top for plates that need to show it.

import { lerp, pt } from '../../lib/geom.js';
import { INK, LINE, LINE_FINE, MATERIAL } from '../../lib/style.js';
import {
  DRIVER_SIDE,
  NOSE_X,
  archLips,
  aroundAxle,
  bonnetAt,
  doorHandle,
  doorMirror,
  frontEnd,
  frontPanelLines,
  fuelDoor,
  headlamp,
  lowerBody,
  screenGeometry,
  sideShown,
  underside,
  wheelHousings,
  wheels,
} from './common.js';

const FABRIC = '#2C2E2D';
const SEAT = '#323736';

function layout(s) {
  const screen = screenGeometry(s);
  return {
    screen,
    hbR: s.chinH + 70,
    doorFrontX: s.cowlX + 120,
    doorRearX: s.bPillarX,
    deckH: s.beltR + 22,
    header: pt(screen.roofFrontX + screen.sliver.top + 40, s.roofFrontH),
  };
}

function outline(s, g) {
  const P = (x, y, r = 0) => pt(x, y, r * s.radius);
  return [
    ...frontEnd(s),
    P(s.cowlX + 260, s.beltF + 6, 200),
    P(lerp(s.cowlX, g.doorRearX, 0.6), s.beltF - 14, 1500),
    P(g.doorRearX + 100, s.beltF + 25, 600),
    P(g.doorRearX + 330, g.deckH, 600),
    P(s.L - 420, g.deckH - 3, 900),
    P(s.L - 95, g.deckH - 53, 160),
    P(s.L - 8, 0.56 * s.H, 120),
    P(s.L, 0.42 * s.H, 120),
    P(s.L - 45, g.hbR + 105, 90),
    P(s.L - 210, g.hbR + 22, 90),
    ...underside(s, g.hbR),
  ];
}

function windscreen(sk, s, g, paint) {
  const { roofFrontX, sliver, pillar, aBaseX, onA } = g.screen;
  sk.shape(
    [
      pt(s.cowlX + 12, s.cowlH - 10),
      pt(roofFrontX - 6, s.roofFrontH),
      pt(roofFrontX + sliver.top, s.roofFrontH - 8),
      pt(s.cowlX + sliver.base, s.cowlH - 10),
    ],
    { fill: MATERIAL.glass, stroke: INK, width: LINE },
  );
  sk.shape(
    [
      pt(s.cowlX + sliver.base, s.cowlH - 10),
      pt(roofFrontX + sliver.top, s.roofFrontH - 8),
      pt(roofFrontX + sliver.top + 26, s.roofFrontH + 10, 22),
      pt(roofFrontX + sliver.top + pillar + 16, s.roofFrontH - 8, 26),
      pt(s.cowlX + sliver.base + pillar, s.cowlH - 10),
    ],
    { fill: paint.base, stroke: INK, width: LINE },
  );
  // Fixed quarter light between the pillar and the door glass channel.
  const topY = s.beltF + 190;
  sk.shape(
    [pt(aBaseX + 14, s.beltF + 6), pt(onA(topY) + 14, topY, 10), pt(onA(topY) + 14, s.beltF + 6)],
    {
      fill: MATERIAL.glass,
      stroke: INK,
      width: LINE_FINE,
    },
  );
}

// Everything that stands above the door line with the roof folded away.
function openCabin(sk, s, g) {
  const base = s.beltF;
  const seatX = g.doorRearX - 150;
  sk.ellipse(g.doorFrontX + 410, base + 10, 26, 180, {
    fill: MATERIAL.trim,
    stroke: INK,
    width: LINE_FINE,
    rotate: -24,
  });
  sk.shape(
    [
      pt(seatX - 110, base - 60),
      pt(seatX - 70, base + 190, 60),
      pt(seatX - 22, base + 296, 44),
      pt(seatX + 92, base + 288, 50),
      pt(seatX + 132, base + 110, 80),
      pt(seatX + 128, base - 60),
    ],
    { fill: SEAT, stroke: INK, width: LINE_FINE },
  );
  const hoopX = g.doorRearX + 150;
  sk.tube(
    [
      pt(hoopX - 58, base - 30),
      pt(hoopX - 52, base + 214, 54),
      pt(hoopX + 54, base + 214, 54),
      pt(hoopX + 62, base - 30),
    ],
    {
      fill: MATERIAL.alloyShade,
      bore: 30,
    },
  );
  // The folded soft top rests behind the roll hoops.
  const stackX = g.doorRearX + 250;
  sk.shape(
    [
      pt(stackX, base - 20),
      pt(stackX + 36, base + 96, 44),
      pt(stackX + 360, base + 100, 54),
      pt(stackX + 420, base - 20),
    ],
    {
      fill: FABRIC,
      stroke: INK,
      width: LINE_FINE,
    },
  );
  sk.line([pt(stackX + 50, base + 68), pt(stackX + 350, base + 72)], {
    stroke: MATERIAL.glassLine,
    width: LINE_FINE,
  });
}

function raisedTop(sk, s, g) {
  const rearFoot = pt(g.doorRearX + 640, g.deckH + 10);
  const top = [
    pt(g.header.x - 30, s.roofFrontH - 30),
    pt(g.header.x + 10, s.roofFrontH + 8, 30),
    pt(g.doorRearX - 60, s.H, 900),
    pt(g.doorRearX + 330, s.H - 110, 500),
    pt(rearFoot.x, rearFoot.y, 70),
    pt(g.doorRearX + 60, s.beltF + 10, 40),
    pt(g.screen.aBaseX + 210, s.beltF),
  ];
  sk.shape(top, { fill: FABRIC, stroke: INK, width: LINE });
  const glass = [
    pt(g.screen.onA(s.beltF + 190) + 34, s.beltF + 6),
    pt(g.screen.onA(s.roofFrontH - 60) + 40, s.roofFrontH - 60, 40),
    pt(g.doorRearX - 90, s.H - 52, 300),
    pt(g.doorRearX + 44, s.beltF + 250, 140),
    pt(g.doorRearX + 30, s.beltF + 6, 20),
  ];
  sk.shape(glass, { fill: MATERIAL.glass, stroke: INK, width: LINE });
  // Roof bows: the seams along which the fabric folds.
  const seam = { stroke: MATERIAL.glassLine, width: LINE_FINE };
  sk.line([pt(g.doorRearX + 70, s.H - 44), pt(g.doorRearX + 110, s.beltF + 40)], seam);
  sk.line([pt(g.doorRearX + 290, s.H - 132), pt(g.doorRearX + 330, s.beltF + 60)], seam);
}

function panelLines(sk, s, g, paint, lamp) {
  const on = { stroke: paint.line, width: LINE_FINE };
  frontPanelLines(sk, s, paint, lamp, g.screen.aBaseX);
  const doorFoot = s.sillTop + 6;
  sk.line(
    [
      pt(g.doorFrontX + 70, s.beltF - 2),
      pt(g.doorFrontX - 10, s.beltF - 250, 200),
      pt(g.doorFrontX, doorFoot),
    ],
    on,
  );
  sk.line(
    [
      pt(g.doorRearX + 24, s.beltF + 4),
      pt(g.doorRearX, s.beltF - 200, 150),
      pt(g.doorRearX - 34, doorFoot),
    ],
    on,
  );
  sk.line([pt(g.doorFrontX, doorFoot), pt(g.doorRearX - 34, doorFoot)], on);
  sk.line([aroundAxle(s, s.xr, s.Ra, 30), pt(s.L - 196, 0.52 * s.H)], { ...on, clip: 'body' });
  // Side repeater on the front wing.
  const vent = pt(s.xf + s.Ra + 120, s.beltF - 150);
  sk.shape(
    [
      pt(vent.x - 60, vent.y - 16, 16),
      pt(vent.x + 60, vent.y - 16, 16),
      pt(vent.x + 60, vent.y + 16, 16),
      pt(vent.x - 60, vent.y + 16, 16),
    ],
    {
      fill: MATERIAL.lampAmber,
      ...on,
    },
  );
  archLips(sk, s, paint);
}

function tailLamp(sk, s, g, paint) {
  const edge = { stroke: paint.dark ? paint.line : INK, width: LINE_FINE, clip: 'body' };
  sk.shape(
    [
      pt(s.L - 16, g.deckH - 110, 24),
      pt(s.L - 236, g.deckH - 96, 34),
      pt(s.L - 204, 0.52 * s.H, 44),
      pt(s.L, 0.5 * s.H, 30),
    ],
    { fill: MATERIAL.lampRed, ...edge },
  );
  sk.circle(s.L - 150, g.deckH - 168, 34, { fill: MATERIAL.lampClear, ...edge });
}

function anchors(s, g, roofUp) {
  const doorMidY = (s.beltF + s.sillTop) / 2;
  const archTop = s.R + s.Ra;
  const bonnetX = lerp(NOSE_X, s.cowlX, 0.5);
  const door = pt((g.doorFrontX + g.doorRearX) / 2, doorMidY);
  return {
    front_bumper: pt(70, s.bumperH + 30),
    front_bumper_lip: pt(120, s.chinH + 45),
    front_wing: pt(s.xf + 0.4 * s.Ra, archTop + 0.5 * (s.beltF - archTop)),
    front_door: door,
    rear_quarter: pt(s.xr + 0.3 * s.Ra, archTop + 0.5 * (g.deckH - archTop)),
    rear_arch: pt(s.xr, archTop + 30),
    front_arch: pt(s.xf, archTop + 30),
    sill: pt((s.xf + s.xr) / 2, s.gc + 0.5 * (s.sillTop - s.gc)),
    front_wheel: pt(s.xf, s.R),
    rear_wheel: pt(s.xr, s.R),
    bonnet: pt(bonnetX, bonnetAt(s, bonnetX) - 30),
    rear_bumper: pt(s.L - 70, 0.4 * s.H),
    body: door,
    door_seal: pt(door.x, s.beltF - 14),
    soft_top: roofUp ? pt(g.doorRearX + 300, s.beltF + 190) : pt(g.doorRearX + 460, s.beltF + 60),
    roof: roofUp ? pt(g.doorRearX - 60, s.H - 30) : pt(g.doorRearX + 460, s.beltF + 60),
  };
}

/** Draws the side elevation into `sk` and returns named anchor points (mm). */
export function drawRoadsterSide(sk, s, paint, { roofUp = false } = {}) {
  const g = layout(s);
  const body = outline(s, g);

  wheelHousings(sk, s);
  if (!roofUp) openCabin(sk, s, g);
  sk.defineClip('body', body);
  sk.shape(body, { fill: paint.base, stroke: null });
  lowerBody(sk, s, paint);
  const lamp = headlamp(sk, s, paint);
  tailLamp(sk, s, g, paint);
  panelLines(sk, s, g, paint, lamp);
  sk.shape(body, { stroke: INK, width: LINE });
  if (roofUp) raisedTop(sk, s, g);
  windscreen(sk, s, g, paint);
  doorHandle(sk, g.doorRearX - 200, s.beltF - 96, paint, {
    lock: sideShown(sk) === DRIVER_SIDE,
  });
  doorMirror(sk, g.screen.aBaseX + 60, s.beltF - 30, paint);
  fuelDoor(sk, s.xr + 40, s.R + s.Ra + 0.5 * (g.deckH - s.R - s.Ra), paint);
  wheels(sk, s);
  return anchors(s, g, roofUp);
}
