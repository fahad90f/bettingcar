import type { Page } from '@playwright/test';
import { expect, expectAccessible, expectNoHorizontalOverflow, test, visit } from './fixtures';
import { breakableStreams, loseConnection, lotState, pkr, signInAs } from './support/demo';

/*
 * The marketplace with its demo data, through the running API: two people bidding on
 * the same lot in separate browser sessions, the catalogue, and a sale from payment
 * to the first step of the handover. Needs the database of `scripts/e2e.sh`.
 */

const panel = (page: Page) => page.getByRole('region', { name: /^Bidding on Lot/ });
const bar = (page: Page) => page.getByRole('region', { name: 'Bid on this lot' });
const history = (page: Page) => page.getByRole('region', { name: 'Bid history' });
const dialog = (page: Page) => page.getByRole('dialog');

/** Opens the review of the minimum bid, accepting the buyer terms if they are asked for. */
async function review(page: Page, isMobile: boolean, amount: number) {
  if (isMobile) {
    await bar(page).getByRole('button', { name: 'Review bid' }).click();
    await dialog(page).getByRole('button', { name: 'Use minimum' }).click();
    await dialog(page).getByRole('button', { name: 'Review bid' }).click();
  } else {
    await panel(page).getByRole('button', { name: 'Use minimum' }).click();
    await panel(page).getByRole('button', { name: 'Review bid' }).click();
  }
  const terms = dialog(page).getByRole('checkbox', { name: /I have read and accept/ });
  const final = dialog(page).getByRole('button', { name: `Place bid of ${pkr(amount)}` });
  await expect(terms.or(final)).toBeVisible();
  if (await terms.isVisible()) {
    await terms.click();
    await dialog(page).getByRole('button', { name: 'Accept and continue' }).click();
  }
  await expect(final).toBeVisible();
  // The final button does not answer in the moment after it appears.
  await page.waitForTimeout(700);
  return final;
}

/** The amounts of the newest bids, as the page lists them. */
async function newestAmounts(page: Page, count: number) {
  const text = await history(page).innerText();
  return [...text.matchAll(/PKR [\d,]+/g)].slice(0, count).map((match) => match[0]);
}

test.describe('two people on one lot', () => {
  test('bid, be outbid, meet a stale minimum, reconnect, and see one history', async ({
    browser,
    isMobile,
  }) => {
    test.setTimeout(90_000);
    // Each project has a lot of its own, so that they can run at the same time.
    const lotNumber = isMobile ? 36 : 24;
    const [ayesha, bilal, visitor] = (await Promise.all(
      [0, 1, 2].map(async () => (await browser.newContext()).newPage()),
    )) as [Page, Page, Page];
    const lot = await lotState(visitor, lotNumber);
    const step = (n: number) => lot.minimum + n * lot.increment;
    await breakableStreams(ayesha);
    await signInAs(ayesha, 'Ayesha Khan', lot.path);
    await signInAs(bilal, 'Bilal Ahmed', lot.path);
    await visit(visitor, lot.path);

    // Ayesha reviews the minimum. The bid, the fee and the total are what will be charged.
    const first = await review(ayesha, isMobile, step(0));
    const statement = dialog(ayesha);
    await expect(statement).toContainText(pkr(step(0)));
    await expect(statement).toContainText(pkr(step(0) / 100));
    await expect(statement).toContainText(pkr(step(0) + step(0) / 100));
    if (lotNumber === 24 && step(0) === 8_475_000) {
      await expect(statement).toContainText('PKR 84,750');
      await expect(statement).toContainText('PKR 8,559,750');
    }
    await expect(statement).toContainText('Not included');
    await expectAccessible(ayesha);
    await first.click();
    await expect(
      dialog(ayesha).getByText(`Your bid of ${pkr(step(0))} was accepted`),
    ).toBeVisible();
    await dialog(ayesha).getByRole('button', { name: 'Done' }).click();
    const place = (page: Page) => (isMobile ? bar(page) : panel(page));
    await expect(
      place(ayesha).getByText('You’re leading').or(place(ayesha).getByText("You're leading")),
    ).toBeVisible();

    // Bilal and the visitor did nothing, and see it.
    for (const page of [bilal, visitor]) {
      await expect(
        panel(page)
          .getByText(pkr(step(0)), { exact: true })
          .first(),
      ).toBeVisible();
      await expect(history(page)).toContainText(`${lot.bids + 1} bids`);
    }

    // Bilal opens the review of the next minimum. Meanwhile a third person takes it.
    const stale = await review(bilal, isMobile, step(1));
    const hina = await (await browser.newContext()).newPage();
    await signInAs(hina, 'Hina Raza', lot.path);
    await (await review(hina, isMobile, step(1))).click();
    await expect(dialog(hina).getByText(`Your bid of ${pkr(step(1))} was accepted`)).toBeVisible();
    // Whether the page has heard of it yet or not, Bilal's bid is refused and explained.
    if (await stale.isVisible()) await stale.click({ timeout: 3_000 }).catch(() => undefined);
    await expect(dialog(bilal)).toContainText(`The minimum is now ${pkr(step(2))}`);
    await expect(dialog(bilal).getByRole('button', { name: /^Place bid of/ })).toHaveCount(0);
    expect((await lotState(visitor, lotNumber)).bids).toBe(lot.bids + 2);
    // Ayesha is told that she has been outbid.
    await expect(place(ayesha).getByText(/You.ve been outbid/)).toBeVisible();

    // Bilal enters the new minimum, and only a new confirmation places it.
    await dialog(bilal)
      .getByRole('textbox', { name: /Your bid/ })
      .fill(String(step(2)));
    await dialog(bilal).getByRole('button', { name: 'Review bid' }).click();
    const again = dialog(bilal).getByRole('button', { name: `Place bid of ${pkr(step(2))}` });
    await expect(again).toBeVisible();
    await bilal.waitForTimeout(700);
    // Ayesha loses her connection while this happens.
    await loseConnection(ayesha);
    await again.click();
    await expect(dialog(bilal).getByText(`Your bid of ${pkr(step(2))} was accepted`)).toBeVisible();
    await expect(history(visitor)).toContainText(`${lot.bids + 3} bids`);
    await expect(
      panel(ayesha)
        .getByText(/Reconnecting|Connection lost/)
        .first(),
    ).toBeVisible();
    await expect(history(ayesha)).toContainText(`${lot.bids + 2} bids`);
    await ayesha.context().setOffline(false);
    await expect(history(ayesha)).toContainText(`${lot.bids + 3} bids`, { timeout: 30_000 });

    // Everybody has the same history, newest first, and nobody's name is in it.
    const expected = [step(2), step(1), step(0)].map(pkr);
    for (const page of [ayesha, visitor]) {
      await expect.poll(() => newestAmounts(page, 3)).toEqual(expected);
      expect(await history(page).innerText()).not.toMatch(/Ayesha|Bilal|Hina/);
    }
    await visitor.reload();
    await expect.poll(() => newestAmounts(visitor, 3)).toEqual(expected);
    expect(await visitor.content()).not.toMatch(/Bilal Ahmed|Hina Raza|demo\.alder\.example/);
  });
});

test.describe('without a mouse, without motion, without sight', () => {
  test('a bid can be prepared and abandoned with the keyboard alone', async ({
    page,
    isMobile,
  }) => {
    test.skip(isMobile, 'Phones have no Tab key; the desktop run covers it');
    const { path, bids } = await lotState(page, 33);
    await signInAs(page, 'Omar Farooq', path);
    await visit(page, path);
    // The first stop is the way past the navigation.
    await page.keyboard.press('Tab');
    await expect(page.getByRole('link', { name: 'Skip to main content' })).toBeFocused();
    await page.keyboard.press('Enter');

    const field = panel(page).getByRole('textbox', { name: /Your bid/ });
    for (let stops = 0; stops < 60; stops += 1) {
      await page.keyboard.press('Tab');
      if (await field.evaluate((element) => element === document.activeElement)) break;
    }
    await expect(field).toBeFocused();
    const outline = await field.evaluate((element) => {
      const holder = element.parentElement!;
      return [getComputedStyle(element), getComputedStyle(holder)].some(
        (style) => style.outlineStyle !== 'none' && Number.parseFloat(style.outlineWidth) >= 2,
      );
    });
    expect(outline, 'The focused field has a visible outline').toBe(true);

    await page.keyboard.press('Tab');
    await expect(panel(page).getByRole('button', { name: 'Use minimum' })).toBeFocused();
    await page.keyboard.press('Enter');
    const reviewButton = panel(page).getByRole('button', { name: 'Review bid' });
    for (let stops = 0; stops < 5; stops += 1) {
      if (await reviewButton.evaluate((element) => element === document.activeElement)) break;
      await page.keyboard.press('Tab');
    }
    await expect(reviewButton).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(dialog(page)).toBeVisible();
    // Focus is inside the dialog, stays there, and comes back.
    for (let stops = 0; stops < 12; stops += 1) {
      await page.keyboard.press('Tab');
      expect(
        await dialog(page).evaluate((element) => element.contains(document.activeElement)),
      ).toBe(true);
    }
    await page.keyboard.press('Escape');
    await expect(dialog(page)).toHaveCount(0);
    await expect(reviewButton).toBeFocused();
    expect((await lotState(page, 33)).bids).toBe(bids);
  });

  test('nothing moves when reduced motion is asked for', async ({ page, isMobile }) => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await visit(page, '/auctions');
    if (isMobile) {
      await page.getByRole('button', { name: /^Filters/ }).click();
      await expect(dialog(page)).toBeVisible();
    }
    const moving = await page.evaluate(() =>
      [...document.querySelectorAll('*')]
        .map((element) => getComputedStyle(element))
        .flatMap((style) => [
          ...style.transitionDuration.split(','),
          ...style.animationDuration.split(','),
        ])
        .map((value) => (value.trim().endsWith('ms') ? 0.001 : 1) * Number.parseFloat(value))
        .filter((seconds) => seconds > 0.02),
    );
    expect(moving).toEqual([]);
  });

  test('a new bid is read out once, and the countdown never is', async ({
    page,
    browser,
    isMobile,
  }) => {
    const lotNumber = isMobile ? 38 : 37;
    const before = await lotState(page, lotNumber);
    await visit(page, before.path);
    await page.evaluate(() => {
      const heard: string[] = [];
      (window as unknown as { heard: string[] }).heard = heard;
      const regions = '[aria-live]:not([aria-live="off"]), [role="status"], [role="alert"]';
      new MutationObserver((changes) => {
        for (const change of changes) {
          const element =
            change.target instanceof Element ? change.target : change.target.parentElement;
          const text = element?.closest(regions)?.textContent?.trim();
          if (text && heard.at(-1) !== text) heard.push(text);
        }
      }).observe(document.body, { subtree: true, childList: true, characterData: true });
    });
    const heard = () => page.evaluate(() => (window as unknown as { heard: string[] }).heard);
    // Several seconds pass on the countdown.
    await page.waitForTimeout(3_500);
    expect(await heard()).toEqual([]);

    const rival = await (await browser.newContext()).newPage();
    await signInAs(rival, 'Zainab Malik', before.path);
    await (await review(rival, isMobile, before.minimum)).click();
    await expect(panel(page).getByText(pkr(before.minimum), { exact: true }).first()).toBeVisible();
    await expect.poll(heard).toHaveLength(1);
    expect((await heard())[0]).toContain(before.minimum.toLocaleString('en-US'));
  });
});

test.describe('the catalogue', () => {
  test('filters are shareable, removable and survive a visit to a lot', async ({
    page,
    isMobile,
    browserErrors,
  }) => {
    await visit(page, '/auctions');
    await expect(page.getByRole('heading', { level: 1, name: 'Live auctions' })).toBeVisible();
    if (isMobile) await page.getByRole('button', { name: /^Filters/ }).click();
    const filters = isMobile
      ? page.getByRole('dialog')
      : page.getByRole('region', { name: 'Filters' });
    await filters.getByRole('checkbox', { name: /Toyota/ }).click();
    if (isMobile) await filters.getByRole('button', { name: /^Show/ }).click();
    await expect(page).toHaveURL(/make=Toyota/i);
    const active = page.getByRole('group', { name: 'Active filters' });
    await expect(active.getByRole('button', { name: /Toyota/ })).toBeVisible();
    const cards = page.getByRole('main').getByRole('article');
    await expect(cards).toHaveCount(3);
    await expect(cards.filter({ hasNotText: 'Toyota' })).toHaveCount(0);

    // Leave for a lot and come back: the same list, at the same place.
    const last = cards.last().getByRole('heading').getByRole('link');
    await last.scrollIntoViewIfNeeded();
    const before = await page.evaluate(() => window.scrollY);
    await last.click();
    await expect(page).toHaveURL(/\/lots\//);
    await page.goBack();
    await expect(cards).toHaveCount(3);
    await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(before - 80);
    await expect(page).toHaveURL(/make=Toyota/i);

    // The address alone restores the list.
    const shared = page.url();
    await visit(page, shared);
    await expect(cards).toHaveCount(3);
    await active.getByRole('button', { name: 'Clear all' }).click();
    await expect(page).not.toHaveURL(/make=/);
    await expect(active).toHaveCount(0);

    // Nothing found says so and offers the way back.
    await page.getByRole('searchbox').fill('Lamborghini');
    await page.getByRole('searchbox').press('Enter');
    await expect(page).toHaveURL(/q=Lamborghini/);
    await expect(page.getByRole('link', { name: 'Clear all filters' })).toBeVisible();
    expect(browserErrors).toEqual([]);
  });

  for (const path of ['/', '/auctions', '/auctions/upcoming', '/results', '/lots/24', '/lots/22']) {
    test(`${path} is accessible, fits every width and has no dead links`, async ({
      page,
      browserErrors,
      missingRoutes,
    }) => {
      await visit(page, path);
      await expectAccessible(page);
      for (const width of [320, 768, 1024]) await expectNoHorizontalOverflow(page, width);
      expect(browserErrors).toEqual([]);
      expect(missingRoutes).toEqual([]);
    });
  }

  test('a visitor sees the full cost and never the reserve', async ({ page }) => {
    await visit(page, '/lots/31');
    await expect(panel(page)).toContainText('Total if you win');
    await expect(panel(page)).toContainText('Not included in this total');
    await expect(panel(page)).toContainText('Reserve not met');
    const html = await page.content();
    expect(html).not.toMatch(/reserve_minor|reserve_amount|reserve_price/);
  });
});

test.describe('after the sale', () => {
  test('the winner pays once, however often the provider reports it, and the handover opens', async ({
    page,
    browser,
    isMobile,
  }) => {
    test.skip(isMobile, 'The one sale that awaits payment is paid once, by the desktop run');
    test.setTimeout(60_000);
    await signInAs(page, 'Ayesha Khan', '/account/wins');
    await page.getByRole('link', { name: /Toyota Yaris/ }).click();
    await expect(page.getByRole('heading', { level: 1 })).toContainText('Toyota Yaris');
    await expectAccessible(page);

    // Declined first: nothing changes hands, and it can be tried again.
    const payWith = async (outcome: string) => {
      await page.getByRole('button', { name: /^Pay PKR/ }).click();
      await expect(page).toHaveURL(/\/dev\/sandbox-payments\//);
      await page.getByRole('radio', { name: outcome }).click();
      await page.getByRole('button', { name: 'Finish and return' }).click();
      await expect(page).toHaveURL(/\/account\/wins\//);
    };
    await payWith('The payment is declined');
    await expect(page.getByText('The last payment did not go through')).toBeVisible({
      timeout: 20_000,
    });
    await payWith('It succeeds and the provider says so twice');
    await expect(page.getByText('Received', { exact: true }).first()).toBeVisible({
      timeout: 20_000,
    });
    await expect(page.getByRole('button', { name: /^Pay PKR/ })).toHaveCount(0);

    // Somebody else's sale does not exist, as far as they can tell.
    const other = await (await browser.newContext()).newPage();
    const path = new URL(page.url()).pathname;
    await signInAs(other, 'Bilal Ahmed');
    const response = await other.goto(path);
    expect(response?.status()).toBe(404);
  });
});
