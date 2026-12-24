import type { Locator, Page } from '@playwright/test';
import { expect, test } from './fixtures';

/*
 * The bidding panel, its bottom bar, the review dialog and the bid history, on the
 * preview at /dev/bidding. The preview runs the real components against a simulated
 * auction server inside the page, so these tests need no API.
 */

const GALLERY = '/dev/bidding';
const WALKTHROUGH = '/dev/bidding?view=walkthrough';
const WIDTHS = [1440, 768, 390, 320];
const FINAL = 'Place bid of PKR 8,475,000';

const panel = (page: Page) => page.getByRole('region', { name: 'Bidding on Lot 024' });
const bar = (page: Page) => page.getByRole('region', { name: 'Bid on this lot' });
const history = (page: Page) => page.getByRole('region', { name: 'Bid history' });
const dialog = (page: Page) => page.getByRole('dialog');
const control = (page: Page, name: string) => page.getByRole('button', { name, exact: true });

/** Where the caller's standing is shown at this width: the panel, or the bar below 1024px. */
const standing = (page: Page, isMobile: boolean): Locator => (isMobile ? bar(page) : panel(page));

async function openWalkthrough(visit: (path: string) => Promise<unknown>, page: Page) {
  const response = (await visit(WALKTHROUGH)) as { status(): number } | null;
  test.skip(response?.status() === 404, 'The preview exists only when APP_ENV=local');
  await expect(panel(page).getByText('PKR 8,450,000')).toBeVisible();
}

/** Enters the minimum and asks for the review, the way this viewport offers it. */
async function requestReview(page: Page, isMobile: boolean) {
  if (isMobile) {
    await bar(page).getByRole('button', { name: 'Review bid' }).click();
    await dialog(page).getByRole('button', { name: 'Use minimum' }).click();
    await dialog(page).getByRole('button', { name: 'Review bid' }).click();
  } else {
    await panel(page).getByRole('button', { name: 'Use minimum' }).click();
    await panel(page).getByRole('button', { name: 'Review bid' }).click();
  }
}

/** The first review of the walkthrough asks for the buyer terms. */
async function acceptTerms(page: Page) {
  await expect(dialog(page)).toHaveAccessibleName('Accept the buyer terms');
  await dialog(page)
    .getByRole('checkbox', { name: /I have read and accept/ })
    .click();
  await dialog(page).getByRole('button', { name: 'Accept and continue' }).click();
}

/** Reaches the review of the acceptance example and returns its final button, ready to press. */
async function reviewMinimum(page: Page, isMobile: boolean, { terms = true } = {}) {
  await requestReview(page, isMobile);
  if (terms) await acceptTerms(page);
  const button = dialog(page).getByRole('button', { name: FINAL });
  await expect(button).toBeVisible({ timeout: 15_000 });
  // The button does not answer in the moment after it appears.
  await page.waitForTimeout(700);
  return button;
}

test.describe('bidding: every state', () => {
  test('shows each state in words, accessibly and without browser errors', async ({
    page,
    visit,
    expectAccessible,
    browserErrors,
  }) => {
    const response = await visit(GALLERY);
    test.skip(response?.status() === 404, 'The preview exists only when APP_ENV=local');

    for (const words of [
      "You're leading",
      "You've been outbid",
      'Reserve not met',
      'Auction extended',
      'Confirming result',
      'You won this lot',
      'Final offer',
      'Sign in to bid',
      'Verify mobile number',
    ]) {
      await expect(page.getByText(words, { exact: true }).first()).toBeVisible();
    }
    // The three connection states reach their words a few seconds after loading.
    await expect(page.getByText('Updating every few seconds').first()).toBeVisible();
    await expect(page.getByText('Connection lost').first()).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText('Reconnecting').first()).toBeVisible();

    await expectAccessible();
    expect(browserErrors).toEqual([]);
  });

  test('never shows the value of a reserve', async ({ page, visit }) => {
    const response = await visit(GALLERY);
    test.skip(response?.status() === 404, 'The preview exists only when APP_ENV=local');
    await expect(page.getByText('Reserve not met').first()).toBeVisible();
    const text = await page.locator('main').innerText();
    // The reserves of the simulated lots (src/test/fixtures/bidding.ts).
    expect(text).not.toContain('8,410,000');
    expect(text).not.toContain('9,050,000');
  });

  test('does not scroll sideways at any supported width', async ({
    visit,
    expectNoHorizontalOverflow,
  }) => {
    const response = await visit(GALLERY);
    test.skip(response?.status() === 404, 'The preview exists only when APP_ENV=local');
    for (const width of WIDTHS) {
      await expectNoHorizontalOverflow(width);
    }
  });
});

test.describe('bidding: the flow', () => {
  test('the acceptance example: review, confirm, lead, and be outbid', async ({
    page,
    visit,
    isMobile,
    expectAccessible,
    browserErrors,
  }) => {
    await openWalkthrough(visit, page);
    await expect(panel(page).getByText('14 bids')).toBeVisible();
    await expect(history(page).getByText('14 bids, newest first')).toBeVisible();
    await expectAccessible();

    const button = await reviewMinimum(page, isMobile);
    const review = dialog(page);
    await expect(review).toHaveAccessibleName('Review bid');
    await expect(review.getByText('Lot 024')).toBeVisible();
    await expect(review.getByText('2022 Honda Civic RS')).toBeVisible();
    await expect(review.getByText('Lahore · 38,400 km')).toBeVisible();
    await expect(review.getByText('PKR 8,475,000', { exact: true })).toBeVisible();
    await expect(review.getByText('PKR 84,750')).toBeVisible();
    await expect(review.getByText('PKR 8,559,750')).toBeVisible();
    await expect(review.getByText('Not included in this total')).toBeVisible();
    await expect(review.getByText(/^Transfer fee, token tax/)).toBeVisible();
    await expect(
      review.getByRole('link', { name: /Buyer Terms, version 0\.1-draft/ }),
    ).toBeVisible();
    await expect(button).toHaveText(FINAL);
    await expect(button).not.toBeFocused();
    await expectAccessible();

    await button.click();
    await expect(review.getByText('Your bid of PKR 8,475,000 was accepted')).toBeVisible();
    await expectAccessible();
    await review.getByRole('button', { name: 'Done' }).click();
    await expect(review).toBeHidden();

    await expect(standing(page, isMobile).getByText("You're leading")).toBeVisible();
    await expect(history(page).getByText('15 bids, newest first')).toBeVisible();
    await expect(history(page).getByText('You', { exact: true })).toHaveCount(1);
    // Nobody can outbid themselves: there is nothing to enter.
    await expect(page.getByRole('button', { name: 'Review bid' })).toHaveCount(0);

    await control(page, 'A rival bids the minimum').first().click();
    await expect(standing(page, isMobile).getByText("You've been outbid")).toBeVisible();
    await expect(panel(page).getByText('PKR 8,500,000').first()).toBeVisible();
    await expect(history(page).getByText('16 bids, newest first')).toBeVisible();
    await expectAccessible();
    expect(browserErrors).toEqual([]);
  });

  test('nothing but the final button places a bid', async ({ page, visit, isMobile }) => {
    await openWalkthrough(visit, page);

    if (isMobile) {
      await bar(page).getByRole('button', { name: 'Review bid' }).dblclick();
      await expect(dialog(page)).toHaveAccessibleName('Your bid on Lot 024');
      const field = dialog(page).getByRole('textbox', { name: /Your bid/ });
      await dialog(page).getByRole('button', { name: 'Use minimum' }).click();
      await expect(field).toHaveValue('8,475,000');
      await field.press('Enter');
    } else {
      const field = panel(page).getByRole('textbox', { name: /Your bid/ });
      await panel(page).getByRole('button', { name: 'Use minimum' }).click();
      await expect(field).toHaveValue('8,475,000');
      await expect(dialog(page)).toHaveCount(0);
      // Enter opens the review. It does not bid.
      await field.press('Enter');
    }
    await acceptTerms(page);
    await expect(dialog(page).getByRole('button', { name: FINAL })).toBeVisible();
    await page.waitForTimeout(700);
    // Enter and Space with focus where the dialog put it: still no bid.
    await page.keyboard.press('Enter');
    await page.keyboard.press('Space');
    await page.keyboard.press('Escape');
    await expect(dialog(page)).toBeHidden();

    // A double click on "Review bid" opens one review and lands on nothing.
    if (!isMobile) {
      await panel(page).getByRole('button', { name: 'Review bid' }).dblclick();
      await expect(dialog(page).getByRole('button', { name: FINAL })).toBeVisible();
      await page.keyboard.press('Escape');
      await expect(dialog(page)).toBeHidden();
    }

    await page.waitForTimeout(800);
    await expect(history(page).getByText('14 bids, newest first')).toBeVisible();
    await expect(panel(page).getByText('14 bids')).toBeVisible();
    await expect(page.getByText("You're leading")).toHaveCount(0);
  });

  test('a stale minimum keeps the amount, explains the change and asks for a new review', async ({
    page,
    visit,
    isMobile,
    expectAccessible,
  }) => {
    await openWalkthrough(visit, page);
    await control(page, 'Just before my bid is decided').click();
    const button = await reviewMinimum(page, isMobile);
    await button.click();

    const explanation = dialog(page).getByRole('status').filter({ hasText: 'Another bid arrived' });
    await expect(explanation).toContainText('Your bid was not placed');
    await expect(explanation).toContainText(
      'Another bid arrived. The minimum is now PKR 8,500,000.',
    );
    await expect(explanation).toContainText('Your amount of PKR 8,475,000 is below it.');
    const field = dialog(page).getByRole('textbox', { name: /Your bid/ });
    await expect(field).toHaveValue('8,475,000');
    await expect(dialog(page).getByRole('button', { name: /^Place bid of/ })).toHaveCount(0);
    await expectAccessible();

    // The kept amount cannot be reviewed as it is, and it is not raised for the person.
    await dialog(page).getByRole('button', { name: 'Review bid' }).click();
    await expect(dialog(page).getByText('Enter PKR 8,500,000 or more')).toBeVisible();
    await expect(field).toHaveValue('8,475,000');

    // A new amount, a new review, a new confirmation.
    await field.fill('8500000');
    await dialog(page).getByRole('button', { name: 'Review bid' }).click();
    const again = dialog(page).getByRole('button', { name: 'Place bid of PKR 8,500,000' });
    await expect(again).toBeVisible();
    await page.waitForTimeout(700);
    await again.click();
    await expect(dialog(page).getByText('Your bid of PKR 8,500,000 was accepted')).toBeVisible();
    await dialog(page).getByRole('button', { name: 'Done' }).click();
    // The rival's bid and the one new bid: nothing was sent twice.
    await expect(history(page).getByText('16 bids, newest first')).toBeVisible();
  });

  test('a lost response is resolved from the stored outcome before anything else is offered', async ({
    page,
    visit,
    isMobile,
  }) => {
    await openWalkthrough(visit, page);
    await control(page, 'Lose the answer').click();
    await control(page, 'Slow the server down').click();
    const button = await reviewMinimum(page, isMobile);
    await button.click();

    await expect(dialog(page)).toHaveAccessibleName('Checking your bid');
    await expect(
      dialog(page).getByText(/We are asking the auction whether it was placed/),
    ).toBeVisible({
      timeout: 15_000,
    });
    // While the outcome is unknown there is no way to send another bid, or to leave.
    await expect(dialog(page).getByRole('button')).toHaveCount(0);
    await page.keyboard.press('Escape');
    await expect(dialog(page)).toBeVisible();

    await expect(dialog(page).getByText('Your bid of PKR 8,475,000 was accepted')).toBeVisible({
      timeout: 15_000,
    });
    await dialog(page).getByRole('button', { name: 'Done' }).click();
    await expect(standing(page, isMobile).getByText("You're leading")).toBeVisible();
    await expect(history(page).getByText('15 bids, newest first')).toBeVisible();
    await expect(history(page).getByText('You', { exact: true })).toHaveCount(1);
  });

  test('a bid that never arrived is reported as not placed and can be sent again', async ({
    page,
    visit,
    isMobile,
  }) => {
    await openWalkthrough(visit, page);
    await control(page, 'Drop the request').click();
    const button = await reviewMinimum(page, isMobile);
    await button.click();

    await expect(dialog(page).getByText('Your bid never reached the auction')).toBeVisible({
      timeout: 20_000,
    });
    await page.waitForTimeout(700);
    await dialog(page).getByRole('button', { name: FINAL }).click();
    await expect(dialog(page).getByText('Your bid of PKR 8,475,000 was accepted')).toBeVisible();
    await dialog(page).getByRole('button', { name: 'Done' }).click();
    // One bid in the end: the request that vanished placed nothing.
    await expect(history(page).getByText('15 bids, newest first')).toBeVisible();
    await expect(history(page).getByText('You', { exact: true })).toHaveCount(1);
  });

  test('an extension is shown, and zero means "Confirming result" until the server reports the sale', async ({
    page,
    visit,
    isMobile,
  }) => {
    test.slow();
    await openWalkthrough(visit, page);
    await control(page, '90 seconds to go').click();
    await expect(panel(page).getByText(/^01m \d\ds$/)).toBeVisible();

    await control(page, 'A rival bids the minimum').last().click();
    await expect(panel(page).getByText('Auction extended')).toBeVisible();
    await expect(panel(page).getByText(/^It was due to close at/)).toBeVisible();
    await expect(history(page).getByText('Extended the auction')).toHaveCount(1);
    if (isMobile) await expect(bar(page).getByText('Auction extended')).toBeVisible();

    await control(page, '10 seconds to go').click();
    await expect(panel(page).getByText('Confirming result').first()).toBeVisible({
      timeout: 20_000,
    });
    // No winner and no price are declared from the countdown.
    await expect(panel(page).getByText('Highest bid')).toBeVisible();
    await expect(panel(page).getByText(/sold for/i)).toHaveCount(0);

    await expect(panel(page).getByText('Sold for', { exact: true })).toBeVisible({
      timeout: 20_000,
    });
    await expect(panel(page).getByText('Sold', { exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Review bid' })).toHaveCount(0);
  });

  test('says when the connection is not live', async ({ page, visit }) => {
    await openWalkthrough(visit, page);
    await control(page, 'Break the event stream').click();
    await expect(panel(page).getByText('Reconnecting', { exact: true })).toBeVisible();
    await expect(panel(page).getByText('Updating every few seconds')).toBeVisible({
      timeout: 20_000,
    });
    // Polling still brings a rival's bid.
    await control(page, 'A rival bids the minimum').first().click();
    await expect(panel(page).getByText('15 bids')).toBeVisible({ timeout: 10_000 });
  });
});

test.describe('bidding: layout and focus', () => {
  test('the dialog traps focus and returns it to the control that opened it', async ({
    page,
    visit,
    isMobile,
  }) => {
    test.skip(isMobile, 'Keyboard navigation is a desktop concern');
    await openWalkthrough(visit, page);
    const opener = panel(page).getByRole('button', { name: 'Review bid' });
    await panel(page).getByRole('button', { name: 'Use minimum' }).click();
    await opener.focus();
    await page.keyboard.press('Enter');
    await acceptTerms(page);
    await expect(dialog(page).getByRole('button', { name: FINAL })).toBeVisible();

    for (let presses = 0; presses < 10; presses += 1) {
      await page.keyboard.press('Tab');
      const inside = await dialog(page).evaluate((element) =>
        element.contains(document.activeElement),
      );
      expect(inside).toBe(true);
    }
    await page.keyboard.press('Escape');
    await expect(dialog(page)).toBeHidden();
    await expect(opener).toBeFocused();
  });

  test('the walkthrough does not scroll sideways, with or without the dialog', async ({
    page,
    visit,
    expectNoHorizontalOverflow,
  }) => {
    await openWalkthrough(visit, page);
    for (const width of WIDTHS) {
      await expectNoHorizontalOverflow(width);
    }
    await page.setViewportSize({ width: 320, height: 640 });
    await bar(page).getByRole('button', { name: 'Review bid' }).click();
    await dialog(page).getByRole('button', { name: 'Use minimum' }).click();
    await expectNoHorizontalOverflow();
    await dialog(page).getByRole('button', { name: 'Review bid' }).click();
    await acceptTerms(page);
    const button = dialog(page).getByRole('button', { name: FINAL });
    await expect(button).toBeVisible();
    await expectNoHorizontalOverflow();
    // The final button is fully inside the 320px screen, with its whole label.
    const box = await button.boundingBox();
    expect(box?.x).toBeGreaterThanOrEqual(0);
    expect((box?.x ?? 0) + (box?.width ?? 0)).toBeLessThanOrEqual(320);
  });

  test('the bottom bar stays in view below 1024px and covers nothing at the end of the page', async ({
    page,
    visit,
    isMobile,
  }) => {
    test.skip(!isMobile, 'The bar replaces the entry form below 1024px');
    await openWalkthrough(visit, page);
    const viewport = page.viewportSize();
    if (!viewport) throw new Error('No viewport');

    // Part-way down the page the bar sits on the bottom edge.
    await page.evaluate(() => window.scrollTo(0, 600));
    await expect(bar(page)).toBeInViewport();
    const stuck = await bar(page).boundingBox();
    expect(Math.round((stuck?.y ?? 0) + (stuck?.height ?? 0))).toBe(viewport.height);

    // At the very end it rests in its own place, above the footer, not on top of it.
    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
    const resting = await bar(page).boundingBox();
    const footer = await page.getByRole('contentinfo').boundingBox();
    expect((resting?.y ?? 0) + (resting?.height ?? 0)).toBeLessThanOrEqual((footer?.y ?? 0) + 1);
    // And the panel's entry form is not offered twice.
    await expect(panel(page).getByRole('textbox', { name: /Your bid/ })).toBeHidden();
  });
});
