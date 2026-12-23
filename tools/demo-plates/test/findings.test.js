import assert from 'node:assert/strict';
import { test } from 'node:test';
import { interpretFinding } from '../src/findings.js';
import { loadInventory } from '../src/inventory.js';
import { PLATES } from '../src/plates.js';
import { DEFECT_KINDS } from '../src/views/closeups/index.js';

const inventory = await loadInventory();
const findings = inventory.lots.flatMap((lot) =>
  lot.findings.map((finding) => ({ lot: lot.lot, finding })),
);

test('every finding in the inventory has a drawing rule', () => {
  for (const { lot, finding } of findings) {
    const result = interpretFinding(finding);
    assert.ok(
      PLATES[result.plate],
      `lot ${lot}: ${finding.area} is placed on the unknown plate "${result.plate}"`,
    );
    if (result.closeup)
      assert.ok(DEFECT_KINDS.includes(result.closeup.defect), `lot ${lot}: ${finding.finding}`);
  }
});

test('a finding without evidence gets a context plate but no close-up', () => {
  const result = interpretFinding({
    area: 'Air conditioning',
    finding: 'Not cooling',
    evidence: 'none',
  });
  assert.deepEqual(result, { plate: 'dashboard', anchor: 'climate', closeup: null });
});

test('right-hand parts are located on the right side elevation', () => {
  assert.equal(
    interpretFinding({ area: 'Right rear quarter panel', finding: 'Paint scratch' }).plate,
    'right_side',
  );
  assert.equal(
    interpretFinding({ area: 'Rear right door', finding: 'Paint chip' }).plate,
    'right_side',
  );
  assert.equal(
    interpretFinding({ area: 'Left rear door', finding: 'Paint scratch' }).plate,
    'cover',
  );
  assert.equal(
    interpretFinding({ area: 'Rear arches', finding: 'No corrosion found' }).plate,
    'cover',
  );
});

test('the more specific wording wins', () => {
  assert.equal(
    interpretFinding({ area: 'Infotainment screen', finding: 'Hairline scratch' }).closeup.defect,
    'hairline',
  );
  assert.equal(
    interpretFinding({ area: 'Load bed', finding: 'Scratches from use' }).closeup.defect,
    'bed_scratches',
  );
  assert.equal(
    interpretFinding({ area: 'Rear arches', finding: 'No corrosion found' }).closeup.defect,
    'sound',
  );
  assert.equal(
    interpretFinding({ area: 'Underbody', finding: 'Surface corrosion on skid plate' }).closeup
      .defect,
    'skid_plate_rust',
  );
  assert.equal(
    interpretFinding({ area: 'Front bumper, lower lip', finding: 'Stone chips' }).anchor,
    'front_bumper_lip',
  );
});

test('a pinpointed defect moves the context marker; a general one does not', () => {
  const chip = interpretFinding({
    area: 'Windscreen',
    finding: 'Small chip outside the wiper sweep',
  });
  assert.equal(chip.anchor, 'windscreen_edge');
  assert.equal(chip.closeup.anchor, 'windscreen_edge');
  const respray = interpretFinding({ area: 'Whole body', finding: 'Resprayed in original colour' });
  assert.equal(respray.anchor, 'body');
  assert.equal(respray.closeup.anchor, 'door_seal');
});

test('tyre wear carries the measured depth', () => {
  assert.equal(
    interpretFinding({ area: 'Front left tyre', finding: 'Worn to about 3 mm' }).closeup.depthMm,
    3,
  );
});

test('an unrecognised finding is an error that says where to add the rule', () => {
  assert.throws(
    () => interpretFinding({ area: 'Exhaust silencer', finding: 'Noisy' }),
    /No drawing rule for the area "Exhaust silencer".*findings\.js/,
  );
  assert.throws(
    () => interpretFinding({ area: 'Bonnet', finding: 'Hail damage' }),
    /No drawing rule for the finding "Hail damage"/,
  );
});
