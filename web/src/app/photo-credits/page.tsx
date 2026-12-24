import { PageHeader } from '@/components/layout/page-header';
import { Badge } from '@/components/ui/badge';
import { Container } from '@/components/ui/container';
import { EmptyState } from '@/components/ui/empty-state';
import { TextLink } from '@/components/ui/link';
import { Pagination } from '@/components/ui/pagination';
import { Text } from '@/components/ui/typography';
import { parsePage, type SearchParams } from '@/components/catalogue/catalogue-query.logic';
import { cachedServerApi, unwrap } from '@/lib/api/server';
import { formatCount, formatLot, lotPath } from '@/lib/format';
import { pageMetadata } from '@/lib/metadata';
import { routes } from '@/lib/routes';

export const metadata = pageMetadata({
  title: 'Photo credits',
  description: 'Who made the images on our lot pages, and under which licence they are shown.',
  path: routes.photoCredits,
});

export default async function PhotoCreditsPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  const params = await searchParams;
  const credits = await unwrap(
    cachedServerApi(300).GET('/v1/photo-credits', {
      params: { query: { page: parsePage(params), page_size: 48 } },
    }),
  );
  return (
    <>
      <PageHeader
        title="Photo credits"
        lead="Images that did not come from the seller are listed here with their maker and licence. An illustrative image shows a similar vehicle and is not evidence of the condition of the one on sale."
        size="content"
      />
      <Container size="content" className="pb-section">
        {credits.items.length === 0 ? (
          <EmptyState title="No credits to list">
            Every image on our lot pages was provided by its seller.
          </EmptyState>
        ) : (
          <ul className="border-t border-mineral">
            {credits.items.map((entry) => (
              <li
                key={`${entry.lot.auction_id}-${entry.credit.author}-${entry.credit.license}`}
                className="flex flex-col gap-2 border-b border-mineral py-5 sm:flex-row sm:justify-between sm:gap-8"
              >
                <div>
                  <Text size="small" tone="muted" className="tabular">
                    {formatLot(entry.lot.lot_number)}
                  </Text>
                  <TextLink href={lotPath(entry.lot.slug)}>{entry.lot.title}</TextLink>
                </div>
                <div className="sm:max-w-sm sm:text-right">
                  <Text>{entry.credit.author}</Text>
                  <Text size="small" tone="muted">
                    {entry.credit.license} · {formatCount(entry.image_count, 'image')}
                  </Text>
                  <div className="mt-1 flex flex-wrap items-center gap-3 sm:justify-end">
                    {entry.is_illustrative && <Badge>Illustrative</Badge>}
                    {entry.credit.source_url && (
                      <TextLink href={entry.credit.source_url} external>
                        Source
                      </TextLink>
                    )}
                  </div>
                </div>
              </li>
            ))}
          </ul>
        )}
        <Pagination
          page={credits.page.page}
          totalPages={credits.page.total_pages}
          pathname={routes.photoCredits}
          searchParams={params}
          label="Photo credits"
          className="mt-10"
        />
      </Container>
    </>
  );
}
