import assert from 'node:assert/strict';
import { mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { after, test } from 'node:test';
import { loadInventory, loadMarket } from '../src/inventory.js';
import { buildManifest } from '../src/manifest.js';
import { loadPhotographs } from '../src/photographs.js';
import { buildPlan } from '../src/plan.js';
import { validateMedia } from '../src/validate.js';

const [inventory, market] = await Promise.all([loadInventory(), loadMarket()]);
const mediaDir = await mkdtemp(join(tmpdir(), 'demo-plates-'));
after(() => rm(mediaDir, { recursive: true }));

// The smallest byte sequence the size reader accepts: start of image and a frame header.
const jpegHeader = (width, height) =>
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
const record = { images: [photograph('photographs/lot-043/front.jpg')], findings: [] };

async function writePhotographs(json) {
  await mkdir(join(mediaDir, 'photographs/lot-043'), { recursive: true });
  await writeFile(join(mediaDir, 'photographs/lot-043/front.jpg'), jpegHeader(2400, 1600));
  await writeFile(join(mediaDir, 'photographs.json'), JSON.stringify(json));
}

const validate = (manifest) => validateMedia({ inventory: oneLot, market, manifest, mediaDir });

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
  assert.equal(plan.find((e) => e.dir === 'lot-024').plates.length, 19);

  const manifest = buildManifest([entry], new Map(), market);
  assert.deepEqual(manifest.lots['43'], record);
  assert.deepEqual((await validate(manifest)).errors, []);
});

test('photographs must live under photographs/', async () => {
  await writePhotographs({
    lots: { 43: { images: [photograph('lot-043/front.jpg')], findings: [] } },
  });
  await assert.rejects(loadPhotographs(mediaDir), /must be under photographs\//);
});

test('a photograph may not be labelled or mixed with illustrations', async () => {
  await writePhotographs({ lots: { 43: record } });
  const labelled = {
    lots: {
      43: {
        images: [photograph(record.images[0].file, { alt: 'Illustration: front' })],
        findings: [],
      },
    },
    submissions: {},
  };
  assert.match((await validate(labelled)).errors.join('\n'), /does not call it an illustration/);

  const mixed = {
    lots: {
      43: {
        images: [
          record.images[0],
          photograph('photographs/lot-043/front.jpg', { is_illustrative: true, sort_order: 2 }),
        ],
        findings: [],
      },
    },
    submissions: {},
  };
  assert.match((await validate(mixed)).errors.join('\n'), /must not be mixed/);
});

test('missing, mis-sized and unreferenced files are reported', async () => {
  await writePhotographs({ lots: { 43: record } });
  const wrongSize = {
    lots: {
      43: {
        images: [photograph(record.images[0].file, { width: 1600, height: 1200 })],
        findings: [],
      },
    },
    submissions: {},
  };
  assert.match(
    (await validate(wrongSize)).errors.join('\n'),
    /image is 2400x1600, the manifest says 1600x1200/,
  );

  const missing = {
    lots: { 43: { images: [photograph('photographs/lot-043/rear.jpg')], findings: [] } },
    submissions: {},
  };
  const errors = (await validate(missing)).errors.join('\n');
  assert.match(errors, /rear\.jpg: file is missing/);
  assert.match(errors, /photographs\/lot-043\/front\.jpg: on disk but not in the manifest/);
});
