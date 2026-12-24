/*
 * Positions on a photograph, as the API stores them: fractions of its width and
 * height, measured from the top left corner. Everything stays inside the picture, and
 * is rounded so that what is saved is what was shown.
 */

export interface Point {
  x: number;
  y: number;
}

export interface Box extends Point {
  w: number;
  h: number;
}

/** Where the picture is drawn on the screen, in CSS pixels. */
export interface Frame {
  left: number;
  top: number;
  width: number;
  height: number;
}

/** The smallest region that can be drawn: 2% of the picture each way. */
export const MIN_SIDE = 0.02;
/** How far an arrow key moves something, and how far with Shift. */
export const NUDGE = 0.01;
export const STRIDE = 0.05;

const PRECISION = 10_000;
const round = (value: number) => Math.round(value * PRECISION) / PRECISION;
const clamp = (value: number, low: number, high: number) => Math.min(Math.max(value, low), high);

export function placePoint(point: Point): Point {
  return { x: round(clamp(point.x, 0, 1)), y: round(clamp(point.y, 0, 1)) };
}

/** The point of the picture under the pointer; the nearest edge when it is outside. */
export function pointAt(frame: Frame, clientX: number, clientY: number): Point {
  if (frame.width <= 0 || frame.height <= 0) return { x: 0, y: 0 };
  return placePoint({
    x: (clientX - frame.left) / frame.width,
    y: (clientY - frame.top) / frame.height,
  });
}

/** Keeps a region's size and moves it just far enough to lie inside the picture. */
export function placeBox(box: Box): Box {
  const w = round(clamp(box.w, MIN_SIDE, 1));
  const h = round(clamp(box.h, MIN_SIDE, 1));
  return {
    x: round(clamp(box.x, 0, round(1 - w))),
    y: round(clamp(box.y, 0, round(1 - h))),
    w,
    h,
  };
}

/** The region between two corners, whichever way it was drawn. */
export function boxBetween(from: Point, to: Point): Box {
  return placeBox({
    x: Math.min(from.x, to.x),
    y: Math.min(from.y, to.y),
    w: Math.abs(from.x - to.x),
    h: Math.abs(from.y - to.y),
  });
}

/** Whether a drag was meant to draw a region rather than to click. */
export function isDrawn(from: Point, to: Point): boolean {
  return Math.abs(from.x - to.x) >= MIN_SIDE && Math.abs(from.y - to.y) >= MIN_SIDE;
}

export function moveBox(box: Box, dx: number, dy: number): Box {
  return placeBox({ ...box, x: box.x + dx, y: box.y + dy });
}

/** Changes the size from the bottom right corner, without pushing the region along. */
export function resizeBox(box: Box, dw: number, dh: number): Box {
  return placeBox({
    ...box,
    w: clamp(box.w + dw, MIN_SIDE, Math.max(MIN_SIDE, 1 - box.x)),
    h: clamp(box.h + dh, MIN_SIDE, Math.max(MIN_SIDE, 1 - box.y)),
  });
}

/** The direction of an arrow key as a unit step, or null for any other key. */
export function arrowStep(key: string): { dx: number; dy: number } | null {
  switch (key) {
    case 'ArrowLeft':
      return { dx: -1, dy: 0 };
    case 'ArrowRight':
      return { dx: 1, dy: 0 };
    case 'ArrowUp':
      return { dx: 0, dy: -1 };
    case 'ArrowDown':
      return { dx: 0, dy: 1 };
    default:
      return null;
  }
}

/** A fraction as a whole percentage: 0.623 is "62%". */
export function percent(fraction: number): string {
  return `${Math.round(fraction * 100)}%`;
}

export function describePoint(point: Point): string {
  return `${percent(point.x)} across, ${percent(point.y)} down`;
}
