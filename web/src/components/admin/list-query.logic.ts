/* Reading a staff list's address: `?status=pending&q=civic&page=2`. */

export type SearchParams = Readonly<Record<string, string | string[] | undefined>>;

/** Shows every status. The API has no such value: it is what leaving the filter out means. */
export const ALL = 'all';

const MAX_QUERY = 80;

/** One value of the address, trimmed. Empty when it is missing or repeated. */
export function param(query: SearchParams, name: string): string {
  const value = query[name];
  return typeof value === 'string' ? value.trim() : '';
}

/** The search text, cut to what the API accepts. */
export function searchText(query: SearchParams): string {
  return param(query, 'q').slice(0, MAX_QUERY);
}

export function pageNumber(query: SearchParams): number {
  const text = param(query, 'page');
  return /^[1-9]\d{0,5}$/.test(text) ? Number(text) : 1;
}

/** A filter's value when it is one of `allowed`; `fallback` when it is missing or unknown. */
export function choice<Value extends string, Fallback extends string>(
  query: SearchParams,
  name: string,
  allowed: readonly Value[],
  fallback: Fallback,
): Value | Fallback {
  const value = param(query, name);
  return allowed.find((known) => known === value) ?? fallback;
}

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** True for an identifier the API could know. Anything else is no record at all. */
export const isRecordId = (value: string): boolean => UUID.test(value);
