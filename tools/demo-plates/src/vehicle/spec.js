// Turns an inventory vehicle into the dimensional spec every view draws from.
// One spec per vehicle is what keeps a lot's side, front and rear plates in
// agreement with each other.

import { CITY_CAR_MAX_CC, GENERIC, MODELS } from './profiles.js';

// Design ratios per body style. Heights are fractions of overall height,
// lengths along the car are fractions of the wheelbase unless noted in mm.
const DESIGN = {
  sedan: {
    roofRatio: 0.72,
    noseH: 0.525,
    bumperH: 0.3,
    chinLift: 10,
    cowlBack: 0.125,
    cowlH: 0.665,
    screenRake: 28,
    roofDrop: 38,
    peakAt: 0.62,
    beltF: 0.675,
    beltRise: 55,
    roofRail: 42,
    bPillarAt: 0.6,
    archGap: 55,
    sillH: 115,
    radius: 1,
    cladding: 0,
    roofRails: false,
    steps: false,
    tail: { kind: 'deck', deckH: 0.765, deckLen: 0.44, rake: 23 },
  },
  hatchback: {
    roofRatio: 0.74,
    noseH: 0.5,
    bumperH: 0.29,
    chinLift: 10,
    cowlBack: 0.11,
    cowlH: 0.665,
    screenRake: 31,
    roofDrop: 40,
    peakAt: 0.55,
    beltF: 0.665,
    beltRise: 70,
    roofRail: 42,
    bPillarAt: 0.6,
    archGap: 55,
    sillH: 115,
    radius: 1,
    cladding: 0,
    roofRails: false,
    steps: false,
    tail: { kind: 'hatch', roofEnd: 0.42, roofEndDrop: 70, breakBack: 0.1, breakH: 0.7 },
  },
  suv: {
    roofRatio: 0.78,
    noseH: 0.62,
    bumperH: 0.37,
    chinLift: 50,
    cowlBack: 0.13,
    cowlH: 0.7,
    screenRake: 33,
    roofDrop: 40,
    peakAt: 0.52,
    beltF: 0.7,
    beltRise: 60,
    roofRail: 45,
    bPillarAt: 0.585,
    archGap: 75,
    sillH: 150,
    radius: 1,
    cladding: 55,
    roofRails: true,
    steps: false,
    tail: { kind: 'hatch', roofEnd: 0.33, roofEndDrop: 75, breakBack: 0.08, breakH: 0.74 },
  },
  crossover: {
    roofRatio: 0.76,
    noseH: 0.56,
    bumperH: 0.34,
    chinLift: 40,
    cowlBack: 0.12,
    cowlH: 0.68,
    screenRake: 30,
    roofDrop: 40,
    peakAt: 0.5,
    beltF: 0.69,
    beltRise: 90,
    roofRail: 42,
    bPillarAt: 0.59,
    archGap: 65,
    sillH: 130,
    radius: 1,
    cladding: 40,
    roofRails: false,
    steps: false,
    tail: { kind: 'hatch', roofEnd: 0.5, roofEndDrop: 110, breakBack: 0.1, breakH: 0.74 },
  },
  pickup: {
    roofRatio: 0.8,
    noseH: 0.6,
    bumperH: 0.4,
    chinLift: 20,
    cowlBack: 0.115,
    cowlH: 0.68,
    screenRake: 38,
    roofDrop: 35,
    peakAt: 0.5,
    beltF: 0.69,
    beltRise: 25,
    roofRail: 45,
    bPillarAt: 0.51,
    archGap: 90,
    sillH: 170,
    radius: 0.8,
    cladding: 45,
    roofRails: false,
    steps: true,
    tail: { kind: 'bed' },
  },
  convertible: {
    roofRatio: 0.7,
    noseH: 0.475,
    bumperH: 0.31,
    chinLift: 20,
    cowlBack: 0.255,
    cowlH: 0.645,
    screenRake: 31,
    roofDrop: 40,
    peakAt: 0.5,
    beltF: 0.645,
    beltRise: 40,
    roofRail: 0,
    bPillarAt: 0.72,
    archGap: 50,
    sillH: 105,
    radius: 1,
    cladding: 0,
    roofRails: false,
    steps: false,
    tail: { kind: 'roadster' },
  },
};

// Variants adjust a body style for cars that share its name but not its shape.
const VARIANTS = {
  'hatchback/city': {
    roofRatio: 0.8,
    cowlBack: 0.075,
    cowlH: 0.66,
    screenRake: 38,
    peakAt: 0.5,
    beltRise: 45,
    tail: { roofEnd: 0.52, roofEndDrop: 45, breakBack: 0.14, breakH: 0.66 },
  },
  'hatchback/boxy': {
    roofRatio: 0.8,
    cowlBack: 0.11,
    screenRake: 40,
    radius: 0.5,
    beltRise: 15,
    noseH: 0.535,
    cowlH: 0.675,
    peakAt: 0.5,
    tail: { roofEnd: 0.72, roofEndDrop: 35, breakBack: 0.16, breakH: 0.65 },
  },
  'hatchback/liftback': {
    screenRake: 26,
    peakAt: 0.48,
    noseH: 0.47,
    beltRise: 95,
    tail: { roofEnd: 0.7, roofEndDrop: 150, breakBack: 0.1, breakH: 0.73 },
  },
  'suv/frame': {
    roofRatio: 0.8,
    chinLift: 60,
    noseH: 0.63,
    screenRake: 36,
    steps: true,
    beltRise: 90,
    tail: { roofEnd: 0.22, roofEndDrop: 60, breakBack: 0.05, breakH: 0.72 },
  },
  'suv/boxy': {
    roofRatio: 0.86,
    radius: 0.5,
    chinLift: 50,
    screenRake: 48,
    noseH: 0.635,
    cowlBack: 0.15,
    cowlH: 0.695,
    beltRise: 10,
    steps: true,
    cladding: 40,
    roofRails: false,
    peakAt: 0.55,
    tail: { roofEnd: 0.17, roofEndDrop: 45, breakBack: 0.04, breakH: 0.69 },
  },
  'crossover/coupe': { beltRise: 130, tail: { roofEndDrop: 140 } },
  'crossover/wagon': {
    beltRise: 60,
    roofRails: true,
    tail: { roofEnd: 0.28, roofEndDrop: 70, breakBack: 0.07, breakH: 0.73 },
  },
};

/** End of the speedometer scale, km/h. */
const SPEED_SCALE = { city: 160, pickup: 200, convertible: 240 };

function defaultCluster(vehicle, era) {
  if (vehicle.fuel_type === 'hybrid') return 'hybrid';
  return era === 'classic' ? 'classic' : 'twin';
}

function pickProfile(vehicle) {
  const key = `${vehicle.make} ${vehicle.model}`.toLowerCase();
  if (MODELS[key]) return MODELS[key];
  const generic = GENERIC[vehicle.body_type];
  if (!generic) throw new Error(`No drawing for body type "${vehicle.body_type}" (${key})`);
  const cityCar = vehicle.body_type === 'hatchback' && vehicle.engine_cc <= CITY_CAR_MAX_CC;
  return cityCar ? { ...generic, variant: 'city' } : generic;
}

function mergeDesign(body, variant, overrides) {
  const base = DESIGN[body];
  const tuned = VARIANTS[`${body}/${variant}`] ?? {};
  const { tail: overrideTail, ...rest } = overrides;
  return {
    ...base,
    ...tuned,
    ...rest,
    tail: { ...base.tail, ...tuned.tail, ...overrideTail },
  };
}

/** Resolves every dimension, in millimetres, from an inventory `vehicle`. */
export function resolveSpec(vehicle) {
  const body = vehicle.body_type;
  const {
    size: [L, W, H, wb, fo, gc],
    tyre: [tyreWidth, aspect, rimInches],
    wheels,
    alloy = 'bright',
    variant = 'standard',
    era,
    cluster,
    speedMax,
    ...overrides
  } = pickProfile(vehicle);
  const design = mergeDesign(body, variant, overrides);

  const resolvedEra = era ?? (vehicle.year < 2000 ? 'classic' : 'modern');
  const rimR = (rimInches * 25.4) / 2 + 12;
  const R = rimR - 12 + (tyreWidth * aspect) / 100;
  const ro = L - fo - wb;
  const tail = { ...design.tail };
  for (const key of ['deckH', 'breakH']) if (tail[key]) tail[key] *= H;
  for (const key of ['deckLen', 'roofEnd', 'breakBack']) if (tail[key]) tail[key] *= ro;

  return {
    body,
    variant,
    era: resolvedEra,
    L,
    W,
    H,
    wb,
    fo,
    ro,
    gc,
    xf: fo,
    xr: fo + wb,
    R,
    rimR,
    tyreWidth,
    Ra: R + design.archGap,
    sillTop: gc + design.sillH,
    chinH: gc + design.chinLift,
    noseH: design.noseH * H,
    bumperH: design.bumperH * H,
    cowlX: fo + design.cowlBack * wb,
    cowlH: design.cowlH * H,
    screenRake: design.screenRake,
    roofFrontH: H - design.roofDrop,
    peakX: fo + design.peakAt * wb,
    beltF: design.beltF * H,
    beltR: design.beltF * H + design.beltRise,
    roofRail: design.roofRail,
    bPillarX: fo + design.bPillarAt * wb,
    radius: design.radius,
    roofRatio: design.roofRatio,
    cladding: design.cladding,
    roofRails: design.roofRails,
    steps: design.steps,
    // Ladder-frame 4x4s show a skid plate and a live rear axle beneath the body.
    offroad: body === 'pickup' || variant === 'frame' || (body === 'suv' && variant === 'boxy'),
    tail,
    wheels,
    alloy,
    cluster: cluster ?? defaultCluster(vehicle, resolvedEra),
    speedMax: speedMax ?? SPEED_SCALE[variant === 'city' ? 'city' : body] ?? 220,
    fuel: vehicle.fuel_type,
    cylinders: (vehicle.engine_cc ?? 0) > 2900 ? 6 : 4,
    year: vehicle.year,
    seats: vehicle.seats ?? 5,
    transmission: vehicle.transmission,
    drivetrain: vehicle.drivetrain ?? 'fwd',
  };
}
