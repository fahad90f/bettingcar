// Reads the demo inventory and the market configuration, and derives the
// words used to describe a vehicle in alt text and captions.

import { readFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';

export const REPO_ROOT = fileURLToPath(new URL('../../../', import.meta.url));
export const INVENTORY_PATH = `${REPO_ROOT}seed/demo/inventory.json`;
export const MARKET_PATH = `${REPO_ROOT}config/market.json`;
export const MEDIA_DIR = `${REPO_ROOT}seed/demo/media`;

const readJson = async (path) => JSON.parse(await readFile(path, 'utf8'));

export const loadInventory = (path = INVENTORY_PATH) => readJson(path);

export const loadMarket = (path = MARKET_PATH) => readJson(path);

/** Display name as the product shows it: "2022 Honda Civic RS". */
export const vehicleName = (vehicle) =>
  [vehicle.year, vehicle.make, vehicle.model, vehicle.trim].filter(Boolean).join(' ');

const BASIC_COLOURS = [
  'white',
  'black',
  'grey',
  'gray',
  'silver',
  'red',
  'blue',
  'green',
  'brown',
  'bronze',
  'beige',
  'gold',
  'orange',
  'yellow',
  'maroon',
];

/** Plain colour word for alt text: "Meteoroid Grey" → "grey", "Dark Green" → "dark green". */
export function colourWord(vehicle) {
  const words = String(vehicle.exterior_color ?? '')
    .toLowerCase()
    .split(/\s+/);
  const index = words.findIndex((word) => BASIC_COLOURS.includes(word));
  if (index < 0) return words.join(' ') || 'painted';
  const shade = ['dark', 'light'].includes(words[index - 1]) ? `${words[index - 1]} ` : '';
  return `${shade}${words[index]}`;
}

/** Distance with thousands grouping, as the market's locale writes it. */
export const formatKm = (km, locale = 'en-PK') => `${new Intl.NumberFormat(locale).format(km)} km`;
