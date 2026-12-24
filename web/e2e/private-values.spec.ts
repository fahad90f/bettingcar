import type { Page, Response } from '@playwright/test';
import { expect, test, visit } from './fixtures';
import { signInAs } from './support/demo';
import { kindOf, linksOf } from './support/walk';

/*
 * Reads everything the application sends to a browser: documents, the component data
 * inside them, later navigations and the API's answers. The demo's private numbers have
 * a form of their own, so that one of them is found wherever it turns up, shown or not.
 */

/** Not sent to anybody by opening a page, but for the places named below. */
const never: Readonly<Record<string, RegExp>> = {
  'a full chassis number': /DEMXALDRA\d{8}/i,
  // The form shows 00000-0000000-0 as its example.
  'a full identity number': /\b00000-?(?!0000000)\d{7}-?\d\b/,
  'a full bank account number': /PK\d\dDEMO\d{16}/i,
  // An amount called a reserve: in data, as the API writes amounts, or as the value
  // beside the word on a page. The word alone is no secret.
  'the value of a reserve':
    /reserve(?:_minor|_amount|_price)?\\*"\s*:\s*(?:\{\\*"amount|\\*"?\d)|>[^<>]*\breserve<\/d?[a-z]+>(?:<(?!\/d[dl])[^>]*>|\s)*PKR/i,
};

/** How people are reached, and where they live. */
const contact = {
  'an email address': /[\w.+-]+@demo\.alder\.example/i,
  'a mobile number': /(?:\+92|\b0)300\d{7}\b/,
  'a home address': /Demo Street 1/,
};

/*
 * Where a private value belongs. A reviewer compares the chassis number with the
 * registration book, and the API records that they read it. Whoever sets up the auction
 * needs the reserve, and sellers see their own. Finding a value there also shows that
 * the patterns find it.
 */
const chassisUnderReview = /^a full chassis number in \/admin\/listings\/[0-9a-f-]{36}:/;
const reserveToSetUp =
  /^the value of a reserve in \/admin\/(?:listings|auctions)(?:\/[0-9a-f-]{36})?:/;
const ownReserve = /^the value of a reserve in \/selling\/listings\/[0-9a-f-]{36}/;

interface Reader {
  who: string;
  name?: string;
  start: string;
  /** What this person must not find besides the numbers nobody finds. */
  hidden?: Readonly<Record<string, RegExp>>;
  /** The places above that are open to this person, and that they do find. */
  mayRead?: readonly RegExp[];
  atLeast: number;
}

const staff = (name: string, atLeast: number, mayRead: readonly RegExp[] = []): Reader => ({
  who: name,
  name,
  start: '/admin',
  mayRead,
  atLeast,
});

const readers: readonly Reader[] = [
  { who: 'a visitor', start: '/', hidden: contact, atLeast: 20 },
  { who: 'a buyer', name: 'Bilal Ahmed', start: '/account', atLeast: 25 },
  { who: 'a seller', name: 'Sana Javed', start: '/selling', mayRead: [ownReserve], atLeast: 25 },
  staff('Rabia (Review)', 7, [chassisUnderReview]),
  staff('Imran (Auctions)', 6, [reserveToSetUp]),
  staff('Saad (Finance)', 8),
  staff('Mehwish (Compliance)', 12),
  staff('Ali (Support)', 10),
  staff('Farah (Admin)', 25, [chassisUnderReview, reserveToSetUp]),
];

/** Collects what the forbidden patterns find in the answers a page receives. */
function listen(page: Page, forbidden: Readonly<Record<string, RegExp>>) {
  const found = new Set<string>();
  const reading: Promise<void>[] = [];
  let answers = 0;
  const search = (body: string, url: string) => {
    if (body) answers += 1;
    for (const [what, pattern] of Object.entries(forbidden)) {
      const match = pattern.exec(body);
      if (!match) continue;
      const place = body.slice(Math.max(0, match.index - 60), match.index + 80);
      found.add(`${what} in ${new URL(url).pathname}: …${place}…`);
    }
  };
  /*
   * Navigations and the API's answers, as they come in. The browser drops some of them
   * when a page is left, and their text then never arrives: they are given up after a
   * while. Documents are read by the walk itself, so none of those is missed.
   */
  const overhear = async (response: Response) => {
    const type = response.headers()['content-type'] ?? '';
    if (!/json|x-component/.test(type) || response.url().includes('/api/v1/dev/')) return;
    const body = await Promise.race([
      response.text().catch(() => ''),
      new Promise<string>((resolve) => setTimeout(resolve, 5_000, '')),
    ]);
    search(body, response.url());
  };
  page.on('response', (response) => reading.push(overhear(response)));
  return {
    search,
    async finish() {
      await Promise.all(reading);
      return { found: [...found], answers };
    },
  };
}

for (const { who, name, start, hidden, mayRead = [], atLeast } of readers) {
  test(`${who} is sent no private value on any page`, async ({ page, isMobile }) => {
    test.skip(isMobile, 'The answers do not depend on the screen');
    test.setTimeout(240_000);
    if (name) await signInAs(page, name, start);
    const heard = listen(page, { ...never, ...hidden });
    const waiting = [new URL(start, test.info().project.use.baseURL)];
    const seen = new Set<string>();
    for (let url = waiting.shift(); url; url = waiting.shift()) {
      const kind = kindOf(url);
      // Staff stay in their area. Opening the page for a new listing starts a draft.
      if (start === '/admin' && !url.pathname.startsWith(start)) continue;
      if (seen.has(kind) || kind === '/selling/listings/new') continue;
      seen.add(kind);
      const document = await page.request.get(url.href);
      expect(document.status(), url.pathname).toBe(200);
      heard.search(await document.text(), url.href);
      await visit(page, url.href);
      waiting.push(...(await linksOf(page)));
    }
    expect(seen.size, [...seen].join('\n')).toBeGreaterThanOrEqual(atLeast);
    const { found, answers } = await heard.finish();
    // Every document, and more than that from the pages themselves.
    expect(answers).toBeGreaterThan(seen.size);
    expect(found.filter((entry) => !mayRead.some((place) => place.test(entry)))).toEqual([]);
    for (const place of mayRead) expect(found).toContainEqual(expect.stringMatching(place));
  });
}
