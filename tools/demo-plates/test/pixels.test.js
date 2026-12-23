// These tests read finished plates back as pictures, so they need the Chromium
// build that `generate` uses. Without it they are skipped, not failed.

import assert from 'node:assert/strict';
import { mkdir, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { basename, dirname, join } from 'node:path';
import { after, test } from 'node:test';
import { loadInventory, loadMarket } from '../src/inventory.js';
import { jpegSize } from '../src/jpeg.js';
import { NOTICE } from '../src/lib/plate.js';
import { MATERIAL } from '../src/lib/style.js';
import { buildManifest } from '../src/manifest.js';
import { drawOverlays } from '../src/overlay.js';
import { NOTICE_TOLERANCE, checkPixels } from '../src/pixels.js';
import { buildPlan } from '../src/plan.js';
import { JPEG_QUALITY, MIN_JPEG_QUALITY, Rasteriser } from '../src/raster.js';

const [inventory, market] = await Promise.all([loadInventory(), loadMarket()]);
const plan = buildPlan(inventory, market);
const lot = plan.find((entry) => entry.dir === 'lot-024');
const plateOf = (kind) => lot.plates.find((plate) => plate.kind === kind);
const cover = plateOf('cover').render();
const book = plateOf('documents').render();

const raster = new Rasteriser();
let skip = false;
try {
  await raster.open();
} catch (error) {
  skip = `Chromium is not available: ${error.message.split('\n')[0]}`;
}
const mediaDir = await mkdtemp(join(tmpdir(), 'demo-plates-pixels-'));
after(async () => {
  await raster.close();
  await rm(mediaDir, { recursive: true });
});

let written = 0;
/** Encodes `svg`, writes it to the media directory and returns its image record. */
async function image(svg, { category = 'exterior', quality = JPEG_QUALITY } = {}) {
  written += 1;
  const file = `plate-${written}.jpg`;
  await writeFile(join(mediaDir, file), await raster.jpeg(svg, quality));
  return { file, category, is_illustrative: true };
}

const look = (images, findings = []) =>
  checkPixels({ manifest: { lots: { 24: { images, findings } } }, mediaDir, raster });

test('the notice is found in the pixels of a finished plate', { skip }, async () => {
  const { errors, stats } = await look([
    await image(cover.svg),
    await image(cover.svg, { quality: MIN_JPEG_QUALITY }),
    await image(book.svg, { category: 'documents' }),
    await image(plateOf('front_two_view').render().svg),
  ]);
  assert.deepEqual(errors, []);
  assert.equal(stats.plates, 4);
  assert.ok(stats.worstNotice < NOTICE_TOLERANCE / 3, `difference ${stats.worstNotice}`);
});

test('a plate without a legible notice is refused', { skip }, async () => {
  const spoiled = {
    'no notice': cover.svg.replace(NOTICE, ''),
    'other words': cover.svg.replace(NOTICE, 'Photograph of the vehicle as offered for sale'),
    'the denial cut off': cover.svg.replace(NOTICE, 'Illustration \u2014 demo vehicle'),
    'the denial reversed': cover.svg.replace(
      NOTICE,
      'Illustration \u2014 demo vehicle, a photograph',
    ),
    'covered by the drawing': cover.svg.replace(
      '</svg>',
      '<rect x="430" y="1120" width="170" height="60" fill="#5B6064"/></svg>',
    ),
    'too faint to read': cover.svg.replace('id="notice"', 'id="notice" opacity="0.35"'),
    'out of focus': cover.svg.replace('id="notice"', 'id="notice" filter="url(#soft-shadow)"'),
  };
  for (const [what, svg] of Object.entries(spoiled)) {
    assert.notEqual(svg, cover.svg, `${what}: the plate was not changed`);
    const { errors, stats } = await look([await image(svg)]);
    assert.equal(errors.length, 1, what);
    assert.match(errors[0], /the illustration notice is not legible in the image/, what);
    assert.ok(stats.worstNotice > 2 * NOTICE_TOLERANCE, `${what}: difference ${stats.worstNotice}`);
  }
});

test('each kind of plate is held to its own notice', { skip }, async () => {
  const bookAsCar = await look([await image(book.svg)]);
  assert.equal(bookAsCar.errors.length, 1);
  const carAsBook = await look([await image(cover.svg, { category: 'documents' })]);
  assert.equal(carAsBook.errors.length, 1);
});

test('a plate drawn out of focus still has a sharp notice', { skip }, async () => {
  const brv = plan.find((entry) => entry.dir === 'submission-changes-brv');
  const soft = brv.plates.find((plate) => plate.kind === 'odometer_soft').render();
  const { errors } = await look([await image(soft.svg, { category: 'interior' })]);
  assert.deepEqual(errors, []);
});

test('a marker that points at empty paper is reported', { skip }, async () => {
  const context = await image(cover.svg);
  const onTheDoor = { seq: 3, context_file: context.file };
  const marker = ({ x, y }) => ({ marker_x: x, marker_y: y });
  const good = await look([context], [{ ...onTheDoor, ...marker(cover.anchors.rear_door) }]);
  assert.deepEqual(good.errors, []);
  assert.equal(good.stats.markers, 1);

  const bad = await look(
    [context],
    [
      { ...onTheDoor, ...marker(cover.anchors.rear_door) },
      { seq: 4, context_file: context.file, marker_x: 0.5, marker_y: 0.12 },
      { seq: 5, context_file: context.file, marker_x: 1, marker_y: 1 },
    ],
  );
  assert.deepEqual(bad.errors, [
    `lots.24: finding 4: the marker on ${context.file} points at empty paper`,
    `lots.24: finding 5: the marker on ${context.file} points at empty paper`,
  ]);
});

test('white paint is told apart from the paper', { skip }, async () => {
  // The palest car in the inventory: its panels are only a few levels darker than the paper.
  const white = plan.find((entry) => entry.dir === 'lot-031');
  const side = white.plates.find((plate) => plate.kind === 'right_side');
  const drawn = side.render();
  const context = await image(drawn.svg);
  const findings = ['rear_quarter', 'front_door', 'rear_door', 'bonnet'].map((anchor, i) => ({
    seq: i + 1,
    context_file: context.file,
    marker_x: drawn.anchors[anchor].x,
    marker_y: drawn.anchors[anchor].y,
  }));
  const { errors, stats } = await look([context], findings);
  assert.deepEqual(errors, []);
  assert.equal(stats.markers, 4);
});

test('the overlay draws each marker where the manifest puts it', { skip }, async () => {
  // Lot 23 has two findings on two different plates.
  const yaris = plan.find((entry) => entry.dir === 'lot-023');
  const anchors = new Map();
  for (const plate of yaris.plates) {
    const drawn = plate.render();
    anchors.set(plate.file, drawn.anchors);
    const target = join(mediaDir, plate.file);
    await mkdir(dirname(target), { recursive: true });
    await writeFile(target, await raster.jpeg(drawn.svg, JPEG_QUALITY));
  }
  const manifest = buildManifest([yaris], anchors, market);
  const toDir = join(mediaDir, 'overlays');
  const written = await drawOverlays({ inventory, manifest, mediaDir, toDir, raster });
  assert.deepEqual(written.map((file) => basename(file)).sort(), [
    'lot-023--01-cover.jpg',
    'lot-023--06-rear.jpg',
  ]);

  const marker = [1, 3, 5].map((at) => parseInt(MATERIAL.marker.slice(at, at + 2), 16));
  for (const finding of manifest.lots['23'].findings) {
    const picture = await readFile(join(toDir, finding.context_file.replace('/', '--')));
    assert.deepEqual(jpegSize(picture), { width: 1600, height: 1200 });
    // The dot at the centre of the ring sits on the marker position itself.
    const at = {
      x: Math.round(finding.marker_x * 1600) - 1,
      y: Math.round(finding.marker_y * 1200) - 1,
    };
    const { regions } = await raster.readPixels(picture, [{ ...at, width: 3, height: 3 }]);
    const centre = [...regions[0].subarray(16, 19)];
    const distance = Math.hypot(...centre.map((value, channel) => value - marker[channel]));
    assert.ok(distance < 40, `finding ${finding.seq}: ${centre} is not the marker colour`);
  }
});
