import { PageHeader } from '@/components/layout/page-header';
import { Container } from '@/components/ui/container';
import { EmptyState } from '@/components/ui/empty-state';
import { LinkButton } from '@/components/ui/link';
import { Pagination } from '@/components/ui/pagination';
import { TabNav } from '@/components/ui/tabs';
import { VisuallyHidden } from '@/components/ui/visually-hidden';
import { serverApi, unwrap } from '@/lib/api/server';
import { formatCount } from '@/lib/format';
import { requestTime } from '@/lib/request-time';
import { routes } from '@/lib/routes';
import { getSession } from '@/lib/session';
import {
  ActiveFilters,
  CatalogueFilterSheet,
  CatalogueSearch,
  CatalogueSidebar,
  CatalogueSortSelect,
} from './catalogue-controls';
import { CatalogueProvider, CatalogueResults } from './catalogue-navigation';
import {
  activeFilters,
  apiQuery,
  catalogueHref,
  parseCatalogueQuery,
  parsePage,
  withoutFilters,
  type CatalogueView,
  type SearchParams,
} from './catalogue-query.logic';
import { LotCard } from './lot-card';
import { SaveSearch } from './save-search';

interface ViewText {
  path: string;
  title: string;
  lead: string;
  /** "3 live auctions" */
  noun: string;
  emptyTitle: string;
  empty: string;
}

export const catalogueViews: Record<CatalogueView, ViewText> = {
  live: {
    path: routes.auctions,
    title: 'Live auctions',
    lead: 'Open for bidding now. Every lot shows its faults, its inspection and what it would cost in full.',
    noun: 'live auction',
    emptyTitle: 'No auctions are live',
    empty: 'New lots open throughout the week. See what is coming up next.',
  },
  upcoming: {
    path: routes.upcoming,
    title: 'Upcoming auctions',
    lead: 'Published and open to inspection. Bidding starts at the time shown.',
    noun: 'upcoming auction',
    emptyTitle: 'Nothing is scheduled yet',
    empty: 'Lots appear here as soon as they are published.',
  },
  results: {
    path: routes.results,
    title: 'Results',
    lead: 'What sold, for how much, and what did not. A final offer is the highest bid on a lot that did not sell.',
    noun: 'result',
    emptyTitle: 'No results yet',
    empty: 'Closed auctions are listed here with their final price.',
  },
};

/** One view of the catalogue: filters, sort, results and pages, all in the address bar. */
export async function CataloguePage({
  view,
  searchParams,
}: {
  view: CatalogueView;
  searchParams: SearchParams;
}) {
  const text = catalogueViews[view];
  const query = parseCatalogueQuery(searchParams);
  const page = parsePage(searchParams);
  const api = await serverApi();
  const [results, facets] = await Promise.all([
    unwrap(
      api.GET('/v1/auctions', {
        params: { query: { view, ...apiQuery(query), page, page_size: 12 } },
        querySerializer: { array: { style: 'form', explode: false } },
      }),
    ),
    unwrap(api.GET('/v1/auctions/facets', { params: { query: { view } } })),
  ]);
  const signedIn = (await getSession()).state === 'signed_in';
  const now = requestTime();
  const filtered = activeFilters(query).length > 0;
  const href = catalogueHref(text.path, query);
  const { page: pageInfo } = results;
  const count = formatCount(pageInfo.total, text.noun);

  return (
    <CatalogueProvider pathname={text.path} query={query}>
      <PageHeader title={text.title} lead={text.lead} className="pb-6 lg:pb-6" />
      <Container className="pb-section">
        <TabNav
          label="Auctions"
          items={(Object.keys(catalogueViews) as CatalogueView[]).map((name) => ({
            href: catalogueViews[name].path,
            label: { live: 'Live', upcoming: 'Upcoming', results: 'Results' }[name],
            current: name === view,
          }))}
        />
        <div className="mt-6 grid gap-x-gutter gap-y-6 lg:grid-cols-12">
          <aside className="hidden lg:col-span-3 lg:block lg:pr-4">
            <CatalogueSidebar facets={facets} />
          </aside>
          <div className="min-w-0 lg:col-span-9">
            <div className="flex flex-wrap items-center justify-between gap-4">
              <CatalogueSearch />
              <div className="flex w-full flex-wrap items-center justify-between gap-3 sm:w-auto">
                <div className="lg:hidden">
                  <CatalogueFilterSheet facets={facets} />
                </div>
                <CatalogueSortSelect available={results.available_sorts} />
              </div>
            </div>
            <div className="mt-5 flex flex-col gap-3">
              <p role="status" className="text-small text-graphite tabular">
                {filtered ? `${count} match your filters` : count}
                {pageInfo.total_pages > 1 && ` · page ${pageInfo.page} of ${pageInfo.total_pages}`}
              </p>
              <ActiveFilters />
              <div className="-ml-3">
                <SaveSearch view={view} pathname={text.path} signedIn={signedIn} />
              </div>
            </div>
            <CatalogueResults className="mt-6">
              <VisuallyHidden>
                <h2>Lots</h2>
              </VisuallyHidden>
              {results.items.length > 0 ? (
                <ul className="grid gap-x-gutter gap-y-12 sm:grid-cols-2 xl:grid-cols-3">
                  {results.items.map((lot, index) => (
                    <li key={lot.auction_id}>
                      <LotCard lot={lot} now={now} returnTo={href} priority={index < 3} />
                    </li>
                  ))}
                </ul>
              ) : filtered ? (
                <EmptyState
                  title="No lots match these filters"
                  headingLevel={3}
                  action={
                    <LinkButton
                      href={catalogueHref(text.path, withoutFilters(query))}
                      variant="secondary"
                    >
                      Clear all filters
                    </LinkButton>
                  }
                >
                  Remove a filter or widen a range. Facts a seller has not provided never match.
                </EmptyState>
              ) : (
                <EmptyState
                  title={text.emptyTitle}
                  headingLevel={3}
                  action={
                    <LinkButton
                      href={view === 'upcoming' ? routes.auctions : routes.upcoming}
                      variant="secondary"
                    >
                      {view === 'upcoming' ? 'View live auctions' : 'View upcoming auctions'}
                    </LinkButton>
                  }
                >
                  {text.empty}
                </EmptyState>
              )}
              <Pagination
                page={pageInfo.page}
                totalPages={pageInfo.total_pages}
                pathname={text.path}
                searchParams={searchParams}
                label={text.title}
                className="mt-12"
              />
            </CatalogueResults>
          </div>
        </div>
      </Container>
    </CatalogueProvider>
  );
}
