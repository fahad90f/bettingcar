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
  cover: {
    slot: 'front_three_quarter',
    slug: 'cover',
    zoom: 'left',
    caption: () => illustration('Left side'),
    alt: (v) => `Illustration: left side of a ${painted(v)}`,
    render: (c) => sidePlate({ spec: c.spec, paint: c.paint, side: 'left' }),
  },
  two_view: {
    slot: 'rear_three_quarter',
    slug: 'rear-and-right-side',
    caption: () => illustration('Rear and right side, two views'),
    alt: (v) =>
      `Illustration: rear and right side of a ${painted(v)}, drawn as two elevations in place of a rear three-quarter view`,
    render: (c) => twoViewPlate({ spec: c.spec, paint: c.paint }),
  },
  left_roof_up: {
    slot: 'left_side',
    slug: 'left-side-roof-raised',
    zoom: 'left_roof_up',
    caption: () => illustration('Left side, soft top raised'),
    alt: (v) => `Illustration: left side of a ${painted(v)} with the soft top raised`,
    render: (c) => sidePlate({ spec: c.spec, paint: c.paint, side: 'left', roofUp: true }),
  },
  right_side: {
    slot: 'right_side',
    slug: 'right-side',
    zoom: 'right',
    caption: () => illustration('Right side'),
    alt: (v) => `Illustration: right side of a ${painted(v)}`,
    render: (c) => sidePlate({ spec: c.spec, paint: c.paint, side: 'right' }),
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

/** Every entry gets these. */
export const BASE_SET = ['cover', 'front', 'rear', 'dashboard', 'odometer', 'engine_bay'];

/** Added for the featured (acceptance) lot so every guided-capture slot is shown. */
export const FULL_SET_EXTRAS = [
  'two_view',
  'right_side',
  'front_seats',
  'rear_seats',
  'boot',
  'wheels',
  'documents',
];
