// Documents plate: an illustrated registration book spread. Vehicle particulars
// that the listing already publishes are legible; every personal detail and
// every identifier is a solid redaction bar, as it would be after review.

import { plate } from '../lib/plate.js';
import { FONT_FAMILY, INK, PLATE_WIDTH } from '../lib/style.js';
import { circle, el, group, line, rect, text } from '../lib/svg.js';

export const REDACTION_CAPTION = 'Published with personal details redacted';

const PAGE = '#FAF9F3';
const SPREAD = { x: 200, y: 128, width: 1200, height: 760 };
const ROW = 50;
const BAR_HEIGHT = 24;

const type = (size, weight = 400, extra = {}) => ({
  'font-family': FONT_FAMILY,
  'font-size': size,
  'font-weight': weight,
  fill: INK,
  ...extra,
});

const titleCase = (value) =>
  String(value)
    .replace(/_/g, ' ')
    .replace(/^\w/, (c) => c.toUpperCase());

function vehicleRows(vehicle) {
  const known = (value, format = String) =>
    value === undefined || value === null ? 'Unknown' : format(value);
  const registered = [vehicle.registration_region, vehicle.registration_year]
    .filter(Boolean)
    .join(', ');
  return [
    ['Make', known(vehicle.make)],
    ['Model', [vehicle.model, vehicle.trim].filter(Boolean).join(' ')],
    ['Body type', known(vehicle.body_type, titleCase)],
    ['Year of manufacture', known(vehicle.year)],
    ['Colour', known(vehicle.exterior_color)],
    ['Engine capacity', known(vehicle.engine_cc, (cc) => `${cc} cc`)],
    ['Fuel', known(vehicle.fuel_type, titleCase)],
    ['Seating capacity', known(vehicle.seats)],
    ['Registered in', registered || 'Unknown'],
    ['Chassis no.', { redact: 236 }],
    ['Engine no.', { redact: 180 }],
  ];
}

const OWNER_ROWS = [
  ['Registration no.', { redact: 150 }],
  ["Owner's name", { redact: 250 }],
  ["Father's or husband's name", { redact: 220 }],
  ['National identity no.', { redact: 196 }],
  ['Address', { redact: 264 }],
  ['', { redact: 180 }],
  ['Date of registration', { redact: 130 }],
  ['Signature of owner', { redact: 110 }],
];

function page(x, heading, rows, number) {
  const left = x + 48;
  const valueX = x + 286;
  const top = SPREAD.y + 70;
  const out = [
    text(
      left,
      top,
      'MOTOR VEHICLE REGISTRATION BOOK',
      type(14, 600, { 'letter-spacing': 2.2, opacity: 0.75 }),
    ),
    line(left, top + 22, x + SPREAD.width / 2 - 48, top + 22, { stroke: INK, 'stroke-width': 1.5 }),
    text(left, top + 68, heading, type(21, 600)),
  ];
  rows.forEach(([label, value], i) => {
    const y = top + 126 + i * ROW;
    if (label) out.push(text(left, y, label, type(16, 400, { opacity: 0.72 })));
    out.push(
      typeof value === 'object'
        ? rect(valueX, y - BAR_HEIGHT + 5, value.redact, BAR_HEIGHT, { fill: INK, rx: 3 })
        : text(valueX, y, value, type(17, 500)),
    );
    out.push(
      line(left, y + 14, x + SPREAD.width / 2 - 48, y + 14, {
        stroke: INK,
        'stroke-width': 1,
        opacity: 0.16,
      }),
    );
  });
  out.push(
    text(
      x + SPREAD.width / 4,
      SPREAD.y + SPREAD.height - 28,
      `Page ${number}`,
      type(14, 400, { 'text-anchor': 'middle', opacity: 0.6 }),
    ),
  );
  return out;
}

// A blank seal: concentric rings only, so no real authority's emblem is imitated.
function blankSeal(cx, cy) {
  return [27, 21].map((r) =>
    circle(cx, cy, r, { fill: 'none', stroke: INK, 'stroke-width': 1.5, opacity: 0.55 }),
  );
}

export function documentPlate({ vehicle }) {
  const { x, y, width, height } = SPREAD;
  const middle = x + width / 2;
  const content = group(
    null,
    rect(x + 4, y + 12, width - 8, height, {
      fill: INK,
      opacity: 0.16,
      rx: 12,
      filter: 'url(#soft-shadow)',
    }),
    rect(x, y, width, height, { fill: PAGE, stroke: INK, 'stroke-width': 3, rx: 10 }),
    line(middle, y, middle, y + height, { stroke: INK, 'stroke-width': 1.5, opacity: 0.5 }),
    ...page(x, 'Particulars of owner', OWNER_ROWS, 2),
    ...page(middle, 'Particulars of vehicle', vehicleRows(vehicle), 3),
    ...blankSeal(middle - 78, y + 54),
    el(
      'g',
      null,
      text(
        PLATE_WIDTH / 2,
        y + height + 74,
        REDACTION_CAPTION,
        type(25, 500, { 'text-anchor': 'middle' }),
      ),
    ),
  );
  return {
    svg: plate({
      content,
      label: 'Registration book',
      notice: 'Illustration \u2014 demo document, not a real registration book',
    }),
    anchors: {},
  };
}
