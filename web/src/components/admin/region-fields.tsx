'use client';

import { Trash2 } from 'lucide-react';
import { IconButton } from '@/components/ui/icon-button';
import { Icon } from '@/components/ui/icon';
import { Input } from '@/components/ui/input';
import { toPercent, withPercent, type Box, type Side } from './redaction.logic';

const sides: readonly { side: Side; label: string }[] = [
  { side: 'x', label: 'From the left' },
  { side: 'y', label: 'From the top' },
  { side: 'w', label: 'Width' },
  { side: 'h', label: 'Height' },
];

/** The marked regions as numbers, for setting one exactly without dragging it. */
export function RegionFields({
  boxes,
  onChange,
}: {
  boxes: readonly Box[];
  onChange: (boxes: readonly Box[]) => void;
}) {
  return (
    <ol className="flex flex-col border-t border-mineral">
      {boxes.map((box, index) => (
        <li
          // eslint-disable-next-line react/no-array-index-key -- a region has no identity but its place in the list
          key={index}
          className="flex items-end gap-3 border-b border-mineral py-3"
        >
          <span className="w-6 pb-2.5 text-small font-semibold tabular">
            <span className="sr-only">Region</span> {index + 1}
          </span>
          <div className="grid min-w-0 flex-1 grid-cols-2 gap-3 sm:grid-cols-4">
            {sides.map(({ side, label }) => (
              <label key={side} className="flex min-w-0 flex-col gap-1 text-small text-graphite">
                {label}
                <Input
                  type="number"
                  inputMode="decimal"
                  min={0}
                  max={100}
                  step={0.5}
                  trailing="%"
                  aria-label={`Region ${index + 1}: ${label.toLowerCase()}, percent`}
                  // Remounted when the region is dragged, so the field shows where it went.
                  key={toPercent(box[side])}
                  defaultValue={toPercent(box[side])}
                  onBlur={(event) => {
                    const next = withPercent(box, side, event.target.value);
                    onChange(boxes.map((current, at) => (at === index ? next : current)));
                  }}
                />
              </label>
            ))}
          </div>
          <IconButton
            label={`Remove region ${index + 1}`}
            onClick={() => onChange(boxes.filter((_, at) => at !== index))}
          >
            <Icon icon={Trash2} />
          </IconButton>
        </li>
      ))}
    </ol>
  );
}
