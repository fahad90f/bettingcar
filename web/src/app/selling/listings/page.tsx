import { parsePage, type SearchParams } from '@/components/catalogue/catalogue-query.logic';
import { AreaHeading } from '@/components/layout/area-heading';
import { ListingRows } from '@/components/selling/listing-rows';
import { listingView, listingViews } from '@/components/selling/listing-status.logic';
import { EmptyState } from '@/components/ui/empty-state';
import { LinkButton } from '@/components/ui/link';
import { Pagination } from '@/components/ui/pagination';
import { TabNav } from '@/components/ui/tabs';
import { serverApi, unwrap } from '@/lib/api/server';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';
import { requireUser } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Listings',
  path: routes.sellingListings,
  noindex: true,
});

export default async function ListingsPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  await requireUser();
  const params = await searchParams;
  const view = listingView(typeof params.view === 'string' ? params.view : undefined);
  const api = await serverApi();
  const listings = await unwrap(
    api.GET('/v1/seller/listings', {
      params: {
        query: {
          page: parsePage(params),
          page_size: 20,
          ...(view.statuses.length > 0 ? { status: [...view.statuses] } : {}),
        },
      },
    }),
  );
  const start = <LinkButton href={routes.sellingNewListing}>List a car</LinkButton>;
  return (
    <>
      <AreaHeading
        title="Listings"
        lead="Every car you have listed or started to list."
        actions={start}
      />
      <TabNav
        label="Listings"
        items={listingViews.map((entry) => ({
          href:
            entry.id === 'all'
              ? routes.sellingListings
              : `${routes.sellingListings}?view=${entry.id}`,
          label: entry.label,
          current: entry.id === view.id,
        }))}
      />
      <div className="mt-6">
        {listings.items.length > 0 ? (
          <ListingRows listings={listings.items} label={`Listings: ${view.label}`} />
        ) : view.id === 'all' ? (
          <EmptyState title="You have not listed a car yet">
            Start a draft whenever you like. Nobody sees it until you submit it.
          </EmptyState>
        ) : (
          <EmptyState title="Nothing here">
            None of your listings is in this group at the moment.
          </EmptyState>
        )}
      </div>
      <Pagination
        page={listings.page.page}
        totalPages={listings.page.total_pages}
        pathname={routes.sellingListings}
        searchParams={params}
        label="Listings"
        className="mt-10"
      />
    </>
  );
}
