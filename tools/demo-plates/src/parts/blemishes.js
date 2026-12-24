// Defects drawn plainly over a zoomed panel. Every function works in plate
// pixels around a centre point and takes a seeded random source, so the same
// finding always produces the same marks.

import { polar, pt, roundedPath } from '../lib/geom.js';
import { blend } from '../lib/color.js';
import { INK, MATERIAL, PAPER } from '../lib/style.js';
import { circle, group, num, path } from '../lib/svg.js';

const PRIMER = '#D9DBD5';

/** Colour for marks that expose what lies under the paint. */
const exposed = (paint) => (paint.light ? '#7A827F' : PRIMER);
/** Colour for abrasion that only dulls the surface. */
const abraded = (paint) => (paint.light ? '#8D9491' : blend(paint.base, '#FFFFFF', 0.62));

const polylineD = (points) =>
  points.map((p, i) => `${i ? 'L' : 'M'}${num(p.x)} ${num(p.y)}`).join('');

/** An irregular closed blob around (cx, cy). */
function blob(cx, cy, radius, rng, lobes = 9, wobble = 0.3) {
  const points = [];
  for (let i = 0; i < lobes; i += 1) {
    const r = radius * (1 - wobble / 2 + wobble * rng());
    const p = polar(cx, cy, r, (360 / lobes) * i + rng.between(-8, 8));
    points.push(pt(p.x, p.y, radius));
  }
  return roundedPath(points);
}

/** Stone chips: a peppering of small flecks where the paint is gone. */
export function stoneChips({ cx, cy, spread = 150, count = 34, paint, rng }) {
  const flecks = [];
  for (let i = 0; i < count; i += 1) {
    // Two uniform draws averaged pull the scatter towards the centre.
    const x = cx + spread * (rng() + rng() - 1);
    const y = cy + spread * 0.5 * (rng() + rng() - 1);
    const size = rng.between(2.2, 6.5);
    flecks.push(
      path(blob(x, y, size, rng, 5, 0.7), {
        fill: exposed(paint),
        stroke: INK,
        'stroke-width': 0.8,
        'stroke-opacity': 0.55,
      }),
    );
  }
  return group(null, ...flecks);
}

/** A paint scratch: one wavering line with a fainter companion. */
export function scratch({ cx, cy, length = 150, angle = -8, paint, rng }) {
  const colour = abraded(paint);
  const along = (t, offset) => {
    const base = polar(cx, cy, (t - 0.5) * length, angle);
    const normal = polar(0, 0, offset + rng.between(-1.4, 1.4), angle + 90);
    return pt(base.x + normal.x, base.y + normal.y);
  };
  const main = [];
  for (let i = 0; i <= 8; i += 1) main.push(along(i / 8, 0));
  const second = [];
  for (let i = 1; i <= 5; i += 1) second.push(along(0.2 + i * 0.1, 7));
  return group(
    { fill: 'none', 'stroke-linecap': 'round', 'stroke-linejoin': 'round' },
    path(polylineD(main), { stroke: INK, 'stroke-width': 5.6, opacity: 0.3 }),
    path(polylineD(main), { stroke: colour, 'stroke-width': 3.2 }),
    path(polylineD(second), { stroke: colour, 'stroke-width': 1.8, opacity: 0.8 }),
  );
}

/** A dent: nested contours, with the shade tone on the side that falls away. */
export function dent({ cx, cy, rx = 78, ry = 54, paint, rng }) {
  const rings = [1, 0.66, 0.34].map((k, i) => {
    const points = [];
    for (let j = 0; j < 10; j += 1) {
      const a = 36 * j;
      const wobble = 1 + rng.between(-0.08, 0.08);
      points.push(
        pt(
          cx + rx * k * wobble * Math.cos((a * Math.PI) / 180),
          cy + ry * k * wobble * Math.sin((a * Math.PI) / 180),
          rx,
        ),
      );
    }
    return path(roundedPath(points), {
      fill: i === 0 ? paint.shade : 'none',
      'fill-opacity': 0.55,
      stroke: paint.line,
      'stroke-width': 2,
      opacity: 1 - i * 0.22,
    });
  });
  const crease = [
    pt(cx - rx * 0.5, cy + ry * 0.1),
    pt(cx - rx * 0.1, cy - ry * 0.05),
    pt(cx + rx * 0.45, cy + ry * 0.12),
  ];
  return group(
    null,
    ...rings,
    path(polylineD(crease), {
      fill: 'none',
      stroke: paint.line,
      'stroke-width': 1.5,
      opacity: 0.7,
    }),
  );
}

/** A scuff: a patch of short parallel rub marks. */
export function scuff({ cx, cy, width = 190, height = 80, angle = -12, paint, rng }) {
  const colour = abraded(paint);
  const marks = [];
  for (let i = 0; i < 26; i += 1) {
    const u = rng() + rng() - 1;
    const v = rng() + rng() - 1;
    const centre = pt(cx + (u * width) / 2, cy + (v * height) / 2);
    const half = rng.between(10, 44) * (1 - Math.abs(u) * 0.5);
    const a = polar(centre.x, centre.y, half, angle + rng.between(-4, 4));
    const b = polar(centre.x, centre.y, -half, angle + rng.between(-4, 4));
    marks.push(
      path(polylineD([a, b]), {
        stroke: i % 5 === 0 ? INK : colour,
        'stroke-width': rng.between(1.4, 3.6),
        opacity: i % 5 === 0 ? 0.35 : 0.8,
      }),
    );
  }
  return group({ fill: 'none', 'stroke-linecap': 'round' }, ...marks);
}

/**
 * A refinished area: inside `radius`, everything to the right of a masking
 * line carries a slightly different tone and the fine stipple of fresh paint.
 */
export function repaint({ cx, cy, radius = 160, paint, rng, id = 'repaint' }) {
  const tone = paint.dark ? blend(paint.base, '#FFFFFF', 0.07) : blend(paint.base, INK, 0.07);
  const edge = [];
  for (let i = 0; i <= 8; i += 1) {
    edge.push(pt(cx - radius * 0.12 + rng.between(-7, 7), cy - radius + (2 * radius * i) / 8, 40));
  }
  const region = roundedPath([
    ...edge,
    pt(cx + radius * 1.2, cy + radius),
    pt(cx + radius * 1.2, cy - radius),
  ]);
  const stipple = [];
  for (let i = 0; i < 90; i += 1) {
    const p = polar(cx + radius * 0.4, cy, radius * 0.75 * Math.sqrt(rng()), rng.between(0, 360));
    stipple.push(circle(p.x, p.y, rng.between(0.9, 1.9), { fill: paint.line, opacity: 0.34 }));
  }
  return group(
    null,
    `<clipPath id="${id}"><circle cx="${num(cx)}" cy="${num(cy)}" r="${num(radius)}"/></clipPath>`,
    group({ 'clip-path': `url(#${id})` }, path(region, { fill: tone }), ...stipple),
    group(
      { 'clip-path': `url(#${id})` },
      path(roundedPath(edge, { closed: false }), {
        fill: 'none',
        stroke: paint.line,
        'stroke-width': 2,
        'stroke-dasharray': '11 7',
      }),
    ),
  );
}

/** A brushed touch-up: a small patch that does not quite match. */
export function touchUp({ cx, cy, paint, rng }) {
  const tone = paint.dark ? blend(paint.base, '#FFFFFF', 0.12) : blend(paint.base, INK, 0.12);
  return group(
    null,
    path(blob(cx, cy, 34, rng, 8, 0.45), {
      fill: tone,
      stroke: paint.line,
      'stroke-width': 1.5,
      'stroke-opacity': 0.7,
    }),
    path(polylineD([pt(cx - 18, cy + 6), pt(cx + 4, cy - 4), pt(cx + 20, cy + 2)]), {
      fill: 'none',
      stroke: paint.line,
      'stroke-width': 1.2,
      opacity: 0.5,
    }),
    path(polylineD([pt(cx - 12, cy + 14), pt(cx + 14, cy + 10)]), {
      fill: 'none',
      stroke: paint.line,
      'stroke-width': 1.2,
      opacity: 0.4,
    }),
  );
}

/** A single paint chip down to the primer. */
export function paintChip({ cx, cy, paint, rng }) {
  return group(
    null,
    path(blob(cx, cy, 19, rng, 6, 0.6), {
      fill: exposed(paint),
      stroke: INK,
      'stroke-width': 1.4,
      'stroke-opacity': 0.7,
    }),
    path(blob(cx + 2, cy + 1, 7, rng, 5, 0.6), { fill: MATERIAL.alloyDark, opacity: 0.8 }),
  );
}

/** Surface rust: brown blotches with darker pitting. */
export function rust({ cx, cy, width = 220, height = 60, count = 9, rng }) {
  const marks = [];
  for (let i = 0; i < count; i += 1) {
    const x = cx + (width / 2) * (rng() + rng() - 1);
    const y = cy + (height / 2) * (rng() + rng() - 1);
    const r = rng.between(9, 26);
    marks.push(
      path(blob(x, y, r, rng, 7, 0.55), {
        fill: MATERIAL.rust,
        stroke: '#5E3B27',
        'stroke-width': 1.2,
        opacity: 0.92,
      }),
    );
    for (let j = 0; j < 4; j += 1) {
      const p = polar(x, y, r * 0.6 * rng(), rng.between(0, 360));
      marks.push(circle(p.x, p.y, rng.between(1, 2.4), { fill: '#5E3B27' }));
    }
  }
  return group(null, ...marks);
}

/** Corrosion breaking out along an edge: paint blisters above a rusty seam. */
export function edgeCorrosion({ cx, cy, width = 260, paint, rng }) {
  const blisters = [];
  for (let i = 0; i < 16; i += 1) {
    const x = cx + (width / 2) * (rng() + rng() - 1);
    const y = cy - rng.between(8, 46);
    blisters.push(
      circle(x, y, rng.between(3, 8), {
        fill: 'none',
        stroke: paint.line,
        'stroke-width': 1.5,
        opacity: 0.85,
      }),
    );
  }
  return group(null, rust({ cx, cy: cy + 4, width, height: 26, count: 11, rng }), ...blisters);
}

/** A stain on upholstery: a faint tide mark. */
export function stain({ cx, cy, radius = 70, tone, rng }) {
  return group(
    null,
    path(blob(cx, cy, radius, rng, 9, 0.5), {
      fill: tone,
      'fill-opacity': 0.2,
      stroke: tone,
      'stroke-width': 2,
      'stroke-opacity': 0.55,
    }),
    path(blob(cx + radius * 0.5, cy + radius * 0.2, radius * 0.4, rng, 7, 0.5), {
      fill: tone,
      'fill-opacity': 0.14,
      stroke: tone,
      'stroke-width': 1.5,
      'stroke-opacity': 0.4,
    }),
  );
}

/** Wear on a seat bolster: creases and a rubbed, lighter patch. */
export function bolsterWear({ cx, cy, trim, rng, angle = 78 }) {
  const worn = blend(trim.base, PAPER, 0.4);
  const marks = [path(blob(cx, cy, 46, rng, 8, 0.5), { fill: worn, opacity: 0.55 })];
  for (let i = 0; i < 9; i += 1) {
    const centre = pt(cx + rng.between(-34, 34), cy + rng.between(-52, 52));
    const half = rng.between(10, 26);
    const a = polar(centre.x, centre.y, half, angle + rng.between(-18, 18));
    const b = polar(centre.x, centre.y, -half, angle + rng.between(-18, 18));
    marks.push(
      path(polylineD([a, pt(centre.x + rng.between(-3, 3), centre.y), b]), {
        fill: 'none',
        stroke: INK,
        'stroke-width': 1.5,
        opacity: 0.55,
        'stroke-linecap': 'round',
      }),
    );
  }
  return group(null, ...marks);
}

/** A hairline scratch: long, thin and slightly bowed. */
export function hairline({ cx, cy, length = 300, angle = -24 }) {
  const a = polar(cx, cy, -length / 2, angle);
  const b = polar(cx, cy, length / 2, angle);
  const mid = polar(cx, cy, 10, angle + 90);
  return path(`M${num(a.x)} ${num(a.y)}Q${num(mid.x)} ${num(mid.y)} ${num(b.x)} ${num(b.y)}`, {
    fill: 'none',
    stroke: '#C4CCC9',
    'stroke-width': 1.6,
    'stroke-linecap': 'round',
  });
}

/** A stone chip in glass: a small bullseye with short radiating cracks. */
export function glassChip({ cx, cy, rng }) {
  const cracks = [];
  for (let i = 0; i < 6; i += 1) {
    const angle = 60 * i + rng.between(-18, 18);
    cracks.push(
      path(
        polylineD([
          polar(cx, cy, 7, angle),
          polar(cx, cy, rng.between(17, 32), angle + rng.between(-8, 8)),
        ]),
        { stroke: '#E3E9E6', 'stroke-width': 1.8 },
      ),
    );
  }
  return group(
    { fill: 'none', 'stroke-linecap': 'round' },
    ...cracks,
    circle(cx, cy, 8, {
      fill: '#E3E9E6',
      'fill-opacity': 0.5,
      stroke: '#E3E9E6',
      'stroke-width': 1.8,
    }),
  );
}

/** Worn fabric along a fold: a pale band with frayed fibres. */
export function fabricWear({ cx, cy, length = 220, angle = -62, rng }) {
  const fibres = [];
  for (let i = 0; i < 30; i += 1) {
    const base = polar(cx, cy, (rng() - 0.5) * length, angle);
    const tip = polar(base.x, base.y, rng.between(5, 15), angle + 90 + rng.between(-50, 50));
    fibres.push(
      path(polylineD([base, tip]), { stroke: '#B9BEBB', 'stroke-width': 1.3, opacity: 0.85 }),
    );
  }
  const a = polar(cx, cy, -length / 2, angle);
  const b = polar(cx, cy, length / 2, angle);
  return group(
    { fill: 'none', 'stroke-linecap': 'round' },
    path(polylineD([a, b]), { stroke: '#8C928F', 'stroke-width': 9, opacity: 0.55 }),
    ...fibres,
  );
}

/** A trim strip coming away: a lifted end standing off its panel. */
export function trimLifting({ cx, cy, trim }) {
  const strip = roundedPath([
    pt(cx - 120, cy - 14, 6),
    pt(cx + 70, cy - 14, 6),
    pt(cx + 112, cy - 44, 6),
    pt(cx + 118, cy - 22, 6),
    pt(cx + 76, cy + 12, 6),
    pt(cx - 120, cy + 12, 6),
  ]);
  return group(
    null,
    path(
      roundedPath([
        pt(cx + 30, cy - 14),
        pt(cx + 118, cy - 14),
        pt(cx + 118, cy + 12),
        pt(cx + 30, cy + 12),
      ]),
      { fill: INK, opacity: 0.5 },
    ),
    path(strip, { fill: MATERIAL.alloyShade, stroke: INK, 'stroke-width': 2 }),
    path(polylineD([pt(cx + 62, cy - 12), pt(cx + 70, cy + 10)]), {
      fill: 'none',
      stroke: trim.line,
      'stroke-width': 1.2,
      opacity: 0.6,
    }),
  );
}
