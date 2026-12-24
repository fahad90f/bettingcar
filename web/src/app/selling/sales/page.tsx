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

export const metadata = pageMetadata({ title: 'Sales', path: routes.sellingSales, noindex: true });

export default async function SalesPage({ searchParams }: { searchParams: Promise<SearchParams> }) {
  await requireUser();
  const params = await searchParams;
  const api = await serverApi();
  const sales = await unwrap(
    api.GET('/v1/seller/sales', { params: { query: { page: parsePage(params), page_size: 20 } } }),
  );
  return (
    <>
      <AreaHeading
        title="Sales"
        lead="Your cars that sold, from the buyer’s payment to your proceeds. Each says whose move it is."
      />
      {sales.items.length === 0 ? (
        <EmptyState
          title="No sales yet"
          action={
            <LinkButton href={routes.sellingListings} variant="secondary">
              Go to your listings
            </LinkButton>
          }
        >
          When one of your cars sells, payment, handover and your proceeds are followed here.
        </EmptyState>
      ) : (
        <SaleList sales={sales.items} label="Your sales" side="seller" />
      )}
      <Pagination
        page={sales.page.page}
        totalPages={sales.page.total_pages}
        pathname={routes.sellingSales}
        searchParams={params}
        label="Sales"
        className="mt-10"
      />
    </>
  );
}
