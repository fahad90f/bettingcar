// The plate itself: paper, the drawing, and the caption that keeps every image
// honest when it is opened on its own.

import { FONT_FAMILY, INK, LINE, PAPER, PLATE_HEIGHT, PLATE_WIDTH } from './style.js';
import { circle, el, ellipse, group, rect, text } from './svg.js';

export const NOTICE = 'Illustration \u2014 demo vehicle, not a photograph';

const MARGIN_X = 64;
const CAPTION_BASELINE = PLATE_HEIGHT - 42;
const SOFT = 'soft-shadow';

function caption(notice, label) {
  const base = { 'font-family': FONT_FAMILY, 'font-size': 23, fill: INK };
  return group(
    null,
    text(MARGIN_X, CAPTION_BASELINE, notice, { ...base, 'font-weight': 500 }),
    label &&
      text(PLATE_WIDTH - MARGIN_X, CAPTION_BASELINE, label, {
        ...base,
        'font-weight': 400,
        'text-anchor': 'end',
        opacity: 0.72,
      }),
  );
}

/**
 * Wraps drawing markup into a complete plate.
 * @param {object} options
 * @param {string} options.content  drawing markup in plate pixels
 * @param {string} options.label    short view name shown at the lower right
 * @param {string} [options.notice] overrides the standard illustration notice
 */
export function plate({ content, label, notice = NOTICE }) {
  return el(
    'svg',
    {
      xmlns: 'http://www.w3.org/2000/svg',
      width: PLATE_WIDTH,
      height: PLATE_HEIGHT,
      viewBox: `0 0 ${PLATE_WIDTH} ${PLATE_HEIGHT}`,
    },
    el(
      'defs',
      null,
      el(
        'filter',
        { id: SOFT, x: '-20%', y: '-300%', width: '140%', height: '700%' },
        el('feGaussianBlur', { stdDeviation: 9 }),
      ),
    ),
    rect(0, 0, PLATE_WIDTH, PLATE_HEIGHT, { fill: PAPER }),
    content,
    caption(notice, label),
  );
}

/** Soft contact shadow on the ground under an object spanning x0..x1. */
export function groundShadow(x0, x1, groundY, { strength = 0.26, depth = 13 } = {}) {
  const cx = (x0 + x1) / 2;
  return ellipse(cx, groundY + depth * 0.45, (x1 - x0) / 2, depth, {
    fill: INK,
    opacity: strength,
    filter: `url(#${SOFT})`,
  });
}

/**
 * A circular detail view, the drafting convention for an enlarged part.
 * `content` is clipped to the circle; `overlay` (markers) is drawn above it.
 */
export function loupe({ cx, cy, r, content, overlay = '', background = PAPER }) {
  const id = 'loupe';
  return group(
    null,
    el('clipPath', { id }, circle(cx, cy, r)),
    group(
      { 'clip-path': `url(#${id})` },
      circle(cx, cy, r, { fill: background }),
      content,
      overlay,
    ),
    circle(cx, cy, r, { fill: 'none', stroke: INK, 'stroke-width': LINE }),
  );
}
