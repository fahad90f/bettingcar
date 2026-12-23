import assert from 'node:assert/strict';
import { test } from 'node:test';
import { hasEvidence } from '../src/findings.js';
import { loadInventory, loadMarket } from '../src/inventory.js';
import { NOTICE } from '../src/lib/plate.js';
import { buildManifest } from '../src/manifest.js';
import { buildPlan } from '../src/plan.js';
import { BASE_SET, FULL_SET_EXTRAS, PLATES } from '../src/plates.js';

const [inventory, market] = await Promise.all([loadInventory(), loadMarket()]);
const plan = buildPlan(inventory, market);
const byDir = new Map(plan.map((entry) => [entry.dir, entry]));
const kinds = (entry) => entry.plates.map((plate) => plate.kind);

test('there is one entry per lot and submission, in inventory order', () => {
  assert.equal(plan.length, inventory.lots.length + inventory.submissions.length);
  assert.equal(plan[0].dir, 'lot-018');
  assert.equal(byDir.get('lot-024').key, '24');
  assert.equal(byDir.get('submission-draft-corolla').key, 'draft_corolla');
});

test('every entry has the base set and file names are unique and stable', () => {
  const files = plan.flatMap((entry) => entry.plates.map((plate) => plate.file));
  assert.equal(new Set(files).size, files.length);
  for (const entry of plan) {
    for (const kind of BASE_SET)
      assert.ok(kinds(entry).includes(kind), `${entry.dir} lacks ${kind}`);
    assert.equal(entry.plates[0].file, `${entry.dir}/01-cover.jpg`);
  }
  assert.ok(files.includes('lot-024/16-fault-03-left-rear-door.jpg'));
});

test('the featured lot gets the full set, in guided-capture order', () => {
  const lot = byDir.get('lot-024');
  for (const kind of FULL_SET_EXTRAS) assert.ok(kinds(lot).includes(kind), `lot-024 lacks ${kind}`);
  const slotOrder = market.photo_slots.map((slot) => slot.code);
  const slots = lot.plates
    .filter((plate) => plate.slot)
    .map((plate) => slotOrder.indexOf(plate.slot));
  assert.deepEqual(
    slots,
    [...slots].sort((a, b) => a - b),
  );
  assert.equal(lot.plates.at(-1).kind, 'fault');
});

test('findings add the plate that shows them, and close-ups only where evidence exists', () => {
  assert.ok(kinds(byDir.get('lot-019')).includes('right_side'));
  assert.ok(kinds(byDir.get('lot-018')).includes('rear_seats'));
  assert.ok(kinds(byDir.get('lot-038')).includes('left_roof_up'));
  assert.ok(!kinds(byDir.get('lot-043')).includes('right_side'));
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

test('every plate draws to well-formed numbers and carries the illustration notice', () => {
  for (const entry of plan) {
    for (const plate of entry.plates) {
      const { svg } = plate.render();
      assert.ok(svg.startsWith('<svg '), plate.file);
      assert.ok(!/NaN|undefined|Infinity/.test(svg), `${plate.file} contains a broken number`);
      assert.ok(svg.includes('Illustration \u2014 demo'), `${plate.file} lacks the notice`);
      if (plate.kind !== 'documents') assert.ok(svg.includes(NOTICE));
    }
  }
});

test('drawing is deterministic', () => {
  const lot = byDir.get('lot-024');
  for (const plate of lot.plates) assert.equal(plate.render().svg, plate.render().svg, plate.file);
});

test('the manifest has the documented shape', () => {
  const anchors = new Map(
    plan.flatMap((entry) => entry.plates.map((plate) => [plate.file, plate.render().anchors])),
  );
  const manifest = buildManifest(plan, anchors, market);
  assert.deepEqual(Object.keys(manifest), ['lots', 'submissions']);
  assert.deepEqual(
    Object.keys(manifest.submissions),
    inventory.submissions.map((s) => s.key),
  );

  const lot = manifest.lots['24'];
  assert.deepEqual(lot.images[0], {
    file: 'lot-024/01-cover.jpg',
    category: 'exterior',
    slot: PLATES.cover.slot,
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
  assert.equal(
    lot.images.find((image) => image.category === 'documents').caption,
    'Published with personal details redacted',
  );
  assert.equal(lot.findings.length, 7);
  assert.equal(lot.findings[6].closeup_file, null);
  assert.equal(lot.findings[2].context_file, 'lot-024/01-cover.jpg');
  for (const record of Object.values(manifest.lots)) {
    for (const finding of record.findings) {
      assert.ok(finding.marker_x > 0.05 && finding.marker_x < 0.95, JSON.stringify(finding));
      assert.ok(finding.marker_y > 0.05 && finding.marker_y < 0.95, JSON.stringify(finding));
    }
  }
});
