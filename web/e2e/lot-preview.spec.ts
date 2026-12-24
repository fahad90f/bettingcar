import type { Locator, Page } from '@playwright/test';
import { chassisAlwaysMasked, privacyFindings } from '../src/test/privacy';
import { expect, test } from './fixtures';

/*
 * The vehicle page as the local preview composes it from fixture data: the gallery,
 * the Condition index, the content sections and the page layout. The preview exists
 * only when APP_ENV=local; everywhere else these tests are skipped.
 */

const PREVIEW = '/dev/lot';
const VARIANTS = ['no-photographs', 'no-evidence', 'missing-facts', 'no-inspection', 'long-text'];
const WIDTHS = [1440, 768, 390, 320];

test.beforeEach(async ({ request }) => {
  const response = await request.get(PREVIEW);
  test.skip(response.status() === 404, 'The lot preview exists only when APP_ENV=local');
});

const carousel = (page: Page) => page.getByRole('group', { name: /^Photographs of / });
const viewer = (page: Page) =>
  page.getByRole('group', { name: /^(Close-up of finding|Wider view)/ });
const findings = (page: Page) => page.getByRole('list', { name: 'Findings' });
const sectionNav = (page: Page) => page.getByRole('navigation', { name: 'Sections of this lot' });

/** The position the gallery prints between its previous and next buttons. */
const galleryCount = (page: Page) =>
  page.getByRole('region', { name: 'Photographs' }).locator('p[aria-hidden="true"]');

const box = async (locator: Locator) => {
  const bounds = await locator.boundingBox();
  if (!bounds) throw new Error('The element has no box');
  return bounds;
};

/** The lower edge of whatever is pinned to the top of the viewport over `x`. */
function pinnedBelow(page: Page, x: number): Promise<number> {
  return page.evaluate((column) => {
    let bottom = 0;
    for (const element of document.querySelectorAll<HTMLElement>('body *')) {
      const { position } = getComputedStyle(element);
      if (position !== 'sticky' && position !== 'fixed') continue;
      const rect = element.getBoundingClientRect();
      // Pinned to the top edge, over this column, and not a full-height overlay.
      if (rect.top <= bottom + 1 && rect.height > 0 && rect.height < 200) {
        if (rect.left <= column && rect.right >= column) bottom = Math.max(bottom, rect.bottom);
      }
    }
    return bottom;
  }, x);
}

test.describe('the page as a whole', () => {
  test('renders complete, with one title, and is accessible', async ({
    page,
    visit,
    expectAccessible,
    browserErrors,
  }) => {
    const response = await visit(PREVIEW);
    expect(response?.status()).toBe(200);

    await expect(page.getByRole('heading', { level: 1 })).toHaveText('2022 Honda Civic RS');
    await expect(page.getByRole('heading', { level: 1 })).toHaveCount(1);
    for (const name of [
      'Condition index',
      'Specification',
      'History',
      'Seller’s statement',
      'Verification',
      'Collection and viewing',
      'Questions',
    ]) {
      await expect(page.getByRole('heading', { level: 2, name, exact: true })).toBeVisible();
    }
    await expect(page.getByRole('complementary', { name: 'Bidding' })).toBeVisible();

    await expectAccessible();
    expect(browserErrors).toEqual([]);
  });

  for (const variant of VARIANTS) {
    test(`is accessible in the "${variant}" state`, async ({
      visit,
      expectAccessible,
      browserErrors,
    }) => {
      await visit(`${PREVIEW}?variant=${variant}`);
      await expectAccessible();
      expect(browserErrors).toEqual([]);
    });
  }

  for (const viewerState of ['visitor', 'unverified']) {
    test(`is accessible for a viewer who is "${viewerState}"`, async ({
      page,
      visit,
      expectAccessible,
    }) => {
      await visit(`${PREVIEW}?viewer=${viewerState}`);
      await expect(page.getByRole('textbox', { name: 'Your question' })).toHaveCount(0);
      await expectAccessible();
    });
  }

  test('does not scroll sideways at any supported width, in any state', async ({
    visit,
    expectNoHorizontalOverflow,
  }) => {
    for (const query of ['', ...VARIANTS.map((variant) => `?variant=${variant}`)]) {
      await visit(`${PREVIEW}${query}`);
      for (const width of WIDTHS) await expectNoHorizontalOverflow(width);
    }
  });

  test('never contains a reserve amount, a full chassis number or contact details', async ({
    request,
  }) => {
    const states = ['complete', ...VARIANTS].flatMap((variant) =>
      ['verified', 'visitor', 'unverified'].map(
        (viewerState) => `?${new URLSearchParams({ variant, viewer: viewerState })}`,
      ),
    );
    for (const state of states) {
      const response = await request.get(`${PREVIEW}${state}`);
      expect(response.status(), state).toBe(200);
      // The whole response: the markup and the data serialised for the browser.
      const html = await response.text();
      expect(privacyFindings(html), state).toEqual([]);
      expect(chassisAlwaysMasked(html, '204531'), state).toBe(true);
      expect(html, state).not.toContain('8400000');
      expect(html.replaceAll(',', ''), state).not.toContain('8400000');
      expect(html, state).not.toMatch(/reserve_status|"reserve"|reserve_met/);
    }
  });

  test('does not shift while its images load', async ({ page, visit }) => {
    await page.addInitScript(() => {
      const shifts: number[] = [];
      new PerformanceObserver((list) => {
        for (const entry of list.getEntries()) {
          const shift = entry as PerformanceEntry & { value: number; hadRecentInput: boolean };
          if (!shift.hadRecentInput) shifts.push(shift.value);
        }
      }).observe({ type: 'layout-shift', buffered: true });
      (window as unknown as { layoutShifts: number[] }).layoutShifts = shifts;
    });
    // Hold every image back so that the page is laid out before any of them arrives.
    await page.route('**/dev/lot/media/**', async (route) => {
      await new Promise((resolve) => setTimeout(resolve, 400));
      await route.continue();
    });

    await visit(PREVIEW);
    const arrived = (image: Locator) =>
      image.evaluate((element: HTMLImageElement) => element.complete && element.naturalWidth > 0);
    await expect.poll(() => arrived(carousel(page).locator('img').first())).toBe(true);
    await page.evaluate(() => document.getElementById('condition')?.scrollIntoView());
    await expect.poll(() => arrived(viewer(page).locator('img'))).toBe(true);

    const total = await page.evaluate(() =>
      (window as unknown as { layoutShifts: number[] }).layoutShifts.reduce((a, b) => a + b, 0),
    );
    expect(total).toBeLessThan(0.01);
  });
});

test.describe('layout', () => {
  test('gives the gallery eight columns and pins the bidding panel in four', async ({
    page,
    visit,
    isMobile,
  }) => {
    test.skip(isMobile, 'The two-column layout starts at 1024px');
    await visit(PREVIEW);

    const gallery = await box(page.getByRole('region', { name: 'Photographs' }));
    const bidding = page.getByRole('complementary', { name: 'Bidding' }).locator('> div');
    const panel = await box(bidding);
    // Eight columns and seven gutters beside four columns and three gutters.
    expect(gallery.width / panel.width).toBeGreaterThan(1.95);
    expect(gallery.width / panel.width).toBeLessThan(2.2);
    expect(panel.x).toBeGreaterThan(gallery.x + gallery.width);
    expect(Math.abs(panel.y - gallery.y)).toBeLessThan(1);

    // Far down the page the panel is still in view, below the pinned notice.
    await page.evaluate(() => document.getElementById('history')?.scrollIntoView());
    const pinned = await box(bidding);
    const chrome = await pinnedBelow(page, pinned.x + pinned.width / 2);
    expect(pinned.y).toBeGreaterThanOrEqual(chrome - 1);
    expect(pinned.y).toBeLessThan(200);
  });

  test('is one column on a small screen, with a bar that covers neither content nor footer', async ({
    page,
    visit,
    isMobile,
  }) => {
    test.skip(!isMobile, 'The single column is for small screens');
    await visit(PREVIEW);
    const viewport = page.viewportSize()!;

    const gallery = await box(page.getByRole('region', { name: 'Photographs' }));
    const panel = await box(page.getByRole('complementary', { name: 'Bidding' }));
    expect(panel.y).toBeGreaterThan(gallery.y + gallery.height - 1);
    expect(Math.abs(panel.width - gallery.width)).toBeLessThan(1);

    // While the page scrolls the bar sits on the bottom edge.
    const bar = page
      .getByText(/^Bid bar placeholder/)
      .locator('xpath=ancestor-or-self::div[contains(@class, "sticky")][1]');
    const atTop = await box(bar);
    expect(Math.abs(atTop.y + atTop.height - viewport.height)).toBeLessThan(1);

    // At the end of the page it has come to rest above the footer.
    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
    const footer = await box(page.getByRole('contentinfo'));
    const atEnd = await box(bar);
    expect(atEnd.y + atEnd.height).toBeLessThanOrEqual(footer.y + 1);

    // The last control of the page is not under it.
    await page.getByRole('button', { name: 'Send question' }).scrollIntoViewIfNeeded();
    const send = await box(page.getByRole('button', { name: 'Send question' }));
    const resting = await box(bar);
    expect(send.y + send.height).toBeLessThanOrEqual(resting.y + 1);
  });

  test('jumps to a section from the keyboard without hiding it under the pinned bars', async ({
    page,
    visit,
    isMobile,
  }) => {
    test.skip(isMobile, 'Keyboard navigation is a desktop concern');
    await visit(PREVIEW);

    const link = sectionNav(page).getByRole('link', { name: 'Specification' });
    await link.focus();
    await expect(link).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/#specification$/);

    const heading = page.getByRole('heading', { level: 2, name: 'Specification' });
    await expect(heading).toBeInViewport();
    const title = await box(heading);
    const chrome = await pinnedBelow(page, title.x + 10);
    // The navigation itself is pinned here, under the notice.
    expect(chrome).toBeGreaterThan(40);
    expect(title.y).toBeGreaterThanOrEqual(chrome);
    await expect(link).toHaveAttribute('aria-current', 'location');

    // The next press of the tab key continues from the section that was jumped to, not
    // from the navigation: focus lands on something after the section's heading.
    await page.keyboard.press('Tab');
    const position = await heading.evaluate((title) => {
      const focused = document.activeElement;
      const follows =
        focused !== null &&
        Boolean(title.compareDocumentPosition(focused) & Node.DOCUMENT_POSITION_FOLLOWING);
      return { follows, inNavigation: Boolean(focused?.closest('nav')) };
    });
    expect(position).toEqual({ follows: true, inNavigation: false });

    // Every link works the same way.
    for (const name of [
      'Condition',
      'History',
      'Seller',
      'Verification',
      'Collection',
      'Questions',
    ]) {
      const item = sectionNav(page).getByRole('link', { name, exact: true });
      await item.focus();
      await page.keyboard.press('Enter');
      const target = page.locator(new URL(page.url()).hash);
      const top = (await box(target)).y;
      expect(top, name).toBeGreaterThanOrEqual((await pinnedBelow(page, 100)) - 1);
      expect(top, name).toBeLessThan(260);
    }
  });

  test('marks nothing in the navigation above the first section, after any jump', async ({
    page,
    visit,
  }) => {
    await visit(PREVIEW);
    const marked = sectionNav(page).locator('[aria-current]');
    await expect(marked).toHaveCount(0);

    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
    await expect(marked).toHaveText('Questions');
    await page.evaluate(() => window.scrollTo(0, 0));
    await expect(marked).toHaveCount(0);
  });
});

test.describe('gallery', () => {
  test('loads the cover first, the rest lazily, and every image with its dimensions', async ({
    page,
    visit,
  }) => {
    await visit(PREVIEW);

    const images = await page
      .getByRole('region', { name: 'Photographs' })
      .locator('img')
      .evaluateAll((elements: HTMLImageElement[]) =>
        elements.map((image) => ({
          alt: image.alt,
          width: image.getAttribute('width'),
          height: image.getAttribute('height'),
          loading: image.loading,
          priority: image.getAttribute('fetchpriority'),
          sizes: image.sizes,
          renditions: new Set(image.srcset.split(', ').map((entry) => entry.split(' ')[0])).size,
        })),
      );
    expect(images.length).toBeGreaterThanOrEqual(20 + 6);
    for (const image of images) {
      expect(image.alt).not.toBe('');
      expect(image.width).toBe('1600');
      expect(image.height).toBe('1200');
      expect(image.sizes).not.toBe('');
      expect(image.renditions).toBeGreaterThan(1);
    }
    expect(images[0]).toMatchObject({ loading: 'eager', priority: 'high' });
    for (const image of images.slice(1)) expect(image.loading).toBe('lazy');

    // The cover has arrived; a photograph far along the track has not been fetched.
    const loaded = (index: number) =>
      carousel(page)
        .locator('img')
        .nth(index)
        .evaluate((image: HTMLImageElement) => image.complete && image.naturalWidth > 0);
    await expect.poll(() => loaded(0)).toBe(true);
    expect(await loaded(12)).toBe(false);
  });

  test('labels the demo images as illustrative, on the picture and beside it', async ({
    page,
    visit,
  }) => {
    await visit(PREVIEW);
    const gallery = page.getByRole('region', { name: 'Photographs' });

    await expect(carousel(page).getByText('Illustrative demo image').first()).toBeVisible();
    await expect(
      gallery.getByText(/^Illustrative demo image\. It shows a similar vehicle/),
    ).toBeVisible();
    await expect(gallery.locator('[data-illustrative-statement]')).toHaveText(
      /^Illustrative demo images\s*All 20 images of this lot are illustrations, not photographs of the car\.$/,
    );
    await expect(gallery.getByText(/Illustration: .+ demo illustration\./)).toBeVisible();
  });

  test('steps with the buttons and switches groups with the tabs', async ({ page, visit }) => {
    await visit(PREVIEW);
    await expect(galleryCount(page)).toHaveText('1 of 20');
    await expect(page.getByRole('tab')).toHaveText([
      /^Exterior\s*6/,
      /^Interior\s*5/,
      /^Mechanical\s*2/,
      /^Documents\s*1/,
      /^Faults\s*6/,
    ]);

    const before = await box(carousel(page));
    await page.getByRole('button', { name: 'Next photograph' }).click();
    await expect(galleryCount(page)).toHaveText('2 of 20');
    await expect(
      page.getByText('Front and left side, two elevations (illustration)'),
    ).toBeVisible();

    await page.getByRole('tab', { name: /Faults/ }).click();
    await expect(galleryCount(page)).toHaveText('15 of 20');
    await expect(
      page.getByRole('listbox', { name: 'Faults photographs' }).getByRole('option'),
    ).toHaveCount(6);
    await expect(carousel(page).getByRole('img')).toHaveAttribute('alt', /front bumper, lower lip/);

    // The frame is the same size for every photograph.
    const after = await box(carousel(page));
    expect(after.width).toBe(before.width);
    expect(after.height).toBe(before.height);
  });

  test('is operated from the keyboard without moving the page', async ({
    page,
    visit,
    isMobile,
  }) => {
    test.skip(isMobile, 'Keyboard navigation is a desktop concern');
    await page.setViewportSize({ width: 1024, height: 900 });
    await visit(`${PREVIEW}?variant=long-text`);
    await page.getByRole('tab', { name: /Faults/ }).click();
    const list = page.getByRole('listbox', { name: 'Faults photographs' });
    const selected = list.getByRole('option', { selected: true });

    await list.getByRole('option').first().focus();
    const scrollBefore = await page.evaluate(() => window.scrollY);

    await page.keyboard.press('ArrowRight');
    await expect(selected).toHaveAccessibleName(/^Photograph 16 of 20/);
    await expect(selected).toBeFocused();
    await expect(galleryCount(page)).toHaveText('16 of 20');

    await page.keyboard.press('End');
    await expect(selected).toHaveAccessibleName(/^Photograph 20 of 20/);
    await expect(selected).toBeFocused();
    // The row scrolled sideways to show it.
    const row = await box(list);
    const thumbnail = await box(selected);
    expect(thumbnail.x).toBeGreaterThanOrEqual(row.x - 1);
    expect(thumbnail.x + thumbnail.width).toBeLessThanOrEqual(row.x + row.width + 1);

    await page.keyboard.press('Home');
    await expect(selected).toHaveAccessibleName(/^Photograph 15 of 20/);
    await page.keyboard.press('ArrowLeft');
    await expect(selected).toHaveAccessibleName(/^Photograph 15 of 20/);

    // None of that scrolled the page; the vertical arrows still do.
    expect(await page.evaluate(() => window.scrollY)).toBe(scrollBefore);
    await page.keyboard.press('ArrowDown');
    await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(scrollBefore);

    // The photograph itself is a stop in the tab order and steps with the arrows.
    await carousel(page).focus();
    await page.keyboard.press('ArrowLeft');
    await expect(galleryCount(page)).toHaveText('14 of 20');
  });

  test('is swiped on a touch screen, with the position kept up to date', async ({
    page,
    visit,
    isMobile,
  }) => {
    test.skip(!isMobile, 'Swiping is for touch screens');
    await visit(PREVIEW);
    const track = carousel(page);

    expect(
      await track.evaluate((element) => {
        const style = getComputedStyle(element);
        return [style.overflowX, style.scrollSnapType];
      }),
    ).toEqual(['auto', 'x mandatory']);

    // A swipe is native scrolling: move the track by one photograph, then by several.
    await track.evaluate((element) =>
      element.scrollTo({ left: element.clientWidth, behavior: 'instant' }),
    );
    await expect(galleryCount(page)).toHaveText('2 of 20');
    await expect(page.getByRole('option', { selected: true })).toHaveAccessibleName(
      /^Photograph 2 of 20/,
    );

    await track.evaluate((element) =>
      element.scrollTo({ left: element.clientWidth * 6, behavior: 'instant' }),
    );
    await expect(galleryCount(page)).toHaveText('7 of 20');
    await expect(page.getByRole('tab', { name: /Interior/ })).toHaveAttribute(
      'aria-selected',
      'true',
    );

    // The buttons move the same track.
    await page.getByRole('button', { name: 'Previous photograph' }).click();
    await expect(galleryCount(page)).toHaveText('6 of 20');
    await expect
      .poll(() => track.evaluate((element) => Math.round(element.scrollLeft / element.clientWidth)))
      .toBe(5);
  });

  test('shows a photograph full screen and gives focus back afterwards', async ({
    page,
    visit,
    expectAccessible,
    isMobile,
  }) => {
    await visit(PREVIEW);
    const opener = page.getByRole('button', { name: 'Full screen' });
    await opener.click();

    const dialog = page.getByRole('dialog', { name: 'Photographs of 2022 Honda Civic RS' });
    await expect(dialog).toBeVisible();
    await expect(dialog).toBeFocused();
    const size = await box(dialog);
    const viewport = page.viewportSize()!;
    expect(size.width).toBe(viewport.width);
    expect(size.height).toBe(viewport.height);
    await expect(dialog.getByRole('button', { name: 'Close full screen' })).toBeVisible();
    await expect(dialog.getByText('1 of 20', { exact: true })).toBeVisible();
    await expect(
      dialog.getByText(/^Illustrative demo image\. It shows a similar vehicle/),
    ).toBeVisible();
    await expectAccessible();

    await dialog.getByRole('button', { name: 'Next photograph' }).click();
    await expect(dialog.getByText('2 of 20', { exact: true })).toBeVisible();
    if (!isMobile) {
      await page.keyboard.press('ArrowRight');
      await expect(dialog.getByText('3 of 20', { exact: true })).toBeVisible();
      await page.keyboard.press('ArrowLeft');
      await expect(dialog.getByText('2 of 20', { exact: true })).toBeVisible();
    }

    await page.keyboard.press('Escape');
    await expect(dialog).toBeHidden();
    await expect(opener).toBeFocused();
    // The gallery followed the dialog.
    await expect(galleryCount(page)).toHaveText('2 of 20');
  });

  test('zooms to actual size, where the photograph is moved by keys, by scrolling and by dragging', async ({
    page,
    visit,
    expectAccessible,
    isMobile,
  }) => {
    await visit(PREVIEW);
    await page.getByRole('button', { name: 'Full screen' }).click();
    const dialog = page.getByRole('dialog');
    const toggle = dialog.getByRole('button', { name: 'Actual size' });
    const fitted = dialog.getByRole('group', { name: 'Photograph fitted to the screen' });

    // Fitted: the whole photograph is inside the space, undistorted.
    await expect(toggle).toHaveAttribute('aria-pressed', 'false');
    const space = await box(fitted);
    const picture = await box(fitted.getByRole('img'));
    expect(picture.width).toBeLessThanOrEqual(space.width + 1);
    expect(picture.height).toBeLessThanOrEqual(space.height + 1);
    expect(picture.width / picture.height).toBeCloseTo(4 / 3, 1);

    await toggle.click();
    await expect(toggle).toHaveAttribute('aria-pressed', 'true');
    const actual = dialog.getByRole('group', { name: /^Photograph at actual size/ });
    const full = await box(actual.getByRole('img'));
    expect(Math.round(full.width)).toBe(1600);
    expect(Math.round(full.height)).toBe(1200);
    await expectAccessible();

    const offset = () => actual.evaluate((element) => [element.scrollLeft, element.scrollTop]);
    const [left, top] = await offset();
    // It opens on the middle of the photograph.
    expect(left).toBeGreaterThan(0);

    if (!isMobile) {
      await page.keyboard.press('ArrowRight');
      await page.keyboard.press('ArrowDown');
      await expect.poll(async () => (await offset())[0]).toBeGreaterThan(left!);
      await expect.poll(async () => (await offset())[1]).toBeGreaterThan(top!);
      // The arrows moved the photograph, not the gallery.
      await expect(dialog.getByText('1 of 20', { exact: true })).toBeVisible();

      // Dragging the photograph to the right and down brings what is left and above into view.
      const [beforeDragLeft, beforeDragTop] = await offset();
      const area = await box(actual);
      await page.mouse.move(area.x + area.width / 2, area.y + area.height / 2);
      await page.mouse.down();
      await page.mouse.move(area.x + area.width / 2 + 120, area.y + area.height / 2 + 80, {
        steps: 6,
      });
      await page.mouse.up();
      const [afterDragLeft, afterDragTop] = await offset();
      expect(afterDragLeft).toBe(beforeDragLeft! - 120);
      expect(afterDragTop).toBe(beforeDragTop! - 80);
      // Letting go after a drag does not count as a click: the view stays zoomed.
      await expect(toggle).toHaveAttribute('aria-pressed', 'true');
    }

    // Scrolling moves it too, natively.
    await actual.evaluate((element) =>
      element.scrollBy({ left: -60, top: -40, behavior: 'instant' }),
    );
    const [scrolledLeft] = await offset();
    expect(scrolledLeft).toBeLessThan((await box(actual)).width + 1600);

    await toggle.click();
    await expect(toggle).toHaveAttribute('aria-pressed', 'false');
    await expect(fitted).toBeVisible();
  });

  test('says so when a lot has no photographs', async ({ page, visit }) => {
    await visit(`${PREVIEW}?variant=no-photographs`);

    await expect(page.getByRole('heading', { name: 'No photographs' })).toBeVisible();
    await expect(page.locator('main img')).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Full screen' })).toHaveCount(0);
  });

  test('shows a fallback tile, of the same size, when a file fails to load', async ({
    page,
    visit,
  }) => {
    await page.route('**/dev/lot/media/lot-024/01-cover.jpg*', (route) => route.abort());
    await visit(PREVIEW);

    const tile = carousel(page).getByRole('img', { name: 'Photograph not available' });
    await expect(tile).toBeVisible();
    await expect(carousel(page).getByText('Photograph not available')).toBeVisible();
    const frame = await box(carousel(page));
    expect(frame.width / frame.height).toBeCloseTo(4 / 3, 2);
    const fallback = await box(tile);
    expect(Math.round(fallback.width)).toBe(Math.round(frame.width));
    expect(Math.round(fallback.height)).toBe(Math.round(frame.height));
  });
});

test.describe('Condition index', () => {
  test('opens on a wider photograph with numbered markers placed on it', async ({
    page,
    visit,
  }) => {
    await visit(PREVIEW);

    await expect(viewer(page)).toHaveAccessibleName('Wider view');
    await expect(findings(page).getByRole('link')).toHaveCount(7);
    const markers = viewer(page).getByRole('link');
    await expect(markers).toHaveText(['01', '02']);

    // Each marker sits at its fraction of the photograph, and is a target of 44px.
    const picture = await box(viewer(page).getByRole('img'));
    const first = await box(markers.first());
    expect(first.x + first.width / 2).toBeCloseTo(picture.x + picture.width * 0.5708, 0);
    expect(first.y + first.height / 2).toBeCloseTo(picture.y + picture.height * 0.6431, 0);
    expect(first.width).toBeGreaterThanOrEqual(44);
    expect(first.height).toBeGreaterThanOrEqual(44);

    // A marker is a still number in ink on a light edge: nothing about it animates.
    const style = await markers
      .first()
      .locator('span')
      .evaluate((element) => {
        const computed = getComputedStyle(element);
        return {
          animation: computed.animationName,
          ink: computed.backgroundColor,
          number: computed.color,
          edge: computed.borderTopColor,
        };
      });
    expect(style).toEqual({
      animation: 'none',
      ink: 'rgb(24, 33, 31)',
      number: 'rgb(248, 248, 245)',
      edge: 'rgb(255, 255, 255)',
    });
  });

  test('shows the exact close-up of a chosen finding and a way back to the wider view', async ({
    page,
    visit,
  }) => {
    await visit(PREVIEW);
    const frameBefore = await box(viewer(page).locator('.aspect-4\\/3'));

    await findings(page)
      .getByRole('link', { name: /^03 · Left rear door · Paint scratch/ })
      .click();

    await expect(viewer(page)).toHaveAccessibleName(
      'Close-up of finding 03 · Left rear door · Paint scratch',
    );
    await expect(page).toHaveURL(/#finding-03$/);
    const closeup = viewer(page).getByRole('img');
    await expect(closeup).toHaveAttribute('alt', /Area: left rear door\. Finding: paint scratch\./);
    await expect
      .poll(() => closeup.evaluate((image: HTMLImageElement) => image.currentSrc))
      .toContain('17-fault-03-left-rear-door.jpg');
    await expect(
      viewer(page).getByText('About 12 cm, through the clear coat, not to metal.'),
    ).toBeVisible();
    await expect(viewer(page).getByText('Independent inspection')).toBeVisible();
    await expect(viewer(page).getByRole('link')).toHaveCount(0);
    await expect(viewer(page)).toBeInViewport();
    // The frame did not change size, so nothing under it moved.
    expect(await box(viewer(page).locator('.aspect-4\\/3'))).toMatchObject({
      width: frameBefore.width,
      height: frameBefore.height,
    });

    await page.getByRole('button', { name: 'Back to wider view' }).click();

    await expect(viewer(page)).toHaveAccessibleName('Wider view, finding 03 picked out');
    await expect(viewer(page).getByRole('img')).toHaveAttribute(
      'alt',
      /^Illustration: left side of/,
    );
    const marker = viewer(page).getByRole('link', { name: /^Finding 03 / });
    await expect(marker).toHaveAttribute('aria-current', 'true');
    await expect(marker).toBeFocused();
    await expect(page).not.toHaveURL(/#finding/);
  });

  test('keeps the selection in the address, across a reload and for a link', async ({
    page,
    visit,
  }) => {
    await visit(PREVIEW);
    await findings(page).getByRole('link', { name: /^05 / }).click();
    await expect(page).toHaveURL(/#finding-05$/);

    await page.reload();
    await page.locator('html[data-hydrated="true"]').waitFor({ state: 'attached' });
    await expect(viewer(page)).toHaveAccessibleName(
      /^Close-up of finding 05 · Driver's seat bolster/,
    );
    await expect(viewer(page)).toBeInViewport();

    // A link to another finding, followed in the same tab.
    await page.goto(`${PREVIEW}#finding-06`);
    await expect(viewer(page)).toHaveAccessibleName(/^Close-up of finding 06 /);

    // Choosing findings does not pile up history: one step back leaves the preview state.
    await visit(`${PREVIEW}?variant=no-inspection`);
    await findings(page).getByRole('link', { name: /^02 / }).click();
    await page.getByRole('button', { name: 'Next finding' }).click();
    await expect(page).toHaveURL(/#finding-03$/);
    await page.goBack();
    await expect(page).not.toHaveURL(/variant=no-inspection/);
  });

  test('steps through the findings and goes round at both ends', async ({ page, visit }) => {
    await visit(`${PREVIEW}#finding-07`);
    await expect(viewer(page)).toHaveAccessibleName(/^Close-up of finding 07 /);

    await page.getByRole('button', { name: 'Next finding' }).click();
    await expect(page).toHaveURL(/#finding-01$/);
    await expect(viewer(page)).toHaveAccessibleName(/^Close-up of finding 01 /);

    await page.getByRole('button', { name: 'Previous finding' }).click();
    await expect(page).toHaveURL(/#finding-07$/);
    await page.getByRole('button', { name: 'Previous finding' }).click();
    await expect(page).toHaveURL(/#finding-06$/);
  });

  test('labels missing evidence and shows no picture in its place', async ({
    page,
    visit,
    expectAccessible,
  }) => {
    await visit(`${PREVIEW}?variant=no-evidence#finding-07`);

    await expect(viewer(page)).toHaveAccessibleName(
      'Close-up of finding 07 · Boot · Tool kit incomplete',
    );
    await expect(viewer(page).locator('img')).toHaveCount(0);
    await expect(viewer(page).getByText('No photograph provided').first()).toBeVisible();
    await expect(viewer(page).getByText(/No other picture is shown in its place/)).toBeVisible();
    await expect(findings(page).getByRole('link', { name: /^07 / })).toContainText(
      'No photograph provided',
    );
    await expectAccessible();

    // A finding with no marker and no photograph is still in the list and can be opened.
    const unmarked = findings(page).getByRole('link', { name: /^08 · Second key/ });
    await expect(unmarked).toBeVisible();
    await unmarked.click();
    await expect(page).toHaveURL(/#finding-08$/);
    await expect(viewer(page).locator('img')).toHaveCount(0);
    await page.getByRole('button', { name: 'Back to wider view' }).click();
    await expect(
      viewer(page).getByText('This finding is not marked on a photograph.'),
    ).toBeVisible();
  });

  test('is operated from the keyboard, with a visible focus ring on the markers', async ({
    page,
    visit,
    isMobile,
  }) => {
    test.skip(isMobile, 'Keyboard navigation is a desktop concern');
    await visit(PREVIEW);

    const marker = viewer(page).getByRole('link', { name: /^Finding 02 / });
    await page.getByRole('button', { name: 'Previous finding' }).focus();
    await page.keyboard.press('Shift+Tab');
    await expect(marker).toBeFocused();
    const ring = () =>
      marker.locator('span').evaluate((element) => {
        const style = getComputedStyle(element);
        return { style: style.outlineStyle, width: style.outlineWidth, color: style.outlineColor };
      });
    // The ring is the system's own: 2px, in the focus colour, once its fade has ended.
    await expect.poll(ring).toEqual({ style: 'solid', width: '2px', color: 'rgb(19, 76, 63)' });

    await page.keyboard.press('Enter');
    await expect(viewer(page)).toHaveAccessibleName(/^Close-up of finding 02 /);
    await expect(viewer(page)).toBeFocused();

    // The way back is the next stop.
    await page.keyboard.press('Tab');
    await expect(page.getByRole('button', { name: 'Back to wider view' })).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(viewer(page).getByRole('link', { name: /^Finding 02 / })).toBeFocused();
  });

  test('stacks on a small screen and brings the close-up into view when a finding is chosen', async ({
    page,
    visit,
    isMobile,
  }) => {
    test.skip(!isMobile, 'The stacked layout is for small screens');
    await visit(PREVIEW);

    const picture = await box(viewer(page).locator('.aspect-4\\/3'));
    const list = await box(findings(page));
    expect(list.y).toBeGreaterThan(picture.y + picture.height);

    // From the list, far below the picture, one tap shows the close-up.
    const entry = findings(page).getByRole('link', { name: /^06 / });
    await entry.scrollIntoViewIfNeeded();
    await entry.tap();
    await expect(viewer(page)).toHaveAccessibleName(/^Close-up of finding 06 /);
    const frame = viewer(page).locator('.aspect-4\\/3');
    await expect(frame).toBeInViewport({ ratio: 1 });
    // Not under the pinned notice.
    expect((await box(frame)).y).toBeGreaterThanOrEqual(await pinnedBelow(page, 100));

    // The controls are directly under the picture, within reach of a thumb.
    const back = page.getByRole('button', { name: 'Back to wider view' });
    await expect(back).toBeInViewport();
    const control = await box(back);
    expect(control.height).toBeGreaterThanOrEqual(44);
    expect(control.y - ((await box(frame)).y + (await box(frame)).height)).toBeLessThan(40);
    for (const name of ['Previous finding', 'Next finding']) {
      const button = await box(page.getByRole('button', { name }));
      expect(button.width).toBeGreaterThanOrEqual(44);
      expect(button.height).toBeGreaterThanOrEqual(44);
    }
  });

  test('is accessible with a close-up open', async ({ visit, expectAccessible }) => {
    await visit(`${PREVIEW}#finding-03`);
    await expectAccessible();
  });
});

test.describe('content sections', () => {
  test('explain each verification label when it is opened', async ({
    page,
    visit,
    expectAccessible,
  }) => {
    await visit(PREVIEW);
    const label = page.getByRole('button', { name: /^Independent inspection/ });
    await expect(label).toHaveAttribute('aria-expanded', 'false');

    await label.click();

    await expect(label).toHaveAttribute('aria-expanded', 'true');
    const panel = page.getByRole('region', { name: /^Independent inspection/ });
    await expect(panel.getByText('What it covers')).toBeVisible();
    await expect(panel.getByText(/A third-party inspector examined the vehicle/)).toBeVisible();
    await expect(panel.getByText(/It is not a warranty\./)).toBeVisible();

    await page.getByRole('button', { name: /^Registration record checked/ }).click();
    await expect(
      page.getByText('This check was not done, so nothing it would cover has been confirmed.'),
    ).toBeVisible();
    await expectAccessible();
  });

  test('print "Unknown" for missing facts and never an empty cell', async ({ page, visit }) => {
    await visit(`${PREVIEW}?variant=missing-facts`);

    const cells = await page.locator('main dd, main td').allInnerTexts();
    expect(cells.length).toBeGreaterThan(20);
    for (const cell of cells) expect(cell.trim()).not.toBe('');
    expect(cells.filter((cell) => cell.trim().startsWith('Unknown')).length).toBe(16);
  });

  test('tell seller statements from independent inspections at a glance', async ({
    page,
    visit,
  }) => {
    await visit(PREVIEW);

    const look = (kind: string) =>
      page.locator(`[data-source="${kind}"]`).evaluateAll((labels) =>
        labels.map((label) => {
          const style = getComputedStyle(label);
          return [label.textContent, style.backgroundColor, style.borderTopWidth, style.color].join(
            '|',
          );
        }),
      );
    const seller = new Set(await look('seller_statement'));
    const inspection = new Set(await look('independent_inspection'));
    // One look each, wherever the label appears, and not the same look.
    expect([...seller]).toEqual(['Seller statement|rgba(0, 0, 0, 0)|1px|rgb(24, 33, 31)']);
    expect([...inspection]).toEqual([
      'Independent inspection|rgb(231, 239, 235)|0px|rgb(19, 76, 63)',
    ]);
  });

  test('take a viewing request through its dialog', async ({ page, visit, expectAccessible }) => {
    await visit(PREVIEW);
    const trigger = page.getByRole('button', { name: 'Request a viewing' });
    await trigger.click();
    const dialog = page.getByRole('dialog', { name: 'Request a viewing' });
    await expect(dialog).toBeVisible();
    await expectAccessible();

    await dialog.getByRole('button', { name: 'Send request' }).click();
    await expect(dialog.getByRole('alert')).toContainText('Say when you could come to see the car');
    await expectAccessible();

    await dialog.getByRole('textbox', { name: 'When could you come?' }).fill('Saturday morning');
    await dialog.getByRole('button', { name: 'Send request' }).click();
    await expect(dialog).toBeHidden();
    await expect(page.getByRole('status').filter({ hasText: 'Viewing requested' })).toContainText(
      'It is a request, not a booking',
    );
    await expect(trigger).toHaveCount(0);
  });

  test('send a question to moderation and show what the API refuses', async ({ page, visit }) => {
    await visit(PREVIEW);
    const question = page.getByRole('textbox', { name: 'Your question' });
    const published = page.locator('#questions ol > li');
    await expect(published).toHaveCount(4);

    await question.fill('Call me on 03001234567 about the car');
    await page.getByRole('button', { name: 'Send question' }).click();
    await expect(page.locator('#questions').getByRole('alert')).toContainText(
      'Remove the phone number, email address or link',
    );

    await question.fill('Is the spare wheel the original one?');
    await page.getByRole('button', { name: 'Send question' }).click();
    await expect(
      page.getByRole('status').filter({ hasText: 'Question sent for review' }),
    ).toBeVisible();
    // Nothing is published by the browser.
    await expect(published).toHaveCount(4);
  });
});

test.describe('with reduced motion', () => {
  test.use({ reducedMotion: 'reduce' });

  test('changes photographs and opens overlays without animation', async ({ page, visit }) => {
    await visit(PREVIEW);
    const track = carousel(page);

    expect(await track.evaluate((element) => getComputedStyle(element).scrollBehavior)).toBe(
      'auto',
    );
    await page.getByRole('button', { name: 'Next photograph' }).click();
    // No glide: the track is on the next photograph at once.
    expect(await track.evaluate((element) => element.scrollLeft / element.clientWidth)).toBe(1);

    await page.getByRole('button', { name: 'Full screen' }).click();
    const dialog = page.getByRole('dialog');
    await expect(dialog).toBeVisible();
    const seconds = (value: string) =>
      Math.max(
        ...value
          .split(',')
          .map((part) => (part.includes('ms') ? parseFloat(part) / 1000 : parseFloat(part))),
      );
    expect(
      seconds(await dialog.evaluate((element) => getComputedStyle(element).animationDuration)),
    ).toBeLessThan(0.001);
    await page.keyboard.press('Escape');
    await expect(dialog).toBeHidden();

    const marker = viewer(page).getByRole('link').first().locator('span');
    expect(
      seconds(await marker.evaluate((element) => getComputedStyle(element).transitionDuration)),
    ).toBeLessThan(0.001);

    await page.getByRole('button', { name: /^Seller identity checked/ }).click();
    const panel = page.getByRole('region', { name: /^Seller identity checked/ });
    await expect(panel).toBeVisible();
    expect(
      seconds(await panel.evaluate((element) => getComputedStyle(element).animationDuration)),
    ).toBeLessThan(0.001);
  });
});
