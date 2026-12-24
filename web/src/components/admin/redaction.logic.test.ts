import { describe, expect, it } from 'vitest';
import {
  byKey,
  describeBox,
  drawn,
  fit,
  moved,
  newBox,
  redactionProblem,
  resized,
  toPercent,
  withPercent,
} from './redaction.logic';

const plate = { x: 0.41, y: 0.58, w: 0.18, h: 0.07 };

const inside = (box: { x: number; y: number; w: number; h: number }) =>
  box.x >= 0 && box.y >= 0 && box.w > 0 && box.h > 0 && box.x + box.w <= 1 && box.y + box.h <= 1;

describe('drawing a region', () => {
  it('takes the two corners in either order', () => {
    const box = { x: 0.2, y: 0.3, w: 0.4, h: 0.1 };
    expect(drawn({ x: 0.2, y: 0.3 }, { x: 0.6, y: 0.4 })).toEqual(box);
    expect(drawn({ x: 0.6, y: 0.4 }, { x: 0.2, y: 0.3 })).toEqual(box);
  });

  it('stops at the edge of the picture', () => {
    expect(drawn({ x: 0.9, y: 0.9 }, { x: 1.4, y: 1.2 })).toEqual({
      x: 0.9,
      y: 0.9,
      w: 0.1,
      h: 0.1,
    });
  });

  it('ignores a click without a drag', () => {
    expect(drawn({ x: 0.5, y: 0.5 }, { x: 0.503, y: 0.6 })).toBeNull();
  });
});

describe('changing a region', () => {
  it('moves without changing its size, up to the edge', () => {
    expect(moved(plate, { x: 0.1, y: -0.08 })).toEqual({ ...plate, x: 0.51, y: 0.5 });
    expect(moved(plate, { x: 5, y: 5 })).toEqual({ ...plate, x: 0.82, y: 0.93 });
    expect(moved(plate, { x: -5, y: -5 })).toEqual({ ...plate, x: 0, y: 0 });
  });

  it('resizes from the lower right corner and never disappears', () => {
    expect(resized(plate, { x: 0.02, y: 0.03 })).toEqual({ ...plate, w: 0.2, h: 0.1 });
    expect(resized(plate, { x: -1, y: -1 })).toEqual({ ...plate, w: 0.01, h: 0.01 });
    expect(resized(plate, { x: 9, y: 9 })).toEqual({ ...plate, w: 0.59, h: 0.42 });
  });

  it('answers to the arrow keys, with Shift for the size', () => {
    expect(byKey(plate, 'ArrowRight', false)).toEqual({ ...plate, x: 0.42 });
    expect(byKey(plate, 'ArrowUp', false)).toEqual({ ...plate, y: 0.57 });
    expect(byKey(plate, 'ArrowDown', true)).toEqual({ ...plate, h: 0.08 });
    expect(byKey(plate, 'Enter', false)).toBeNull();
  });

  it('takes a side typed in as a percentage', () => {
    expect(withPercent(plate, 'x', '20.5')).toEqual({ ...plate, x: 0.205 });
    expect(withPercent(plate, 'w', '95')).toEqual({ ...plate, w: 0.59 });
    expect(withPercent(plate, 'h', '')).toEqual(plate);
    expect(withPercent(plate, 'h', 'wide')).toEqual(plate);
    expect(toPercent(0.205)).toBe('20.5');
  });

  it('always leaves a region the API accepts', () => {
    for (let index = 0; index < 500; index += 1) {
      const seed = (step: number) => ((index * 7919 + step * 104729) % 10007) / 5000 - 0.5;
      const box = fit({ x: seed(1), y: seed(2), w: seed(3), h: seed(4) });
      expect(inside(box), JSON.stringify(box)).toBe(true);
    }
    expect(inside(newBox())).toBe(true);
  });
});

describe('describeBox', () => {
  it('says where a region is', () => {
    expect(describeBox(plate)).toBe('41% from the left, 58% from the top, 18% wide, 7% high');
  });
});

describe('redactionProblem', () => {
  it('wants a choice that fits the marked regions', () => {
    expect(redactionProblem(null, [])).toMatch(/Say what/);
    expect(redactionProblem('redacted', [])).toMatch(/at least one/);
    expect(redactionProblem('not_required', [plate])).toMatch(/Remove/);
    expect(redactionProblem('not_required', [])).toBeNull();
    expect(redactionProblem('redacted', [plate])).toBeNull();
    expect(redactionProblem('required', [])).toBeNull();
  });
});
