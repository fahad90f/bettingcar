/*
 * Takes the review screenshots of docs/screenshots from a running application with the
 * demo data, at 390 and 1440 pixels:
 *
 *   node scripts/screenshots.mjs [base-url]
 *
 * It signs in as demo people, opens the review of a bid without placing it, and changes
 * nothing.
 */
import { mkdir } from 'node:fs/promises';
import path from 'node:path';
import { chromium } from '@playwright/test';

const base = process.argv[2] ?? 'http://localhost:3000';
const out = path.join(import.meta.dirname, '../../docs/screenshots');
await mkdir(out, { recursive: true });

const lot = '/lots/24';

async function ready(page) {
  await page.locator('html[data-hydrated="true"]').waitFor({ state: 'attached' });
  await page.locator('template[id^="B:"]').first().waitFor({ state: 'detached' });
  await page.evaluate(() => document.fonts.ready);
  await page.waitForLoadState('networkidle', { timeout: 4000 }).catch(() => undefined);
}

/** Images further down load when they are scrolled to, which a full-page shot does not do. */
async function loadImages(page) {
  await page.evaluate(async () => {
    for (let y = 0; y < document.documentElement.scrollHeight; y += innerHeight / 2) {
      scrollTo(0, y);
      await new Promise((resolve) => setTimeout(resolve, 60));
    }
    scrollTo(0, 0);
    // Loaded is not painted: decode() resolves when a picture can be drawn.
    const shown = [...document.images].filter((image) => image.getClientRects().length > 0);
    await Promise.race([
      Promise.all(shown.map((image) => image.decode().catch(() => undefined))),
      new Promise((resolve) => setTimeout(resolve, 8000)),
    ]);
  });
}

/** A bar fixed to the bottom of the window belongs at the end of a full-page picture. */
async function fitWindow(page, width) {
  const height = await page.evaluate(() => document.documentElement.scrollHeight);
  await page.setViewportSize({ width, height });
  await page.waitForTimeout(400);
}

async function signIn(page, name, next) {
  await page.goto(`${base}/dev/accounts?next=${encodeURIComponent(next)}`);
  await ready(page);
  await page.getByRole('button', { name: `Sign in as ${name}`, exact: true }).click();
  await page.waitForURL((url) => !url.pathname.startsWith('/dev/accounts'));
  await ready(page);
}

async function reviewBid(page, phone) {
  const place = phone
    ? page.getByRole('region', { name: 'Bid on this lot' })
    : page.getByRole('region', { name: /^Bidding on Lot/ });
  if (phone) await place.getByRole('button', { name: 'Review bid' }).click();
  const form = phone ? page.getByRole('dialog') : place;
  await form.getByRole('button', { name: 'Use minimum' }).click();
  await form.getByRole('button', { name: 'Review bid' }).click();
  const terms = page.getByRole('checkbox', { name: /I have read and accept/ });
  const final = page.getByRole('button', { name: /^Place bid of/ });
  await terms.or(final).waitFor();
  if (await terms.isVisible()) {
    await terms.click();
    await page.getByRole('button', { name: 'Accept and continue' }).click();
  }
  await final.waitFor();
  await page.waitForTimeout(600);
}

/** name, who looks, the path, whether the whole page is wanted, and what to do first. */
const shots = [
  { name: 'home', path: '/' },
  { name: 'live-auctions', path: '/auctions' },
  { name: 'results', path: '/results' },
  { name: 'lot', path: lot },
  { name: 'bid-confirmation', path: lot, as: 'Ayesha Khan', viewport: true, before: reviewBid },
  { name: 'buyer-sale', path: '/account/wins', as: 'Bilal Ahmed', open: /Honda City/ },
  { name: 'seller-overview', path: '/selling', as: 'Sana Javed' },
  { name: 'seller-listings', path: '/selling/listings', as: 'Sana Javed' },
  { name: 'seller-new-listing', path: '/selling/listings/new', as: 'Sana Javed' },
  { name: 'admin-queue', path: '/admin/listings', as: 'Rabia (Review)' },
  { name: 'admin-review', path: '/admin/listings', as: 'Rabia (Review)', open: /^20\d\d / },
  { name: 'admin-overview', path: '/admin', as: 'Farah (Admin)' },
];

const only = process.argv.slice(3);
const wanted = shots.filter((shot) => only.length === 0 || only.includes(shot.name));
const browser = await chromium.launch();
for (const width of [1440, 390]) {
  const phone = width === 390;
  const waiting = [...wanted];
  const takeNext = async () => {
    for (let shot = waiting.shift(); shot; shot = waiting.shift()) {
      const context = await browser.newContext({
        viewport: { width, height: phone ? 844 : 900 },
        deviceScaleFactor: 2,
        isMobile: phone,
        hasTouch: phone,
        reducedMotion: 'reduce',
      });
      const page = await context.newPage();
      try {
        if (shot.as) await signIn(page, shot.as, shot.path);
        else {
          await page.goto(base + shot.path);
          await ready(page);
        }
        if (shot.open) {
          await page.getByRole('main').getByRole('link', { name: shot.open }).first().click();
          await page.waitForURL((url) => url.pathname !== shot.path);
          await ready(page);
        }
        await shot.before?.(page, phone);
        if (await page.getByRole('heading', { name: /not found|went wrong/i }).count()) {
          throw new Error(`${page.url()} is an error page`);
        }
        if (!shot.viewport) {
          await loadImages(page);
          if (phone) await fitWindow(page, width);
        }
        const file = `${shot.name}-${width}.jpg`;
        await page.screenshot({
          path: path.join(out, file),
          type: 'jpeg',
          quality: 78,
          fullPage: !shot.viewport,
        });
        console.log(file);
      } catch (error) {
        process.exitCode = 1;
        console.error(`${shot.name} at ${width}: ${String(error).split('\n')[0]}`);
      } finally {
        await context.close();
      }
    }
  };
  // A few at a time: more would take each other's processor time and catch pages half drawn.
  await Promise.all([takeNext(), takeNext(), takeNext()]);
}
await browser.close();
