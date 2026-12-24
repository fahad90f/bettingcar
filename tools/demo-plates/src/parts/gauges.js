// Instrument dials. Model units here are arbitrary (the cluster view picks the
// scale); angles follow the usual 270° sweep from lower left to lower right.

import { arcPoints, polar, pt } from '../lib/geom.js';
import { INK, LINE, LINE_FINE, MATERIAL } from '../lib/style.js';

export const FACE = '#1E2423';
export const MARK = '#E9EBE6';
export const NEEDLE = '#D9562F';

const START = 225;
const SWEEP = 270;

const angleFor = (value, min, max) => START - (SWEEP * (value - min)) / (max - min);

function needle(sk, cx, cy, r, angle) {
  const tip = polar(cx, cy, r * 0.8, angle);
  const tail = polar(cx, cy, r * 0.14, angle + 180);
  sk.line([tail, tip], { stroke: NEEDLE, width: Math.max(LINE, sk.view.len(r * 0.028)) });
  sk.circle(cx, cy, r * 0.09, { fill: MATERIAL.trim, stroke: INK, width: LINE_FINE });
}

/**
 * A round dial with a numbered scale.
 * @param {object} d
 * @param {number} d.max,d.step  scale end and numbered interval (scale starts at 0)
 * @param {number} d.value       where the needle rests
 * @param {number} [d.labelEvery] number every n-th interval only, for crowded scales
 * @param {number} [d.redFrom]   start of the red band
 * @param {string} [d.unit]      caption under the hub
 * @param {boolean} [d.detail]   numerals, minor ticks and caption (off for miniatures)
 */
export function dial(
  sk,
  { cx, cy, r, max, step, labelEvery = 1, value = 0, redFrom, unit, detail = true },
) {
  sk.circle(cx, cy, r * 1.06, { fill: MATERIAL.trim, stroke: INK, width: LINE });
  sk.circle(cx, cy, r, { fill: FACE, stroke: INK, width: LINE_FINE });
  if (redFrom !== undefined) {
    sk.line(arcPoints(cx, cy, r * 0.88, angleFor(redFrom, 0, max), angleFor(max, 0, max), 3), {
      stroke: MATERIAL.lampRed,
      width: Math.max(LINE, sk.view.len(r * 0.07)),
    });
  }
  const minor = step / (detail ? 4 : 1);
  for (let v = 0; v <= max + 1e-6; v += minor) {
    const major = Math.abs(v / step - Math.round(v / step)) < 1e-6;
    const a = angleFor(v, 0, max);
    sk.line([polar(cx, cy, r * (major ? 0.8 : 0.86), a), polar(cx, cy, r * 0.93, a)], {
      stroke: MARK,
      width: major ? LINE : LINE_FINE,
      opacity: major ? 1 : 0.7,
    });
    if (major && detail && Math.round(v / step) % labelEvery === 0) {
      const at = polar(cx, cy, r * 0.64, a);
      const size = sk.view.len(r * 0.125);
      sk.text(at.x, at.y - r * 0.045, String(Math.round(v)), { size, fill: MARK, tabular: true });
    }
  }
  if (detail && unit)
    sk.text(cx, cy + r * 0.27, unit, {
      size: sk.view.len(r * 0.085),
      fill: MARK,
      opacity: 0.8,
      weight: 400,
    });
  needle(sk, cx, cy, r, angleFor(value, 0, max));
}

/** A small quadrant gauge (fuel level, coolant temperature) with end letters. */
export function quadrant(sk, { cx, cy, r, value, low, high, detail = true }) {
  const from = 150;
  const to = 30;
  sk.line(arcPoints(cx, cy, r, from, to, 4), { stroke: MARK, width: LINE_FINE, opacity: 0.8 });
  for (const t of [0, 0.5, 1]) {
    const a = from + (to - from) * t;
    sk.line([polar(cx, cy, r * 0.84, a), polar(cx, cy, r, a)], { stroke: MARK, width: LINE });
  }
  if (detail) {
    const size = sk.view.len(r * 0.3);
    sk.text(cx - r * 1.08, cy + r * 0.34, low, { size, fill: MARK, weight: 500 });
    sk.text(cx + r * 1.08, cy + r * 0.34, high, { size, fill: MARK, weight: 500 });
  }
  const a = from + (to - from) * value;
  sk.line([pt(cx, cy), polar(cx, cy, r * 0.9, a)], {
    stroke: NEEDLE,
    width: Math.max(LINE_FINE, sk.view.len(r * 0.07)),
  });
  sk.circle(cx, cy, r * 0.12, { fill: MATERIAL.trim, stroke: INK, width: LINE_FINE });
}

/** Hybrid power meter: charge, eco and power zones instead of engine speed. */
export function powerMeter(sk, { cx, cy, r, detail = true }) {
  sk.circle(cx, cy, r * 1.06, { fill: MATERIAL.trim, stroke: INK, width: LINE });
  sk.circle(cx, cy, r, { fill: FACE, stroke: INK, width: LINE_FINE });
  const zones = [
    { from: 225, to: 170, colour: '#6FA58C', label: 'CHG' },
    { from: 165, to: 60, colour: MARK, label: 'ECO' },
    { from: 55, to: -45, colour: '#B9C0BC', label: 'PWR' },
  ];
  const width = Math.max(LINE, sk.view.len(r * 0.07));
  for (const zone of zones) {
    sk.line(arcPoints(cx, cy, r * 0.86, zone.from, zone.to, 3), { stroke: zone.colour, width });
    if (!detail) continue;
    const at = polar(cx, cy, r * 0.6, (zone.from + zone.to) / 2);
    sk.text(at.x, at.y - r * 0.04, zone.label, {
      size: sk.view.len(r * 0.115),
      fill: MARK,
      spacing: 1,
    });
  }
  needle(sk, cx, cy, r, 150);
}
