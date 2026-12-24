import { SavedSearchList } from '@/components/account/saved-search-list';
import { AreaHeading } from '@/components/layout/area-heading';
import { EmptyState } from '@/components/ui/empty-state';
import { LinkButton } from '@/components/ui/link';
import { serverApi, unwrap } from '@/lib/api/server';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';
import { requireUser } from '@/lib/session';

export const metadata = pageMetadata({
  title: 'Saved searches',
  path: routes.accountSavedSearches,
  noindex: true,
});

export default async function SavedSearchesPage() {
  await requireUser();
  const api = await serverApi();
  const { items } = await unwrap(api.GET('/v1/me/saved-searches'));
  return (
    <>
      <AreaHeading
        title="Saved searches"
        lead="We tell you when a newly published auction matches."
      />
      {items.length === 0 ? (
        <EmptyState
          title="No saved searches"
          action={
            <LinkButton href={routes.auctions} variant="secondary">
              Search the auctions
            </LinkButton>
          }
        >
          Choose some filters in the catalogue, then “Save this search”.
        </EmptyState>
      ) : (
        <SavedSearchList searches={items} />
      )}
    </>
  );
}
