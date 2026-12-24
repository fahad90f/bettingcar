'use client';

import { useId, useRef, type KeyboardEvent, type PointerEvent } from 'react';
import type { MediaAsset } from '@/components/uploads/upload';
import { findingNumber } from '@/components/lot/condition-index.logic';
import { FindingBadge } from '@/components/lot/finding-badge';
import { Button } from '@/components/ui/button';
import { Text } from '@/components/ui/typography';
import { AnnotatedImage } from './annotated-image';
import {
  arrowStep,
  describePoint,
  NUDGE,
  percent,
  placePoint,
  pointAt,
  STRIDE,
  type Point,
} from './image-geometry.logic';
import { PositionSlider } from './position-slider';

/**
 * Places the marker of a fault on a wider photograph: with the pointer on the picture,
 * with the arrow keys on the marker, or with the two sliders below it.
 */
export function MarkerEditor({
  asset,
  seq,
  marker,
  onChange,
}: {
  asset: MediaAsset;
  /** The number the marker shows: the position of the fault in the list. */
  seq: number;
  marker: Point | null;
  onChange: (marker: Point | null) => void;
}) {
  const id = useId();
  const surface = useRef<HTMLDivElement>(null);

  const follow = (event: PointerEvent<HTMLElement>) => {
    const frame = surface.current?.getBoundingClientRect();
    if (frame) onChange(pointAt(frame, event.clientX, event.clientY));
  };
  const nudge = (event: KeyboardEvent) => {
    const step = arrowStep(event.key);
    if (!step || !marker) return;
    event.preventDefault();
    const distance = event.shiftKey ? STRIDE : NUDGE;
    onChange(placePoint({ x: marker.x + step.dx * distance, y: marker.y + step.dy * distance }));
  };

  return (
    <div>
      <AnnotatedImage
        ref={surface}
        asset={asset}
        sizes="(min-width: 1024px) 40vw, 90vw"
        className="cursor-crosshair"
        data-marker-surface
        onPointerUp={follow}
      >
        {marker && (
          <button
            type="button"
            aria-label={`Marker of fault ${findingNumber(seq)}, ${describePoint(marker)}`}
            aria-describedby={`${id}-help`}
            // Runtime position on the picture.
            style={{ left: percentStyle(marker.x), top: percentStyle(marker.y) }}
            className="absolute -translate-x-1/2 -translate-y-1/2 cursor-move touch-none rounded-full"
            onKeyDown={nudge}
            onPointerDown={(event) => event.currentTarget.setPointerCapture(event.pointerId)}
            onPointerMove={(event) => {
              if (event.currentTarget.hasPointerCapture(event.pointerId)) follow(event);
            }}
          >
            <FindingBadge seq={seq} size="lg" />
          </button>
        )}
      </AnnotatedImage>
      <Text size="small" tone="muted" id={`${id}-help`} className="mt-2">
        {marker
          ? 'Click the picture or drag the marker to move it. With the keyboard, use the arrow keys on the marker, with Shift for larger steps.'
          : 'Click the picture where the fault is, or add the marker and move it with the arrow keys.'}
      </Text>
      {marker ? (
        <div className="mt-3 flex flex-col gap-3">
          <div className="grid gap-x-gutter gap-y-3 sm:grid-cols-2">
            <PositionSlider
              label="Across"
              value={marker.x}
              valueText={`${percent(marker.x)} from the left`}
              onChange={(x) => onChange(placePoint({ ...marker, x }))}
            />
            <PositionSlider
              label="Down"
              value={marker.y}
              valueText={`${percent(marker.y)} from the top`}
              onChange={(y) => onChange(placePoint({ ...marker, y }))}
            />
          </div>
          <div>
            <Button variant="secondary" size="sm" onClick={() => onChange(null)}>
              Remove the marker
            </Button>
          </div>
        </div>
      ) : (
        <Button
          variant="secondary"
          size="sm"
          className="mt-3"
          onClick={() => onChange({ x: 0.5, y: 0.5 })}
        >
          Add a marker in the middle
        </Button>
      )}
    </div>
  );
}

function percentStyle(fraction: number): string {
  return `${fraction * 100}%`;
}
