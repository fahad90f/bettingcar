import assert from 'node:assert/strict';
import { test } from 'node:test';
import { blend, luminance, parseHex } from '../src/lib/color.js';
import { interiorSet } from '../src/lib/interior.js';
import { createRng, seedFrom } from '../src/lib/rng.js';
import { INK, paintSet } from '../src/lib/style.js';

test('blend moves between two colours and rejects malformed input', () => {
  assert.equal(blend('#000000', '#FFFFFF', 0.5), '#808080');
  assert.equal(blend('#102030', '#FFFFFF', 0), '#102030');
  assert.throws(() => parseHex('grey'), /#RRGGBB/);
});

test('dark paint gets a lighter shade and a light line so detail stays visible', () => {
  const black = paintSet('#1E2022');
  assert.equal(black.dark, true);
  assert.ok(luminance(black.shade) > luminance(black.base));
  assert.notEqual(black.line, INK);

  const white = paintSet('#E9EAE6');
  assert.equal(white.dark, false);
  assert.ok(luminance(white.shade) < luminance(white.base));
  assert.equal(white.line, INK);
});

test('interior colours are read from the inventory wording', () => {
  assert.equal(interiorSet('Black with red stitching').key, 'black');
  assert.ok(interiorSet('Black with red stitching').stitch);
  assert.equal(interiorSet('Beige').stitch, null);
  assert.equal(interiorSet(undefined).key, 'black');
});

test('the random source is repeatable for a seed and stays in range', () => {
  const a = createRng(seedFrom('lot-024/finding-3'));
  const b = createRng(seedFrom('lot-024/finding-3'));
  const c = createRng(seedFrom('lot-024/finding-4'));
  const first = [a(), a(), a()];
  assert.deepEqual(first, [b(), b(), b()]);
  assert.notDeepEqual(first, [c(), c(), c()]);
  for (let i = 0; i < 1000; i += 1) {
    const value = a.between(2, 5);
    assert.ok(value >= 2 && value < 5);
  }
});
