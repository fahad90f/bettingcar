'use client';

import { useRef, useState, type KeyboardEvent, type PointerEvent } from 'react';
import { VehicleImage } from '@/components/ui/vehicle-image';
import type { VehicleImageData } from '@/components/ui/vehicle-image.logic';
import { cn } from '@/lib/cn';
import { byKey, describeBox, drawn, moved, resized, type Box, type Point } from './redaction.logic';

interface Gesture {
  kind: 'draw' | 'move' | 'resize';
  index: number;
  from: Point;
  /** The region as it was when the gesture began. */
  start: Box | null;
}

/**
 * The picture with the regions to cover drawn over it. A pointer draws, moves and
 * resizes them. From the keyboard each region is a button: arrow keys move it, Shift
 * with an arrow key resizes it, Delete removes it.
 */
export function RedactionCanvas({
  image,
  boxes,
  onChange,
  full,
  labelledBy,
}: {
  image: VehicleImageData & { width: number; height: number };
  boxes: readonly Box[];
  onChange: (boxes: readonly Box[]) => void;
  /** No further region can be drawn. */
  full: boolean;
  labelledBy: string;
}) {
  const frame = useRef<HTMLDivElement>(null);
  const gesture = useRef<Gesture | null>(null);
  const [draft, setDraft] = useState<Box | null>(null);

  const pointOf = (event: PointerEvent): Point => {
    const bounds = frame.current?.getBoundingClientRect();
    if (!bounds || bounds.width === 0 || bounds.height === 0) return { x: 0, y: 0 };
    return {
      x: (event.clientX - bounds.left) / bounds.width,
      y: (event.clientY - bounds.top) / bounds.height,
    };
  };

  const replace = (index: number, box: Box) =>
    onChange(boxes.map((current, at) => (at === index ? box : current)));

  const begin = (event: PointerEvent, kind: Gesture['kind'], index = -1) => {
    if (event.button !== 0 || (kind === 'draw' && full)) return;
    event.stopPropagation();
    frame.current?.setPointerCapture(event.pointerId);
    gesture.current = { kind, index, from: pointOf(event), start: boxes[index] ?? null };
  };

  const track = (event: PointerEvent) => {
    const current = gesture.current;
    if (!current) return;
    const to = pointOf(event);
    if (current.kind === 'draw') {
      setDraft(drawn(current.from, to));
      return;
    }
    if (!current.start) return;
    const by = { x: to.x - current.from.x, y: to.y - current.from.y };
    const change = current.kind === 'move' ? moved : resized;
    replace(current.index, change(current.start, by));
  };

  const end = (event: PointerEvent) => {
    const current = gesture.current;
    gesture.current = null;
    setDraft(null);
    if (current?.kind !== 'draw') return;
    const box = drawn(current.from, pointOf(event));
    if (box) onChange([...boxes, box]);
  };

  const onKey = (event: KeyboardEvent, index: number) => {
    const box = boxes[index];
    if (!box) return;
    if (event.key === 'Delete' || event.key === 'Backspace') {
      event.preventDefault();
      onChange(boxes.filter((_, at) => at !== index));
      return;
    }
    const next = byKey(box, event.key, event.shiftKey);
    if (!next) return;
    event.preventDefault();
    replace(index, next);
  };

  const place = (box: Box) => ({
    left: `${box.x * 100}%`,
    top: `${box.y * 100}%`,
    width: `${box.w * 100}%`,
    height: `${box.h * 100}%`,
  });

  return (
    <div
      ref={frame}
      role="group"
      aria-labelledby={labelledBy}
      data-surface="inverse"
      className={cn(
        'relative w-full touch-none overflow-hidden rounded-lg select-none',
        full ? 'cursor-default' : 'cursor-crosshair',
      )}
      style={{ aspectRatio: `${image.width} / ${image.height}` }}
      onPointerDown={(event) => begin(event, 'draw')}
      onPointerMove={track}
      onPointerUp={end}
      onPointerCancel={() => {
        gesture.current = null;
        setDraft(null);
      }}
    >
      <VehicleImage
        image={image}
        ratio="container"
        fit="contain"
        square
        priority
        sizes="(min-width: 768px) 720px, 100vw"
        illustrativeLabel="beside"
        className="pointer-events-none"
      />
      {boxes.map((box, index) => (
        <button
          // eslint-disable-next-line react/no-array-index-key -- a region has no identity but its place in the list
          key={index}
          type="button"
          aria-label={`Region ${index + 1}: ${describeBox(box)}. Arrow keys move it, Shift with an arrow key resizes it, Delete removes it.`}
          className="absolute cursor-move touch-none rounded-sm border-2 border-on-inverse bg-inverse/75 text-on-inverse ring-1 ring-inverse focus-visible:-outline-offset-4"
          style={place(box)}
          onPointerDown={(event) => begin(event, 'move', index)}
          onKeyDown={(event) => onKey(event, index)}
        >
          <span
            aria-hidden="true"
            className="pointer-events-none absolute inset-0 grid place-items-center text-small font-semibold"
          >
            {index + 1}
          </span>
          <span
            aria-hidden="true"
            className="absolute -right-1 -bottom-1 size-4 cursor-nwse-resize rounded-sm border border-inverse bg-on-inverse"
            onPointerDown={(event) => begin(event, 'resize', index)}
          />
        </button>
      ))}
      {draft && (
        <span
          aria-hidden="true"
          className="pointer-events-none absolute rounded-sm border-2 border-dashed border-on-inverse bg-inverse/50 ring-1 ring-inverse"
          style={place(draft)}
        />
      )}
    </div>
  );
}
