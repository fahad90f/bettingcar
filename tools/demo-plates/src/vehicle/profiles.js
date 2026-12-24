// Approximate published proportions for the models in the demo inventory, in
// millimetres. They only steer proportion (length, wheelbase, roof height,
// wheel size) so that a city car, a saloon and a ladder-frame 4x4 do not share
// one silhouette. The drawings stay generic: no manufacturer's design, badge or
// grille is reproduced.
//
// size:  [length, width, height, wheelbase, front overhang, sill height]
//        Sill height is the body's lower edge between the wheels, which sits
//        above the published minimum ground clearance.
// tyre:  [section width mm, aspect ratio %, rim diameter inches]
// extra: variant and era pick a design from spec.js; the other keys override
//        single design ratios or instrument details for that model.

const model = (size, tyre, wheels, extra = {}) => ({ size, tyre, wheels, ...extra });

export const MODELS = {
  'honda city': model([4400, 1695, 1485, 2550, 850, 200], [175, 65, 15], 'split'),
  'honda civic': model([4675, 1800, 1415, 2735, 915, 175], [235, 40, 18], 'split', {
    alloy: 'dark',
    screenRake: 26,
    tail: { rake: 19, deckLen: 0.38 },
  }),
  'toyota corolla': model([4620, 1775, 1475, 2700, 915, 190], [205, 55, 16], 'multi'),
  'toyota yaris': model([4425, 1730, 1475, 2550, 860, 190], [185, 60, 15], 'five', {
    tail: { deckLen: 0.4 },
  }),
  'mercedes-benz c 180': model([4690, 1810, 1440, 2840, 790, 170], [225, 50, 17], 'five', {
    cowlBack: 0.21,
    noseH: 0.51,
    screenRake: 27,
    speedMax: 260,
    tail: { rake: 24, deckLen: 0.42 },
  }),
  'suzuki mehran': model([3300, 1405, 1410, 2175, 590, 210], [145, 70, 12], 'steel', {
    variant: 'boxy',
    era: 'classic',
    cluster: 'basic',
    speedMax: 140,
  }),
  'suzuki alto': model([3395, 1475, 1490, 2460, 545, 205], [145, 80, 13], 'cap', {
    variant: 'city',
    speedMax: 140,
  }),
  'kia picanto': model([3595, 1595, 1485, 2385, 650, 195], [165, 60, 14], 'five', {
    variant: 'city',
  }),
  'suzuki swift': model([3845, 1735, 1500, 2450, 800, 190], [185, 55, 16], 'split'),
  'toyota aqua': model([4050, 1695, 1455, 2550, 840, 180], [175, 65, 15], 'multi', {
    variant: 'liftback',
    speedMax: 180,
  }),
  'kia sportage': model([4480, 1855, 1645, 2670, 905, 245], [225, 60, 17], 'five'),
  'haval h6': model([4655, 1885, 1725, 2740, 930, 250], [225, 55, 19], 'split'),
  'hyundai tucson': model([4630, 1865, 1665, 2755, 915, 250], [235, 55, 19], 'split'),
  'mg hs': model([4575, 1875, 1665, 2720, 915, 245], [235, 50, 18], 'multi'),
  'toyota fortuner': model([4795, 1855, 1835, 2745, 935, 400], [265, 60, 18], 'six', {
    variant: 'frame',
    speedMax: 200,
  }),
  'toyota land cruiser': model([4820, 1930, 1860, 2850, 820, 440], [275, 70, 16], 'steel', {
    variant: 'boxy',
    era: 'classic',
    speedMax: 180,
  }),
  'honda vezel': model([4295, 1770, 1605, 2610, 880, 235], [215, 55, 17], 'five', {
    variant: 'coupe',
  }),
  'honda br-v': model([4455, 1735, 1665, 2660, 850, 250], [195, 60, 16], 'split', {
    variant: 'wagon',
  }),
  'toyota hilux': model([5330, 1855, 1815, 3085, 1000, 450], [265, 65, 17], 'six'),
  'mazda mx-5': model([3995, 1720, 1245, 2330, 790, 170], [205, 45, 17], 'five'),
};

/** Fallback proportions for a body style that has no model entry. */
export const GENERIC = {
  sedan: model([4550, 1760, 1460, 2650, 880, 190], [205, 55, 16], 'five'),
  hatchback: model([3900, 1720, 1500, 2500, 800, 190], [185, 60, 15], 'five'),
  suv: model([4600, 1860, 1680, 2720, 915, 245], [235, 55, 18], 'five'),
  crossover: model([4350, 1780, 1610, 2620, 870, 235], [215, 55, 17], 'five'),
  pickup: model([5330, 1855, 1815, 3085, 1000, 450], [265, 65, 17], 'six'),
  convertible: model([4000, 1720, 1245, 2330, 790, 170], [205, 45, 17], 'five'),
};

/** Small-engined hatchbacks without a model entry are drawn as city cars. */
export const CITY_CAR_MAX_CC = 1000;
