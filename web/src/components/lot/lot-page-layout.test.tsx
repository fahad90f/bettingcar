import { act, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { LotPageLayout } from './lot-page-layout';
import { LotSection } from './lot-section';

const sections = [
  { id: 'condition', label: 'Condition' },
  { id: 'specification', label: 'Specification' },
  { id: 'questions', label: 'Questions' },
];

function renderLayout(bottomBar: boolean = true) {
  return render(
    <LotPageLayout
      header={<h1>2022 Honda Civic RS</h1>}
      gallery={<div data-testid="gallery">Gallery</div>}
      bidding={<div data-testid="bidding">Bidding panel</div>}
      bottomBar={bottomBar ? <div data-testid="bar">Bid bar</div> : undefined}
      sections={sections}
    >
      <LotSection id="condition" title="Condition index">
        <p>Findings</p>
      </LotSection>
      <LotSection id="specification" title="Specification">
        <p>Facts</p>
      </LotSection>
      <LotSection id="questions" title="Questions">
        <p>Answers</p>
      </LotSection>
    </LotPageLayout>,
  );
}

afterEach(() => {
  document.querySelector('[data-sticky-chrome]')?.remove();
});

describe('LotPageLayout', () => {
  it('puts the photographs first, then the bidding panel, then the navigation and the content', () => {
    const { container } = renderLayout();

    const order = [...container.querySelectorAll('[data-testid], nav, section')].map(
      (element) => element.getAttribute('data-testid') ?? element.id ?? element.tagName,
    );
    // The order a narrow screen, a keyboard and a screen reader all follow.
    expect(order).toEqual([
      'gallery',
      'bidding',
      '',
      'condition',
      'specification',
      'questions',
      'bar',
    ]);
  });

  it('gives the photographs and content eight columns and the bidding panel four', () => {
    renderLayout();

    expect(screen.getByTestId('gallery').parentElement).toHaveClass('col-span-12', 'lg:col-span-8');
    const aside = screen.getByRole('complementary', { name: 'Bidding' });
    expect(aside).toHaveClass('col-span-12', 'lg:col-span-4', 'lg:col-start-9', 'lg:row-span-2');
    expect(aside).toContainElement(screen.getByTestId('bidding'));
    // The panel is pinned from 1024px and is in normal flow below that.
    expect(screen.getByTestId('bidding').parentElement).toHaveClass('lg:sticky');
    expect(
      screen.getByRole('region', { name: 'Condition index' }).closest('.lg\\:col-span-8'),
    ).not.toBeNull();
  });

  it('keeps room for a bottom bar on a small screen, at the end of the page', () => {
    const { container } = renderLayout();

    const bar = screen.getByTestId('bar').closest('.sticky');
    expect(bar).toHaveClass('bottom-0', 'lg:hidden');
    // In the flow, after everything else: it comes to rest there and covers nothing.
    expect(container.firstElementChild?.lastElementChild).toBe(bar);
  });

  it('has no bar when there is nothing to put in it', () => {
    const { container } = renderLayout(false);
    expect(container.querySelector('.bottom-0')).toBeNull();
  });

  describe('the section navigation', () => {
    const nav = () => screen.getByRole('navigation', { name: 'Sections of this lot' });

    it('links to every section with an ordinary in-page link', () => {
      renderLayout();

      const links = within(nav()).getAllByRole('link');
      expect(links.map((link) => [link.textContent, link.getAttribute('href')])).toEqual([
        ['Condition', '#condition'],
        ['Specification', '#specification'],
        ['Questions', '#questions'],
      ]);
      // Each link has a target on the page, and nothing is marked before any is reached.
      for (const link of links) {
        expect(document.querySelector(link.getAttribute('href')!)).not.toBeNull();
        expect(link).not.toHaveAttribute('aria-current');
        expect(link.tabIndex).toBe(0);
      }
    });

    it('lands each section clear of the pinned bars', () => {
      renderLayout();
      for (const { id } of sections) {
        expect(document.getElementById(id)).toHaveClass('scroll-mt-6');
      }
    });

    it('marks the section being read', () => {
      let report: () => void = () => undefined;
      vi.stubGlobal(
        'IntersectionObserver',
        class {
          constructor(callback: () => void) {
            report = callback;
          }
          observe() {}
          disconnect() {}
        },
      );
      renderLayout();
      const top = (id: string, value: number) => {
        document.getElementById(id)!.getBoundingClientRect = () => ({ top: value }) as DOMRect;
      };

      // The condition section has passed the reading line; the others are further down.
      top('condition', -300);
      top('specification', 400);
      top('questions', 1900);
      act(() => report());
      expect(within(nav()).getByRole('link', { name: 'Condition' })).toHaveAttribute(
        'aria-current',
        'location',
      );

      top('specification', 120);
      act(() => report());
      expect(within(nav()).getByRole('link', { name: 'Specification' })).toHaveAttribute(
        'aria-current',
        'location',
      );
      expect(within(nav()).getByRole('link', { name: 'Condition' })).not.toHaveAttribute(
        'aria-current',
      );

      // Back above the first section: nothing is marked.
      top('condition', 900);
      top('specification', 1600);
      act(() => report());
      expect(within(nav()).queryByRole('link', { current: 'location' })).toBeNull();
    });

    it('publishes the height of the site’s pinned bar for everything pinned below it', () => {
      const chrome = document.createElement('div');
      chrome.setAttribute('data-sticky-chrome', '');
      Object.defineProperty(chrome, 'offsetHeight', { value: 32 });
      document.body.append(chrome);

      const { container } = renderLayout();

      const page = container.querySelector<HTMLElement>('[data-lot-page]');
      expect(page?.style.getPropertyValue('--sticky-chrome')).toBe('32px');
      expect(nav()).toHaveClass('lg:sticky', 'lg:top-(--sticky-chrome)');
    });

    it('publishes zero when the site pins nothing', () => {
      const { container } = renderLayout();
      const page = container.querySelector<HTMLElement>('[data-lot-page]');
      expect(page?.style.getPropertyValue('--sticky-chrome')).toBe('0px');
    });
  });
});

describe('LotSection', () => {
  it('is a labelled region with a heading of the level asked for', () => {
    render(
      <LotSection id="history" title="History" lead="What the seller declared.">
        <LotSection title="Ownership" level={3} aside={<span>Seller statement</span>}>
          <p>Rows</p>
        </LotSection>
      </LotSection>,
    );

    const history = screen.getByRole('region', { name: 'History' });
    expect(history).toHaveAttribute('id', 'history');
    expect(within(history).getByRole('heading', { level: 2, name: 'History' })).toBeInTheDocument();
    expect(within(history).getByText('What the seller declared.')).toBeInTheDocument();
    const ownership = within(history).getByRole('region', { name: 'Ownership' });
    expect(within(ownership).getByRole('heading', { level: 3 })).toHaveTextContent('Ownership');
    expect(within(ownership).getByText('Seller statement')).toBeInTheDocument();
  });
});
