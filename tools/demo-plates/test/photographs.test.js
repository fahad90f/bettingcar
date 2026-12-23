import assert from 'node:assert/strict';
import { mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { after, test } from 'node:test';
import { loadInventory, loadMarket } from '../src/inventory.js';
import { buildManifest } from '../src/manifest.js';
import { loadPhotographs } from '../src/photographs.js';
import { buildPlan } from '../src/plan.js';
import { validateMedia } from '../src/validate.js';

const [inventory, market] = await Promise.all([loadInventory(), loadMarket()]);
const mediaDir = await mkdtemp(join(tmpdir(), 'demo-plates-'));
after(() => rm(mediaDir, { recursive: true }));

// The smallest byte sequence the size reader accepts: start of image and a frame
// header. `salt` makes each file's content its own.
const jpegHeader = (width, height, salt = 0) =>
  Buffer.from([
    0xff,
    0xd8,
    0xff,
    0xc0,
    0,
    17,
    8,
    height >> 8,
    height & 0xff,
    width >> 8,
    width & 0xff,
    3,
    1,
    0x22,
    0,
    2,
    0x11,
    1,
    3,
    0x11,
    1,
    salt,
  ]);

const photograph = (file, overrides = {}) => ({
  file,
  category: 'exterior',
  slot: 'front_three_quarter',
  alt: 'Front three-quarter view of the car in daylight',
  caption: 'Front three-quarter',
  width: 2400,
  height: 1600,
  is_illustrative: false,
  credit: {
    author: 'A. Photographer',
    license: 'CC BY 4.0',
    source_url: 'https://example.org/photo/1',
  },
  sort_order: 1,
  ...overrides,
});

// A one-lot inventory keeps the validation run to the lot under test.
const swift = inventory.lots.find((lot) => lot.lot === 43);
const oneLot = { lots: [swift], submissions: [] };
const FRONT = 'photographs/lot-043/front-three-quarter.jpg';

// One photograph for every slot the market requires, in capture order.
const record = {
  images: market.photo_slots
    .filter((slot) => slot.required)
    .map((slot, i) =>
      photograph(`photographs/lot-043/${slot.code.replaceAll('_', '-')}.jpg`, {
        category: slot.category,
        slot: slot.code,
        alt: `${slot.label} of the car in daylight`,
        caption: slot.label,
        sort_order: i + 1,
      }),
    ),
  findings: [],
};

async function writePhotographs(json) {
  await rm(join(mediaDir, 'photographs'), { recursive: true, force: true });
  for (const [i, image] of record.images.entries()) {
    const target = join(mediaDir, image.file);
    await mkdir(dirname(target), { recursive: true });
    await writeFile(target, jpegHeader(2400, 1600, i));
  }
  await writeFile(join(mediaDir, 'photographs.json'), JSON.stringify(json));
}

const validate = (manifest) => validateMedia({ inventory: oneLot, market, manifest, mediaDir });
const only = (images) => ({ lots: { 43: { images, findings: [] } }, submissions: {} });

test('without photographs.json every entry is illustrated', async () => {
  const empty = await mkdtemp(join(tmpdir(), 'demo-plates-empty-'));
  assert.deepEqual(await loadPhotographs(empty), { lots: {}, submissions: {} });
  await rm(empty, { recursive: true });
});

test('a photographed lot is not drawn and keeps its record in the manifest', async () => {
  await writePhotographs({ lots: { 43: record } });
  const photographs = await loadPhotographs(mediaDir);
  const plan = buildPlan(inventory, market, photographs);
  const entry = plan.find((e) => e.dir === 'lot-043');
  assert.equal(entry.plates.length, 0);
  assert.deepEqual(entry.replacements, []);
  assert.equal(plan.find((e) => e.dir === 'lot-024').plates.length, 20);

  const manifest = buildManifest([entry], new Map(), market);
  assert.deepEqual(manifest.lots['43'], record);
  assert.deepEqual((await validate(manifest)).errors, []);
});

test('a photographed lot needs every required slot and an exterior photograph first', async () => {
  await writePhotographs({ lots: { 43: record } });
  const withoutOdometer = record.images
    .filter((image) => image.slot !== 'odometer')
    .map((image, i) => ({ ...image, sort_order: i + 1 }));
  await rm(join(mediaDir, 'photographs/lot-043/odometer.jpg'));
  assert.deepEqual((await validate(only(withoutOdometer))).errors, [
    'lots.43: no image for the required slot "odometer"',
  ]);

  await writePhotographs({ lots: { 43: record } });
  const dashboardFirst = [
    ...record.images.filter((image) => image.slot === 'dashboard'),
    ...record.images.filter((image) => image.slot !== 'dashboard'),
  ].map((image, i) => ({ ...image, sort_order: i + 1 }));
  const errors = (await validate(only(dashboardFirst))).errors.join('\n');
  assert.match(errors, /the first image must be an exterior image/);
  assert.match(errors, /images must be ordered exterior, interior, mechanical, documents, faults/);
});

test('photographs must live under photographs/', async () => {
  await writePhotographs({
    lots: { 43: { images: [photograph('lot-043/front.jpg')], findings: [] } },
  });
  await assert.rejects(loadPhotographs(mediaDir), /must be under photographs\//);
});

test('a photograph may not be labelled or mixed with illustrations', async () => {
  await writePhotographs({ lots: { 43: record } });
  const [front, ...rest] = record.images;
  const labelled = only([{ ...front, alt: 'Illustration: front' }, ...rest]);
  assert.match((await validate(labelled)).errors.join('\n'), /does not call it an illustration/);

  const mixed = only([{ ...front, is_illustrative: true }, ...rest]);
  assert.match((await validate(mixed)).errors.join('\n'), /must not be mixed/);
});

test('missing, mis-sized and unreferenced files are reported', async () => {
  await writePhotographs({ lots: { 43: record } });
  const [front, ...rest] = record.images;
  const wrongSize = only([{ ...front, width: 1600, height: 1200 }, ...rest]);
  assert.match(
    (await validate(wrongSize)).errors.join('\n'),
    /image is 2400x1600, the manifest says 1600x1200/,
  );

  const missing = only([{ ...front, file: 'photographs/lot-043/front.jpg' }, ...rest]);
  const errors = (await validate(missing)).errors.join('\n');
  assert.match(errors, /front\.jpg: file is missing/);
  assert.ok(errors.includes(`${FRONT}: on disk but not in the manifest`));
});
