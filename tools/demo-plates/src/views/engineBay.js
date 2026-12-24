// Engine bay plate: a tidy plan view with the bonnet removed. The layout
// follows the drivetrain: transverse for front-wheel drive, longitudinal for
// rear- and four-wheel drive, with an inverter and orange high-voltage
// cables on hybrids and a turbocharger and intercooler on diesels.
// Model space: x is millimetres from the centre line, positive to the viewer's
// right (the car's left; the driver sits on the viewer's left), y is
// millimetres rearwards from the front of the bay.

import { pt } from '../lib/geom.js';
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
import { mirrored } from '../vehicle/ends/common.js';
import { toFractions } from './side.js';

const BAY = '#3C4241';
const COVER = '#474D4D';
const CAST = '#B9BDB9';
const PLASTIC = '#E7E5D9';
const CAP_YELLOW = '#D8B23A';
const CAP_BLUE = '#3F6FA6';
const TERMINAL_RED = '#B8392E';
const HOSE = '#2C3130';

function layout(spec) {
  const half = spec.W / 2 - 150;
  const length = Math.max(700, Math.min(1250, spec.cowlX - 200));
  return {
    hw: spec.W / 2,
    half,
    length,
    k: length / 1060,
    // Narrow cars get proportionally narrower engines and boxes so nothing collides.
    w: Math.min(1, half / 760),
    longitudinal: spec.drivetrain !== 'fwd',
    hybrid: spec.fuel === 'hybrid',
    diesel: spec.fuel === 'diesel',
    cylinders: spec.cylinders,
  };
}

function frontEnd(sk, g, paint) {
  const body = mirrored([
    pt(g.hw * 0.35, -200, 1200),
    pt(g.hw - 90, -150, 300),
    pt(g.hw, 120, 260),
    pt(g.hw, g.length + 210),
  ]);
  sk.defineClip('body', body);
  sk.shape(body, { fill: paint.base, stroke: null });
  sk.shape(
    [
      pt(-g.hw, g.length + 110),
      pt(g.hw, g.length + 110),
      pt(g.hw, g.length + 400),
      pt(-g.hw, g.length + 400),
    ],
    {
      fill: MATERIAL.glass,
      stroke: INK,
      width: LINE_FINE,
      clip: 'body',
    },
  );
  sk.shape(
    [
      pt(-g.hw + 60, g.length + 20),
      pt(g.hw - 60, g.length + 20),
      pt(g.hw - 60, g.length + 110),
      pt(-g.hw + 60, g.length + 110),
    ],
    {
      fill: MATERIAL.trim,
      stroke: INK,
      width: LINE_FINE,
    },
  );
  for (const x of [-g.half * 0.7, -40]) {
    sk.line([pt(x, g.length + 62), pt(x + g.half * 0.62, g.length + 78)], {
      stroke: MATERIAL.glassLine,
      width: LINE,
    });
  }
  sk.line([pt(-g.hw, -30), pt(g.hw, -30)], { stroke: paint.line, width: LINE_FINE, clip: 'body' });
  for (const side of [-1, 1]) {
    sk.shape(
      [
        pt(side * (g.hw - 400), -150, 30),
        pt(side * (g.hw - 80), -96, 90),
        pt(side * (g.hw - 26), 60, 30),
        pt(side * (g.hw - 300), -20, 20),
      ],
      { fill: MATERIAL.lampClear, stroke: INK, width: LINE_FINE, clip: 'body' },
    );
  }
  sk.shape(body, { stroke: INK, width: LINE });

  sk.box(0, g.length / 2, 2 * g.half, g.length, 60, { fill: BAY, stroke: INK, width: LINE });
  sk.shape([pt(-g.half + 20, 14), pt(g.half - 20, 14), pt(g.half - 40, 74), pt(-g.half + 40, 74)], {
    fill: paint.shade,
    stroke: INK,
    width: LINE_FINE,
  });
  sk.box(0, 44, 90, 40, 8, { fill: MATERIAL.alloyShade, stroke: INK, width: LINE_FINE });
}

function finned(sk, x, y, width, height, fill, pitch = 26) {
  sk.box(x, y, width, height, 10, { fill, stroke: INK, width: LINE_FINE });
  for (let dx = -width / 2 + pitch; dx < width / 2 - 4; dx += pitch) {
    sk.line([pt(x + dx, y - height / 2 + 8), pt(x + dx, y + height / 2 - 8)], {
      stroke: INK,
      width: 1,
      opacity: 0.45,
    });
  }
}

function cap(sk, x, y, r, fill) {
  sk.circle(x, y, r, { fill, stroke: INK, width: LINE_FINE });
  sk.line([pt(x - r * 0.5, y), pt(x + r * 0.5, y)], {
    stroke: INK,
    width: LINE_FINE,
    opacity: 0.6,
  });
}

// Parts every bay has, wherever the engine sits. Returns label targets.
function ancillaries(sk, g, paint) {
  const { half, length, k } = g;
  finned(sk, 0, 128, 1.24 * half, 96, MATERIAL.trim);
  for (const side of [-1, 1]) {
    const x = side * (half - 95);
    sk.circle(x, length - 190 * k, 84, { fill: paint.shade, stroke: INK, width: LINE });
    sk.circle(x, length - 190 * k, 46, {
      fill: MATERIAL.alloyShade,
      stroke: INK,
      width: LINE_FINE,
    });
  }
  const servo = pt(-(half - 250), length - 105 * k);
  sk.circle(servo.x, servo.y, 112, { fill: MATERIAL.trim, stroke: INK, width: LINE });
  const brake = pt(servo.x, servo.y - 150);
  sk.box(brake.x, brake.y, 124, 92, 18, { fill: PLASTIC, stroke: INK, width: LINE_FINE });
  cap(sk, brake.x, brake.y, 30, CAP_YELLOW);

  const washer = pt(-(half - 72), 240 * k);
  cap(sk, washer.x, washer.y, 34, CAP_BLUE);
  const coolant = pt(-(half - 150), 430 * k);
  sk.box(coolant.x, coolant.y, 176, 150, 32, { fill: PLASTIC, stroke: INK, width: LINE_FINE });
  sk.line([pt(coolant.x - 60, coolant.y - 30), pt(coolant.x + 60, coolant.y - 30)], {
    stroke: INK,
    width: 1,
    opacity: 0.5,
  });
  cap(sk, coolant.x + 30, coolant.y + 26, 32, MATERIAL.trim);

  const battery = pt(half - 172, 250 * k);
  sk.box(battery.x, battery.y, 270, 178, 12, { fill: '#2B3031', stroke: INK, width: LINE });
  sk.line([pt(battery.x - 135, battery.y), pt(battery.x + 135, battery.y)], {
    stroke: MATERIAL.alloyShade,
    width: Math.max(LINE, sk.view.len(16)),
  });
  sk.box(battery.x + 84, battery.y + 50, 62, 46, 8, {
    fill: TERMINAL_RED,
    stroke: INK,
    width: LINE_FINE,
  });
  sk.box(battery.x - 84, battery.y + 50, 50, 40, 8, {
    fill: MATERIAL.alloyShade,
    stroke: INK,
    width: LINE_FINE,
  });

  const fuses = pt(half - 250, length - 215 * k);
  sk.box(fuses.x, fuses.y, 170, 112, 16, { fill: MATERIAL.trim, stroke: INK, width: LINE_FINE });
  sk.box(fuses.x, fuses.y, 132, 76, 10, { stroke: MATERIAL.glassLine, width: LINE_FINE });
  return [
    { text: 'Brake fluid', at: brake },
    { text: 'Washer fluid', at: washer },
    { text: 'Coolant', at: coolant },
    { text: 'Battery', at: battery },
    { text: 'Fuses', at: fuses },
  ];
}

function engineCover(sk, x, y, width, height, cylinders) {
  sk.box(x, y, width, height, 40, { fill: COVER, stroke: INK, width: LINE });
  sk.box(x, y, width - 70, height - 70, 26, {
    stroke: MATERIAL.glassLine,
    width: LINE_FINE,
    opacity: 0.8,
  });
  const along = height > width;
  for (let i = 0; i < cylinders; i += 1) {
    const t = (i + 0.5) / cylinders - 0.5;
    const span = (along ? height : width) - 150;
    sk.circle(x + (along ? 0 : t * span), y + (along ? t * span : 0), 22, {
      fill: MATERIAL.trim,
      stroke: INK,
      width: LINE_FINE,
    });
  }
}

function airBox(sk, x, y, w = 1) {
  sk.box(x, y, 250 * w, 228 * w, 24, { fill: MATERIAL.trim, stroke: INK, width: LINE });
  sk.box(x, y, 196 * w, 174 * w, 14, { stroke: MATERIAL.glassLine, width: LINE_FINE });
  for (const dx of [-110 * w, 110 * w]) {
    sk.box(x + dx, y, 26, 54 * w, 6, { fill: MATERIAL.alloyShade, stroke: INK, width: LINE_FINE });
  }
}

// Hybrid electrics beside the engine: transaxle, inverter and the orange cables between them.
function hybridDrive(sk, g) {
  const { length, k } = g;
  const transaxle = pt(300, 370 * k);
  sk.box(transaxle.x, transaxle.y, 260, 130, 34, { fill: CAST, stroke: INK, width: LINE });
  const inverter = pt(270, 590 * k);
  finned(sk, inverter.x, inverter.y, 360, 250 * k, CAST, 30);
  sk.box(inverter.x, inverter.y + 86 * k, 300, 36, 6, {
    fill: MATERIAL.highVoltage,
    stroke: INK,
    width: LINE_FINE,
  });
  const cable = { fill: MATERIAL.highVoltage, bore: 30 };
  const toCabin = pt(inverter.x - 90, length - 60, 60);
  sk.tube(
    [pt(inverter.x - 90, inverter.y + 120 * k), toCabin, pt(inverter.x - 10, length - 20)],
    cable,
  );
  const toAxle = pt(inverter.x + 170, transaxle.y + 40, 40);
  sk.tube(
    [pt(inverter.x + 150, inverter.y - 90 * k), toAxle, pt(transaxle.x + 60, transaxle.y + 30)],
    cable,
  );
  return {
    gearbox: transaxle,
    labels: [
      { text: 'Inverter', at: inverter },
      { text: 'Transaxle', at: transaxle },
      { text: 'High-voltage cable', at: pt(inverter.x - 90, length - 110) },
    ],
  };
}

// Gearbox on the end of the engine, with the air filter and its intake hose.
function transverseGearbox(sk, g, engine, width) {
  const { half, k, w } = g;
  const gearbox = pt(engine.x + width / 2 + 120 * w, 450 * k);
  sk.box(gearbox.x, gearbox.y, 230 * w, 260 * k, 44, { fill: CAST, stroke: INK, width: LINE });
  for (const dy of [-60, 0, 60]) {
    const y = gearbox.y + dy * k;
    sk.line([pt(gearbox.x - 80 * w, y), pt(gearbox.x + 80 * w, y)], {
      stroke: INK,
      width: 1,
      opacity: 0.45,
    });
  }
  const filter = pt(half - 40 - 145 * w, 575 * k);
  const intake = pt(filter.x - 230 * w, filter.y + 120 * k, 80);
  const throttle = pt(engine.x + 150 * w, engine.y + 190 * k);
  sk.tube([pt(filter.x - 120 * w, filter.y + 40), intake, throttle], { fill: HOSE, bore: 66 * w });
  airBox(sk, filter.x, filter.y, w);
  sk.tube(
    [pt(210 * w, 176), pt(230 * w, 260 * k, 50), pt(engine.x + 170 * w, engine.y - 150 * k)],
    {
      fill: HOSE,
      bore: 34,
    },
  );
  return {
    gearbox,
    labels: [
      { text: 'Gearbox', at: gearbox },
      { text: 'Air filter', at: filter },
    ],
  };
}

function transverse(sk, g) {
  const { k, w } = g;
  const engine = pt((g.hybrid ? -190 : -70) * w, 470 * k);
  const width = (g.hybrid ? 400 : 540) * w;
  sk.box(engine.x, engine.y + 190 * k, width - 60, 84, 30, {
    fill: MATERIAL.alloyShade,
    stroke: INK,
    width: LINE_FINE,
  });
  engineCover(sk, engine.x, engine.y, width, 320 * k, g.cylinders);
  cap(sk, engine.x - width / 2 + 70, engine.y + 96 * k, 36, MATERIAL.trim);
  const engineLabel = {
    text: g.hybrid ? 'Petrol engine' : 'Engine',
    at: pt(engine.x - width / 2 + 44, engine.y - 136 * k),
  };
  const drive = g.hybrid ? hybridDrive(sk, g) : transverseGearbox(sk, g, engine, width);
  return { labels: [engineLabel, ...drive.labels], gearbox: drive.gearbox };
}

function longitudinal(sk, g) {
  const { half, length, k } = g;
  const engine = pt(0, length * 0.5 + 30);
  const engineLength = Math.min(720, length - 340);
  const labels = [{ text: 'Engine', at: pt(engine.x - 110, engine.y - engineLength * 0.38) }];
  sk.box(190, engine.y + 20, 124, engineLength * 0.62, 44, {
    fill: CAST,
    stroke: INK,
    width: LINE_FINE,
  });
  sk.box(-186, engine.y, 100, engineLength * 0.56, 20, {
    fill: MATERIAL.alloyDark,
    stroke: INK,
    width: LINE_FINE,
  });
  const filter = pt(half - 185, 575 * k);

  if (g.diesel) {
    const cooler = pt(0, 226);
    const turbo = pt(-236, engine.y + engineLength * 0.24);
    const pipe = { fill: CAST, bore: 58 };
    sk.tube(
      [pt(turbo.x - 10, turbo.y - 40), pt(turbo.x - 40, 330, 90), pt(-0.5 * half, cooler.y)],
      pipe,
    );
    sk.tube(
      [pt(0.5 * half, cooler.y), pt(250, 330, 90), pt(200, engine.y - engineLength * 0.2)],
      pipe,
    );
    finned(sk, cooler.x, cooler.y, 1.02 * half, 70, CAST, 22);
    sk.circle(turbo.x, turbo.y, 74, { fill: CAST, stroke: INK, width: LINE });
    sk.circle(turbo.x, turbo.y, 34, { fill: MATERIAL.alloyDark, stroke: INK, width: LINE_FINE });
    const fuelFilter = pt(-(half - 470), length - 130 * k);
    sk.circle(fuelFilter.x, fuelFilter.y, 56, { fill: MATERIAL.trim, stroke: INK, width: LINE });
    sk.circle(fuelFilter.x, fuelFilter.y, 22, {
      fill: MATERIAL.alloyShade,
      stroke: INK,
      width: LINE_FINE,
    });
    labels.push(
      { text: 'Turbocharger', at: turbo },
      { text: 'Intercooler', at: pt(0.44 * half, cooler.y) },
      { text: 'Fuel filter', at: fuelFilter },
    );
  }
  sk.tube([pt(filter.x - 120, filter.y + 30), pt(300, filter.y + 60, 80), pt(230, engine.y + 40)], {
    fill: HOSE,
    bore: 66,
  });
  airBox(sk, filter.x, filter.y);
  engineCover(sk, engine.x, engine.y, 300, engineLength, g.cylinders);
  cap(sk, engine.x - 80, engine.y + engineLength * 0.36, 34, MATERIAL.trim);
  labels.push({ text: 'Air filter', at: filter });
  // A longitudinal gearbox sits under the bulkhead; mark where its bell housing begins.
  return { labels, gearbox: pt(0, engine.y + engineLength / 2 + 30) };
}

// Labels sit in two columns outside the car, joined to their part by a fine leader.
function annotate(sk, g, labels) {
  const gap = 58;
  for (const side of [-1, 1]) {
    const column = labels
      .filter((label) => Math.sign(label.at.x || 1) === side)
      .sort((a, b) => b.at.y - a.at.y);
    let previous = Infinity;
    for (const label of column) {
      const y = Math.min(label.at.y, previous - gap);
      previous = y;
      const edge = side * (g.hw + 46);
      sk.line([label.at, pt(side * (g.hw - 20), y, 30), pt(edge, y)], {
        stroke: INK,
        width: 1.5,
        opacity: 0.7,
      });
      sk.circle(label.at.x, label.at.y, 7, { fill: INK, stroke: null });
      sk.text(edge + side * 12, y - 8, label.text, {
        size: 21,
        anchor: side < 0 ? 'end' : 'start',
        weight: 500,
      });
    }
  }
}

/** Draws the engine bay into `sk` and returns named anchor points (model units). */
export function drawEngineBay(sk, { spec, paint }) {
  const g = layout(spec);
  frontEnd(sk, g, paint);
  const common = ancillaries(sk, g, paint);
  const drive = g.longitudinal ? longitudinal(sk, g) : transverse(sk, g);
  annotate(sk, g, [...common, ...drive.labels]);
  return { gearbox: drive.gearbox, battery: common[3].at, engine: drive.labels[0].at };
}

export function engineBayPlate({ spec, paint }) {
  const g = layout(spec);
  const scale = Math.min(0.6, 1040 / spec.W);
  const view = createView({
    scale,
    originX: PLATE_WIDTH / 2,
    originY: PLATE_HEIGHT / 2 - 24 + ((g.length + 10) / 2) * scale,
  });
  const sk = new Sketch(view, 'bay');
  const anchors = drawEngineBay(sk, { spec, paint: paintSet(paint) });
  return {
    svg: plate({ content: sk.toString(), label: 'Engine bay, seen from above' }),
    anchors: toFractions(anchors, view),
  };
}
