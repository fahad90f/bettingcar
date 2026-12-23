import type { Locator } from '@playwright/test';
import { expect, test } from './fixtures';

/*
 * The application shell and the styleguide. These run without the API: the shell
 * must render as signed out and say that sign-in is unavailable.
 */

const WIDTHS = [1440, 768, 390, 320];

/** The vertical position of the baseline of the first run of text inside an element. */
function textBaseline(locator: Locator): Promise<number> {
  return locator.evaluate((element) => {
    const walker = document.createTreeWalker(element, NodeFilter.SHOW_TEXT);
    let text = walker.nextNode() as Text | null;
    while (text && !text.data.trim()) text = walker.nextNode() as Text | null;
    if (!text?.parentNode) throw new Error('The element has no text to measure');

    // A zero-size inline box sits exactly on the baseline of the line it is in.
    const line = document.createElement('span');
    const marker = document.createElement('span');
    marker.style.cssText = 'display:inline-block;width:0;height:0;vertical-align:baseline';
    text.parentNode.insertBefore(line, text);
    line.append(text, marker);
    const baseline = marker.getBoundingClientRect().bottom;
    line.replaceWith(text);
    return baseline;
  });
}

/** The baseline of the wordmark's lettering: y = 0 in the artwork's own coordinates. */
function artworkBaseline(locator: Locator): Promise<number> {
  return locator.evaluate((svg: SVGSVGElement) => {
    const box = svg.getBoundingClientRect();
    const { y, height } = svg.viewBox.baseVal;
    return box.top + (-y / height) * box.height;
  });
}

test.describe('home placeholder', () => {
  test('renders the shell and is accessible', async ({
    page,
    visit,
    expectAccessible,
    browserErrors,
  }) => {
    const response = await visit('/');
    expect(response?.status()).toBe(200);

    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    await expect(page.getByRole('link', { name: 'Sell a car' }).first()).toBeVisible();
    await expect(page.getByRole('contentinfo')).toContainText('Photo credits');

    await expectAccessible();
    expect(browserErrors).toEqual([]);
  });

  test('does not scroll sideways at any supported width', async ({
    visit,
    expectNoHorizontalOverflow,
  }) => {
    await visit('/');
    for (const width of WIDTHS) {
      await expectNoHorizontalOverflow(width);
    }
  });

  test('sends the security headers with a per-request nonce', async ({ request }) => {
    const first = await request.get('/');
    const second = await request.get('/');
    const csp = first.headers()['content-security-policy'] ?? '';

    expect(csp).toContain("default-src 'self'");
    expect(csp).toContain("frame-ancestors 'none'");
    expect(csp).toMatch(/script-src 'self' 'nonce-[A-Za-z0-9+/=]+' 'strict-dynamic'/);
    expect(csp).not.toBe(second.headers()['content-security-policy']);
    expect(first.headers()['x-content-type-options']).toBe('nosniff');
    expect(first.headers()['referrer-policy']).toBe('strict-origin-when-cross-origin');
    expect(first.headers()['x-powered-by']).toBeUndefined();
  });

  test('the header keeps the wordmark and the text beside it on one baseline', async ({
    page,
    visit,
    isMobile,
  }) => {
    await visit('/');
    await page.evaluate(() => document.fonts.ready.then(() => undefined));

    const header = page.getByRole('banner');
    const wordmark = await artworkBaseline(
      header
        .getByRole('link', { name: / home$/ })
        .locator('svg')
        .filter({ visible: true }),
    );
    const beside = isMobile
      ? [header.getByRole('link', { name: 'Sell a car' })]
      : [
          header.getByRole('navigation').getByRole('link', { name: 'Auctions' }),
          header.getByRole('link', { name: 'Sign in' }),
        ];
    for (const element of beside) {
      expect(Math.abs((await textBaseline(element)) - wordmark)).toBeLessThan(0.5);
    }
  });

  test('the skip link is the first stop and moves focus to the main content', async ({
    page,
    visit,
    isMobile,
  }) => {
    test.skip(isMobile, 'Keyboard navigation is a desktop concern');
    await visit('/');
    await page.keyboard.press('Tab');
    const skipLink = page.getByRole('link', { name: 'Skip to main content' });
    await expect(skipLink).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(page.locator('main')).toBeFocused();
  });
});

test.describe('pages that do not exist', () => {
  test('answer 404 with the not-found page in the house style', async ({
    page,
    visit,
    expectAccessible,
  }) => {
    const response = await visit('/no-such-page');
    expect(response?.status()).toBe(404);

    await expect(page.getByRole('heading', { level: 1 })).toHaveText(
      'This page could not be found',
    );
    await expect(page.getByRole('main').getByRole('link', { name: /auctions/i })).toBeVisible();
    await expectAccessible();
  });
});

test.describe('navigation between pages', () => {
  test('shows a line of progress while a slow page is prepared', async ({ page, visit }) => {
    const response = await visit('/dev');
    test.skip(response?.status() === 404, 'The developer tools exist only when APP_ENV=local');

    // Hold back the next page's data for long enough to need feedback.
    await page.route(/[?&]_rsc=/, async (route) => {
      await new Promise((resolve) => setTimeout(resolve, 1200));
      await route.continue();
    });
    const progress = page.locator('[data-navigation-progress]');
    await expect(progress).toHaveCount(0);

    await page.getByRole('link', { name: /^Styleguide/ }).click();
    await expect(progress).toBeVisible();
    // The line itself starts after a short delay and then advances.
    await expect
      .poll(async () => (await progress.locator('div').boundingBox())?.width ?? 0)
      .toBeGreaterThan(40);

    await expect(page.getByRole('heading', { level: 1, name: 'Styleguide' })).toBeVisible();
    await expect(progress).toHaveCount(0);
  });
});

test.describe('private areas', () => {
  test('are never cached or indexed', async ({ request }) => {
    const response = await request.get('/dev');
    expect(response.headers()['cache-control']).toContain('no-store');
    expect(response.headers()['x-robots-tag']).toContain('noindex');
  });
});

test.describe('styleguide', () => {
  test('is accessible and free of browser errors', async ({
    page,
    visit,
    expectAccessible,
    browserErrors,
  }) => {
    const response = await visit('/dev/styleguide');
    test.skip(response?.status() === 404, 'The styleguide exists only when APP_ENV=local');

    await expect(page.getByRole('heading', { level: 1, name: 'Styleguide' })).toBeVisible();
    await expectAccessible();
    expect(browserErrors).toEqual([]);
  });

  test('does not scroll sideways at any supported width', async ({
    visit,
    expectNoHorizontalOverflow,
  }) => {
    const response = await visit('/dev/styleguide');
    test.skip(response?.status() === 404, 'The styleguide exists only when APP_ENV=local');
    for (const width of WIDTHS) {
      await expectNoHorizontalOverflow(width);
    }
  });

  test('a dialog traps focus and returns it to its trigger', async ({ page, visit }) => {
    const response = await visit('/dev/styleguide');
    test.skip(response?.status() === 404, 'The styleguide exists only when APP_ENV=local');

    const trigger = page.getByRole('button', { name: 'Open dialog' });
    await trigger.click();
    const dialog = page.getByRole('dialog', { name: 'Confirm your bid' });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByText('PKR 8,559,750')).toBeVisible();

    await page.keyboard.press('Escape');
    await expect(dialog).toBeHidden();
    await expect(trigger).toBeFocused();
  });

  test('the example form reports its errors in a focused summary', async ({ page, visit }) => {
    const response = await visit('/dev/styleguide');
    test.skip(response?.status() === 404, 'The styleguide exists only when APP_ENV=local');

    await page.getByRole('button', { name: 'Check this form' }).click();
    const summary = page.getByRole('alert').filter({ hasText: 'Check the following' });
    await expect(summary).toBeFocused();
    await expect(summary.getByRole('link', { name: 'Enter your name' })).toBeVisible();

    await summary.getByRole('link', { name: 'Enter your name' }).click();
    await expect(page.getByRole('textbox', { name: 'Full name' })).toBeFocused();
  });

  test('overlays open cleanly under the Content Security Policy', async ({
    page,
    visit,
    expectAccessible,
    browserErrors,
  }) => {
    const response = await visit('/dev/styleguide');
    test.skip(response?.status() === 404, 'The styleguide exists only when APP_ENV=local');

    // The scroll lock behind a dialog and the select list both inject a <style> element.
    await page.getByRole('button', { name: 'Open filters' }).click();
    await expect(page.getByRole('dialog', { name: 'Filters' })).toBeVisible();
    await expectAccessible();
    await page.keyboard.press('Escape');

    await page.getByRole('combobox', { name: 'City', exact: true }).click();
    await expect(page.getByRole('option', { name: 'Lahore' })).toBeVisible();
    // Radix hides the page behind an open list while keeping focus inside it; axe cannot see that.
    await expectAccessible({ disableRules: ['aria-hidden-focus'] });
    await page.getByRole('option', { name: 'Lahore' }).click();
    await expect(page.getByRole('combobox', { name: 'City', exact: true })).toHaveText('Lahore');

    expect(browserErrors).toEqual([]);
  });

  test('the money input groups digits and keeps an exact value', async ({ page, visit }) => {
    const response = await visit('/dev/styleguide');
    test.skip(response?.status() === 404, 'The styleguide exists only when APP_ENV=local');

    const input = page.getByRole('textbox', { name: 'Your bid' }).first();
    await input.fill('');
    await input.pressSequentially('8559750');
    await expect(input).toHaveValue('8,559,750');
    await expect(page.getByText('Value sent to the API: 8559750')).toBeVisible();
  });
});

test.describe('navigation on a phone', () => {
  test('opens as a sheet that lists the primary pages and returns focus when closed', async ({
    page,
    visit,
    isMobile,
    expectAccessible,
  }) => {
    test.skip(!isMobile, 'The navigation sheet replaces the bar below 768px');
    await visit('/');

    await expect(page.getByRole('banner').getByRole('link', { name: 'Sell a car' })).toBeVisible();
    const menuButton = page.getByRole('button', { name: 'Menu' });
    await menuButton.click();

    const sheet = page.getByRole('dialog', { name: 'Menu' });
    for (const name of ['Auctions', 'Results', 'Sell a car', 'How it works', 'Watchlist']) {
      await expect(sheet.getByRole('link', { name, exact: true })).toBeVisible();
    }
    await expect(sheet.getByRole('link', { name: 'Sign in' })).toBeVisible();
    await expectAccessible();

    await page.keyboard.press('Escape');
    await expect(sheet).toBeHidden();
    await expect(menuButton).toBeFocused();
  });
});
