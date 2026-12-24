// Plane geometry shared by every drawing: points, sampled arcs and the rounded
// outline builder that gives the plates their soft-cornered, drafted look.

import { num } from './svg.js';

export const pt = (x, y, r = 0) => ({ x, y, r });

export const lerp = (a, b, t) => a + (b - a) * t;

const distance = (p, q) => Math.hypot(q.x - p.x, q.y - p.y);

export const rad = (deg) => (deg * Math.PI) / 180;

/** Point on a circle. Angles are in degrees, measured from +x towards +y. */
export const polar = (cx, cy, r, deg) =>
  pt(cx + r * Math.cos(rad(deg)), cy + r * Math.sin(rad(deg)));

/** Samples an arc as points, inclusive of both ends, in the direction from → to. */
export function arcPoints(cx, cy, r, fromDeg, toDeg, stepDeg = 3) {
  const steps = Math.max(2, Math.ceil(Math.abs(toDeg - fromDeg) / stepDeg));
  const points = [];
  for (let i = 0; i <= steps; i += 1) {
    points.push(polar(cx, cy, r, lerp(fromDeg, toDeg, i / steps)));
  }
  return points;
}

const moveTo = (p) => `M${num(p.x)} ${num(p.y)}`;
const lineTo = (p) => `L${num(p.x)} ${num(p.y)}`;
const curveTo = (c1, c2, p) =>
  `C${num(c1.x)} ${num(c1.y)} ${num(c2.x)} ${num(c2.y)} ${num(p.x)} ${num(p.y)}`;

// A corner is replaced by a circular fillet. The fillet never uses more than
// half of either adjoining edge, so neighbouring large radii blend into one
// continuous curve instead of overlapping.
function fillet(prev, corner, next) {
  const lenIn = distance(corner, prev);
  const lenOut = distance(corner, next);
  if (!corner.r || lenIn < 1e-6 || lenOut < 1e-6) return null;

  const inDir = pt((prev.x - corner.x) / lenIn, (prev.y - corner.y) / lenIn);
  const outDir = pt((next.x - corner.x) / lenOut, (next.y - corner.y) / lenOut);
  const cos = Math.max(-1, Math.min(1, inDir.x * outDir.x + inDir.y * outDir.y));
  const turn = Math.PI - Math.acos(cos);
  if (turn < 1e-3) return null;

  const tangent = Math.min(corner.r * Math.tan(turn / 2), lenIn / 2, lenOut / 2);
  const handle = tangent * (1 - ((4 / 3) * Math.tan(turn / 4)) / Math.tan(turn / 2));
  const start = pt(corner.x + inDir.x * tangent, corner.y + inDir.y * tangent);
  const end = pt(corner.x + outDir.x * tangent, corner.y + outDir.y * tangent);
  return {
    start,
    end,
    c1: pt(corner.x + inDir.x * handle, corner.y + inDir.y * handle),
    c2: pt(corner.x + outDir.x * handle, corner.y + outDir.y * handle),
  };
}

/**
 * Builds a path through `points`, rounding every corner that has a radius `r`.
 * Open paths keep their first and last point sharp.
 */
export function roundedPath(points, { closed = true } = {}) {
  const count = points.length;
  if (count < 2) return '';
  const at = (i) => points[(i + count) % count];
  const corners = points.map((corner, i) =>
    closed || (i > 0 && i < count - 1) ? fillet(at(i - 1), corner, at(i + 1)) : null,
  );

  const first = corners[0];
  let d = moveTo(first ? first.end : points[0]);
  for (let i = 1; i <= (closed ? count : count - 1); i += 1) {
    const corner = corners[i % count];
    if (corner) {
      d += lineTo(corner.start) + curveTo(corner.c1, corner.c2, corner.end);
    } else {
      d += lineTo(at(i));
    }
  }
  return closed ? `${d}Z` : d;
}
