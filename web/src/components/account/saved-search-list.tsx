'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';
import {
  activeFilters,
  catalogueHref,
  emptyQuery,
  type CatalogueQuery,
} from '@/components/catalogue/catalogue-query.logic';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/choice';
import { TextLink } from '@/components/ui/link';
import { toast } from '@/components/ui/toast';
import { api, isApiError, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { routes } from '@/lib/routes';

type SavedSearch = Schema<'SavedSearch'>;

/** The filters of a saved search as the catalogue's own query. */
export function savedQuery(filters: Schema<'CatalogueFilters'>): CatalogueQuery {
  return {
    ...emptyQuery,
    q: filters.q ?? '',
    make: filters.make,
    model: filters.model,
    year_min: filters.year_min,
    year_max: filters.year_max,
    price_min: filters.price_min?.amount ?? '',
    price_max: filters.price_max?.amount ?? '',
    city: filters.city,
    mileage_max: filters.mileage_max,
    transmission: filters.transmission,
    fuel_type: filters.fuel_type,
    body_type: filters.body_type,
    reserve: filters.reserve,
    outcome: filters.outcome,
  };
}

const paths = { live: routes.auctions, upcoming: routes.upcoming, results: routes.results };

export function SavedSearchList({ searches }: { searches: readonly SavedSearch[] }) {
  return (
    <ul className="border-t border-mineral">
      {searches.map((search) => (
        <SavedSearchItem key={search.id} search={search} />
      ))}
    </ul>
  );
}

function SavedSearchItem({ search }: { search: SavedSearch }) {
  const router = useRouter();
  const [busy, setBusy] = useState(false);
  const query = savedQuery(search.filters);
  const path = { params: { path: { id: search.id } } };

  async function change(action: () => Promise<unknown>) {
    setBusy(true);
    try {
      await action();
      router.refresh();
    } catch (error) {
      toast({
        tone: 'attention',
        title: 'Not changed',
        description: (isApiError(error) && error.detail) || 'Try again in a moment.',
      });
    } finally {
      setBusy(false);
    }
  }

  return (
    <li className="flex flex-wrap items-start justify-between gap-5 border-b border-mineral py-5">
      <div className="max-w-lg min-w-0">
        <TextLink href={catalogueHref(paths[search.filters.view], query)} className="font-semibold">
          {search.name}
        </TextLink>
        <p className="mt-1 text-small text-graphite">
          {activeFilters(query)
            .map((filter) => filter.label)
            .join(' · ') || 'Every lot'}
        </p>
      </div>
      <div className="flex flex-wrap items-center gap-x-6 gap-y-3">
        <Checkbox
          checked={search.notify_in_app}
          disabled={busy}
          onCheckedChange={(on) =>
            change(() =>
              unwrap(
                api.PATCH('/v1/me/saved-searches/{id}', {
                  ...path,
                  body: { notify_in_app: on === true },
                }),
              ),
            )
          }
        >
          Notify here
        </Checkbox>
        <Checkbox
          checked={search.notify_email}
          disabled={busy}
          onCheckedChange={(on) =>
            change(() =>
              unwrap(
                api.PATCH('/v1/me/saved-searches/{id}', {
                  ...path,
                  body: { notify_email: on === true },
                }),
              ),
            )
          }
        >
          Email
        </Checkbox>
        <Button
          variant="quiet"
          size="sm"
          disabled={busy}
          aria-label={`Delete ${search.name}`}
          onClick={() => change(() => unwrap(api.DELETE('/v1/me/saved-searches/{id}', path)))}
        >
          Delete
        </Button>
      </div>
    </li>
  );
}
