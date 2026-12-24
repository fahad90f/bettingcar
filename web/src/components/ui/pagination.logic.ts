export type PageEntry = number | 'gap';

/**
 * The page numbers to show: always the first and last page and the pages around the
 * current one, with 'gap' where numbers are skipped. A gap never hides a single
 * page; that page is shown instead.
 */
export function paginationRange(page: number, totalPages: number, siblings = 1): PageEntry[] {
  const last = Math.max(1, Math.floor(totalPages));
  const current = Math.min(Math.max(1, Math.floor(page)), last);
  const from = Math.max(1, current - siblings);
  const to = Math.min(last, current + siblings);

  const entries: PageEntry[] = [];
  const push = (start: number, end: number) => {
    for (let value = start; value <= end; value += 1) entries.push(value);
  };

  if (from > 1) {
    entries.push(1);
    if (from === 3) entries.push(2);
    else if (from > 3) entries.push('gap');
  }
  push(from, to);
  if (to < last) {
    if (to === last - 2) entries.push(last - 1);
    else if (to < last - 2) entries.push('gap');
    entries.push(last);
  }
  return entries;
}

export type SearchParamsInput =
  URLSearchParams | Readonly<Record<string, string | readonly string[] | undefined>>;

/**
 * The URL of a page of results, keeping every other query parameter (filters, sort)
 * as it is. Page 1 has no page parameter, so each list has one canonical first URL.
 */
export function pageHref(
  pathname: string,
  searchParams: SearchParamsInput | undefined,
  page: number,
  param = 'page',
): string {
  const query = new URLSearchParams();
  if (searchParams instanceof URLSearchParams) {
    for (const [key, value] of searchParams) query.append(key, value);
  } else if (searchParams) {
    for (const [key, value] of Object.entries(searchParams)) {
      if (value === undefined) continue;
      for (const item of typeof value === 'string' ? [value] : value) query.append(key, item);
    }
  }
  query.delete(param);
  if (page > 1) query.set(param, String(page));
  const text = query.toString();
  return text ? `${pathname}?${text}` : pathname;
}
