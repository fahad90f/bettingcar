'use client';

import { useId, useRef, useState, type KeyboardEvent, type PointerEvent } from 'react';
import type { MediaAsset } from '@/components/uploads/upload';
import { announce } from '@/components/ui/announcer';
import { Button } from '@/components/ui/button';
import { Text } from '@/components/ui/typography';
import { cn } from '@/lib/cn';
import { AnnotatedImage } from './annotated-image';
import {
  arrowStep,
  boxBetween,
  isDrawn,
  MIN_SIDE,
  moveBox,
  NUDGE,
  percent,
  placeBox,
  pointAt,
  resizeBox,
  STRIDE,
  type Box,
  type Point,
} from './image-geometry.logic';
import { PositionSlider } from './position-slider';

/** The API accepts this many regions on one photograph. */
const MAX_BOXES = 20;

const sidesOf = (box: Box) => ({
  left: `${box.x * 100}%`,
  top: `${box.y * 100}%`,
  width: `${box.w * 100}%`,
  height: `${box.h * 100}%`,
});

const describe = (box: Box) =>
  `${percent(box.x)} from the left, ${percent(box.y)} from the top, ${percent(box.w)} wide, ${percent(box.h)} high`;

type Gesture =
  { kind: 'draw'; from: Point; to: Point } | { kind: 'move'; index: number; from: Point; box: Box };

/**
 * Marks the regions of a photograph that must not be published: a number plate, a
 * face, an address. Drawn with the pointer, or added with a button and then moved and
 * sized with the arrow keys or the sliders.
 */
export function RedactionEditor({
  asset,
  boxes,
  onChange,
}: {
  asset: MediaAsset;
  boxes: readonly Box[];
  onChange: (boxes: Box[]) => void;
}) {
  const id = useId();
  const surface = useRef<HTMLDivElement>(null);
  const [selected, setSelected] = useState<number | null>(boxes.length > 0 ? 0 : null);
  const [gesture, setGesture] = useState<Gesture | null>(null);

  const change = (index: number, box: Box) =>
    onChange(boxes.map((entry, position) => (position === index ? box : entry)));
  const add = (box: Box) => {
    onChange([...boxes, box]);
    setSelected(boxes.length);
    announce(`Region ${boxes.length + 1} added`);
  };
  const remove = (index: number) => {
    onChange(boxes.filter((_, position) => position !== index));
    setSelected(boxes.length > 1 ? Math.max(0, index - 1) : null);
    announce(`Region ${index + 1} removed`);
  };

  const pointOf = (event: PointerEvent): Point | null => {
    const frame = surface.current?.getBoundingClientRect();
    return frame ? pointAt(frame, event.clientX, event.clientY) : null;
  };
  const start = (event: PointerEvent<HTMLElement>, index?: number) => {
    const from = pointOf(event);
    if (!from || event.button !== 0) return;
    event.stopPropagation();
    surface.current?.setPointerCapture(event.pointerId);
    const box = index === undefined ? undefined : boxes[index];
    if (index !== undefined && box) {
      setSelected(index);
      setGesture({ kind: 'move', index, from, box });
    } else if (boxes.length < MAX_BOXES) {
      setGesture({ kind: 'draw', from, to: from });
    }
  };
  const follow = (event: PointerEvent<HTMLElement>) => {
    const to = pointOf(event);
    if (!gesture || !to) return;
    if (gesture.kind === 'draw') setGesture({ ...gesture, to });
    else change(gesture.index, moveBox(gesture.box, to.x - gesture.from.x, to.y - gesture.from.y));
  };
  const finish = () => {
    if (gesture?.kind === 'draw' && isDrawn(gesture.from, gesture.to)) {
      add(boxBetween(gesture.from, gesture.to));
    }
    setGesture(null);
  };

  const handleKey = (event: KeyboardEvent, index: number, box: Box) => {
    if (event.key === 'Delete' || event.key === 'Backspace') {
      event.preventDefault();
      remove(index);
      return;
    }
    const step = arrowStep(event.key);
    if (!step) return;
    event.preventDefault();
    const act = event.shiftKey ? resizeBox : moveBox;
    const distance = event.ctrlKey ? STRIDE : NUDGE;
    change(index, act(box, step.dx * distance, step.dy * distance));
  };

  const current = selected === null ? undefined : boxes[selected];
  const full = boxes.length >= MAX_BOXES;
  return (
    <div>
      <AnnotatedImage
        ref={surface}
        asset={asset}
        sizes="(min-width: 768px) 44rem, 90vw"
        className="cursor-crosshair touch-none"
        data-redaction-surface
        onPointerDown={(event) => start(event)}
        onPointerMove={follow}
        onPointerUp={finish}
        onPointerCancel={() => setGesture(null)}
      >
        {boxes.map((box, index) => (
          <button
            // Regions have no identity of their own; their order is what the API stores.
            // eslint-disable-next-line react/no-array-index-key
            key={index}
            type="button"
            aria-label={`Region ${index + 1}: ${describe(box)}`}
            aria-describedby={`${id}-help`}
            aria-pressed={index === selected}
            style={sidesOf(box)}
            className={cn(
              'absolute cursor-move touch-none bg-inverse/90 text-micro font-semibold text-on-inverse',
              index === selected ? 'border-2 border-surface' : 'border border-surface/60',
            )}
            onFocus={() => setSelected(index)}
            onPointerDown={(event) => start(event, index)}
            onKeyDown={(event) => handleKey(event, index, box)}
          >
            {index + 1}
          </button>
        ))}
        {gesture?.kind === 'draw' && isDrawn(gesture.from, gesture.to) && (
          <span
            aria-hidden="true"
            style={sidesOf(boxBetween(gesture.from, gesture.to))}
            className="absolute border-2 border-surface bg-inverse/60"
          />
        )}
      </AnnotatedImage>
      <Text size="small" tone="muted" id={`${id}-help`} className="mt-2">
        Draw over what must be hidden. With the keyboard, add a region, then move it with the arrow
        keys and size it with Shift and the arrow keys.
      </Text>
      <div className="mt-3 flex flex-wrap gap-3">
        <Button
          variant="secondary"
          size="sm"
          disabled={full}
          onClick={() => add(placeBox({ x: 0.4, y: 0.45, w: 0.2, h: 0.1 }))}
        >
          Add a region
        </Button>
        {current && selected !== null && (
          <Button variant="secondary" size="sm" onClick={() => remove(selected)}>
            Remove region {selected + 1}
          </Button>
        )}
      </div>
      {current && selected !== null && (
        <fieldset className="mt-4">
          <legend className="mb-2 text-small font-medium text-ink">Region {selected + 1}</legend>
          <div className="grid gap-x-gutter gap-y-3 sm:grid-cols-2">
            <PositionSlider
              label="Across"
              value={current.x}
              max={1 - current.w}
              valueText={`${percent(current.x)} from the left`}
              onChange={(x) => change(selected, placeBox({ ...current, x }))}
            />
            <PositionSlider
              label="Down"
              value={current.y}
              max={1 - current.h}
              valueText={`${percent(current.y)} from the top`}
              onChange={(y) => change(selected, placeBox({ ...current, y }))}
            />
            <PositionSlider
              label="Width"
              value={current.w}
              min={MIN_SIDE}
              max={1 - current.x}
              valueText={`${percent(current.w)} of the picture`}
              onChange={(w) => change(selected, resizeBox(current, w - current.w, 0))}
            />
            <PositionSlider
              label="Height"
              value={current.h}
              min={MIN_SIDE}
              max={1 - current.y}
              valueText={`${percent(current.h)} of the picture`}
              onChange={(h) => change(selected, resizeBox(current, 0, h - current.h))}
            />
          </div>
        </fieldset>
      )}
    </div>
  );
}
