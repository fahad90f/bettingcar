// A drawing surface that takes model coordinates (millimetres, y up) and emits
// plate pixels. Views decide the scale and origin; drawings never see pixels,
// so the same vehicle code renders a whole elevation or a zoomed detail with
// identical line weights.

import { pt, roundedPath } from './geom.js';
import { FONT_FAMILY, INK, LINE, LINE_FINE } from './style.js';
import { circle, el, ellipse, group, num, path, text } from './svg.js';

/**
 * @param {object} frame
 * @param {number} frame.scale   plate pixels per model millimetre
 * @param {number} frame.originX plate x of model x = 0
 * @param {number} frame.originY plate y of model y = 0 (the ground line)
 * @param {boolean} [frame.mirror] flip horizontally about model x = `span / 2`
 * @param {number} [frame.span]  model width used when mirroring
 */
export function createView({ scale, originX, originY, mirror = false, span = 0 }) {
  const x = (mx) => originX + (mirror ? span - mx : mx) * scale;
  const y = (my) => originY - my * scale;
  const map = (points) => points.map((p) => pt(x(p.x), y(p.y), (p.r ?? 0) * scale));
  return { scale, mirror, x, y, map, len: (mm) => mm * scale, point: (mx, my) => pt(x(mx), y(my)) };
}

export class Sketch {
  /** `id` prefixes clip-path ids and must be unique within one plate. */
  constructor(view, id = 'k') {
    this.view = view;
    this.id = id;
    this.parts = [];
    this.clips = new Map();
  }

  /** Registers a clip region in model coordinates and returns its name. */
  defineClip(name, points) {
    this.clips.set(name, { id: `${this.id}-${name}`, d: this.d(points) });
    return name;
  }

  d(points, closed = true) {
    return roundedPath(this.view.map(points), { closed });
  }

  #emit(svg, clip) {
    if (!clip) {
      this.parts.push(svg);
      return;
    }
    const region = this.clips.get(clip);
    if (!region) throw new Error(`Unknown clip region "${clip}"`);
    this.parts.push(group({ 'clip-path': `url(#${region.id})` }, svg));
  }

  /** A closed, filled outline. Pass `stroke: null` for a fill without a line. */
  shape(points, { fill, stroke = INK, width = LINE, clip, opacity, dash } = {}) {
    this.#emit(
      path(this.d(points, true), {
        fill: fill ?? 'none',
        stroke: stroke ?? 'none',
        'stroke-width': stroke ? width : undefined,
        'stroke-dasharray': dash,
        opacity,
      }),
      clip,
    );
  }

  /** An open line through `points`. */
  line(points, { stroke = INK, width = LINE_FINE, clip, opacity, dash } = {}) {
    this.#emit(
      path(this.d(points, false), {
        fill: 'none',
        stroke,
        'stroke-width': width,
        'stroke-dasharray': dash,
        opacity,
      }),
      clip,
    );
  }

  circle(cx, cy, r, { fill, stroke = INK, width = LINE, clip, opacity, dash } = {}) {
    this.#emit(
      circle(this.view.x(cx), this.view.y(cy), this.view.len(r), {
        fill: fill ?? 'none',
        stroke: stroke ?? 'none',
        'stroke-width': stroke ? width : undefined,
        'stroke-dasharray': dash,
        opacity,
      }),
      clip,
    );
  }

  ellipse(cx, cy, rx, ry, { fill, stroke = INK, width = LINE, clip, opacity, rotate = 0 } = {}) {
    const px = this.view.x(cx);
    const py = this.view.y(cy);
    const turn = this.view.mirror ? rotate : -rotate;
    this.#emit(
      ellipse(px, py, this.view.len(rx), this.view.len(ry), {
        fill: fill ?? 'none',
        stroke: stroke ?? 'none',
        'stroke-width': stroke ? width : undefined,
        opacity,
        transform: rotate ? `rotate(${num(turn)} ${num(px)} ${num(py)})` : undefined,
      }),
      clip,
    );
  }

  /** A rounded rectangle centred on (cx, cy). */
  box(cx, cy, width, height, r = 0, options = {}) {
    const hw = width / 2;
    const hh = height / 2;
    this.shape(
      [
        pt(cx - hw, cy + hh, r),
        pt(cx + hw, cy + hh, r),
        pt(cx + hw, cy - hh, r),
        pt(cx - hw, cy - hh, r),
      ],
      options,
    );
  }

  /** Text at a model position. `size` is in plate pixels and does not scale. */
  text(
    x,
    y,
    content,
    {
      size = 20,
      weight = 500,
      anchor = 'middle',
      fill = INK,
      opacity,
      spacing,
      clip,
      tabular,
    } = {},
  ) {
    this.#emit(
      text(this.view.x(x), this.view.y(y), content, {
        'font-family': FONT_FAMILY,
        'font-size': size,
        'font-weight': weight,
        'text-anchor': anchor,
        'letter-spacing': spacing,
        'font-feature-settings': tabular ? "'tnum' 1" : undefined,
        fill,
        opacity,
      }),
      clip,
    );
  }

  /** A round bar or tube of `bore` millimetres, drawn as a cased line. */
  tube(points, { fill, bore, clip }) {
    const core = Math.max(LINE + 1, this.view.len(bore));
    this.line(points, { stroke: INK, width: core + 2 * LINE_FINE, clip });
    this.line(points, { stroke: fill, width: core, clip });
  }

  /** Adds ready-made plate-space SVG (wheels, markers and other parts). */
  add(svg, clip) {
    this.#emit(svg, clip);
  }

  toString() {
    const defs = [...this.clips.values()].map((c) => el('clipPath', { id: c.id }, path(c.d)));
    return group(
      { 'stroke-linejoin': 'round', 'stroke-linecap': 'round' },
      defs.length ? el('defs', null, ...defs) : '',
      ...this.parts,
    );
  }
}
