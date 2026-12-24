import AxeBuilder from '@axe-core/playwright';
import { expect, test as base, type Page, type Response } from '@playwright/test';

/*
 * Shared helpers for every end-to-end test. Import `test` and `expect` from here
 * instead of from @playwright/test:
 *
 *   import { expect, test } from './fixtures';
 *
 *   test('auctions page', async ({ visit, expectAccessible, expectNoHorizontalOverflow }) => {
 *     await visit('/auctions');
 *     await expectAccessible();
 *     await expectNoHorizontalOverflow(320);
 *   });
 */

const WCAG_TAGS = ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'];

export interface AccessibilityOptions {
  /** CSS selectors to leave out, for third-party content the page does not control. */
  exclude?: string[];
  /** Rule ids to skip, each with a comment at the call site saying why. */
  disableRules?: string[];
}

/*
 * A page that streams part of its content (a <Suspense> boundary, or a loading.tsx
 * above it) is sent with placeholders first. React keeps a <template> element in the
 * document until the real content has been put in place, which can be a few hundred
 * milliseconds after the load event. Until then the page shows a loading state, and
 * measuring it would say nothing about the page.
 */
const PENDING_CONTENT = 'template[id^="B:"]';

/** Waits until the content streamed after the shell has been put in place. */
export async function contentSettled(page: Page) {
  await expect(page.locator(PENDING_CONTENT), 'Page content is still loading').toHaveCount(0);
}

/**
 * Runs axe-core against the current page and fails on any serious or critical
 * WCAG 2.2 AA violation. Moderate and minor findings are attached to the report.
 */
export async function expectAccessible(page: Page, options: AccessibilityOptions = {}) {
  await contentSettled(page);
  let builder = new AxeBuilder({ page }).withTags(WCAG_TAGS);
  for (const selector of options.exclude ?? []) builder = builder.exclude(selector);
  if (options.disableRules?.length) builder = builder.disableRules(options.disableRules);

  const { violations } = await builder.analyze();
  const blocking = violations.filter(
    (violation) => violation.impact === 'serious' || violation.impact === 'critical',
  );
  const summary = blocking.map(
    (violation) =>
      `${violation.id} (${violation.impact}): ${violation.help}\n` +
      violation.nodes.map((node) => `    ${node.target.join(' ')}`).join('\n'),
  );
  expect(summary, `Accessibility violations on ${page.url()}`).toEqual([]);
  return violations;
}

/**
 * Asserts that nothing makes the page scroll sideways. With a width, the viewport is
 * resized to it first (and restored afterwards); 320 is the narrowest supported.
 */
export async function expectNoHorizontalOverflow(page: Page, width?: number) {
  await contentSettled(page);
  const original = page.viewportSize();
  if (width !== undefined && original) {
    await page.setViewportSize({ width, height: original.height });
  }
  const { scrollWidth, clientWidth } = await page.evaluate(() => ({
    scrollWidth: document.documentElement.scrollWidth,
    clientWidth: document.documentElement.clientWidth,
  }));
  if (width !== undefined && original) {
    await page.setViewportSize(original);
  }
  expect(
    scrollWidth,
    `The page is ${scrollWidth - clientWidth}px wider than a ${clientWidth}px viewport`,
  ).toBeLessThanOrEqual(clientWidth);
}

/**
 * Opens a path and waits until the page is complete and interactive: React has
 * hydrated (a click that lands earlier does nothing) and the page's own content has
 * replaced its loading state. Start every test here rather than with `page.goto`.
 */
export async function visit(page: Page, path: string): Promise<Response | null> {
  const response = await page.goto(path);
  if (response && response.status() < 400) {
    await page.locator('html[data-hydrated="true"]').waitFor({ state: 'attached' });
  }
  await contentSettled(page);
  return response;
}

interface Fixtures {
  visit: (path: string) => Promise<Response | null>;
  expectAccessible: (options?: AccessibilityOptions) => Promise<unknown>;
  expectNoHorizontalOverflow: (width?: number) => Promise<void>;
  /** Console errors and uncaught exceptions seen so far. Assert it is empty at the end of a test. */
  browserErrors: string[];
  /**
   * Internal links on the page whose destination returned 404 when Next.js prefetched
   * it. While the application is being built these are routes that do not exist yet;
   * once it is complete, a test can assert that this is empty to catch dead links.
   */
  missingRoutes: string[];
}

/** A prefetch or navigation request for a route's server-component payload. */
const isRoutePayload = (url: string) => new URL(url).searchParams.has('_rsc');

// The second argument of a fixture is conventionally called `use`; it is named
// `provide` here because the React lint rules mistake `use` for the React hook.
export const test = base.extend<Fixtures>({
  visit: async ({ page }, provide) => {
    await provide((path) => visit(page, path));
  },
  expectAccessible: async ({ page }, provide) => {
    await provide((options) => expectAccessible(page, options));
  },
  expectNoHorizontalOverflow: async ({ page }, provide) => {
    await provide((width) => expectNoHorizontalOverflow(page, width));
  },
  missingRoutes: async ({ page }, provide, testInfo) => {
    const routes: string[] = [];
    page.on('response', (response) => {
      if (response.status() !== 404 || !isRoutePayload(response.url())) return;
      const route = new URL(response.url()).pathname;
      if (!routes.includes(route)) routes.push(route);
    });
    await provide(routes);
    for (const route of routes) {
      testInfo.annotations.push({ type: 'missing route', description: route });
    }
  },
  browserErrors: async ({ page, missingRoutes: _ }, provide) => {
    const errors: string[] = [];
    page.on('console', (message) => {
      if (message.type() !== 'error') return;
      // Reported through `missingRoutes` instead: the page itself is not at fault.
      if (message.text().includes('404') && isRoutePayload(message.location().url)) return;
      errors.push(message.text());
    });
    page.on('pageerror', (error) => errors.push(error.message));
    await provide(errors);
  },
});

export { expect };
