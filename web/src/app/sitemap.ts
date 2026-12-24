import type { MetadataRoute } from 'next';
import { legalDocuments } from '@/config/market';
import { cachedServerApi, unwrap } from '@/lib/api/server';
import { siteUrl } from '@/lib/env';
import { legalPath, routes } from '@/lib/routes';

// Read when it is asked for, so that a build does not need a running API.
export const dynamic = 'force-dynamic';

const pages = [
  routes.home,
  routes.auctions,
  routes.upcoming,
  routes.results,
  routes.sell,
  routes.howItWorks,
  routes.help,
  routes.helpBuying,
  routes.helpSelling,
  routes.helpFees,
  routes.helpReserves,
  routes.helpInspections,
  routes.helpVerificationLabels,
  routes.helpDisputes,
  routes.helpContact,
  routes.photoCredits,
  ...legalDocuments.map((document) => legalPath(document.kind)),
];

/** Public pages and every lot that is upcoming, live or closed. Prices are not part of it. */
export default async function sitemap(): Promise<MetadataRoute.Sitemap> {
  const absolute = (path: string) => new URL(path, siteUrl()).toString();
  const api = cachedServerApi(300);
  const lots: MetadataRoute.Sitemap = [];
  for (let page = 1; ; page += 1) {
    const list = await unwrap(
      api.GET('/v1/sitemap/lots', { params: { query: { page, page_size: 5000 } } }),
    );
    lots.push(
      ...list.items.map((lot) => ({
        url: absolute(lot.path),
        lastModified: lot.last_modified,
      })),
    );
    if (page >= list.page.total_pages) break;
  }
  return [...pages.map((path) => ({ url: absolute(path) })), ...lots];
}
