import type { Page } from '@playwright/test';

/** Pages that differ only by a record or a query are one kind of page. */
export function kindOf(url: URL): string {
  return url.pathname
    .replace(/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/g, ':id')
    .replace(/^\/lots\/[^/]+/, '/lots/:slug')
    .replace(/^\/legal\/([^/]+)\/[^/]+/, '/legal/$1/:version');
}

/** Where the links of a page lead on this site, leaving out files and the demo's own tools. */
export async function linksOf(page: Page): Promise<URL[]> {
  const origin = new URL(page.url()).origin;
  const addresses = await page
    .locator('a[href]')
    .evaluateAll((links) => links.map((link) => (link as HTMLAnchorElement).href));
  return addresses
    .map((address) => new URL(address))
    .filter((url) => url.origin === origin && !/^\/(api|media|dev)\b/.test(url.pathname));
}
