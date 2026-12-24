import { render, screen, within } from '@testing-library/react';
import { beforeEach, describe, expect, it } from 'vitest';
import { lotVariants, type LotVariantName } from '@/test/fixtures/lot-variants';
import { chassisAlwaysMasked, privacyFindings } from '@/test/privacy';
import LotPreviewPage from './page';

/*
 * The whole vehicle page, composed as the preview composes it, in every state the
 * fixtures describe. These are the rules that hold for the page as a whole.
 */

const variants = Object.keys(lotVariants) as LotVariantName[];

async function renderPreview(variant: LotVariantName, viewer?: string) {
  const page = await LotPreviewPage({
    searchParams: Promise.resolve({ variant, ...(viewer ? { viewer } : {}) }),
  });
  return render(page);
}

beforeEach(() => {
  window.history.replaceState(null, '', '/dev/lot');
});

describe.each(variants)('the lot page in the "%s" state', (variant) => {
  const { lot } = lotVariants[variant];

  it('has one h1, the name of the vehicle, and heading levels in order', async () => {
    const { container } = await renderPreview(variant);

    expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1);
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent(lot.title);

    const levels = [...container.querySelectorAll('h1, h2, h3, h4, h5, h6')].map((heading) =>
      Number(heading.tagName.slice(1)),
    );
    let previous = 0;
    for (const level of levels) {
      expect(level, `h${level} after h${previous}`).toBeLessThanOrEqual(previous + 1);
      previous = level;
    }
  });

  it('never leaves a fact blank', async () => {
    const { container } = await renderPreview(variant);

    const cells = [...container.querySelectorAll('dd, td')];
    expect(cells.length).toBeGreaterThan(20);
    for (const cell of cells) {
      const text = cell.textContent?.trim() ?? '';
      const label = cell.previousElementSibling?.textContent ?? cell.tagName;
      expect(text, `value of "${label}"`).not.toBe('');
      expect(text, `value of "${label}"`).not.toMatch(/^(-|–|—|n\/a|null|undefined|NaN)$/i);
    }
  });

  it('contains no reserve amount, no full chassis number and no contact details', async () => {
    const { container } = await renderPreview(variant);
    const html = container.innerHTML;

    expect(privacyFindings(html)).toEqual([]);
    expect(chassisAlwaysMasked(html, '204531')).toBe(true);
    expect(html).not.toMatch(/reserve/i);
  });

  it('gives every image a text alternative and its dimensions', async () => {
    const { container } = await renderPreview(variant);

    for (const image of container.querySelectorAll('img')) {
      expect(image.getAttribute('alt')).toBeTruthy();
      expect(Number(image.getAttribute('width'))).toBeGreaterThan(0);
      expect(Number(image.getAttribute('height'))).toBeGreaterThan(0);
    }
  });

  it('links its section navigation to sections that exist', async () => {
    const { container } = await renderPreview(variant);

    const links = within(
      screen.getByRole('navigation', { name: 'Sections of this lot' }),
    ).getAllByRole('link');
    expect(links).toHaveLength(7);
    for (const link of links) {
      expect(container.querySelector(link.getAttribute('href')!)).not.toBeNull();
    }
  });
});

describe('the lot page', () => {
  it('shows "Unknown" for every fact the lot does not have', async () => {
    const { container } = await renderPreview('missing-facts');

    const unknown = [...container.querySelectorAll('dd')].filter((cell) =>
      /^Unknown/.test(cell.textContent ?? ''),
    );
    // Nine specifications, four ownership facts, two of the inspection, and the viewing times.
    expect(unknown).toHaveLength(16);
    expect(
      screen.getByText(/The seller did not say whether the car has any faults/),
    ).toHaveTextContent(/^Unknown\./);
  });

  it('labels seller statements and inspection findings differently wherever they appear', async () => {
    const { container } = await renderPreview('complete');

    const labels = (kind: string) => [...container.querySelectorAll(`[data-source="${kind}"]`)];
    const seller = labels('seller_statement');
    const inspection = labels('independent_inspection');
    expect(seller.length).toBeGreaterThan(8);
    expect(inspection.length).toBeGreaterThan(4);

    // One look per source, the same everywhere on the page, and never the same for both.
    expect(new Set(seller.map((label) => label.className)).size).toBe(1);
    expect(new Set(inspection.map((label) => label.className)).size).toBe(1);
    expect(seller[0]?.className).not.toBe(inspection[0]?.className);
    for (const label of seller) expect(label).toHaveTextContent('Seller statement');
    for (const label of inspection) expect(label).toHaveTextContent('Independent inspection');
  });

  it('has no independent-inspection label when nobody inspected the car', async () => {
    const { container } = await renderPreview('no-inspection');

    expect(container.querySelector('[data-source="independent_inspection"]')).toBeNull();
    expect(
      within(screen.getByRole('region', { name: 'Inspection' })).getByText(
        'No independent inspection',
      ),
    ).toBeInTheDocument();
    expect(screen.getByText(/7 findings, all stated by the seller/)).toBeInTheDocument();
  });

  it('shows no image at all for a lot without photographs', async () => {
    const { container } = await renderPreview('no-photographs');

    expect(container.querySelector('img')).toBeNull();
    expect(screen.getByRole('heading', { name: 'No photographs' })).toBeInTheDocument();
    expect(screen.getAllByText('No photograph provided').length).toBeGreaterThanOrEqual(7);
  });

  it('labels the demo images as illustrative', async () => {
    const { container } = await renderPreview('complete');

    expect(container.querySelector('[data-illustrative-statement]')).not.toBeNull();
    expect(container.querySelectorAll('[data-illustrative-note]').length).toBeGreaterThanOrEqual(2);
  });

  it('shows the ask form only to a verified member', async () => {
    const verified = await renderPreview('complete');
    expect(screen.getByRole('textbox', { name: 'Your question' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Request a viewing' })).toBeInTheDocument();
    verified.unmount();

    const visitor = await renderPreview('complete', 'visitor');
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(screen.getByRole('link', { name: 'Sign in to ask a question' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Sign in to request a viewing' })).toBeInTheDocument();
    visitor.unmount();

    await renderPreview('complete', 'unverified');
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(screen.getAllByRole('link', { name: 'Verify your email address' })).toHaveLength(2);
  });

  it('falls back to the complete lot for a state it does not know', async () => {
    const page = await LotPreviewPage({ searchParams: Promise.resolve({ variant: 'nonsense' }) });
    render(page);
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('2022 Honda Civic RS');
  });
});
