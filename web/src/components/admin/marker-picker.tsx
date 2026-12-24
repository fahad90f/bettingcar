'use client';

import type { MouseEvent } from 'react';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { VehicleImage } from '@/components/ui/vehicle-image';
import type { Schema } from '@/lib/api/types';
import { toPercent } from './redaction.logic';

type Marker = Schema<'FindingMarker'>;

const inRange = (value: number) => Math.min(Math.max(value, 0), 1);
const rounded = (value: number) => Math.round(inRange(value) * 1000) / 1000;

/** Points at a spot on a photograph, by a click on it or by two numbers. */
export function MarkerPicker({
  image,
  marker,
  onChange,
}: {
  image: Schema<'MediaImage'>;
  marker: Marker | null;
  onChange: (marker: Marker) => void;
}) {
  const place = (event: MouseEvent<HTMLButtonElement>) => {
    const bounds = event.currentTarget.getBoundingClientRect();
    // A press of Enter carries no position: it starts from the middle of the picture.
    if (event.detail === 0 || bounds.width === 0) {
      onChange(marker ?? { x: 0.5, y: 0.5 });
      return;
    }
    onChange({
      x: rounded((event.clientX - bounds.left) / bounds.width),
      y: rounded((event.clientY - bounds.top) / bounds.height),
    });
  };
  const typed = (side: 'x' | 'y', text: string) => {
    const value = Number(text);
    if (text.trim() === '' || !Number.isFinite(value)) return;
    onChange({ ...(marker ?? { x: 0.5, y: 0.5 }), [side]: rounded(value / 100) });
  };
  return (
    <div className="grid gap-4 sm:grid-cols-[minmax(0,1fr)_10rem]">
      <button
        type="button"
        aria-label="Point at the finding on the photograph"
        onClick={place}
        className="relative w-full cursor-crosshair overflow-hidden rounded-lg"
        style={{ aspectRatio: `${image.width} / ${image.height}` }}
      >
        <VehicleImage
          image={image}
          ratio="container"
          fit="contain"
          square
          alt=""
          sizes="(min-width: 640px) 480px, 100vw"
          illustrativeLabel="beside"
        />
        {marker && (
          <span
            aria-hidden="true"
            className="absolute size-6 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-on-inverse bg-inverse/40 ring-2 ring-inverse"
            style={{ left: `${marker.x * 100}%`, top: `${marker.y * 100}%` }}
          />
        )}
      </button>
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-1 sm:content-start">
        {(['x', 'y'] as const).map((side) => (
          <Field key={side} label={side === 'x' ? 'From the left' : 'From the top'}>
            <Input
              key={marker ? toPercent(marker[side]) : 'none'}
              type="number"
              inputMode="decimal"
              min={0}
              max={100}
              step={0.5}
              trailing="%"
              defaultValue={marker ? toPercent(marker[side]) : ''}
              onBlur={(event) => typed(side, event.target.value)}
            />
          </Field>
        ))}
      </div>
    </div>
  );
}
