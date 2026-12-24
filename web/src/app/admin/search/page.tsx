import { adminAccess } from '@/components/admin/access';
import {
  ALL,
  choice,
  pageNumber,
  searchText,
  type SearchParams,
} from '@/components/admin/list-query.logic';
import { ListToolbar } from '@/components/admin/list-toolbar';
import { RecordStatus } from '@/components/admin/record-status';
import {
  groupResults,
  resultTitle,
  SEARCH_MIN,
  searchableTypes,
  searchHints,
  searchStatusKind,
  searchTypeLabels,
  type SearchType,
} from '@/components/admin/search.logic';
import type { StatusOf } from '@/components/admin/status';
import { AreaHeading } from '@/components/layout/area-heading';
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list';
import { EmptyState } from '@/components/ui/empty-state';
import { TextLink } from '@/components/ui/link';
import { Pagination } from '@/components/ui/pagination';
import { Heading } from '@/components/ui/typography';
import { serverApi, unwrap } from '@/lib/api/server';
import type { Schema } from '@/lib/api/types';
import { formatCount } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { adminRecordPath, routes } from '@/lib/routes';
import { requireStaff } from '@/lib/session';

export const metadata = pageMetadata({ title: 'Search', path: routes.adminSearch, noindex: true });

export default async function SearchPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  const session = await requireStaff(...adminAccess.search);
  const query = await searchParams;
  const text = searchText(query);
  const types = searchableTypes(session);
  const type = choice(query, 'type', types, ALL);

  return (
    <>
      <AreaHeading
        title="Search"
        lead="One box over the records you may see. Every search is recorded as the kind of thing looked for, never with what you typed."
      />
      <ListToolbar
        search={{ label: 'Search', placeholder: 'Lot 24, Civic, a name or a case number' }}
        filters={[
          {
            name: 'type',
            label: 'In',
            fallback: ALL,
            options: [
              { value: ALL, label: 'Every record' },
              ...types.map((value) => ({ value, label: searchTypeLabels[value] })),
            ],
          },
        ]}
      />
      {text.length < SEARCH_MIN ? (
        <Hints types={types} tooShort={text.length > 0} />
      ) : (
        <Results text={text} type={type} page={pageNumber(query)} query={query} />
      )}
    </>
  );
}

function Hints({ types, tooShort }: { types: readonly SearchType[]; tooShort: boolean }) {
  return (
    <>
      {tooShort && (
        <p role="status" className="mb-4">
          Type at least {SEARCH_MIN} characters.
        </p>
      )}
      <DescriptionList>
        {types.map((type) => (
          <DescriptionItem key={type} label={searchTypeLabels[type]}>
            {searchHints[type]}
          </DescriptionItem>
        ))}
      </DescriptionList>
    </>
  );
}

async function Results({
  text,
  type,
  page: number,
  query,
}: {
  text: string;
  type: SearchType | typeof ALL;
  page: number;
  query: SearchParams;
}) {
  const api = await serverApi();
  const { items, page } = await unwrap(
    api.GET('/v1/admin/search', {
      params: {
        query: { q: text, types: type === ALL ? undefined : [type], page: number },
        // One parameter with commas, as the contract asks: `types=auction,listing`.
      },
      querySerializer: { array: { style: 'form', explode: false } },
    }),
  );
  if (items.length === 0) {
    return (
      <EmptyState title="Nothing found">
        An email address, a telephone number and a chassis number are found only when they are
        complete.
      </EmptyState>
    );
  }
  return (
    <>
      <p role="status" className="mb-6 text-small text-graphite tabular">
        {formatCount(page.total, 'record')}
      </p>
      <div className="flex flex-col gap-8">
        {groupResults(items).map((group) => (
          <section key={group.type} aria-labelledby={`found-${group.type}`}>
            <Heading level={2} size="heading" id={`found-${group.type}`}>
              {searchTypeLabels[group.type]}
            </Heading>
            <ul className="mt-3 border-t border-control">
              {group.items.map((result) => (
                <Found key={result.id} result={result} />
              ))}
            </ul>
          </section>
        ))}
      </div>
      <Pagination
        page={page.page}
        totalPages={page.total_pages}
        pathname={routes.adminSearch}
        searchParams={query}
        label="Pages of results"
        className="mt-6"
      />
    </>
  );
}

function Found({ result }: { result: Schema<'AdminSearchResult'> }) {
  const kind = searchStatusKind[result.type];
  return (
    <li className="flex flex-wrap items-baseline justify-between gap-x-6 gap-y-1 border-b border-mineral py-3">
      <span className="inline-flex min-w-0 flex-col">
        <TextLink href={adminRecordPath(result.type, result.id)} className="self-start">
          {resultTitle(result)}
        </TextLink>
        {result.detail && (
          <span className="text-small break-words text-graphite">{result.detail}</span>
        )}
      </span>
      <RecordStatus kind={kind} value={result.status as StatusOf<typeof kind>} />
    </li>
  );
}
