import { parsePage, type SearchParams } from '@/components/catalogue/catalogue-query.logic';
import { AreaHeading } from '@/components/layout/area-heading';
import { SaleList } from '@/components/settlement/sale-list';
import { EmptyState } from '@/components/ui/empty-state';
import { LinkButton } from '@/components/ui/link';
import { Pagination } from '@/components/ui/pagination';
import { serverApi, unwrap } from '@/lib/api/server';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';
import { requireUser } from '@/lib/session';

export const metadata = pageMetadata({ title: 'Wins', path: routes.accountWins, noindex: true });

export default async function WinsPage({ searchParams }: { searchParams: Promise<SearchParams> }) {
  await requireUser();
  const params = await searchParams;
  const api = await serverApi();
  const wins = await unwrap(
    api.GET('/v1/me/wins', { params: { query: { page: parsePage(params), page_size: 20 } } }),
  );
  return (
    <>
      <AreaHeading
        title="Wins"
        lead="Cars you have won, from payment to the transfer of ownership."
      />
      {wins.items.length === 0 ? (
        <EmptyState
          title="You have not won a lot yet"
          action={
            <LinkButton href={routes.auctions} variant="secondary">
              View live auctions
            </LinkButton>
          }
        >
          When you win, payment, pickup and documents are arranged here.
        </EmptyState>
      ) : (
        <SaleList sales={wins.items} label="Cars you have won" />
      )}
      <Pagination
        page={wins.page.page}
        totalPages={wins.page.total_pages}
        pathname={routes.accountWins}
        searchParams={params}
        label="Wins"
        className="mt-10"
      />
    </>
  );
}
