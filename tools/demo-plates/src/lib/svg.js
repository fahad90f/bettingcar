// Minimal SVG string builders. Numbers are rounded to two decimals so that the
// markup, and therefore the rendered plate, is identical on every run.

export function num(value) {
  const rounded = Math.round(value * 100) / 100;
  return String(Object.is(rounded, -0) ? 0 : rounded);
}

const ESCAPES = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' };

export function escapeText(value) {
  return String(value).replace(/[&<>"]/g, (ch) => ESCAPES[ch]);
}

const UNESCAPES = Object.fromEntries(Object.entries(ESCAPES).map(([ch, entity]) => [entity, ch]));

export function unescapeText(value) {
  return String(value).replace(/&(?:amp|lt|gt|quot);/g, (entity) => UNESCAPES[entity]);
}

export function el(name, attrs, ...children) {
  let out = `<${name}`;
  for (const [key, value] of Object.entries(attrs ?? {})) {
    if (value === undefined || value === null || value === false) continue;
    out += ` ${key}="${typeof value === 'number' ? num(value) : escapeText(value)}"`;
  }
  const body = children.flat(Infinity).filter(Boolean).join('');
  return body ? `${out}>${body}</${name}>` : `${out}/>`;
}

export const group = (attrs, ...children) => el('g', attrs, ...children);

export const path = (d, attrs) => el('path', { d, ...attrs });

export const circle = (cx, cy, r, attrs) => el('circle', { cx, cy, r, ...attrs });

export const ellipse = (cx, cy, rx, ry, attrs) => el('ellipse', { cx, cy, rx, ry, ...attrs });

export const line = (x1, y1, x2, y2, attrs) => el('line', { x1, y1, x2, y2, ...attrs });

export const rect = (x, y, width, height, attrs) => el('rect', { x, y, width, height, ...attrs });

export const text = (x, y, content, attrs) => el('text', { x, y, ...attrs }, escapeText(content));
