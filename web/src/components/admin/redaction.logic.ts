/*
 * The rectangles that cover number plates and personal details, in fractions of the
 * picture (0 to 1 from its top left corner), as the API takes them.
 */
import type { Schema } from '@/lib/api/types';
import { formatFraction } from '@/lib/format';

export type Box = Schema<'AdminRedactionBox'>;

export interface Point {
  x: number;
  y: number;
}

/** Nothing smaller can be drawn: a stray click must not leave an invisible box. */
export const MIN_SIDE = 0.01;
export const MAX_BOXES = 20;
/** One press of an arrow key. */
export const STEP = 0.01;

const DECIMALS = 10_000;
const round = (value: number) => Math.round(value * DECIMALS) / DECIMALS;
const clamp = (value: number, low: number, high: number) => Math.min(Math.max(value, low), high);

/** Keeps a box inside the picture, moving it before making it smaller. */
export function fit(box: Box): Box {
  const w = round(clamp(box.w, MIN_SIDE, 1));
  const h = round(clamp(box.h, MIN_SIDE, 1));
  const x = round(clamp(box.x, 0, 1 - w));
  const y = round(clamp(box.y, 0, 1 - h));
  // The two halves are rounded apart, so their sum can pass the edge by a hair.
  return { x, y, w: Math.min(w, round(1 - x)), h: Math.min(h, round(1 - y)) };
}

/** The box between two corners, whichever was set first. Null for a click without a drag. */
export function drawn(from: Point, to: Point): Box | null {
  const a = { x: clamp(from.x, 0, 1), y: clamp(from.y, 0, 1) };
  const b = { x: clamp(to.x, 0, 1), y: clamp(to.y, 0, 1) };
  const w = Math.abs(a.x - b.x);
  const h = Math.abs(a.y - b.y);
  if (w < MIN_SIDE || h < MIN_SIDE) return null;
  return fit({ x: Math.min(a.x, b.x), y: Math.min(a.y, b.y), w, h });
}

export function moved(box: Box, by: Point): Box {
  return fit({ ...box, x: box.x + by.x, y: box.y + by.y });
}

/** Moves the lower right corner. The box stops at the edge of the picture. */
export function resized(box: Box, by: Point): Box {
  return fit({
    ...box,
    w: clamp(box.w + by.x, MIN_SIDE, 1 - box.x),
    h: clamp(box.h + by.y, MIN_SIDE, 1 - box.y),
  });
}

/** A first box for somebody who is not using a pointer: in the middle, plate-sized. */
export const newBox = (): Box => ({ x: 0.4, y: 0.45, w: 0.2, h: 0.1 });

const ARROWS: Readonly<Record<string, Point>> = {
  ArrowLeft: { x: -STEP, y: 0 },
  ArrowRight: { x: STEP, y: 0 },
  ArrowUp: { x: 0, y: -STEP },
  ArrowDown: { x: 0, y: STEP },
};

/** What a key does to a box: arrows move it, with Shift they resize it. Null for other keys. */
export function byKey(box: Box, key: string, shift: boolean): Box | null {
  const by = ARROWS[key];
  if (!by) return null;
  return shift ? resized(box, by) : moved(box, by);
}

/** "41% from the left, 58% from the top, 18% wide, 7% high" */
export function describeBox(box: Box): string {
  return `${formatFraction(box.x)} from the left, ${formatFraction(box.y)} from the top, ${formatFraction(box.w)} wide, ${formatFraction(box.h)} high`;
}

export type Side = keyof Box;

/** A side as a percentage for a number field: 0.415 becomes "41.5". */
export const toPercent = (fraction: number): string => String(Math.round(fraction * 1000) / 10);

/** The box with one side typed in as a percentage. Unchanged for text that is no number. */
export function withPercent(box: Box, side: Side, text: string): Box {
  const value = Number(text);
  if (text.trim() === '' || !Number.isFinite(value)) return box;
  const next = { ...box, [side]: value / 100 };
  // A side set by hand gives way at the edge; the other sides stay where they are.
  if (side === 'w') next.w = clamp(next.w, MIN_SIDE, 1 - box.x);
  if (side === 'h') next.h = clamp(next.h, MIN_SIDE, 1 - box.y);
  return fit(next);
}

export type RedactionChoice = Schema<'AdminMediaRedactionInput'>['status'];

/** What is wrong with the review as it stands, or null when it can be sent. */
export function redactionProblem(choice: RedactionChoice | null, boxes: readonly Box[]) {
  if (choice === null) return 'Say what the picture needs.';
  if (choice === 'redacted' && boxes.length === 0) {
    return 'Mark at least one region, or say that nothing needs hiding.';
  }
  if (choice === 'not_required' && boxes.length > 0) {
    return 'Remove the marked regions, or say that they are to be covered.';
  }
  return null;
}
