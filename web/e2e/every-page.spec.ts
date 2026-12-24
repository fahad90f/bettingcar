import type { Page } from '@playwright/test';
import { expect, expectAccessible, expectNoHorizontalOverflow, test, visit } from './fixtures';
import { signInAs } from './support/demo';

/*
 * Walks the application as one kind of person after another, following every link they
 * are shown. Each kind of page is opened and checked once: it answers, it meets
 * WCAG 2.2 AA as far as axe can tell, it fits the narrowest screen and it logs no
 * errors. Nothing on the pages is pressed, so the walk changes nothing.
 */

/** Pages that differ only by a record or a query are one kind of page. */
function kindOf(url: URL): string {
  return url.pathname
    .replace(/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/g, ':id')
    .replace(/^\/lots\/[^/]+/, '/lots/:slug')
    .replace(/^\/legal\/([^/]+)\/[^/]+/, '/legal/$1/:version');
}

async function linksOf(page: Page): Promise<URL[]> {
  const origin = new URL(page.url()).origin;
  const addresses = await page
    .locator('a[href]')
    .evaluateAll((links) => links.map((link) => (link as HTMLAnchorElement).href));
  return addresses
    .map((address) => new URL(address))
    .filter((url) => url.origin === origin && !/^\/(api|media|dev)\b/.test(url.pathname));
}

const people = [
  { who: 'a visitor', start: ['/', '/photo-credits', '/recover'], atLeast: 20 },
  { who: 'a buyer', name: 'Bilal Ahmed', start: ['/account'], within: '/account', atLeast: 9 },
  { who: 'a seller', name: 'Sana Javed', start: ['/selling'], within: '/selling', atLeast: 6 },
  {
    who: 'an administrator',
    name: 'Farah (Admin)',
    start: ['/admin'],
    within: '/admin',
    atLeast: 10,
  },
];

for (const { who, name, start, within, atLeast } of people) {
  test(`every page ${who} can reach works, is accessible and fits 320 pixels`, async ({
    page,
    browserErrors,
  }) => {
    test.setTimeout(240_000);
    if (name) await signInAs(page, name, start[0]);
    const origin = new URL(
      page.url() === 'about:blank' ? '/' : page.url(),
      test.info().project.use.baseURL,
    ).origin;
    const waiting = start.map((path) => new URL(path, origin));
    const seen = new Set<string>();
    const problems: string[] = [];

    for (let url = waiting.shift(); url; url = waiting.shift()) {
      const kind = kindOf(url);
      if (seen.has(kind) || (within && !url.pathname.startsWith(within))) continue;
      seen.add(kind);
      const path = url.pathname + url.search;
      try {
        const response = await visit(page, path);
        if (!response || response.status() >= 400) {
          problems.push(`${path}: answered ${response?.status()}`);
          continue;
        }
        await expect(page.getByRole('heading', { level: 1 })).toHaveCount(1);
        await expectAccessible(page);
        await expectNoHorizontalOverflow(page, 320);
      } catch (error) {
        problems.push(`${path}: ${String(error).slice(0, 600)}`);
      }
      problems.push(...browserErrors.splice(0).map((message) => `${path}: logged ${message}`));
      waiting.push(...(await linksOf(page)));
    }

    test.info().annotations.push({ type: 'pages', description: [...seen].sort().join(' ') });
    expect(problems).toEqual([]);
    expect(seen.size, `Only reached ${[...seen].join(' ')}`).toBeGreaterThanOrEqual(atLeast);
  });
}
