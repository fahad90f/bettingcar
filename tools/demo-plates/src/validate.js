// Checks the media directory against the inventory and the market's photo
// slots: every lot and submission is present and complete, every referenced
// file exists at the stated size and carries the illustration notice, and
// every finding is located on one of its lot's images. Returns errors rather
// than throwing so the whole report is shown at once.

import { createHash } from 'node:crypto';
import { readFile, readdir, stat } from 'node:fs/promises';
import { join, relative, sep } from 'node:path';
import { hasEvidence } from './findings.js';
import { jpegComments, jpegSize } from './jpeg.js';
import { noticeFor } from './lib/plate.js';
import { PLATE_HEIGHT, PLATE_WIDTH } from './lib/style.js';
import { PHOTOGRAPHS_DIR } from './photographs.js';
import { CATEGORY_ORDER, isDraft, requiredSlots } from './plan.js';
import { BASE_SET, DRAFT_SET, FULL_SET_EXTRAS, PLATES } from './plates.js';

export const TYPICAL_BYTES = { min: 40_000, max: 110_000 };
/** Everything in the media directory together, the manifest and README included. */
export const MAX_DIRECTORY_BYTES = 21_000_000;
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
const REPLACEMENT_KEYS = [...IMAGE_KEYS, 'replaces'];
const FINDING_KEYS = ['seq', 'closeup_file', 'context_file', 'marker_x', 'marker_y'];
const RECORD_KEYS = ['images', 'findings', 'missing_required_slots', 'replacements'];

const sameKeys = (object, keys) =>
  JSON.stringify(Object.keys(object).sort()) === JSON.stringify([...keys].sort());
const sameList = (a, b) => JSON.stringify(a) === JSON.stringify(b);
const inUnitRange = (value) => typeof value === 'number' && value >= 0 && value <= 1;
const list = (items) => (items.length ? items.join(', ') : 'nothing');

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

/**
 * Checks one image record and its file.
 * @returns {Promise<{bytes: number, digest: string | null}>} the file's size and content hash
 */
async function checkImage(image, { where, mediaDir, slots, illustrative, keys, errors }) {
  const fail = (message) => errors.push(`${where}: ${image.file ?? '(no file)'}: ${message}`);
  if (!sameKeys(image, keys)) fail(`unexpected fields ${Object.keys(image).join(', ')}`);
  if (!CATEGORY_ORDER.includes(image.category)) fail(`unknown category "${image.category}"`);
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
    return { bytes: 0, digest: null };
  }
  try {
    const size = jpegSize(bytes);
    if (size.width !== image.width || size.height !== image.height)
      fail(
        `image is ${size.width}x${size.height}, the manifest says ${image.width}x${image.height}`,
      );
    // The notice drawn into a plate is repeated in the file as a comment.
    const notice = noticeFor(image.category);
    if (illustrative && !jpegComments(bytes).includes(notice))
      fail(`the file does not carry the notice "${notice}"`);
  } catch (error) {
    fail(error.message);
  }
  return { bytes: bytes.length, digest: createHash('sha256').update(bytes).digest('hex') };
}

/** Which required slots are filled, and whether the record says so truthfully. */
function checkCompleteness(record, entry, where, required, errors) {
  const filled = new Set(record.images.map((image) => image.slot));
  const missing = required.filter((slot) => !filled.has(slot));
  const declared = record.missing_required_slots;
  if (!entry.draft) {
    if (declared !== undefined)
      errors.push(`${where}: only a draft may have missing_required_slots`);
    for (const slot of missing) errors.push(`${where}: no image for the required slot "${slot}"`);
  } else if (!Array.isArray(declared)) {
    errors.push(`${where}: a draft must say which required slots it lacks`);
  } else if (!sameList(declared, missing)) {
    errors.push(
      `${where}: missing_required_slots lists ${list(declared)}, but the images lack ${list(missing)}`,
    );
  }
}

// The plates the generator draws for an entry: the right set, one plate to a slot.
function checkPlateSet(images, entry, where, errors) {
  const kinds = entry.draft ? DRAFT_SET : [...BASE_SET, ...(entry.featured ? FULL_SET_EXTRAS : [])];
  const expected = kinds.filter(
    (kind) => !(kind === 'boot' && entry.vehicle.body_type === 'pickup'),
  );
  const slots = images.map((image) => image.slot).filter((slot) => slot !== null);
  for (const kind of expected) {
    const { slot, category } = PLATES[kind];
    const present = slot
      ? slots.includes(slot)
      : images.some((image) => image.category === category);
    if (!present) errors.push(`${where}: no ${kind.replaceAll('_', ' ')} plate`);
  }
  for (const slot of new Set(slots.filter((slot, i) => slots.indexOf(slot) !== i)))
    errors.push(`${where}: more than one plate fills the slot "${slot}"`);
  if (entry.draft) {
    const allowed = DRAFT_SET.map((kind) => PLATES[kind].slot);
    for (const image of images) {
      if (!allowed.includes(image.slot))
        errors.push(
          `${where}: ${image.file}: a draft stops at the ${list(allowed)} plates of the guided upload`,
        );
    }
  }
}

function checkOrder(images, where, errors) {
  const orders = images.map((image) => image.sort_order);
  if (orders.some((order, i) => order !== i + 1))
    errors.push(`${where}: sort_order must run 1..${images.length} in order`);
  // Consumers show the first exterior image as the cover, so it has to come first.
  if (images.length && images[0].category !== 'exterior')
    errors.push(`${where}: the first image must be an exterior image`);
  const ranks = images.map((image) => CATEGORY_ORDER.indexOf(image.category));
  if (ranks.some((rank, i) => i > 0 && rank < ranks[i - 1]))
    errors.push(`${where}: images must be ordered ${CATEGORY_ORDER.join(', ')}`);
}

function checkReplacement(replacement, record, where, errors) {
  const replaced = record.images.find((image) => image.file === replacement.replaces);
  const label = `${where}: replacement ${replacement.file}`;
  if (!replaced) {
    errors.push(`${label}: replaces ${replacement.replaces}, which is not one of the images`);
    return;
  }
  if (record.images.some((image) => image.file === replacement.file))
    errors.push(`${label}: a replacement must not also be one of the images`);
  for (const field of ['slot', 'category', 'sort_order']) {
    if (replacement[field] !== replaced[field])
      errors.push(`${label}: ${field} differs from the image it replaces`);
  }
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

/** Every file in the media directory with its size, as manifest-style paths. */
async function listMediaFiles(mediaDir) {
  const listing = await readdir(mediaDir, { withFileTypes: true, recursive: true });
  const files = await Promise.all(
    listing
      .filter((dirent) => dirent.isFile())
      .map(async (dirent) => {
        const path = join(dirent.parentPath, dirent.name);
        return {
          file: relative(mediaDir, path).split(sep).join('/'),
          bytes: (await stat(path)).size,
        };
      }),
  );
  return files.sort((a, b) => (a.file < b.file ? -1 : 1));
}

function summarise(manifest, sizes, counts, directoryBytes) {
  const present = sizes.filter((size) => size > 0).sort((a, b) => a - b);
  const lots = Object.values(manifest.lots ?? {});
  return {
    entries: lots.length + Object.keys(manifest.submissions ?? {}).length,
    plates: counts.plates,
    replacements: counts.replacements,
    photographs: counts.photographs,
    closeups: lots.reduce((n, lot) => n + lot.findings.filter((f) => f.closeup_file).length, 0),
    findings: lots.reduce((n, lot) => n + lot.findings.length, 0),
    totalBytes: present.reduce((sum, size) => sum + size, 0),
    directoryBytes,
    smallestBytes: present[0] ?? 0,
    medianBytes: present[Math.floor(present.length / 2)] ?? 0,
    largestBytes: present.at(-1) ?? 0,
    outsideTypical: present.filter((size) => size < TYPICAL_BYTES.min || size > TYPICAL_BYTES.max)
      .length,
  };
}

/**
 * @param {object} options
 * @param {object} options.inventory  seed/demo/inventory.json
 * @param {object} options.market     config/market.json
 * @param {object} options.manifest   manifest.json
 * @param {string} options.mediaDir   the directory the manifest describes
 * @param {number} [options.maxDirectoryBytes] size limit for everything in that directory
 * @returns {Promise<{errors: string[], warnings: string[], stats: object}>}
 *   `stats.plates` counts every illustrative file, replacements included
 */
export async function validateMedia({
  inventory,
  market,
  manifest,
  mediaDir,
  maxDirectoryBytes = MAX_DIRECTORY_BYTES,
}) {
  const errors = [];
  const warnings = [];
  const slots = new Map(market.photo_slots.map((slot) => [slot.code, slot.category]));
  const required = requiredSlots(market);
  const expected = {
    lots: inventory.lots.map((lot) => ({ key: String(lot.lot), ...lot, draft: false })),
    submissions: inventory.submissions.map((submission) => ({
      ...submission,
      findings: [],
      draft: isDraft(submission),
    })),
  };
  const plateSizes = [];
  const counts = { plates: 0, replacements: 0, photographs: 0 };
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
      const unknown = Object.keys(record).filter((field) => !RECORD_KEYS.includes(field));
      if (unknown.length) errors.push(`${where}: unexpected fields ${unknown.join(', ')}`);
      const replacements = record.replacements ?? [];
      const files = [...record.images, ...replacements];
      const illustrative = files.some((image) => image.is_illustrative !== false);
      if (illustrative && files.some((image) => image.is_illustrative === false))
        errors.push(`${where}: photographs and illustrations must not be mixed in one entry`);

      // Two slots filled by one picture would only look complete.
      const digests = new Map();
      for (const image of files) {
        if (referenced.has(image.file)) errors.push(`${where}: ${image.file} is listed twice`);
        referenced.add(image.file);
        const replacement = replacements.includes(image);
        const { bytes, digest } = await checkImage(image, {
          where,
          mediaDir,
          slots,
          illustrative,
          keys: replacement ? REPLACEMENT_KEYS : IMAGE_KEYS,
          errors,
        });
        if (digest && digests.has(digest))
          errors.push(`${where}: ${image.file} is the same picture as ${digests.get(digest)}`);
        else if (digest) digests.set(digest, image.file);
        if (illustrative) plateSizes.push(bytes);
        counts[illustrative ? 'plates' : 'photographs'] += 1;
        if (replacement) counts.replacements += 1;
      }
      checkCompleteness(record, entry, where, required, errors);
      if (illustrative) checkPlateSet(record.images, entry, where, errors);
      checkOrder(record.images, where, errors);
      for (const replacement of replacements) checkReplacement(replacement, record, where, errors);
      checkFindings(record, entry, where, errors);
    }
  }
  const onDisk = await listMediaFiles(mediaDir);
  for (const { file } of onDisk) {
    // Files at the top level (the manifest, the README, photographs.json) are not pictures.
    if (file.includes('/') && !referenced.has(file))
      errors.push(`${file}: on disk but not in the manifest`);
  }

  const directoryBytes = onDisk.reduce((sum, { bytes }) => sum + bytes, 0);
  const stats = summarise(manifest, plateSizes, counts, directoryBytes);
  if (directoryBytes > maxDirectoryBytes)
    errors.push(
      `the media directory holds ${directoryBytes} bytes, more than ${maxDirectoryBytes}`,
    );
  if (stats.outsideTypical > counts.plates / 4)
    warnings.push(`${stats.outsideTypical} of ${counts.plates} plates fall outside 40-110 KB`);
  return { errors, warnings, stats };
}
