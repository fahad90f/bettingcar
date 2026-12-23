import assert from 'node:assert/strict';
import { test } from 'node:test';
import { arcPoints, polar, pt, roundedPath } from '../src/lib/geom.js';

test('a path without radii keeps its corners sharp', () => {
  const square = [pt(0, 0), pt(10, 0), pt(10, 10), pt(0, 10)];
  assert.equal(roundedPath(square), 'M0 0L10 0L10 10L0 10L0 0Z');
  assert.equal(roundedPath(square, { closed: false }), 'M0 0L10 0L10 10L0 10');
});

test('a rounded corner is replaced by one curve between its tangent points', () => {
  const d = roundedPath([pt(0, 0), pt(100, 0, 20), pt(100, 100)], { closed: false });
  assert.equal(d, 'M0 0L80 0C91.05 0 100 8.95 100 20L100 100');
});

test('a fillet never uses more than half of an adjoining edge', () => {
  const d = roundedPath([pt(0, 0), pt(10, 0, 500), pt(10, 10)], { closed: false });
  assert.match(d, /^M0 0L5 0C[\d. ]+ 10 5L10 10$/);
});

test('open paths keep their end points even when those carry a radius', () => {
  const d = roundedPath([pt(0, 0, 50), pt(50, 0), pt(50, 50, 50)], { closed: false });
  assert.equal(d, 'M0 0L50 0L50 50');
});

test('arcs are sampled inclusively in the direction given', () => {
  const arc = arcPoints(0, 0, 10, 0, 90, 30);
  assert.equal(arc.length, 4);
  assert.deepEqual([Math.round(arc[0].x), Math.round(arc[0].y)], [10, 0]);
  assert.deepEqual([Math.round(arc.at(-1).x), Math.round(arc.at(-1).y)], [0, 10]);
  assert.ok(Math.abs(polar(5, 5, 2, 180).x - 3) < 1e-9);
});
