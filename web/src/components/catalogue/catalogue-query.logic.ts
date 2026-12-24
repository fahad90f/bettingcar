/*
 * The catalogue's filters as they live in the address bar. Parameter names and values
 * are the API's own, so a link can be shared, edited by hand and bookmarked. What a
 * link gets wrong is dropped rather than turned into an error page.
 */
import { bodyTypeLabels, fuelTypeLabels } from '@/components/lot/labels';
import type { Schema } from '@/lib/api/types';
import { compareAmounts, isAmount } from '@/lib/amount';
import { formatDistance, formatMoney } from '@/lib/format';
import { market } from '@/config/market';

export type CatalogueView = Schema<'CatalogueView'>;
export type CatalogueSort = Schema<'CatalogueSort'>;

export interface CatalogueQuery {
  q: string;
  make: string[];
  model: string[];
  year_min: number | null;
  year_max: number | null;
  /** Decimal strings, "" when unset. */
  price_min: string;
  price_max: string;
  city: string[];
  mileage_max: number | null;
  transmission: Schema<'TransmissionFilter'> | null;
  fuel_type: Schema<'FuelType'>[];
  body_type: Schema<'BodyType'>[];
  reserve: Schema<'ReserveStatus'> | null;
  outcome: Schema<'CatalogueOutcome'> | null;
  sort: CatalogueSort | null;
}

export const emptyQuery: CatalogueQuery = {
  q: '',
  make: [],
  model: [],
  year_min: null,
  year_max: null,
  price_min: '',
  price_max: '',
  city: [],
  mileage_max: null,
  transmission: null,
  fuel_type: [],
  body_type: [],
  reserve: null,
  outcome: null,
  sort: null,
};

export const transmissionFilterLabels: Record<Schema<'TransmissionFilter'>, string> = {
  manual: 'Manual',
  automatic: 'Automatic',
};

export const reserveFilterLabels: Record<Schema<'ReserveStatus'>, string> = {
  no_reserve: 'No reserve',
  reserve_met: 'Reserve met',
  reserve_not_met: 'Reserve not met',
};

export const outcomeLabels: Record<Schema<'CatalogueOutcome'>, string> = {
  sold: 'Sold',
  unsold: 'Not sold',
};

export const sortLabels: Record<CatalogueSort, string> = {
  ending_soon: 'Ending soonest',
  starting_soon: 'Opening soonest',
  recently_closed: 'Most recently closed',
  newest: 'Newest listed',
  price_asc: 'Price, low to high',
  price_desc: 'Price, high to low',
  mileage_asc: 'Lowest mileage',
  year_desc: 'Newest model year',
};

export type SearchParams = Readonly<Record<string, string | string[] | undefined>>;

const MAX_VALUES = 20;

function first(value: string | string[] | undefined): string {
  return ((Array.isArray(value) ? value[0] : value) ?? '').trim();
}

/** `make=Honda,Toyota` and `make=Honda&make=Toyota` mean the same. */
function list(value: string | string[] | undefined, maxLength: number): string[] {
  const parts = (Array.isArray(value) ? value : [value ?? ''])
    .flatMap((part) => part.split(','))
    .map((part) => part.trim())
    .filter((part) => part !== '' && part.length <= maxLength);
  return [...new Set(parts)].slice(0, MAX_VALUES);
}

function oneOf<T extends string>(value: string, labels: Record<T, string>): T | null {
  return Object.hasOwn(labels, value) ? (value as T) : null;
}

function whole(value: string, min: number, max: number): number | null {
  if (!/^\d{1,7}$/.test(value)) return null;
  const number = Number(value);
  return number >= min && number <= max ? number : null;
}

function amount(value: string): string {
  return isAmount(value) && !value.startsWith('-') ? value : '';
}

export function parseCatalogueQuery(params: SearchParams): CatalogueQuery {
  let year_min = whole(first(params.year_min), 1900, 2100);
  let year_max = whole(first(params.year_max), 1900, 2100);
  if (year_min !== null && year_max !== null && year_min > year_max) {
    [year_min, year_max] = [year_max, year_min];
  }
  let price_min = amount(first(params.price_min));
  let price_max = amount(first(params.price_max));
  if (price_min && price_max && compareAmounts(price_min, price_max) > 0) {
    [price_min, price_max] = [price_max, price_min];
  }
  return {
    q: first(params.q).slice(0, 80),
    make: list(params.make, 40),
    model: list(params.model, 60),
    year_min,
    year_max,
    price_min,
    price_max,
    city: list(params.city, 60),
    mileage_max: whole(first(params.mileage_max), 0, 2_000_000),
    transmission: oneOf(first(params.transmission), transmissionFilterLabels),
    fuel_type: list(params.fuel_type, 20).flatMap((value) => oneOf(value, fuelTypeLabels) ?? []),
    body_type: list(params.body_type, 20).flatMap((value) => oneOf(value, bodyTypeLabels) ?? []),
    reserve: oneOf(first(params.reserve), reserveFilterLabels),
    outcome: oneOf(first(params.outcome), outcomeLabels),
    sort: oneOf(first(params.sort), sortLabels),
  };
}

export function parsePage(params: SearchParams): number {
  return whole(first(params.page), 1, 100_000) ?? 1;
}

/** The query as URL parameters, always in the same order, with nothing that is unset. */
export function catalogueSearch(query: CatalogueQuery): string {
  const search = new URLSearchParams();
  const put = (name: string, value: string | number | null) => {
    if (value !== null && value !== '') search.set(name, String(value));
  };
  put('q', query.q);
  put('make', query.make.join(','));
  put('model', query.model.join(','));
  put('body_type', query.body_type.join(','));
  put('fuel_type', query.fuel_type.join(','));
  put('transmission', query.transmission);
  put('year_min', query.year_min);
  put('year_max', query.year_max);
  put('price_min', query.price_min);
  put('price_max', query.price_max);
  put('mileage_max', query.mileage_max);
  put('city', query.city.join(','));
  put('reserve', query.reserve);
  put('outcome', query.outcome);
  put('sort', query.sort);
  return search.toString().replaceAll('%2C', ',');
}

export function catalogueHref(pathname: string, query: CatalogueQuery): string {
  const search = catalogueSearch(query);
  return search ? `${pathname}?${search}` : pathname;
}

/** The query as the API takes it: unset filters left out. */
export function apiQuery(query: CatalogueQuery) {
  const some = <T>(values: T[]) => (values.length > 0 ? values : undefined);
  return {
    q: query.q || undefined,
    make: some(query.make),
    model: some(query.model),
    year_min: query.year_min ?? undefined,
    year_max: query.year_max ?? undefined,
    price_min: query.price_min || undefined,
    price_max: query.price_max || undefined,
    city: some(query.city),
    mileage_max: query.mileage_max ?? undefined,
    transmission: query.transmission ?? undefined,
    fuel_type: some(query.fuel_type),
    body_type: some(query.body_type),
    reserve: query.reserve ?? undefined,
    outcome: query.outcome ?? undefined,
    sort: query.sort ?? undefined,
  };
}

export interface ActiveFilter {
  key: string;
  label: string;
  /** The query without this filter. */
  without: CatalogueQuery;
}

const price = (value: string) => formatMoney({ amount: value, currency: market.currency });

/** Every filter in use, in words, each with the query that remains when it is removed. */
export function activeFilters(query: CatalogueQuery): ActiveFilter[] {
  const filters: ActiveFilter[] = [];
  const add = (key: string, label: string, change: Partial<CatalogueQuery>) =>
    filters.push({ key, label, without: { ...query, ...change } });

  if (query.q) add('q', `“${query.q}”`, { q: '' });
  for (const make of query.make) {
    add(`make:${make}`, make, { make: query.make.filter((value) => value !== make) });
  }
  for (const model of query.model) {
    add(`model:${model}`, model, { model: query.model.filter((value) => value !== model) });
  }
  for (const type of query.body_type) {
    add(`body_type:${type}`, bodyTypeLabels[type], {
      body_type: query.body_type.filter((value) => value !== type),
    });
  }
  for (const fuel of query.fuel_type) {
    add(`fuel_type:${fuel}`, fuelTypeLabels[fuel], {
      fuel_type: query.fuel_type.filter((value) => value !== fuel),
    });
  }
  if (query.transmission) {
    add('transmission', transmissionFilterLabels[query.transmission], { transmission: null });
  }
  if (query.year_min !== null || query.year_max !== null) {
    add('year', rangeLabel(query.year_min, query.year_max, String), {
      year_min: null,
      year_max: null,
    });
  }
  if (query.price_min || query.price_max) {
    add('price', rangeLabel(query.price_min || null, query.price_max || null, price), {
      price_min: '',
      price_max: '',
    });
  }
  if (query.mileage_max !== null) {
    add('mileage_max', `Up to ${formatDistance(query.mileage_max)}`, { mileage_max: null });
  }
  for (const city of query.city) {
    add(`city:${city}`, city, { city: query.city.filter((value) => value !== city) });
  }
  if (query.reserve) add('reserve', reserveFilterLabels[query.reserve], { reserve: null });
  if (query.outcome) add('outcome', outcomeLabels[query.outcome], { outcome: null });
  return filters;
}

function rangeLabel<T>(min: T | null, max: T | null, words: (value: T) => string): string {
  if (min !== null && max !== null) return `${words(min)} to ${words(max)}`;
  if (min !== null) return `From ${words(min)}`;
  return max === null ? '' : `Up to ${words(max)}`;
}

/** The same query with every filter removed and the sort kept. */
export function withoutFilters(query: CatalogueQuery): CatalogueQuery {
  return { ...emptyQuery, sort: query.sort };
}
