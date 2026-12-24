'use client';

import { useState, type ReactNode } from 'react';
import { bodyTypeLabels, fuelTypeLabels } from '@/components/lot/labels';
import { Checkbox, Radio, RadioGroup } from '@/components/ui/choice';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { MoneyInput } from '@/components/ui/money-input';
import { Select, SelectItem } from '@/components/ui/select';
import type { Schema } from '@/lib/api/types';
import { formatDistance, formatMoney, formatNumber } from '@/lib/format';
import {
  outcomeLabels,
  reserveFilterLabels,
  transmissionFilterLabels,
  type CatalogueQuery,
} from './catalogue-query.logic';

export interface FilterFieldsProps {
  facets: Schema<'CatalogueFacets'>;
  query: CatalogueQuery;
  onChange: (next: CatalogueQuery) => void;
}

const MILEAGE_STEPS = [20_000, 40_000, 60_000, 80_000, 100_000, 150_000, 200_000] as const;
const ANY = 'any';

function Group({ legend, children }: { legend: string; children: ReactNode }) {
  return (
    <fieldset className="border-t border-mineral py-5 first:border-t-0 first:pt-0">
      <legend className="float-left mb-3 w-full text-small font-semibold text-ink">{legend}</legend>
      <div className="clear-both">{children}</div>
    </fieldset>
  );
}

interface Choice<T extends string> {
  value: T;
  label: string;
  count: number;
}

/**
 * Checkboxes for the values that occur in this view. A value that is in use but no
 * longer occurs stays listed, so that it can be switched off.
 */
function Choices<T extends string>({
  choices,
  selected,
  onChange,
}: {
  choices: readonly Choice<T>[];
  selected: readonly T[];
  onChange: (next: T[]) => void;
}) {
  const known = new Set(choices.map((choice) => choice.value.toLowerCase()));
  const all = [
    ...choices,
    ...selected
      .filter((value) => !known.has(value.toLowerCase()))
      .map((value) => ({ value, label: value as string, count: 0 })),
  ];
  const isOn = (value: T) => selected.some((item) => item.toLowerCase() === value.toLowerCase());
  return (
    <div className="flex max-h-72 flex-col gap-2.5 overflow-y-auto pr-1">
      {all.map(({ value, label, count }) => (
        <Checkbox
          key={value}
          checked={isOn(value)}
          onCheckedChange={(on) =>
            onChange(
              on === true
                ? [...selected, value]
                : selected.filter((item) => item.toLowerCase() !== value.toLowerCase()),
            )
          }
        >
          {label} <span className="text-graphite tabular">({formatNumber(count)})</span>
        </Checkbox>
      ))}
    </div>
  );
}

/** A number that takes effect when the person leaves the field or presses Enter. */
function YearInput({
  value,
  onCommit,
  ...props
}: {
  value: number | null;
  onCommit: (next: number | null) => void;
  placeholder?: string;
}) {
  const [draft, setDraft] = useState<string | null>(null);
  const commit = () => {
    if (draft === null) return;
    setDraft(null);
    const next = /^\d{4}$/.test(draft) ? Number(draft) : null;
    if (next !== value) onCommit(next);
  };
  return (
    <Input
      {...props}
      inputMode="numeric"
      maxLength={4}
      autoComplete="off"
      value={draft ?? value ?? ''}
      onChange={(event) => setDraft(event.target.value.replace(/\D/g, ''))}
      onBlur={commit}
      onKeyDown={(event) => {
        if (event.key === 'Enter') {
          event.preventDefault();
          commit();
        }
      }}
    />
  );
}

function PriceInput({
  value,
  onCommit,
  ...props
}: {
  value: string;
  onCommit: (next: string) => void;
  placeholder?: string;
}) {
  const [draft, setDraft] = useState<string | null>(null);
  const commit = () => {
    if (draft === null) return;
    setDraft(null);
    if (draft !== value) onCommit(draft);
  };
  return (
    <MoneyInput
      {...props}
      value={draft ?? value}
      onValueChange={setDraft}
      onBlur={commit}
      onKeyDown={(event) => {
        if (event.key === 'Enter') {
          event.preventDefault();
          commit();
        }
      }}
    />
  );
}

/** Every filter of one catalogue view. The sidebar and the sheet show the same fields. */
export function FilterFields({ facets, query, onChange }: FilterFieldsProps) {
  const set = (change: Partial<CatalogueQuery>) => onChange({ ...query, ...change });
  const chosen = new Set(query.make.map((make) => make.toLowerCase()));
  const models = facets.makes
    .filter((make) => chosen.has(make.value.toLowerCase()))
    .flatMap((make) => make.models);

  return (
    <div>
      {(facets.makes.length > 0 || query.make.length > 0) && (
        <Group legend="Make">
          <Choices
            choices={facets.makes.map((make) => ({ ...make, label: make.value }))}
            selected={query.make}
            onChange={(make) => set(make.length > 0 ? { make } : { make, model: [] })}
          />
        </Group>
      )}
      {(models.length > 0 || query.model.length > 0) && (
        <Group legend="Model">
          <Choices
            choices={models.map((model) => ({ ...model, label: model.value }))}
            selected={query.model}
            onChange={(model) => set({ model })}
          />
        </Group>
      )}
      <Group legend="Price">
        <div className="flex flex-col gap-3">
          <Field
            label="From"
            hint={facets.price ? `Lowest ${formatMoney(facets.price.min)}` : undefined}
          >
            <PriceInput value={query.price_min} onCommit={(price_min) => set({ price_min })} />
          </Field>
          <Field
            label="To"
            hint={facets.price ? `Highest ${formatMoney(facets.price.max)}` : undefined}
          >
            <PriceInput value={query.price_max} onCommit={(price_max) => set({ price_max })} />
          </Field>
        </div>
      </Group>
      <Group legend="Model year">
        <div className="grid grid-cols-2 gap-3">
          <Field label="From">
            <YearInput
              value={query.year_min}
              placeholder={facets.year ? String(facets.year.min) : undefined}
              onCommit={(year_min) => set({ year_min })}
            />
          </Field>
          <Field label="To">
            <YearInput
              value={query.year_max}
              placeholder={facets.year ? String(facets.year.max) : undefined}
              onCommit={(year_max) => set({ year_max })}
            />
          </Field>
        </div>
      </Group>
      <Group legend="Mileage">
        <Field label="Up to">
          <Select
            value={query.mileage_max === null ? ANY : String(query.mileage_max)}
            valueLabel={
              query.mileage_max === null ? 'Any mileage' : formatDistance(query.mileage_max)
            }
            onValueChange={(value) =>
              set({ mileage_max: value === ANY ? null : Number.parseInt(value, 10) })
            }
          >
            <SelectItem value={ANY}>Any mileage</SelectItem>
            {[
              ...new Set([
                ...MILEAGE_STEPS,
                ...(query.mileage_max === null ? [] : [query.mileage_max]),
              ]),
            ]
              .sort((a, b) => a - b)
              .map((step) => (
                <SelectItem key={step} value={String(step)}>
                  {formatDistance(step)}
                </SelectItem>
              ))}
          </Select>
        </Field>
      </Group>
      {(facets.cities.length > 0 || query.city.length > 0) && (
        <Group legend="Pickup city">
          <Choices
            choices={facets.cities.map((city) => ({ ...city, label: city.value }))}
            selected={query.city}
            onChange={(city) => set({ city })}
          />
        </Group>
      )}
      <Group legend="Transmission">
        <RadioGroup
          aria-label="Transmission"
          value={query.transmission ?? ANY}
          onValueChange={(value) =>
            set({ transmission: value === ANY ? null : (value as CatalogueQuery['transmission']) })
          }
        >
          <Radio value={ANY}>Any</Radio>
          <Radio value="automatic">{transmissionFilterLabels.automatic}</Radio>
          <Radio value="manual">{transmissionFilterLabels.manual}</Radio>
        </RadioGroup>
      </Group>
      {(facets.body_types.length > 0 || query.body_type.length > 0) && (
        <Group legend="Body type">
          <Choices
            choices={facets.body_types.map((type) => ({
              ...type,
              label: bodyTypeLabels[type.value],
            }))}
            selected={query.body_type}
            onChange={(body_type) => set({ body_type })}
          />
        </Group>
      )}
      {(facets.fuel_types.length > 0 || query.fuel_type.length > 0) && (
        <Group legend="Fuel">
          <Choices
            choices={facets.fuel_types.map((fuel) => ({
              ...fuel,
              label: fuelTypeLabels[fuel.value],
            }))}
            selected={query.fuel_type}
            onChange={(fuel_type) => set({ fuel_type })}
          />
        </Group>
      )}
      <Group legend="Reserve">
        <RadioGroup
          aria-label="Reserve"
          value={query.reserve ?? ANY}
          onValueChange={(value) =>
            set({ reserve: value === ANY ? null : (value as CatalogueQuery['reserve']) })
          }
        >
          <Radio value={ANY}>Any</Radio>
          {(['no_reserve', 'reserve_met', 'reserve_not_met'] as const).map((status) => (
            <Radio key={status} value={status}>
              {reserveFilterLabels[status]}
            </Radio>
          ))}
        </RadioGroup>
      </Group>
      {facets.view === 'results' && (
        <Group legend="Outcome">
          <RadioGroup
            aria-label="Outcome"
            value={query.outcome ?? ANY}
            onValueChange={(value) =>
              set({ outcome: value === ANY ? null : (value as CatalogueQuery['outcome']) })
            }
          >
            <Radio value={ANY}>Any</Radio>
            <Radio value="sold">{outcomeLabels.sold}</Radio>
            <Radio value="unsold">{outcomeLabels.unsold}</Radio>
          </RadioGroup>
        </Group>
      )}
    </div>
  );
}
