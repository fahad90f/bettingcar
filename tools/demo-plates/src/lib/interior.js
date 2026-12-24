// Interior trim colours. The inventory names the cabin colour in words; each
// maps to a flat base, one shade and a line colour that stays legible on it.

import { INK } from './style.js';

const TRIM = {
  black: { base: '#3A3F40', shade: '#2D3233', light: '#4C5253', line: '#8A9391' },
  grey: { base: '#8E9492', shade: '#787E7C', light: '#A6ABA8', line: INK },
  beige: { base: '#CFC2A3', shade: '#B8AA89', light: '#DED4BB', line: INK },
  brown: { base: '#7C5C47', shade: '#66493A', light: '#916F59', line: INK },
};

/** Upper dashboards and carpets are charcoal whatever the trim colour. */
export const CHARCOAL = TRIM.black;

export const HEADLINER = '#D3D5CF';
export const DAYLIGHT = '#DDE2DE';
export const STITCH_RED = '#B8392E';

/**
 * @param {string} [name] the inventory's interior colour, e.g. "Black with red stitching"
 * @returns trim colours plus `stitch`, set when the name calls for contrast stitching
 */
export function interiorSet(name = 'Black') {
  const lower = name.toLowerCase();
  const key = Object.keys(TRIM).find((colour) => lower.includes(colour)) ?? 'black';
  return { ...TRIM[key], key, stitch: lower.includes('red stitching') ? STITCH_RED : null };
}
