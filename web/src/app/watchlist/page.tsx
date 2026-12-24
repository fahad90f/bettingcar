import { LotCard } from '@/components/catalogue/lot-card';
import { parsePage, type SearchParams } from '@/components/catalogue/catalogue-query.logic';
import { PageHeader } from '@/components/layout/page-header';
import { Container } from '@/components/ui/container';
import { EmptyState } from '@/components/ui/empty-state';
import { LinkButton } from '@/components/ui/link';
import { Pagination } from '@/components/ui/pagination';
import { serverApi, unwrap } from '@/lib/api/server';
import { pageMetadata } from '@/lib/metadata';
import { requestTime } from '@/lib/request-time';
import { routes } from '@/lib/routes';
import { requireUser } from '@/lib/session';

export const metadata = pageMetadata({ title: 'Watchlist', path: routes.watchlist, noindex: true });

export default async function WatchlistPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  await requireUser();
  const params = await searchParams;
  const api = await serverApi();
  const list = await unwrap(
    api.GET('/v1/me/watchlist', { params: { query: { page: parsePage(params), page_size: 24 } } }),
  );
  const now = requestTime();
  return (
    <>
      <PageHeader
        title="Watchlist"
        lead="Lots you saved. We remind you before they close, unless you turn that off."
      />
      <Container className="pb-section">
        {list.items.length === 0 ? (
          <EmptyState
            title="Nothing saved yet"
            action={
              <LinkButton href={routes.auctions} variant="secondary">
                View live auctions
              </LinkButton>
            }
          >
            Use the bookmark on a lot to keep it here.
          </EmptyState>
        ) : (
          <ul className="grid gap-x-gutter gap-y-12 sm:grid-cols-2 lg:grid-cols-3">
            {list.items.map((lot, index) => (
              <li key={lot.auction_id}>
                <LotCard
                  lot={lot}
                  now={now}
                  returnTo={routes.watchlist}
                  headingLevel={2}
                  priority={index < 3}
                />
              </li>
            ))}
          </ul>
        )}
        <Pagination
          page={list.page.page}
          totalPages={list.page.total_pages}
          pathname={routes.watchlist}
          searchParams={params}
          label="Watchlist"
          className="mt-12"
        />
      </Container>
    </>
  );
}
