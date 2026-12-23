import assert from 'node:assert/strict';
import { test } from 'node:test';
import { loadInventory, loadMarket } from '../src/inventory.js';
import { createView, Sketch } from '../src/lib/sketch.js';
import { MATERIAL, PLATE_WIDTH, paintSet } from '../src/lib/style.js';
import { buildPlan } from '../src/plan.js';
import { drawSide } from '../src/vehicle/bodies/index.js';
import { resolveSpec } from '../src/vehicle/spec.js';
import { sidePlate } from '../src/views/side.js';
import { twoViewPlate, twoViewScale } from '../src/views/twoView.js';

const [inventory, market] = await Promise.all([loadInventory(), loadMarket()]);
const vehicles = [...inventory.lots, ...inventory.submissions].map((entry) => entry.vehicle);
const name = (vehicle) => `${vehicle.make} ${vehicle.model}`;
const bodies = [...new Set(vehicles.map((vehicle) => vehicle.body_type))];

/** A sketch that also keeps what it was asked to draw, in model millimetres. */
class Recording extends Sketch {
  drawn = [];

  shape(points, options) {
    this.drawn.push({ kind: 'shape', points, ...options });
    super.shape(points, options);
  }

  circle(cx, cy, r, options) {
    this.drawn.push({ kind: 'circle', cx, cy, r, ...options });
    super.circle(cx, cy, r, options);
  }
}

function drawn(vehicle, side) {
  const spec = resolveSpec(vehicle);
  const view = createView({
    scale: 0.2,
    originX: 0,
    originY: 0,
    mirror: side === 'right',
    span: spec.L,
  });
  const sketch = new Recording(view, 'test');
  drawSide(sketch, spec, paintSet(vehicle.paint_hex));
  return { spec, parts: sketch.drawn };
}

// The filler flap is a rounded rectangle of its own size; nothing else on a side shares it.
const isFuelFlap = (part) => {
  if (part.kind !== 'shape' || part.points.length !== 4) return false;
  const xs = part.points.map((p) => p.x);
  const ys = part.points.map((p) => p.y);
  const near = (value, size) => Math.abs(value - size) < 1e-6;
  return (
    near(Math.max(...xs) - Math.min(...xs), 156) && near(Math.max(...ys) - Math.min(...ys), 144)
  );
};
const isDoorLock = (part) => part.kind === 'circle' && part.fill === MATERIAL.chrome;

test('the inventory covers every body style the side elevations draw', () => {
  assert.deepEqual([...bodies].sort(), [
    'convertible',
    'crossover',
    'hatchback',
    'pickup',
    'sedan',
    'suv',
  ]);
});

test('the fuel filler is on the left side only', () => {
  for (const vehicle of vehicles) {
    const left = drawn(vehicle, 'left');
    const flaps = left.parts.filter(isFuelFlap);
    assert.equal(flaps.length, 1, `${name(vehicle)}: left side`);
    // On the rear half of the car, behind the cabin doors.
    const x = flaps[0].points.reduce((sum, p) => sum + p.x, 0) / 4;
    assert.ok(x > left.spec.bPillarX && x < left.spec.L, `${name(vehicle)}: filler at ${x}`);
    assert.equal(drawn(vehicle, 'right').parts.filter(isFuelFlap).length, 0, name(vehicle));
  }
});

test("the driver's door lock is on the right side only, behind the front door handle", () => {
  for (const vehicle of vehicles) {
    assert.equal(drawn(vehicle, 'left').parts.filter(isDoorLock).length, 0, name(vehicle));
    const { spec, parts } = drawn(vehicle, 'right');
    const locks = parts.filter(isDoorLock);
    assert.equal(locks.length, 1, name(vehicle));
    const [lock] = locks;
    assert.ok(lock.cx > spec.cowlX && lock.cx < spec.bPillarX + 20, `${name(vehicle)}: ${lock.cx}`);
    assert.ok(lock.cy > spec.sillTop && lock.cy < spec.beltF, `${name(vehicle)}: ${lock.cy}`);
  }
});

test('apart from the one-sided parts the right side is the left side mirrored', () => {
  for (const vehicle of vehicles) {
    const left = drawn(vehicle, 'left').parts.filter((part) => !isFuelFlap(part));
    const right = drawn(vehicle, 'right').parts.filter((part) => !isDoorLock(part));
    assert.equal(right.length, left.length, name(vehicle));
  }
});

test('on the right side plate the nose points right and the anchors follow', () => {
  for (const vehicle of vehicles) {
    const spec = resolveSpec(vehicle);
    const left = sidePlate({ spec, paint: vehicle.paint_hex, side: 'left' });
    const right = sidePlate({ spec, paint: vehicle.paint_hex, side: 'right' });
    assert.ok(left.anchors.front_wheel.x < left.anchors.rear_wheel.x, name(vehicle));
    assert.ok(right.anchors.front_wheel.x > right.anchors.rear_wheel.x, name(vehicle));
    for (const [anchor, at] of Object.entries(left.anchors)) {
      const mirrored = right.anchors[anchor];
      assert.ok(Math.abs(at.x + mirrored.x - 1) < 1e-9, `${name(vehicle)}: ${anchor}`);
      assert.equal(at.y, mirrored.y, `${name(vehicle)}: ${anchor}`);
    }
    assert.ok(left.svg.includes('>Left side</text>'));
    assert.ok(right.svg.includes('>Right side</text>'));
  }
});

const split = (anchors, prefix) =>
  Object.fromEntries(
    Object.entries(anchors)
      .filter(([key]) => key.startsWith(`${prefix}.`))
      .map(([key, at]) => [key.slice(prefix.length + 1), at]),
  );

test('a two-view sheet shows the end on the left and turns the side towards it', () => {
  for (const vehicle of vehicles) {
    const spec = resolveSpec(vehicle);
    for (const end of ['front', 'rear']) {
      const { anchors } = twoViewPlate({ spec, paint: vehicle.paint_hex, end });
      const endView = split(anchors, 'end');
      const side = split(anchors, 'side');
      const label = `${name(vehicle)} ${end}`;
      assert.ok(Object.keys(endView).length > 2 && Object.keys(side).length > 8, label);

      const endRight = Math.max(...Object.values(endView).map((at) => at.x));
      const sideLeft = Math.min(...Object.values(side).map((at) => at.x));
      assert.ok(endRight < sideLeft, `${label}: the views overlap`);
      for (const at of Object.values(anchors)) {
        assert.ok(
          at.x > 0.04 && at.x < 0.96 && at.y > 0.2 && at.y < 0.8,
          `${label}: off the sheet`,
        );
      }

      // The front sheet shows the left side, nose first; the rear sheet the right side, tail first.
      const noseFirst = side.front_wheel.x < side.rear_wheel.x;
      assert.equal(noseFirst, end === 'front', label);
      // One scale and one ground line for both views.
      const wheelbasePx = Math.abs(side.rear_wheel.x - side.front_wheel.x) * PLATE_WIDTH;
      assert.ok(Math.abs(wheelbasePx - spec.wb * twoViewScale(spec)) < 1e-6, label);
      assert.equal(side.front_wheel.y, side.rear_wheel.y, label);
    }
  }
});

test('the two sheets of an entry are different drawings of the same car', () => {
  const plan = buildPlan(inventory, market);
  for (const entry of plan.filter((e) => !e.draft)) {
    const front = entry.plates.find((plate) => plate.kind === 'front_two_view').render().svg;
    const rear = entry.plates.find((plate) => plate.kind === 'rear_two_view').render().svg;
    assert.notEqual(front, rear, entry.dir);
    assert.ok(front.includes('>Front</text>') && front.includes('>Left side</text>'), entry.dir);
    assert.ok(rear.includes('>Rear</text>') && rear.includes('>Right side</text>'), entry.dir);
    assert.ok(front.includes(entry.vehicle.paint_hex) && rear.includes(entry.vehicle.paint_hex));
  }
  assert.throws(
    () => twoViewPlate({ spec: resolveSpec(vehicles[0]), paint: '#FFFFFF', end: 'top' }),
    /Unknown two-view sheet "top"/,
  );
});
