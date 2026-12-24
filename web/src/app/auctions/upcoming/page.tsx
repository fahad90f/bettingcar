import { CataloguePage, catalogueViews } from '@/components/catalogue/catalogue-page';
import type { SearchParams } from '@/components/catalogue/catalogue-query.logic';
import { pageMetadata } from '@/lib/metadata';

const view = catalogueViews.upcoming;

// Filtered and paged variants all name the plain list as their canonical address.
export const metadata = pageMetadata({
  title: view.title,
  description: view.lead,
  path: view.path,
});

export default async function Page({ searchParams }: { searchParams: Promise<SearchParams> }) {
  return <CataloguePage view="upcoming" searchParams={await searchParams} />;
}
