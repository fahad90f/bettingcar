// Checks the media directory against the inventory: every lot and submission
// is present, every referenced file exists at the stated size, and every
// finding is located on one of its lot's images. Returns errors rather than
// throwing so the whole report is shown at once.

import { readFile, readdir } from 'node:fs/promises';
import { join, relative, sep } from 'node:path';
import { hasEvidence } from './findings.js';
import { jpegSize } from './jpeg.js';
import { PLATE_HEIGHT, PLATE_WIDTH } from './lib/style.js';
import { PHOTOGRAPHS_DIR } from './photographs.js';
import { BASE_SET, FULL_SET_EXTRAS, PLATES } from './plates.js';

export const TYPICAL_BYTES = { min: 40_000, max: 110_000 };
export const MAX_TOTAL_BYTES = 14 * 1024 * 1024;
const CATEGORIES = ['exterior', 'interior', 'mechanical', 'documents', 'faults'];
const IMAGE_KEYS = [
  'file',
  'category',
  'slot',
  'alt',
  'caption',
  'width',
  'height',
  'is_illustrative',
  'credit',
  'sort_order',
];
const FINDING_KEYS = ['seq', 'closeup_file', 'context_file', 'marker_x', 'marker_y'];

const sameKeys = (object, keys) =>
  JSON.stringify(Object.keys(object).sort()) === JSON.stringify([...keys].sort());
const inUnitRange = (value) => typeof value === 'number' && value >= 0 && value <= 1;

// An illustrative plate must say so everywhere; a photograph must never claim to be one.
function checkProvenance(image, illustrative, fail) {
  const { credit } = image;
  if (!credit?.author || !credit?.license) fail('credit must name an author and a licence');
  if (illustrative) {
    if (image.is_illustrative !== true) fail('is_illustrative must be true');
    if (!/^Illustration: \S/.test(image.alt ?? '')) fail('alt must begin "Illustration: "');
    if (credit?.source_url !== null) fail('an original illustration has no source_url');
    if (image.width !== PLATE_WIDTH || image.height !== PLATE_HEIGHT)
      fail(
        `a plate is ${PLATE_WIDTH}x${PLATE_HEIGHT}, the manifest says ${image.width}x${image.height}`,
      );
    return;
  }
  if (image.is_illustrative !== false) fail('a photograph must have is_illustrative false');
  if (!image.alt || /^Illustration/i.test(image.alt))
    fail('a photograph needs alt text that does not call it an illustration');
  if (credit?.source_url !== null && !/^https?:\/\//.test(credit?.source_url ?? ''))
    fail('source_url must be an http(s) URL or null');
  if (!String(image.file).startsWith(`${PHOTOGRAPHS_DIR}/`))
    fail(`photographs belong under ${PHOTOGRAPHS_DIR}/`);
}

async function checkImage(image, { where, mediaDir, slots, illustrative, errors }) {
  const fail = (message) => errors.push(`${where}: ${image.file ?? '(no file)'}: ${message}`);
  if (!sameKeys(image, IMAGE_KEYS)) fail(`unexpected fields ${Object.keys(image).join(', ')}`);
  if (!CATEGORIES.includes(image.category)) fail(`unknown category "${image.category}"`);
  if (image.slot !== null && !slots.has(image.slot))
    fail(`slot "${image.slot}" is not in config/market.json photo_slots`);
  if (image.slot !== null && slots.get(image.slot) !== image.category)
    fail(`category does not match slot "${image.slot}"`);
  if (!image.caption) fail('caption is empty');
  checkProvenance(image, illustrative, fail);

  let bytes;
  try {
    bytes = await readFile(join(mediaDir, image.file));
  } catch {
    fail('file is missing');
    return 0;
  }
  try {
    const size = jpegSize(bytes);
    if (size.width !== image.width || size.height !== image.height)
      fail(
        `image is ${size.width}x${size.height}, the manifest says ${image.width}x${image.height}`,
      );
  } catch (error) {
    fail(error.message);
  }
  return bytes.length;
}

function checkPlateSet(images, entry, where, illustrative, errors) {
  if (illustrative) {
    const slots = new Set(images.map((image) => image.slot));
    const required = [...BASE_SET, ...(entry.featured ? FULL_SET_EXTRAS : [])].filter(
      (kind) => !(kind === 'boot' && entry.vehicle.body_type === 'pickup'),
    );
    for (const kind of required) {
      const { slot, category } = PLATES[kind];
      const present = slot ? slots.has(slot) : images.some((image) => image.category === category);
      if (!present) errors.push(`${where}: no ${kind.replace('_', ' ')} plate`);
    }
  }
  const orders = images.map((image) => image.sort_order);
  if (orders.some((order, i) => order !== i + 1))
    errors.push(`${where}: sort_order must run 1..${images.length} in order`);
  if (images[0]?.slot !== PLATES.cover.slot)
    errors.push(`${where}: the first image must fill the ${PLATES.cover.slot} slot`);
}

function checkFindings(record, entry, where, errors) {
  const expected = entry.findings ?? [];
  const byFile = new Map(record.images.map((image) => [image.file, image]));
  if (record.findings.length !== expected.length) {
    errors.push(
      `${where}: ${record.findings.length} findings in the manifest, ${expected.length} in the inventory`,
    );
    return;
  }
  record.findings.forEach((finding, i) => {
    const label = `${where}: finding ${i + 1} (${expected[i].area})`;
    if (!sameKeys(finding, FINDING_KEYS)) errors.push(`${label}: unexpected fields`);
    if (finding.seq !== i + 1) errors.push(`${label}: seq is ${finding.seq}`);
    if (!byFile.has(finding.context_file))
      errors.push(`${label}: context image ${finding.context_file} is not one of the lot's images`);
    if (!inUnitRange(finding.marker_x) || !inUnitRange(finding.marker_y))
      errors.push(`${label}: marker is outside the image`);
    if (!hasEvidence(expected[i])) {
      if (finding.closeup_file !== null)
        errors.push(
          `${label}: has a close-up although the inventory says no evidence was provided`,
        );
    } else if (byFile.get(finding.closeup_file)?.category !== 'faults') {
      errors.push(
        `${label}: close-up ${finding.closeup_file} is missing or not in the faults category`,
      );
    }
  });
  const used = new Set(record.findings.map((finding) => finding.closeup_file));
  for (const image of record.images) {
    if (image.category === 'faults' && !used.has(image.file))
      errors.push(`${where}: ${image.file} is not linked to a finding`);
  }
}

/** Every file in the sub-directories of the media directory, as manifest-style paths. */
async function listMediaFiles(mediaDir) {
  const listing = await readdir(mediaDir, { withFileTypes: true, recursive: true });
  return listing
    .filter((dirent) => dirent.isFile())
    .map((dirent) => relative(mediaDir, join(dirent.parentPath, dirent.name)).split(sep).join('/'))
    .filter((file) => file.includes('/'))
    .sort();
}

function summarise(manifest, sizes, counts) {
  const present = sizes.filter((size) => size > 0).sort((a, b) => a - b);
  const lots = Object.values(manifest.lots ?? {});
  return {
    entries: lots.length + Object.keys(manifest.submissions ?? {}).length,
    plates: counts.plates,
    photographs: counts.photographs,
    closeups: lots.reduce((n, lot) => n + lot.findings.filter((f) => f.closeup_file).length, 0),
    findings: lots.reduce((n, lot) => n + lot.findings.length, 0),
    totalBytes: present.reduce((sum, size) => sum + size, 0),
    smallestBytes: present[0] ?? 0,
    medianBytes: present[Math.floor(present.length / 2)] ?? 0,
    largestBytes: present.at(-1) ?? 0,
    outsideTypical: present.filter((size) => size < TYPICAL_BYTES.min || size > TYPICAL_BYTES.max)
      .length,
  };
}

/**
 * @returns {Promise<{errors: string[], warnings: string[], stats: object}>}
 */
export async function validateMedia({ inventory, market, manifest, mediaDir }) {
  const errors = [];
  const warnings = [];
  const slots = new Map(market.photo_slots.map((slot) => [slot.code, slot.category]));
  const expected = {
    lots: inventory.lots.map((lot) => ({ key: String(lot.lot), ...lot })),
    submissions: inventory.submissions.map((submission) => ({ ...submission, findings: [] })),
  };
  const plateSizes = [];
  const counts = { plates: 0, photographs: 0 };
  const referenced = new Set();

  for (const group of ['lots', 'submissions']) {
    const records = manifest[group] ?? {};
    const keys = expected[group].map((entry) => entry.key);
    for (const key of Object.keys(records)) {
      if (!keys.includes(key)) errors.push(`${group}.${key}: not in the inventory`);
    }
    for (const entry of expected[group]) {
      const where = `${group}.${entry.key}`;
      const record = records[entry.key];
      if (!record) {
        errors.push(`${where}: missing from the manifest`);
        continue;
      }
      const illustrative = record.images.some((image) => image.is_illustrative !== false);
      if (illustrative && record.images.some((image) => image.is_illustrative === false))
        errors.push(`${where}: photographs and illustrations must not be mixed in one entry`);
      for (const image of record.images) {
        referenced.add(image.file);
        const bytes = await checkImage(image, { where, mediaDir, slots, illustrative, errors });
        if (illustrative) plateSizes.push(bytes);
        counts[illustrative ? 'plates' : 'photographs'] += 1;
      }
      checkPlateSet(record.images, entry, where, illustrative, errors);
      checkFindings(record, entry, where, errors);
    }
  }
  for (const file of await listMediaFiles(mediaDir)) {
    if (!referenced.has(file)) errors.push(`${file}: on disk but not in the manifest`);
  }

  const stats = summarise(manifest, plateSizes, counts);
  if (stats.totalBytes > MAX_TOTAL_BYTES)
    errors.push(`plates total ${stats.totalBytes} bytes, more than ${MAX_TOTAL_BYTES}`);
  if (stats.outsideTypical > counts.plates / 4)
    warnings.push(`${stats.outsideTypical} of ${counts.plates} plates fall outside 40-110 KB`);
  return { errors, warnings, stats };
}
