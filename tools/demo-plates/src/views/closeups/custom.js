// Detail scenes that are not a zoom of a wider plate: a tyre's tread under a
// depth gauge, a torn upholstery seam and the floor of a pickup's load bed.
// All are drawn in plate pixels around the loupe centre (cx, cy).

import { blend } from '../../lib/color.js';
import { polar, pt, roundedPath } from '../../lib/geom.js';
import { FONT_FAMILY, INK, LINE, LINE_FINE, MATERIAL } from '../../lib/style.js';
import { circle, group, line, num, path, rect, text } from '../../lib/svg.js';

const GROOVE = '#151918';
const PX_PER_MM = 2.6;

// Tread pattern: shoulder blocks at the edges, sipes across the ribs, grooves between.
function treadPattern({ left, top, width, height, grooves }) {
  const parts = [];
  for (let y = top; y < top + height; y += 58) {
    const block = { stroke: GROOVE, 'stroke-width': 5 };
    parts.push(line(left + 6, y, left + width * 0.13, y + 8, block));
    parts.push(line(left + width - 6, y, left + width * 0.87, y + 8, block));
    for (const t of [0.3, 0.5, 0.7]) {
      parts.push(
        line(left + width * (t - 0.06), y + 14, left + width * (t + 0.06), y + 30, {
          stroke: '#454C4A',
          'stroke-width': LINE_FINE,
        }),
      );
    }
  }
  for (const x of grooves) parts.push(rect(x - 12, top, 24, height, { fill: GROOVE }));
  return parts;
}

// Depth gauge: a probe standing in a groove and a scale whose pointer marks the reading.
function depthGauge({ probeX, cy, depthMm }) {
  const gauge = { x: probeX + 40, y: cy - 190, w: 112, h: 318 };
  const scaleTop = gauge.y + 44;
  const perMm = 28;
  const label = { 'font-family': FONT_FAMILY, 'font-weight': 500, fill: INK };
  const fine = { stroke: INK, 'stroke-width': LINE_FINE };
  const parts = [
    rect(probeX - 4, cy - 40, 8, 124, { fill: MATERIAL.alloy, stroke: INK, 'stroke-width': 1 }),
    rect(gauge.x, gauge.y, gauge.w, gauge.h, { fill: MATERIAL.chrome, ...fine, rx: 14 }),
    line(probeX, cy - 40, gauge.x, cy - 40, fine),
  ];
  for (let mm = 0; mm <= 8; mm += 1) {
    const y = scaleTop + mm * perMm;
    const tick = gauge.x + (mm % 2 ? 28 : 38);
    parts.push(line(gauge.x + 12, y, tick, y, { stroke: INK, 'stroke-width': 1.5 }));
    if (mm % 2 === 0) {
      parts.push(text(gauge.x + 50, y + 8, String(mm), { ...label, 'font-size': 22 }));
    }
  }
  const y = scaleTop + depthMm * perMm;
  const pointer = `M${num(gauge.x + 6)} ${num(y)}L${num(gauge.x - 18)} ${num(y - 12)}L${num(gauge.x - 18)} ${num(y + 12)}Z`;
  parts.push(path(pointer, { fill: MATERIAL.marker, stroke: INK, 'stroke-width': 1 }));
  parts.push(
    text(gauge.x + gauge.w / 2, gauge.y + gauge.h - 16, 'mm', {
      ...label,
      'font-size': 18,
      'text-anchor': 'middle',
      opacity: 0.7,
    }),
  );
  return parts;
}

/** Tread face of a tyre with a depth gauge reading `depthMm`. */
export function tyreTread({ cx, cy, r, context, depthMm }) {
  const { spec, paint } = context;
  const width = spec.tyreWidth * PX_PER_MM;
  const left = cx - width / 2;
  const top = cy - r - 20;
  const height = 2 * r + 40;
  const grooves = [0.2, 0.4, 0.6, 0.8].map((t) => left + width * t);
  // The wing above, in the car's paint, so the tyre is seen in its arch.
  const arch = roundedPath([
    pt(cx - r - 10, cy - r - 10),
    pt(cx + r + 10, cy - r - 10),
    pt(cx + r + 10, cy - r * 0.5),
    pt(cx, cy - r * 0.74, 900),
    pt(cx - r - 10, cy - r * 0.5),
  ]);
  const svg = group(
    null,
    rect(cx - r, cy - r, 2 * r, 2 * r, { fill: MATERIAL.void }),
    rect(left, top, width, height, {
      fill: MATERIAL.tyre,
      stroke: INK,
      'stroke-width': LINE,
      rx: 26,
    }),
    treadPattern({ left, top, width, height, grooves }),
    path(arch, { fill: paint.base, stroke: INK, 'stroke-width': LINE }),
    depthGauge({ probeX: grooves[2], cy, depthMm }),
  );
  return { svg, focus: pt(grooves[2], cy + 56), ring: 72 };
}

/** A seam in a seat panel with a run of broken stitches. */
export function tornSeam({ cx, cy, r, context, rng }) {
  const { trim } = context;
  const thread = trim.stitch ?? blend(trim.base, '#F4EFE3', 0.55);
  const seamY = (x) => cy + 18 * Math.sin((x - cx) / 240);
  const span = [];
  for (let x = cx - r - 20; x <= cx + r + 20; x += 20) span.push(pt(x, seamY(x)));
  const d = span.map((p, i) => `${i ? 'L' : 'M'}${num(p.x)} ${num(p.y)}`).join('');
  const parts = [
    rect(cx - r, cy - r, 2 * r, 2 * r, { fill: trim.base }),
    rect(cx - r, cy - r, 2 * r, r - 150, { fill: trim.light, opacity: 0.6 }),
    path(d, { fill: 'none', stroke: INK, 'stroke-width': LINE }),
  ];
  const tear = 118;
  // Stitches run either side of the seam and stop where the thread has let go.
  for (const offset of [-15, 15]) {
    for (let x = cx - r; x < cx + r; x += 22) {
      if (Math.abs(x + 7 - cx) < tear) continue;
      parts.push(
        line(x, seamY(x) + offset, x + 13, seamY(x + 13) + offset, {
          stroke: thread,
          'stroke-width': 3,
          'stroke-linecap': 'round',
        }),
      );
    }
  }
  const gap = roundedPath([
    pt(cx - tear, seamY(cx - tear), 0),
    pt(cx, seamY(cx) - 17, 300),
    pt(cx + tear, seamY(cx + tear), 0),
    pt(cx, seamY(cx) + 15, 300),
  ]);
  parts.push(path(gap, { fill: '#1F1B18', stroke: INK, 'stroke-width': LINE_FINE }));
  for (let i = 0; i < 10; i += 1) {
    const x = cx + rng.between(-tear, tear);
    const side = i % 2 ? 1 : -1;
    const root = pt(x, seamY(x) + side * 14);
    const tip = pt(x + rng.between(-22, 22), root.y + side * rng.between(14, 34));
    const bend = pt((root.x + tip.x) / 2 + rng.between(-14, 14), (root.y + tip.y) / 2);
    parts.push(
      path(
        `M${num(root.x)} ${num(root.y)}Q${num(bend.x)} ${num(bend.y)} ${num(tip.x)} ${num(tip.y)}`,
        { fill: 'none', stroke: thread, 'stroke-width': 2.4, 'stroke-linecap': 'round' },
      ),
    );
  }
  parts.push(
    path(span.map((p, i) => `${i ? 'L' : 'M'}${num(p.x)} ${num(p.y - 210)}`).join(''), {
      fill: 'none',
      stroke: trim.line,
      'stroke-width': LINE_FINE,
      opacity: 0.6,
    }),
  );
  return { svg: group(null, ...parts), focus: pt(cx, cy), ring: 150 };
}

/** The ribbed floor of a load bed, scored by cargo. */
export function loadBed({ cx, cy, r, context, rng }) {
  const { paint } = context;
  const mark = paint.light ? '#8D9491' : blend(paint.base, '#FFFFFF', 0.62);
  const parts = [rect(cx - r, cy - r, 2 * r, 2 * r, { fill: paint.base })];
  for (let x = cx - r + 30; x < cx + r; x += 78) {
    parts.push(rect(x, cy - r, 24, 2 * r, { fill: paint.shade }));
    parts.push(
      line(x, cy - r, x, cy + r, { stroke: paint.line, 'stroke-width': 1.5, opacity: 0.6 }),
    );
    parts.push(
      line(x + 24, cy - r, x + 24, cy + r, {
        stroke: paint.line,
        'stroke-width': 1.5,
        opacity: 0.6,
      }),
    );
  }
  // The wheel-arch box intrudes from one side.
  const box = roundedPath([
    pt(cx + r + 20, cy - 210),
    pt(cx + r * 0.62, cy - 190, 70),
    pt(cx + r * 0.56, cy + 150, 70),
    pt(cx + r + 20, cy + 170),
  ]);
  parts.push(path(box, { fill: paint.base, stroke: INK, 'stroke-width': LINE }));
  parts.push(
    circle(cx - r * 0.62, cy - r * 0.56, 20, {
      fill: 'none',
      stroke: MATERIAL.alloyShade,
      'stroke-width': 7,
    }),
  );
  parts.push(
    circle(cx - r * 0.62, cy - r * 0.56, 20, { fill: 'none', stroke: INK, 'stroke-width': 1.2 }),
  );

  const scores = [];
  for (let i = 0; i < 22; i += 1) {
    const centre = pt(cx + rng.between(-150, 110) * (rng() + 0.3), cy + rng.between(-130, 130));
    const half = rng.between(40, 170);
    const angle = 90 + rng.between(-24, 24);
    const a = polar(centre.x, centre.y, half, angle);
    const b = polar(centre.x, centre.y, -half, angle + rng.between(-3, 3));
    scores.push(
      path(`M${num(a.x)} ${num(a.y)}L${num(b.x)} ${num(b.y)}`, {
        stroke: i % 6 === 0 ? INK : mark,
        'stroke-width': rng.between(1.2, 3),
        opacity: i % 6 === 0 ? 0.4 : 0.85,
      }),
    );
  }
  parts.push(group({ fill: 'none', 'stroke-linecap': 'round' }, ...scores));
  return { svg: group(null, ...parts), focus: pt(cx - 20, cy), ring: 178 };
}
