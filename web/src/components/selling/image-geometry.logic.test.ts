import { describe, expect, it } from 'vitest';
import {
  arrowStep,
  boxBetween,
  describePoint,
  isDrawn,
  MIN_SIDE,
  moveBox,
  placeBox,
  placePoint,
  pointAt,
  resizeBox,
} from './image-geometry.logic';

const frame = { left: 100, top: 50, width: 400, height: 300 };

describe('points', () => {
  it('are fractions of the picture, from its top left corner', () => {
    expect(pointAt(frame, 100, 50)).toEqual({ x: 0, y: 0 });
    expect(pointAt(frame, 348, 215)).toEqual({ x: 0.62, y: 0.55 });
    expect(pointAt(frame, 500, 350)).toEqual({ x: 1, y: 1 });
  });

  it('stay inside when the pointer leaves the picture', () => {
    expect(pointAt(frame, -40, 900)).toEqual({ x: 0, y: 1 });
    expect(placePoint({ x: 1.2, y: -0.1 })).toEqual({ x: 1, y: 0 });
    expect(pointAt({ ...frame, width: 0 }, 10, 10)).toEqual({ x: 0, y: 0 });
  });

  it('are described in words', () => {
    expect(describePoint({ x: 0.623, y: 0.55 })).toBe('62% across, 55% down');
  });
});

describe('boxes', () => {
  it('span two corners, whichever way they are drawn', () => {
    const box = { x: 0.2, y: 0.3, w: 0.4, h: 0.1 };
    expect(boxBetween({ x: 0.2, y: 0.3 }, { x: 0.6, y: 0.4 })).toEqual(box);
    expect(boxBetween({ x: 0.6, y: 0.4 }, { x: 0.2, y: 0.3 })).toEqual(box);
  });

  it('keep their size when they are pushed against an edge', () => {
    const box = { x: 0.7, y: 0.5, w: 0.2, h: 0.1 };
    expect(moveBox(box, 0.5, 0)).toEqual({ ...box, x: 0.8 });
    expect(moveBox(box, -2, 0.01)).toEqual({ ...box, x: 0, y: 0.51 });
  });

  it('grow to the edge and shrink to a size that can still be seen', () => {
    const box = { x: 0.7, y: 0.5, w: 0.2, h: 0.1 };
    expect(resizeBox(box, 1, 0)).toEqual({ ...box, w: 0.3 });
    expect(resizeBox(box, -1, -1)).toEqual({ ...box, w: MIN_SIDE, h: MIN_SIDE });
  });

  it('always lie inside the picture as the API measures it', () => {
    for (let step = 0; step <= 200; step += 1) {
      const box = placeBox({ x: step / 170, y: step / 230, w: step / 190, h: step / 333 });
      expect(box.x + box.w).toBeLessThanOrEqual(1 + 1e-9);
      expect(box.y + box.h).toBeLessThanOrEqual(1 + 1e-9);
      expect(Math.min(box.x, box.y)).toBeGreaterThanOrEqual(0);
      expect(Math.min(box.w, box.h)).toBeGreaterThan(0);
    }
  });

  it('are not drawn by a click', () => {
    expect(isDrawn({ x: 0.5, y: 0.5 }, { x: 0.505, y: 0.6 })).toBe(false);
    expect(isDrawn({ x: 0.5, y: 0.5 }, { x: 0.4, y: 0.6 })).toBe(true);
  });
});

it('reads the arrow keys and leaves the others alone', () => {
  expect(arrowStep('ArrowLeft')).toEqual({ dx: -1, dy: 0 });
  expect(arrowStep('ArrowDown')).toEqual({ dx: 0, dy: 1 });
  expect(arrowStep('Tab')).toBeNull();
});
