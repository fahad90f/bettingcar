'use client';

import { useId } from 'react';
import { percent } from './image-geometry.logic';

/** A position or size on a photograph as a slider: the way in without a pointer. */
export function PositionSlider({
  label,
  value,
  valueText,
  min = 0,
  max = 1,
  onChange,
}: {
  label: string;
  /** A fraction of the picture. */
  value: number;
  valueText: string;
  min?: number;
  max?: number;
  onChange: (value: number) => void;
}) {
  const id = useId();
  return (
    <div className="flex items-center gap-3 text-small">
      <label htmlFor={id} className="w-14 shrink-0 text-graphite">
        {label}
      </label>
      <input
        id={id}
        type="range"
        min={min}
        max={max}
        step={0.01}
        value={value}
        aria-valuetext={valueText}
        onChange={(event) => onChange(event.target.valueAsNumber)}
        className="h-6 min-w-0 flex-1 cursor-pointer accent-green"
      />
      <span aria-hidden="true" className="w-10 shrink-0 text-right tabular">
        {percent(value)}
      </span>
    </div>
  );
}
