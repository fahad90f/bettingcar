'use client';

import { Search } from 'lucide-react';
import { usePathname, useRouter, useSearchParams } from 'next/navigation';
import { useState, useTransition } from 'react';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Icon } from '@/components/ui/icon';
import { Input } from '@/components/ui/input';
import { Select, SelectItem } from '@/components/ui/select';
import { cn } from '@/lib/cn';

export interface ListFilter {
  /** Name of the parameter in the address. */
  name: string;
  label: string;
  options: readonly { value: string; label: string }[];
  /** What the list shows when the address does not say. */
  fallback: string;
}

export interface ListToolbarProps {
  /** Leave out for a list the API cannot search. */
  search?: { label: string; placeholder?: string };
  filters?: readonly ListFilter[];
}

/**
 * The search box and the filters of a staff list. The address holds the query, so a
 * filtered list can be reloaded, bookmarked and sent to a colleague.
 */
export function ListToolbar({ search, filters = [] }: ListToolbarProps) {
  const router = useRouter();
  const pathname = usePathname();
  const current = useSearchParams();
  const [pending, startTransition] = useTransition();
  const [draft, setDraft] = useState<string | null>(null);

  const show = (changes: Readonly<Record<string, string>>) => {
    const next = new URLSearchParams(current);
    for (const [name, value] of Object.entries(changes)) {
      if (value) next.set(name, value);
      else next.delete(name);
    }
    next.delete('page');
    const query = next.toString();
    startTransition(() =>
      router.push(query ? `${pathname}?${query}` : pathname, { scroll: false }),
    );
  };

  return (
    <div
      className={cn(
        'mb-6 flex flex-wrap items-end gap-x-4 gap-y-3 transition-opacity duration-fast',
        pending && 'opacity-60',
      )}
      aria-busy={pending || undefined}
    >
      {filters.map((filter) => (
        <Field key={filter.name} label={filter.label} className="w-full sm:w-60">
          <Select
            value={current.get(filter.name) ?? filter.fallback}
            onValueChange={(value) =>
              show({ [filter.name]: value === filter.fallback ? '' : value })
            }
          >
            {filter.options.map((option) => (
              <SelectItem key={option.value} value={option.value}>
                {option.label}
              </SelectItem>
            ))}
          </Select>
        </Field>
      ))}
      {search && (
        <form
          role="search"
          className="flex w-full items-end gap-2 sm:max-w-md sm:flex-1"
          onSubmit={(event) => {
            event.preventDefault();
            if (draft === null) return;
            show({ q: draft.trim() });
            setDraft(null);
          }}
        >
          <Field label={search.label} className="min-w-0 flex-1">
            <Input
              type="search"
              name="q"
              autoComplete="off"
              maxLength={80}
              placeholder={search.placeholder}
              leading={<Icon icon={Search} size="sm" />}
              value={draft ?? current.get('q') ?? ''}
              onChange={(event) => setDraft(event.target.value)}
            />
          </Field>
          <Button type="submit" variant="secondary">
            Search
          </Button>
        </form>
      )}
    </div>
  );
}
