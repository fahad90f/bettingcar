import type { Page } from '@playwright/test';
import { expect } from '@playwright/test';

/** Signs in as a person of the demo data and opens `next`, a path of this site. */
export async function signInAs(page: Page, name: string, next = '/') {
  await page.goto(`/dev/accounts?next=${encodeURIComponent(next)}`);
  await page.locator('html[data-hydrated="true"]').waitFor({ state: 'attached' });
  await page.getByRole('button', { name: `Sign in as ${name}`, exact: true }).click();
  await page.waitForURL((url) => !url.pathname.startsWith('/dev/accounts'));
  await page.locator('html[data-hydrated="true"]').waitFor({ state: 'attached' });
}

/** What the API says about a lot right now, asked for as a visitor would. */
export async function lotState(page: Page, lotNumber: number) {
  const response = await page.request.get(`/api/v1/lots/${lotNumber}`);
  expect(response.status()).toBe(200);
  const { state, slug } = (await response.json()) as {
    slug: string;
    state: {
      auction_id: string;
      bid_count: number;
      min_next_bid: { amount: string };
      increment: { amount: string };
    };
  };
  return {
    path: `/lots/${slug}`,
    bids: state.bid_count,
    minimum: Number(state.min_next_bid.amount),
    increment: Number(state.increment.amount),
  };
}

/** 8475000 as "PKR 8,475,000". */
export const pkr = (amount: number) => `PKR ${amount.toLocaleString('en-US')}`;

/**
 * Makes the page's event streams breakable. Going offline stops new requests, but the
 * browser keeps a stream that is already open; a lost connection ends that too.
 * Call before the page is opened.
 */
export async function breakableStreams(page: Page) {
  await page.addInitScript(() => {
    const open: EventSource[] = [];
    const Native = window.EventSource;
    window.EventSource = class extends Native {
      constructor(url: string | URL, init?: EventSourceInit) {
        super(url, init);
        open.push(this);
      }
    };
    (window as unknown as { cutStreams: () => void }).cutStreams = () => {
      for (const stream of open.splice(0)) {
        stream.close();
        stream.dispatchEvent(new Event('error'));
      }
    };
  });
}

/** Loses the connection: no new requests, and the open streams end. */
export async function loseConnection(page: Page) {
  await page.context().setOffline(true);
  await page.evaluate(() => (window as unknown as { cutStreams: () => void }).cutStreams());
}
