// The shared visual language of the plates: one paper, one ink, two line
// weights and a small set of flat material colours.

import { blend, isDark, luminance } from './color.js';

export const PLATE_WIDTH = 1600;
export const PLATE_HEIGHT = 1200;

export const PAPER = '#F1F1EC';
export const INK = '#18211F';

/** Stroke widths in plate pixels. They never scale with the drawing. */
export const LINE = 3;
export const LINE_FINE = 2;

export const FONT_FAMILY = "'Inter', sans-serif";

export const MATERIAL = {
  glass: '#2F3B3A',
  glassDeep: '#222C2B',
  glassLine: '#73807D',
  mirrorGlass: '#9DAAA7',
  tyre: '#2B302F',
  void: '#252A29',
  trim: '#353B3A',
  alloy: '#CDD0CC',
  alloyShade: '#A9AEAA',
  alloyDark: '#5E6462',
  brake: '#7B8280',
  lampClear: '#E3E7E3',
  lampLens: '#9BA6A3',
  lampRed: '#A5443A',
  lampAmber: '#C98B3C',
  chrome: '#D5D8D4',
  rubber: '#2F3433',
  plate: '#F7F7F3',
  highVoltage: '#D9772B',
  rust: '#8A5A3B',
  marker: '#C8472B',
};

/** Paint with its single form shade and the line colour that stays visible on it. */
export function paintSet(paint) {
  const dark = isDark(paint);
  return {
    base: paint,
    shade: dark ? blend(paint, '#FFFFFF', 0.1) : blend(paint, INK, 0.14),
    line: dark ? blend(paint, PAPER, 0.42) : INK,
    dark,
    light: luminance(paint) > 0.6,
  };
}

/** Ink line defaults applied to a group; individual shapes override as needed. */
export const inkGroup = (extra = {}) => ({
  fill: 'none',
  stroke: INK,
  'stroke-width': LINE,
  'stroke-linejoin': 'round',
  'stroke-linecap': 'round',
  ...extra,
});
