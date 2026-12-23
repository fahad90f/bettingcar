// The instrument cluster, drawn large for the odometer plate and in miniature
// behind the steering wheel on the dashboard plate.

import { mirrored } from '../vehicle/ends/common.js';
import { pt } from '../lib/geom.js';
import { CHARCOAL } from '../lib/interior.js';
import { plate } from '../lib/plate.js';
import { createView, Sketch } from '../lib/sketch.js';
import { INK, LINE, LINE_FINE, PLATE_HEIGHT, PLATE_WIDTH } from '../lib/style.js';
import { el, group } from '../lib/svg.js';
import { MARK, dial, powerMeter, quadrant } from '../parts/gauges.js';

const PANEL = '#262C2D';
const READY_GREEN = '#7FBF9A';

/** Scale ends chosen from the kind of car, so the gauges suit the engine. */
export function gaugeRanges(spec) {
  const diesel = spec.fuel === 'diesel';
  return {
    speedMax: spec.speedMax,
    revMax: diesel ? 6 : 8,
    redFrom: diesel ? 4.5 : 6.5,
    idle: diesel ? 0.75 : 0.8,
  };
}

// Mechanical odometer: one drum per digit, as fitted before LCD displays.
function drumOdometer(sk, cx, cy, digits, cell, detail) {
  const width = cell * digits.length;
  sk.box(cx, cy, width + cell * 0.3, cell * 1.5, cell * 0.16, {
    fill: '#0F1413',
    stroke: MARK,
    width: LINE_FINE,
  });
  if (!detail) return;
  [...digits].forEach((digit, i) => {
    const x = cx - width / 2 + cell * (i + 0.5);
    if (i > 0)
      sk.line([pt(x - cell / 2, cy - cell * 0.62), pt(x - cell / 2, cy + cell * 0.62)], {
        stroke: MARK,
        width: 1,
        opacity: 0.35,
      });
    sk.text(x, cy - cell * 0.36, digit, {
      size: sk.view.len(cell * 1.02),
      fill: MARK,
      weight: 600,
      tabular: true,
    });
  });
}

function lcd(sk, { x, y, w, h, mileage, gear, ready, detail }) {
  sk.box(x, y, w, h, 22, { fill: '#141A1A', stroke: INK, width: LINE_FINE });
  if (!detail) return;
  const size = (mm) => sk.view.len(mm);
  if (ready)
    sk.text(x, y + h * 0.3, 'READY', {
      size: size(30),
      fill: READY_GREEN,
      weight: 600,
      spacing: 2,
    });
  if (gear)
    sk.text(x, y + (ready ? 0.02 : 0.14) * h, gear, {
      size: size(ready ? 58 : 78),
      fill: MARK,
      weight: 600,
    });
  sk.line([pt(x - w * 0.36, y - h * 0.14), pt(x + w * 0.36, y - h * 0.14)], {
    stroke: MARK,
    width: 1,
    opacity: 0.35,
  });
  sk.text(x - w * 0.36, y - h * 0.26, 'ODO', {
    size: size(22),
    fill: MARK,
    anchor: 'start',
    opacity: 0.75,
    spacing: 1.5,
  });
  sk.text(x + w * 0.36, y - h * 0.26, 'km', {
    size: size(22),
    fill: MARK,
    anchor: 'end',
    opacity: 0.75,
  });
  sk.text(x, y - h * 0.41, String(mileage), {
    size: size(50),
    fill: MARK,
    weight: 600,
    tabular: true,
  });
}

function binnacle(sk) {
  const hood = mirrored([
    pt(300, 345, 900),
    pt(690, 290, 220),
    pt(735, -150, 160),
    pt(610, -330, 130),
  ]);
  sk.shape(hood, { fill: CHARCOAL.base, stroke: INK, width: LINE });
  sk.shape(
    mirrored([pt(290, 300, 900), pt(650, 250, 190), pt(690, -140, 140), pt(580, -288, 110)]),
    {
      fill: PANEL,
      stroke: INK,
      width: LINE_FINE,
    },
  );
}

/**
 * Draws the cluster centred on the sketch origin, about 1470 units wide.
 * @param {object} c
 * @param {object} c.spec     vehicle spec (fuel, cluster layout, transmission)
 * @param {number} c.mileage  odometer reading in kilometres
 * @param {boolean} [c.detail] numerals and captions; off for the dashboard miniature
 * @returns anchor points in model units
 */
export function drawCluster(sk, { spec, mileage, detail = true }) {
  const range = gaugeRanges(spec);
  const gear = spec.transmission === 'manual' ? null : 'P';
  const speedo = {
    max: range.speedMax,
    step: 20,
    labelEvery: range.speedMax > 220 ? 2 : 1,
    value: 0,
    unit: 'km/h',
    detail,
  };
  binnacle(sk);

  if (spec.cluster === 'basic') {
    dial(sk, { cx: -190, cy: 0, r: 250, ...speedo });
    drumOdometer(sk, -190, -158, String(mileage).padStart(6, '0'), 25, detail);
    quadrant(sk, { cx: 360, cy: 60, r: 120, value: 0.62, low: 'E', high: 'F', detail });
    quadrant(sk, { cx: 360, cy: -190, r: 120, value: 0.42, low: 'C', high: 'H', detail });
    return { odometer: pt(-190, -158) };
  }

  if (spec.cluster === 'hybrid') powerMeter(sk, { cx: -385, cy: 0, r: 232, detail });
  else
    dial(sk, {
      cx: -385,
      cy: 0,
      r: 232,
      max: range.revMax,
      step: 1,
      value: range.idle,
      redFrom: range.redFrom,
      unit: '\u00d71000 r/min',
      detail,
    });
  dial(sk, { cx: 385, cy: 0, r: 232, ...speedo });
  quadrant(sk, { cx: -385, cy: -150, r: 62, value: 0.45, low: 'C', high: 'H', detail });
  quadrant(sk, { cx: 385, cy: -150, r: 62, value: 0.62, low: 'E', high: 'F', detail });

  if (spec.cluster === 'classic') {
    drumOdometer(sk, 0, -40, String(mileage).padStart(6, '0'), 34, detail);
    if (detail) sk.text(0, 20, 'km', { size: sk.view.len(24), fill: MARK, opacity: 0.75 });
    return { odometer: pt(0, -40) };
  }
  lcd(sk, {
    x: 0,
    y: -10,
    w: 250,
    h: 300,
    mileage,
    gear,
    ready: spec.cluster === 'hybrid',
    detail,
  });
  return { odometer: pt(0, -110) };
}

/** Blur radius, in plate pixels, of a plate drawn deliberately out of focus. */
const SOFT_FOCUS_PX = 11;

// The whole drawing is blurred, as a photograph taken out of focus would be.
// The caption below it is not part of the drawing and stays sharp.
function outOfFocus(content) {
  const id = 'out-of-focus';
  return group(
    null,
    el(
      'filter',
      { id, x: '-10%', y: '-10%', width: '120%', height: '120%' },
      el('feGaussianBlur', { stdDeviation: SOFT_FOCUS_PX }),
    ),
    group({ filter: `url(#${id})` }, content),
  );
}

/**
 * @param {object} c
 * @param {boolean} [c.soft] draw the cluster out of focus, so that the reading
 *   is hard to make out: the plate a reviewer would ask a seller to retake
 */
export function clusterPlate({ spec, mileage, soft = false }) {
  const view = createView({
    scale: 0.92,
    originX: PLATE_WIDTH / 2,
    originY: PLATE_HEIGHT / 2 - 30,
  });
  const sk = new Sketch(view, 'cluster');
  const anchor = drawCluster(sk, { spec, mileage });
  const odometer = {
    x: view.x(anchor.odometer.x) / PLATE_WIDTH,
    y: view.y(anchor.odometer.y) / PLATE_HEIGHT,
  };
  const content = soft ? outOfFocus(sk.toString()) : sk.toString();
  return {
    svg: plate({ content, label: soft ? 'Odometer, out of focus' : 'Odometer' }),
    anchors: { odometer },
  };
}
