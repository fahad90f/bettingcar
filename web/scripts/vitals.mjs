/*
 * Lab measurement of the page experience: largest contentful paint, layout shift and
 * the slowest interaction, on a phone-sized screen with a slowed network and processor.
 *
 *   node scripts/vitals.mjs [base-url] [runs]
 *
 * Run it against a production build. These are laboratory figures from one machine.
 * They show regressions; only field data from real visitors shows whether the targets
 * (LCP 2.5 s, INP 200 ms, CLS 0.1 at the 75th percentile) are met.
 */
import { chromium } from '@playwright/test';

const base = process.argv[2] ?? 'http://localhost:3000';
const runs = Number(process.argv[3] ?? 3);

// Lighthouse's mobile profile: 1.6 Mbit/s down, 150 ms round trip, a processor 4 times slower.
const network = {
  offline: false,
  latency: 150,
  downloadThroughput: (1.6 * 1024 * 1024) / 8,
  uploadThroughput: (750 * 1024) / 8,
};

const pages = [
  { path: '/', act: (page) => page.getByRole('button', { name: /menu/i }).first().click() },
  {
    path: '/auctions',
    act: async (page) => {
      await page.getByRole('button', { name: /^Filters/ }).click();
      await page.getByRole('dialog').getByRole('checkbox').first().click();
    },
  },
  {
    path: '/lots/24',
    act: async (page) => {
      await page.getByRole('button', { name: /next/i }).first().click();
      await page.getByRole('tab').nth(1).click();
    },
  },
];

const median = (values) => values.toSorted((a, b) => a - b)[Math.floor(values.length / 2)];

const browser = await chromium.launch();
for (const { path, act } of pages) {
  const results = [];
  for (let run = 0; run < runs; run += 1) {
    const context = await browser.newContext({
      viewport: { width: 390, height: 844 },
      deviceScaleFactor: 3,
      isMobile: true,
      hasTouch: true,
    });
    const page = await context.newPage();
    const cdp = await context.newCDPSession(page);
    await cdp.send('Network.enable');
    await cdp.send('Network.emulateNetworkConditions', network);
    await cdp.send('Emulation.setCPUThrottlingRate', { rate: 4 });
    await page.addInitScript(() => {
      window.vitals = { lcp: 0, cls: 0, inp: 0 };
      const watch = (type, seen, options = {}) =>
        new PerformanceObserver((list) => list.getEntries().forEach(seen)).observe({
          type,
          buffered: true,
          ...options,
        });
      watch('largest-contentful-paint', (entry) => (window.vitals.lcp = entry.startTime));
      watch('layout-shift', (entry) => {
        if (!entry.hadRecentInput) window.vitals.cls += entry.value;
      });
      watch(
        'event',
        (entry) => {
          if (entry.interactionId) window.vitals.inp = Math.max(window.vitals.inp, entry.duration);
        },
        { durationThreshold: 16 },
      );
    });
    let bytes = 0;
    cdp.on('Network.loadingFinished', (event) => (bytes += event.encodedDataLength));
    await page.goto(base + path, { waitUntil: 'load' });
    await page.locator('html[data-hydrated="true"]').waitFor({ state: 'attached' });
    await page.waitForTimeout(1500);
    const { lcp } = await page.evaluate(() => window.vitals);
    const loaded = bytes;
    await act(page).catch((error) => console.error(`${path}: ${String(error).split('\n')[0]}`));
    await page.waitForTimeout(800);
    const { cls, inp } = await page.evaluate(() => window.vitals);
    results.push({ lcp, cls, inp, loaded });
    await context.close();
  }
  const of = (key) => median(results.map((result) => result[key]));
  console.log(
    `${path.padEnd(12)} LCP ${(of('lcp') / 1000).toFixed(2)} s   CLS ${of('cls').toFixed(3)}   ` +
      `slowest interaction ${Math.round(of('inp'))} ms   ${Math.round(of('loaded') / 1024)} KB`,
  );
}
await browser.close();
