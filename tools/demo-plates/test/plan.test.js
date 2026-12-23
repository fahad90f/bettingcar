import assert from 'node:assert/strict';
import { test } from 'node:test';
import { hasEvidence } from '../src/findings.js';
import { loadInventory, loadMarket } from '../src/inventory.js';
import { NOTICE, noticeOf } from '../src/lib/plate.js';
import { buildManifest } from '../src/manifest.js';
import { CATEGORY_ORDER, buildPlan, requiredSlots } from '../src/plan.js';
import { BASE_SET, DRAFT_SET, FULL_SET_EXTRAS, PLATES } from '../src/plates.js';

const [inventory, market] = await Promise.all([loadInventory(), loadMarket()]);
const plan = buildPlan(inventory, market);
const byDir = new Map(plan.map((entry) => [entry.dir, entry]));
const kinds = (entry) => entry.plates.map((plate) => plate.kind);
const views = (entry) => entry.plates.filter((plate) => plate.kind !== 'fault');
const everyPlate = (entry) => [...entry.plates, ...entry.replacements.map((r) => r.plate)];
const required = requiredSlots(market);
const complete = plan.filter((entry) => !entry.draft);

const anchors = new Map(
  plan.flatMap((entry) => everyPlate(entry).map((plate) => [plate.file, plate.render().anchors])),
);
const manifest = buildManifest(plan, anchors, market);

test('there is one entry per lot and submission, in inventory order', () => {
  assert.equal(plan.length, inventory.lots.length + inventory.submissions.length);
  assert.equal(plan[0].dir, 'lot-018');
  assert.equal(byDir.get('lot-024').key, '24');
  assert.equal(byDir.get('submission-draft-corolla').key, 'draft_corolla');
});

test('the market requires the eight slots the plate sets were made for', () => {
  assert.deepEqual(required, [
    'front_three_quarter',
    'rear_three_quarter',
    'left_side',
    'right_side',
    'dashboard',
    'odometer',
    'front_seats',
    'engine_bay',
  ]);
  const filled = BASE_SET.map((kind) => PLATES[kind].slot);
  for (const slot of required) assert.ok(filled.includes(slot), `no base plate fills ${slot}`);
});

test('every complete entry has exactly one plate for each required slot', () => {
  assert.equal(complete.length, plan.length - 1);
  for (const entry of complete) {
    // By slot, because a plate sent back by a reviewer stands in for the usual kind.
    for (const kind of BASE_SET) {
      const { slot } = PLATES[kind];
      assert.ok(
        entry.plates.some((plate) => plate.slot === slot),
        `${entry.dir} lacks ${kind}`,
      );
    }
    for (const slot of required) {
      const filling = entry.plates.filter((plate) => plate.slot === slot);
      assert.equal(filling.length, 1, `${entry.dir}: ${filling.length} plates fill ${slot}`);
    }
    assert.deepEqual(entry.missingRequiredSlots, []);
  }
});

test('file names are unique, stable and numbered in display order', () => {
  const files = plan.flatMap((entry) => everyPlate(entry).map((plate) => plate.file));
  assert.equal(new Set(files).size, files.length);
  for (const entry of plan) {
    entry.plates.forEach((plate, i) => {
      const number = String(i + 1).padStart(2, '0');
      assert.ok(plate.file.startsWith(`${entry.dir}/${number}-`), plate.file);
    });
  }
  assert.ok(files.includes('lot-024/02-front-and-left-side.jpg'));
  assert.ok(files.includes('lot-024/17-fault-03-left-rear-door.jpg'));
});

test('the cover is the left side elevation and comes first', () => {
  assert.equal(PLATES.cover.slot, 'left_side');
  for (const entry of plan) {
    const [first] = entry.plates;
    assert.equal(first.file, `${entry.dir}/01-cover.jpg`);
    assert.equal(first.kind, 'cover');
    assert.equal(first.category, 'exterior');
  }
});

test('after the cover the plates run exterior, interior, mechanical, documents, faults', () => {
  const slotOrder = market.photo_slots.map((slot) => slot.code);
  for (const entry of plan) {
    const ranks = entry.plates.map((plate) => CATEGORY_ORDER.indexOf(plate.category));
    assert.ok(!ranks.includes(-1), `${entry.dir} has a plate without a category`);
    assert.deepEqual(
      ranks,
      [...ranks].sort((a, b) => a - b),
      entry.dir,
    );
    // Within a category the slotted plates keep the market's capture order.
    const slots = views(entry)
      .slice(1)
      .filter((plate) => plate.slot)
      .map((plate) => slotOrder.indexOf(plate.slot));
    assert.deepEqual(
      slots,
      [...slots].sort((a, b) => a - b),
      entry.dir,
    );
  }
  assert.deepEqual(kinds(byDir.get('lot-038')).slice(0, 8), [
    'cover',
    'front_two_view',
    'rear_two_view',
    'right_side',
    'front',
    'rear',
    'left_roof_up',
    'dashboard',
  ]);
});

test('the three-quarter slots are filled by two-view sheets that say what they are', () => {
  for (const entry of complete) {
    for (const [slot, end, side] of [
      ['front_three_quarter', 'Front', 'Left side'],
      ['rear_three_quarter', 'Rear', 'Right side'],
    ]) {
      const sheet = entry.plates.find((plate) => plate.slot === slot);
      assert.match(sheet.caption, /two elevations \(illustration\)$/, sheet.file);
      assert.match(sheet.alt, /^Illustration: .* drawn as two elevations side by side/, sheet.file);
      assert.match(sheet.alt, new RegExp(`in place of a ${end.toLowerCase()} three-quarter view`));
      const { svg } = sheet.render();
      for (const label of [end, side]) assert.ok(svg.includes(`>${label}</text>`), sheet.file);
      assert.ok(svg.includes('two elevations</text>'), sheet.file);
    }
  }
});

test('the featured lot gets the full set', () => {
  const lot = byDir.get('lot-024');
  for (const kind of FULL_SET_EXTRAS) assert.ok(kinds(lot).includes(kind), `lot-024 lacks ${kind}`);
  assert.equal(lot.plates.length, 20);
  assert.equal(lot.plates.at(-1).kind, 'fault');
});

test('the draft stops half-way through the photos step and says what it lacks', () => {
  const draft = byDir.get('submission-draft-corolla');
  assert.equal(draft.draft, true);
  assert.deepEqual(kinds(draft), DRAFT_SET);
  assert.deepEqual(kinds(draft), ['cover', 'front', 'dashboard', 'odometer']);
  assert.deepEqual(draft.missingRequiredSlots, [
    'front_three_quarter',
    'rear_three_quarter',
    'right_side',
    'front_seats',
    'engine_bay',
  ]);
  const record = manifest.submissions.draft_corolla;
  assert.deepEqual(record.missing_required_slots, draft.missingRequiredSlots);
  assert.equal(record.images.length, 4);
  for (const entry of complete) {
    assert.ok(!('missing_required_slots' in manifest[entry.group][entry.key]), entry.dir);
  }
});

test('an out-of-focus review note draws the plate soft and keeps a sharp retake beside it', () => {
  const entry = byDir.get('submission-changes-brv');
  const soft = entry.plates.find((plate) => plate.slot === 'odometer');
  assert.equal(soft.kind, 'odometer_soft');
  assert.equal(soft.file, 'submission-changes-brv/08-odometer.jpg');
  assert.match(soft.caption, /out of focus/);
  assert.match(soft.alt, /out of focus/);
  assert.ok(!soft.caption.includes('92,800'), 'the soft plate must not claim a legible reading');
  assert.match(soft.render().svg, /feGaussianBlur stdDeviation="1\d"/);

  assert.equal(entry.replacements.length, 1);
  const [{ replaces, plate: retake }] = entry.replacements;
  assert.equal(replaces, soft);
  assert.equal(retake.file, 'submission-changes-brv/08-odometer-retake.jpg');
  assert.ok(!entry.plates.includes(retake));
  assert.ok(!retake.render().svg.includes('out-of-focus'));
  // The notice is outside the blurred drawing in both.
  for (const plate of [soft, retake]) assert.equal(noticeOf(plate.render().svg), NOTICE);

  const record = manifest.submissions.changes_brv;
  assert.ok(!record.images.some((image) => image.file === retake.file));
  assert.deepEqual(record.replacements, [
    {
      replaces: 'submission-changes-brv/08-odometer.jpg',
      file: 'submission-changes-brv/08-odometer-retake.jpg',
      category: 'interior',
      slot: 'odometer',
      alt: 'Illustration: instrument cluster of a 2017 Honda BR-V i-VTEC S in focus, with the odometer reading 92,800 km; the retake of an out-of-focus plate',
      caption: 'Odometer reading 92,800 km, retaken in focus (illustration)',
      width: 1600,
      height: 1200,
      is_illustrative: true,
      credit: record.images[0].credit,
      sort_order: 8,
    },
  ]);
  for (const other of plan.filter((e) => e !== entry)) assert.deepEqual(other.replacements, []);
});

test('a review note this tool cannot draw is an error that says where to add the plate', () => {
  const withNote = (message) => ({
    lots: [],
    submissions: [
      {
        ...inventory.submissions.find((s) => s.key === 'changes_brv'),
        review_items: [{ section: 'photos', message }],
      },
    ],
  });
  assert.throws(
    () => buildPlan(withNote('The dashboard photograph is out of focus.'), market),
    /No out-of-focus plate for the dashboard slot.*plates\.js/,
  );
  // The slot is the one the note names in full: the front seats, not the front.
  assert.throws(
    () => buildPlan(withNote('The front seats photograph is blurred.'), market),
    /No out-of-focus plate for the front_seats slot/,
  );
  assert.throws(
    () => buildPlan(withNote('The photograph of the handbook is not sharp.'), market),
    /asks for a retake but names no photo slot/,
  );
  // A note that asks for no retake changes nothing.
  const [entry] = buildPlan(withNote('Please add a photograph of the spare wheel.'), market);
  assert.deepEqual(entry.replacements, []);
  assert.ok(kinds(entry).includes('odometer'));
});

test('findings add the plate that shows them, and close-ups only where evidence exists', () => {
  assert.ok(kinds(byDir.get('lot-018')).includes('rear_seats'));
  assert.ok(kinds(byDir.get('lot-038')).includes('left_roof_up'));
  assert.ok(!kinds(byDir.get('lot-043')).includes('rear_seats'));
  for (const lot of inventory.lots) {
    const entry = byDir.get(`lot-${String(lot.lot).padStart(3, '0')}`);
    lot.findings.forEach((finding, i) => {
      assert.equal(
        entry.findings[i].closeupPlate !== null,
        hasEvidence(finding),
        `lot ${lot.lot} finding ${i + 1}`,
      );
      assert.ok(entry.plates.includes(entry.findings[i].contextPlate));
    });
  }
});

test('a finding is located on a single view, never on a two-view sheet', () => {
  for (const entry of plan) {
    for (const finding of entry.findings) {
      assert.ok(
        !['front_two_view', 'rear_two_view'].includes(finding.contextPlate.kind),
        `${entry.dir} finding ${finding.seq}`,
      );
    }
  }
  // The roof-raised view is an extra exterior plate now that the cover fills the left side slot.
  const roadster = byDir.get('lot-038');
  assert.equal(roadster.findings[0].contextPlate.kind, 'left_roof_up');
  assert.equal(roadster.findings[0].contextPlate.slot, null);
  assert.equal(roadster.findings[0].contextPlate.category, 'exterior');
});

test('every plate draws to well-formed numbers and carries the illustration notice', () => {
  for (const entry of plan) {
    for (const plate of everyPlate(entry)) {
      const { svg } = plate.render();
      assert.ok(svg.startsWith('<svg '), plate.file);
      assert.ok(!/NaN|undefined|Infinity/.test(svg), `${plate.file} contains a broken number`);
      assert.match(noticeOf(svg), /^Illustration \u2014 demo .*, not a /, plate.file);
      if (plate.kind !== 'documents') assert.equal(noticeOf(svg), NOTICE);
    }
  }
});

test('drawing is deterministic', () => {
  const lot = byDir.get('lot-024');
  for (const plate of lot.plates) assert.equal(plate.render().svg, plate.render().svg, plate.file);
});

test('the manifest has the documented shape', () => {
  assert.deepEqual(Object.keys(manifest), ['lots', 'submissions']);
  assert.deepEqual(
    Object.keys(manifest.submissions),
    inventory.submissions.map((s) => s.key),
  );

  const lot = manifest.lots['24'];
  assert.deepEqual(Object.keys(lot), ['images', 'findings']);
  assert.deepEqual(lot.images[0], {
    file: 'lot-024/01-cover.jpg',
    category: 'exterior',
    slot: 'left_side',
    alt: 'Illustration: left side of a grey 2022 Honda Civic RS',
    caption: 'Left side (illustration)',
    width: 1600,
    height: 1200,
    is_illustrative: true,
    credit: {
      author: 'Alder demo illustration',
      license: 'Original illustration created for this repository',
      source_url: null,
    },
    sort_order: 1,
  });
  assert.deepEqual(
    lot.images.slice(0, 4).map((image) => [image.slot, image.caption]),
    [
      ['left_side', 'Left side (illustration)'],
      ['front_three_quarter', 'Front and left side, two elevations (illustration)'],
      ['rear_three_quarter', 'Rear and right side, two elevations (illustration)'],
      ['right_side', 'Right side (illustration)'],
    ],
  );
  assert.deepEqual(
    lot.images.map((image) => image.sort_order),
    lot.images.map((_, i) => i + 1),
  );
  assert.equal(
    lot.images.find((image) => image.category === 'documents').caption,
    'Published with personal details redacted',
  );
  assert.equal(lot.findings.length, 7);
  assert.equal(lot.findings[6].closeup_file, null);
  assert.equal(lot.findings[2].context_file, 'lot-024/01-cover.jpg');
  assert.equal(lot.findings[3].context_file, 'lot-024/04-right-side.jpg');
  for (const record of Object.values(manifest.lots)) {
    for (const finding of record.findings) {
      assert.ok(finding.marker_x > 0.05 && finding.marker_x < 0.95, JSON.stringify(finding));
      assert.ok(finding.marker_y > 0.05 && finding.marker_y < 0.95, JSON.stringify(finding));
    }
  }
});
