// The catalogue of plate kinds: which guided-capture slot each one fills, how
// it is named and described, and which view draws it.

import { colourWord, formatKm, vehicleName } from './inventory.js';
import { bootPlate } from './views/boot.js';
import { clusterPlate } from './views/cluster.js';
import { dashboardPlate } from './views/dashboard.js';
import { REDACTION_CAPTION, documentPlate } from './views/document.js';
import { frontPlate, rearPlate } from './views/ends.js';
import { engineBayPlate } from './views/engineBay.js';
import { frontSeatsPlate } from './views/frontSeats.js';
import { rearSeatsPlate } from './views/rearSeats.js';
import { sidePlate } from './views/side.js';
import { twoViewPlate } from './views/twoView.js';
import { wheelsPlate } from './views/wheels.js';

const illustration = (text) => `${text} (illustration)`;
const painted = (v) => `${colourWord(v)} ${vehicleName(v)}`;

const ENGINE_LAYOUT = {
  hybrid: 'hybrid layout with inverter',
  diesel: 'turbocharged diesel layout',
  petrol: 'petrol layout',
};

/**
 * slot:     code from config/market.json photo_slots, or null where none applies
 * category: only for kinds without a slot; slotted kinds take the slot's category
 * zoom:     the detail scene a fault close-up of this plate zooms into
 */
export const PLATES = {
  // The clean left side elevation is every entry's first image, which is what
  // consumers show as the cover. It fills the left side slot.
  cover: {
    slot: 'left_side',
    slug: 'cover',
    zoom: 'left',
    caption: () => illustration('Left side'),
    alt: (v) => `Illustration: left side of a ${painted(v)}`,
    render: (c) => sidePlate({ spec: c.spec, paint: c.paint, side: 'left' }),
  },
  // A flat elevation cannot honestly imitate a three-quarter photograph, so
  // those two slots are filled by sheets of two elevations and say so.
  front_two_view: {
    slot: 'front_three_quarter',
    slug: 'front-and-left-side',
    caption: () => illustration('Front and left side, two elevations'),
    alt: (v) =>
      `Illustration: front and left side of a ${painted(v)}, drawn as two elevations side by side in place of a front three-quarter view; the number plate is blank`,
    render: (c) => twoViewPlate({ spec: c.spec, paint: c.paint, end: 'front' }),
  },
  rear_two_view: {
    slot: 'rear_three_quarter',
    slug: 'rear-and-right-side',
    caption: () => illustration('Rear and right side, two elevations'),
    alt: (v) =>
      `Illustration: rear and right side of a ${painted(v)}, drawn as two elevations side by side in place of a rear three-quarter view; the number plate is blank`,
    render: (c) => twoViewPlate({ spec: c.spec, paint: c.paint, end: 'rear' }),
  },
  right_side: {
    slot: 'right_side',
    slug: 'right-side',
    zoom: 'right',
    caption: () => illustration('Right side'),
    alt: (v) => `Illustration: right side of a ${painted(v)}`,
    render: (c) => sidePlate({ spec: c.spec, paint: c.paint, side: 'right' }),
  },
  // An extra exterior plate outside the guided set: the cover already fills the left side slot.
  left_roof_up: {
    slot: null,
    category: 'exterior',
    slug: 'left-side-roof-raised',
    zoom: 'left_roof_up',
    caption: () => illustration('Left side, soft top raised'),
    alt: (v) => `Illustration: left side of a ${painted(v)} with the soft top raised`,
    render: (c) => sidePlate({ spec: c.spec, paint: c.paint, side: 'left', roofUp: true }),
  },
  front: {
    slot: 'front',
    slug: 'front',
    zoom: 'front',
    caption: () => illustration('Front'),
    alt: (v) => `Illustration: front of a ${painted(v)} with a blank number plate`,
    render: (c) => frontPlate({ spec: c.spec, paint: c.paint }),
  },
  rear: {
    slot: 'rear',
    slug: 'rear',
    zoom: 'rear',
    caption: () => illustration('Rear'),
    alt: (v) => `Illustration: rear of a ${painted(v)} with a blank number plate`,
    render: (c) => rearPlate({ spec: c.spec, paint: c.paint }),
  },
  dashboard: {
    slot: 'dashboard',
    slug: 'dashboard',
    zoom: 'dashboard',
    caption: () => illustration('Dashboard'),
    alt: (v) =>
      `Illustration: right-hand-drive dashboard of a ${vehicleName(v)}${v.interior_color ? `, interior in ${v.interior_color.toLowerCase()}` : ''}`,
    render: (c) => dashboardPlate(c),
  },
  odometer: {
    slot: 'odometer',
    slug: 'odometer',
    caption: (v) => illustration(`Odometer reading ${formatKm(v.mileage_km)}`),
    alt: (v) =>
      `Illustration: instrument cluster of a ${vehicleName(v)} with the odometer reading ${formatKm(v.mileage_km)}`,
    render: (c) => clusterPlate({ spec: c.spec, mileage: c.mileage }),
  },
  // The plate a reviewer sends back: the same cluster, too soft to read.
  odometer_soft: {
    slot: 'odometer',
    slug: 'odometer',
    caption: () => illustration('Odometer, out of focus'),
    alt: (v) =>
      `Illustration: instrument cluster of a ${vehicleName(v)}, drawn out of focus so that the odometer reading cannot be made out`,
    render: (c) => clusterPlate({ spec: c.spec, mileage: c.mileage, soft: true }),
  },
  odometer_retake: {
    slot: 'odometer',
    slug: 'odometer-retake',
    caption: (v) => illustration(`Odometer reading ${formatKm(v.mileage_km)}, retaken in focus`),
    alt: (v) =>
      `Illustration: instrument cluster of a ${vehicleName(v)} in focus, with the odometer reading ${formatKm(v.mileage_km)}; the retake of an out-of-focus plate`,
    render: (c) => clusterPlate({ spec: c.spec, mileage: c.mileage }),
  },
  front_seats: {
    slot: 'front_seats',
    slug: 'front-seats',
    zoom: 'front_seats',
    caption: () => illustration('Front seats'),
    alt: (v) =>
      `Illustration: front seats of a ${vehicleName(v)} seen through the open driver's door`,
    render: (c) => frontSeatsPlate(c),
  },
  rear_seats: {
    slot: 'rear_seats',
    slug: 'rear-seats',
    zoom: 'rear_seats',
    caption: () => illustration('Rear seats'),
    alt: (v) => `Illustration: rear seats of a ${vehicleName(v)}`,
    render: (c) => rearSeatsPlate(c),
  },
  boot: {
    slot: 'boot',
    slug: 'boot',
    caption: () => illustration('Boot'),
    alt: (v) => `Illustration: open boot of a ${painted(v)} showing the spare wheel and tool tray`,
    render: (c) => bootPlate({ spec: c.spec, paint: c.paint }),
  },
  engine_bay: {
    slot: 'engine_bay',
    slug: 'engine-bay',
    caption: () => illustration('Engine bay'),
    alt: (v) =>
      `Illustration: engine bay of a ${vehicleName(v)} seen from above, ${ENGINE_LAYOUT[v.fuel_type] ?? 'engine layout'}`,
    render: (c) => engineBayPlate({ spec: c.spec, paint: c.paint }),
  },
  wheels: {
    slot: 'wheels_tyres',
    slug: 'wheels-tyres',
    caption: () => illustration('Wheels and tyres'),
    alt: (v) => `Illustration: the four wheels and tyres of a ${vehicleName(v)}`,
    render: (c) => wheelsPlate({ spec: c.spec, kerbRash: c.kerbRash, seed: c.seed }),
  },
  documents: {
    slot: null,
    category: 'documents',
    slug: 'documents',
    caption: () => REDACTION_CAPTION,
    alt: (v) =>
      `Illustration: registration book pages for a ${vehicleName(v)} with every personal detail covered by a redaction bar`,
    render: (c) => documentPlate({ vehicle: c.vehicle }),
  },
};

/**
 * Every complete entry gets these: one plate for each required slot of
 * config/market.json, and the two square-on ends.
 */
export const BASE_SET = [
  'cover',
  'front_two_view',
  'rear_two_view',
  'right_side',
  'front',
  'rear',
  'dashboard',
  'odometer',
  'front_seats',
  'engine_bay',
];

/**
 * A draft submission has stopped half-way through the photos step of the
 * guided upload, so it has these plates and no others.
 */
export const DRAFT_SET = ['cover', 'front', 'dashboard', 'odometer'];

/** Added for the featured (acceptance) lot so every guided-capture slot is shown. */
export const FULL_SET_EXTRAS = ['rear_seats', 'boot', 'wheels', 'documents'];

/**
 * Slots whose plate can be drawn out of focus when a review note asks for the
 * photograph to be retaken: the soft plate takes the slot and the sharp one
 * is kept beside it as its replacement.
 */
export const OUT_OF_FOCUS = {
  odometer: { instead: 'odometer', soft: 'odometer_soft', retake: 'odometer_retake' },
};
