import type { Schema } from '@/lib/api/types';
import { formatLot } from '@/lib/format';
import { can, type PermissionHolder } from '@/lib/permissions';
import { adminAccess } from './access';
import type { StatusKind } from './status';

export type SearchType = Schema<'AdminSearchType'>;
type Result = Schema<'AdminSearchResult'>;

export const searchTypeLabels: Readonly<Record<SearchType, string>> = {
  user: 'Accounts',
  listing: 'Listings',
  auction: 'Auctions',
  settlement: 'Settlements',
  case: 'Cases',
};

/** What each kind of record is found by, as searchAdminRecords describes it. */
export const searchHints: Readonly<Record<SearchType, string>> = {
  user: 'Part of a name, or a whole email address or telephone number',
  listing: 'Lot number, part of the make or model, or a chassis number or its last six characters',
  auction: 'Lot number, or part of the make or model',
  settlement: 'Lot number, or a whole invoice or statement number',
  case: 'Case number, or part of the title',
};

/** The kinds of record this person's search can find. */
export function searchableTypes(holder: PermissionHolder): SearchType[] {
  return [
    ...(can(holder, ...adminAccess.users) ? (['user'] as const) : []),
    'listing',
    'auction',
    'settlement',
    ...(can(holder, ...adminAccess.cases) ? (['case'] as const) : []),
  ];
}

/** The words a result's status is shown in. */
export const searchStatusKind = {
  user: 'account',
  listing: 'listing',
  auction: 'auction',
  settlement: 'settlement',
  case: 'case',
} as const satisfies Record<SearchType, StatusKind>;

/** "Lot 024: 2022 Honda Civic RS". A listing without a lot is named by its vehicle alone. */
export function resultTitle(result: Pick<Result, 'title' | 'lot_number' | 'case_number'>): string {
  if (result.case_number !== null) return `No. ${result.case_number}: ${result.title}`;
  return result.lot_number === null
    ? result.title
    : `${formatLot(result.lot_number)}: ${result.title}`;
}

/** Results by kind, in the order the API gave them. */
export function groupResults(results: readonly Result[]): { type: SearchType; items: Result[] }[] {
  const groups = new Map<SearchType, Result[]>();
  for (const result of results) {
    const group = groups.get(result.type);
    if (group) group.push(result);
    else groups.set(result.type, [result]);
  }
  return [...groups].map(([type, items]) => ({ type, items }));
}

export const SEARCH_MIN = 2;
