'use client';

import { Search, SlidersHorizontal, X } from 'lucide-react';
import { type ComponentProps, useDeferredValue, useId, useState } from 'react';
import { Button } from '@/components/ui/button';
import { DialogBody, DialogFooter } from '@/components/ui/dialog';
import { Icon } from '@/components/ui/icon';
import { Input } from '@/components/ui/input';
import { Select, SelectItem } from '@/components/ui/select';
import { Sheet, SheetClose, SheetContent, SheetTrigger } from '@/components/ui/sheet';
import { VisuallyHidden } from '@/components/ui/visually-hidden';
import type { Schema } from '@/lib/api/types';
import { useCatalogue } from './catalogue-navigation';
import {
  activeFilters,
  sortLabels,
  withoutFilters,
  type CatalogueQuery,
  type CatalogueSort,
} from './catalogue-query.logic';
import { FilterFields } from './filter-fields';

type Facets = Schema<'CatalogueFacets'>;

/** Free text over make, model and variant. */
export function CatalogueSearch() {
  const { query, show } = useCatalogue();
  const [draft, setDraft] = useState<string | null>(null);
  const id = useId();
  const submit = () => {
    if (draft === null) return;
    setDraft(null);
    const q = draft.trim().slice(0, 80);
    if (q !== query.q) show({ ...query, q });
  };
  return (
    <form
      role="search"
      className="flex w-full gap-2 sm:max-w-md"
      onSubmit={(event) => {
        event.preventDefault();
        submit();
      }}
    >
      <VisuallyHidden>
        <label htmlFor={id}>Search by make, model or variant</label>
      </VisuallyHidden>
      <Input
        id={id}
        type="search"
        name="q"
        autoComplete="off"
        maxLength={80}
        placeholder="Make, model or variant"
        className="min-w-0"
        leading={<Icon icon={Search} />}
        value={draft ?? query.q}
        onChange={(event) => setDraft(event.target.value)}
      />
      <Button type="submit" variant="secondary" className="shrink-0">
        Search
      </Button>
    </form>
  );
}

export function CatalogueSortSelect({ available }: { available: readonly CatalogueSort[] }) {
  const { query, show } = useCatalogue();
  const id = useId();
  const fallback = available[0];
  if (!fallback) return null;
  const current = query.sort && available.includes(query.sort) ? query.sort : fallback;
  return (
    <div className="flex items-center gap-3">
      <label htmlFor={id} className="text-small whitespace-nowrap text-graphite">
        Sort by
      </label>
      <Select
        id={id}
        value={current}
        valueLabel={sortLabels[current]}
        onValueChange={(value) =>
          show({ ...query, sort: value === fallback ? null : (value as CatalogueSort) })
        }
        className="w-56"
      >
        {available.map((sort) => (
          <SelectItem key={sort} value={sort}>
            {sortLabels[sort]}
          </SelectItem>
        ))}
      </Select>
    </div>
  );
}

/** The filters in use, each removable, with a way to clear them all. */
export function ActiveFilters() {
  const { query, show } = useCatalogue();
  const filters = activeFilters(query);
  if (filters.length === 0) return null;
  return (
    <div className="flex flex-wrap items-center gap-2" role="group" aria-label="Active filters">
      {filters.map((filter) => (
        <button
          key={filter.key}
          type="button"
          onClick={() => show(filter.without)}
          className="inline-flex min-h-9 items-center gap-1.5 rounded-md border border-control bg-surface px-3 text-small text-ink tabular hover:border-ink hover:bg-sunken pointer-coarse:min-h-11"
        >
          <VisuallyHidden>Remove filter: </VisuallyHidden>
          {filter.label}
          <Icon icon={X} size="sm" />
        </button>
      ))}
      <Button variant="quiet" size="sm" onClick={() => show(withoutFilters(query))}>
        Clear all
      </Button>
    </div>
  );
}

/** The filters beside the results, from the lg breakpoint. A change applies at once. */
export function CatalogueSidebar({ facets }: { facets: Facets }) {
  const { query, show } = useCatalogue();
  return (
    <section aria-label="Filters">
      <FilterFields facets={facets} query={query} onChange={show} />
    </section>
  );
}

/**
 * The fields of the sheet, one step after the sheet itself: a slow phone shows that the
 * tap was heard before it builds some forty controls.
 */
function DeferredFields(props: ComponentProps<typeof FilterFields>) {
  const ready = useDeferredValue(true, false);
  return ready ? <FilterFields {...props} /> : <div className="h-[70dvh]" />;
}

/** The filters in a sheet, for smaller screens. Changes apply together, on confirmation. */
export function CatalogueFilterSheet({ facets }: { facets: Facets }) {
  const { query, show } = useCatalogue();
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState<CatalogueQuery>(query);
  const count = activeFilters({ ...query, q: '' }).length;
  return (
    <Sheet
      open={open}
      onOpenChange={(next) => {
        if (next) setDraft(query);
        setOpen(next);
      }}
    >
      <SheetTrigger asChild>
        <Button variant="secondary" iconStart={<Icon icon={SlidersHorizontal} />}>
          Filters{count > 0 && ` (${count})`}
        </Button>
      </SheetTrigger>
      <SheetContent title="Filters">
        <DialogBody>
          <DeferredFields facets={facets} query={draft} onChange={setDraft} />
        </DialogBody>
        <DialogFooter>
          <Button
            variant="secondary"
            className="flex-1"
            onClick={() => setDraft({ ...withoutFilters(draft), q: draft.q })}
          >
            Clear all
          </Button>
          <SheetClose asChild>
            <Button className="flex-1" onClick={() => show(draft)}>
              Show results
            </Button>
          </SheetClose>
        </DialogFooter>
      </SheetContent>
    </Sheet>
  );
}
