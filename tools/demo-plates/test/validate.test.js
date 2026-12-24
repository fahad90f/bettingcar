import assert from 'node:assert/strict';
import { cp, mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { after, test } from 'node:test';
import { loadInventory, loadMarket } from '../src/inventory.js';
import { DOCUMENT_NOTICE, NOTICE, noticeFor } from '../src/lib/plate.js';
import { buildManifest } from '../src/manifest.js';
import { buildPlan } from '../src/plan.js';
import { validateMedia } from '../src/validate.js';

const [inventory, market] = await Promise.all([loadInventory(), loadMarket()]);
const plan = buildPlan(inventory, market);
const anchors = new Map(
  plan.flatMap((entry) =>
    [...entry.plates, ...entry.replacements.map((r) => r.plate)].map((plate) => [
      plate.file,
      plate.render().anchors,
    ]),
  ),
);
const manifest = buildManifest(plan, anchors, market);

const scratch = await mkdtemp(join(tmpdir(), 'demo-plates-validate-'));
after(() => rm(scratch, { recursive: true }));

const segment = (marker, payload) =>
  Buffer.concat([
    Buffer.from([0xff, marker, (payload.length + 2) >> 8, (payload.length + 2) & 0xff]),
    payload,
  ]);

// A stand-in for a plate: no picture, only the header the checks read. The
// unique text keeps every stand-in a different file.
function standIn({ width = 1600, height = 1200, notice, unique }) {
  const frame = Buffer.from([8, height >> 8, height & 0xff, width >> 8, width & 0xff, 1, 1, 17, 0]);
  return Buffer.concat([
    Buffer.from([0xff, 0xd8]),
    segment(0xef, Buffer.from(unique, 'utf8')),
    ...(notice ? [segment(0xfe, Buffer.from(notice, 'utf8'))] : []),
    segment(0xc0, frame),
  ]);
}

const allImages = (record) => [...record.images, ...(record.replacements ?? [])];
const records = [...Object.values(manifest.lots), ...Object.values(manifest.submissions)];

// The whole manifest as stand-in files, written once and copied for tests that change files.
const pristine = join(scratch, 'pristine');
for (const image of records.flatMap(allImages)) {
  const target = join(pristine, image.file);
  await mkdir(dirname(target), { recursive: true });
  await writeFile(target, standIn({ notice: noticeFor(image.category), unique: image.file }));
}
await writeFile(join(pristine, 'manifest.json'), JSON.stringify(manifest));

let copies = 0;
async function mediaCopy() {
  copies += 1;
  const dir = join(scratch, `copy-${copies}`);
  await cp(pristine, dir, { recursive: true });
  return dir;
}

const validate = (changed = manifest, mediaDir = pristine, options = {}) =>
  validateMedia({ inventory, market, manifest: changed, mediaDir, ...options });
const errorsOf = async (...args) => (await validate(...args)).errors;

/** A copy of the manifest with one entry's record passed through `change`. */
function withRecord(group, key, change) {
  const copy = structuredClone(manifest);
  copy[group][key] = change(copy[group][key]) ?? copy[group][key];
  return copy;
}
const renumber = (images) => images.map((image, i) => ({ ...image, sort_order: i + 1 }));

test('the generated manifest validates against its files', async () => {
  const { errors, warnings, stats } = await validate();
  assert.deepEqual(errors, []);
  assert.deepEqual(warnings.length, 1, 'stand-ins are far smaller than real plates');
  assert.equal(stats.entries, 23);
  assert.equal(stats.plates, 272);
  assert.equal(stats.replacements, 1);
  assert.equal(stats.photographs, 0);
  assert.equal(stats.findings, 46);
  assert.equal(stats.closeups, 40);
  assert.ok(stats.directoryBytes > stats.totalBytes, 'the manifest counts towards the directory');
});

test('every non-draft entry needs every required slot of the market', async () => {
  for (const [group, key] of [
    ['lots', '43'],
    ['submissions', 'submitted_picanto'],
    ['submissions', 'changes_brv'],
    ['submissions', 'approved_mghs'],
  ]) {
    const without = withRecord(group, key, (record) => {
      record.images = renumber(record.images.filter((image) => image.slot !== 'right_side'));
    });
    const errors = await errorsOf(without);
    assert.ok(
      errors.includes(`${group}.${key}: no image for the required slot "right_side"`),
      errors.join('\n'),
    );
  }
  // An optional slot may be left empty by a photographed entry, but the plate set is fixed.
  const withoutRear = withRecord('lots', '43', (record) => {
    record.images = renumber(record.images.filter((image) => image.slot !== 'rear'));
  });
  assert.deepEqual(
    (await errorsOf(withoutRear)).filter((error) => !error.includes('on disk')),
    ['lots.43: no rear plate'],
  );
});

test('a slot that the market newly requires is reported for every complete entry', async () => {
  const stricter = structuredClone(market);
  stricter.photo_slots.find((slot) => slot.code === 'boot').required = true;
  const { errors } = await validateMedia({
    inventory,
    market: stricter,
    manifest,
    mediaDir: pristine,
  });
  const lacking = errors.filter((error) => error.endsWith('no image for the required slot "boot"'));
  assert.equal(lacking.length, 21, 'every complete entry but the featured lot');
  assert.ok(
    errors.some((error) => error.startsWith('submissions.draft_corolla: missing_required_slots')),
  );
});

test('the first image of every entry must be an exterior image, in category order', async () => {
  const dashboardFirst = withRecord('lots', '43', (record) => {
    const dashboard = record.images.find((image) => image.slot === 'dashboard');
    record.images = renumber([dashboard, ...record.images.filter((image) => image !== dashboard)]);
  });
  const errors = await errorsOf(dashboardFirst);
  assert.ok(errors.includes('lots.43: the first image must be an exterior image'));
  assert.ok(
    errors.includes(
      'lots.43: images must be ordered exterior, interior, mechanical, documents, faults',
    ),
  );

  const unordered = withRecord('lots', '43', (record) => {
    record.images.reverse();
  });
  assert.ok((await errorsOf(unordered)).includes('lots.43: sort_order must run 1..10 in order'));
});

test('every file must be 1600x1200 and carry the illustration notice', async () => {
  const dir = await mediaCopy();
  const cover = 'lot-043/01-cover.jpg';
  const sheet = 'lot-043/02-front-and-left-side.jpg';
  const book = 'lot-024/14-documents.jpg';
  const retake = 'submission-changes-brv/08-odometer-retake.jpg';
  await writeFile(join(dir, cover), standIn({ unique: 'no notice' }));
  await writeFile(
    join(dir, sheet),
    standIn({ width: 1280, height: 960, notice: NOTICE, unique: 'small' }),
  );
  // The registration book has its own wording, and a replacement is checked like any image.
  await writeFile(join(dir, book), standIn({ notice: NOTICE, unique: 'book' }));
  await writeFile(join(dir, retake), standIn({ notice: 'Odometer', unique: 'retake' }));
  assert.deepEqual(await errorsOf(manifest, dir), [
    `lots.24: ${book}: the file does not carry the notice "${DOCUMENT_NOTICE}"`,
    `lots.43: ${cover}: the file does not carry the notice "${NOTICE}"`,
    `lots.43: ${sheet}: image is 1280x960, the manifest says 1600x1200`,
    `submissions.changes_brv: ${retake}: the file does not carry the notice "${NOTICE}"`,
  ]);

  const mislabelled = withRecord('lots', '43', (record) => {
    record.images[0].width = 1280;
    record.images[0].height = 960;
  });
  const errors = await errorsOf(mislabelled);
  assert.ok(
    errors.includes(`lots.43: ${cover}: a plate is 1600x1200, the manifest says 1280x960`),
    errors.join('\n'),
  );
});

test('a plate must say that it is an illustration in the manifest too', async () => {
  const unlabelled = withRecord('lots', '43', (record) => {
    record.images[1].alt = 'Front and left side of a blue Suzuki Swift';
    record.images[2].caption = '';
  });
  const errors = (await errorsOf(unlabelled)).join('\n');
  assert.match(errors, /02-front-and-left-side\.jpg: alt must begin "Illustration: "/);
  assert.match(errors, /03-rear-and-right-side\.jpg: caption is empty/);
});

test('files that are not referenced, or referenced twice, are reported', async () => {
  const dir = await mediaCopy();
  await writeFile(join(dir, 'lot-043/99-extra.jpg'), standIn({ notice: NOTICE, unique: 'extra' }));
  await mkdir(join(dir, 'lot-999'));
  await writeFile(join(dir, 'lot-999/01-cover.jpg'), standIn({ notice: NOTICE, unique: 'stray' }));
  assert.deepEqual(await errorsOf(manifest, dir), [
    'lot-043/99-extra.jpg: on disk but not in the manifest',
    'lot-999/01-cover.jpg: on disk but not in the manifest',
  ]);

  // Dropping the replacements key leaves the retake on disk with nothing pointing at it.
  const forgotten = withRecord('submissions', 'changes_brv', (record) => {
    delete record.replacements;
  });
  assert.deepEqual(await errorsOf(forgotten), [
    'submission-changes-brv/08-odometer-retake.jpg: on disk but not in the manifest',
  ]);

  const twice = withRecord('lots', '43', (record) => {
    record.images[3] = { ...record.images[3], file: record.images[0].file };
  });
  assert.ok((await errorsOf(twice)).includes('lots.43: lot-043/01-cover.jpg is listed twice'));
});

test('two slots may not be filled by one picture', async () => {
  const dir = await mediaCopy();
  await cp(join(dir, 'lot-043/01-cover.jpg'), join(dir, 'lot-043/04-right-side.jpg'));
  assert.deepEqual(await errorsOf(manifest, dir), [
    'lots.43: lot-043/04-right-side.jpg is the same picture as lot-043/01-cover.jpg',
  ]);

  const doubled = withRecord('lots', '43', (record) => {
    record.images[4].slot = 'right_side';
  });
  const errors = await errorsOf(doubled);
  assert.ok(errors.includes('lots.43: more than one plate fills the slot "right_side"'));
});

test('the draft lacks exactly what the manifest says it lacks', async () => {
  const draft = (change) => withRecord('submissions', 'draft_corolla', change);
  const where = 'submissions.draft_corolla';
  assert.deepEqual(manifest.submissions.draft_corolla.missing_required_slots, [
    'front_three_quarter',
    'rear_three_quarter',
    'right_side',
    'front_seats',
    'engine_bay',
  ]);

  const understated = draft((record) => {
    record.missing_required_slots.pop();
  });
  assert.deepEqual(await errorsOf(understated), [
    `${where}: missing_required_slots lists front_three_quarter, rear_three_quarter, right_side, front_seats, but the images lack front_three_quarter, rear_three_quarter, right_side, front_seats, engine_bay`,
  ]);

  const overstated = draft((record) => {
    record.missing_required_slots.push('odometer');
  });
  assert.match((await errorsOf(overstated)).join('\n'), /engine_bay, odometer, but the images/);

  const reordered = draft((record) => {
    record.missing_required_slots.reverse();
  });
  assert.equal((await errorsOf(reordered)).length, 1, 'slots are listed in capture order');

  const silent = draft((record) => {
    delete record.missing_required_slots;
  });
  assert.deepEqual(await errorsOf(silent), [
    `${where}: a draft must say which required slots it lacks`,
  ]);

  const claimsNothing = draft((record) => {
    record.missing_required_slots = [];
  });
  assert.match(
    (await errorsOf(claimsNothing)).join('\n'),
    /missing_required_slots lists nothing, but the images lack front_three_quarter/,
  );
});

test('a draft keeps to the plates of a half-finished upload', async () => {
  const dir = await mediaCopy();
  const extra = {
    ...manifest.submissions.submitted_picanto.images.find((image) => image.slot === 'engine_bay'),
    file: 'submission-draft-corolla/05-engine-bay.jpg',
    sort_order: 5,
  };
  await writeFile(join(dir, extra.file), standIn({ notice: NOTICE, unique: extra.file }));
  const fuller = withRecord('submissions', 'draft_corolla', (record) => {
    record.images.push(extra);
    record.missing_required_slots = record.missing_required_slots.filter(
      (slot) => slot !== 'engine_bay',
    );
  });
  assert.deepEqual(await errorsOf(fuller, dir), [
    `submissions.draft_corolla: ${extra.file}: a draft stops at the left_side, front, dashboard, odometer plates of the guided upload`,
  ]);
});

test('only a draft may be incomplete', async () => {
  const excused = withRecord('submissions', 'approved_mghs', (record) => {
    record.images = renumber(record.images.filter((image) => image.slot !== 'engine_bay'));
    record.missing_required_slots = ['engine_bay'];
  });
  const errors = await errorsOf(excused);
  assert.ok(
    errors.includes('submissions.approved_mghs: only a draft may have missing_required_slots'),
  );
  assert.ok(
    errors.includes('submissions.approved_mghs: no image for the required slot "engine_bay"'),
  );
});

test('a replacement stands for one of the images and is not one of them', async () => {
  const brv = (change) => withRecord('submissions', 'changes_brv', change);
  const where =
    'submissions.changes_brv: replacement submission-changes-brv/08-odometer-retake.jpg';

  const adrift = brv((record) => {
    record.replacements[0].replaces = 'submission-changes-brv/08-speedometer.jpg';
  });
  assert.deepEqual(await errorsOf(adrift), [
    `${where}: replaces submission-changes-brv/08-speedometer.jpg, which is not one of the images`,
  ]);

  const otherSlot = brv((record) => {
    record.replacements[0].replaces = 'submission-changes-brv/07-dashboard.jpg';
  });
  assert.deepEqual(await errorsOf(otherSlot), [
    `${where}: slot differs from the image it replaces`,
    `${where}: sort_order differs from the image it replaces`,
  ]);

  const untidy = brv((record) => {
    record.replacements[0].note = 'retaken with the ignition on';
  });
  assert.match((await errorsOf(untidy)).join('\n'), /08-odometer-retake\.jpg: unexpected fields/);

  const unknownKey = brv((record) => {
    record.retakes = record.replacements;
  });
  assert.ok(
    (await errorsOf(unknownKey)).includes('submissions.changes_brv: unexpected fields retakes'),
  );
});

test('a finding must stay on one of its lot\u2019s images', async () => {
  const moved = withRecord('lots', '24', (record) => {
    record.findings[2].context_file = 'lot-024/01-left-side.jpg';
    record.findings[3].marker_x = 1.2;
  });
  const errors = (await errorsOf(moved)).join('\n');
  assert.match(
    errors,
    /finding 3 \(Left rear door\): context image .* is not one of the lot's images/,
  );
  assert.match(errors, /finding 4 \(Right front alloy wheel\): marker is outside the image/);
});

test('the media directory has a size limit that counts every file in it', async () => {
  const { stats } = await validate();
  assert.deepEqual(
    await errorsOf(manifest, pristine, { maxDirectoryBytes: stats.directoryBytes }),
    [],
  );
  assert.deepEqual(
    await errorsOf(manifest, pristine, { maxDirectoryBytes: stats.directoryBytes - 1 }),
    [
      `the media directory holds ${stats.directoryBytes} bytes, more than ${stats.directoryBytes - 1}`,
    ],
  );
});
