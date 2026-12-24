import { act, fireEvent, render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { NavigationProgress } from './navigation-progress';
import { startsPageNavigation } from './navigation-progress.logic';

const address = vi.hoisted(() => ({ pathname: '/auctions', search: 'city=lahore' }));

vi.mock('next/navigation', () => ({
  usePathname: () => address.pathname,
  useSearchParams: () => new URLSearchParams(address.search),
}));

const plainClick = { button: 0, metaKey: false, ctrlKey: false, shiftKey: false, altKey: false };
const here = { origin: 'https://site.example', pathname: '/auctions', search: '?city=lahore' };

function anchor(attributes: Record<string, string>): HTMLAnchorElement {
  const element = document.createElement('a');
  for (const [name, value] of Object.entries(attributes)) element.setAttribute(name, value);
  return element;
}

describe('startsPageNavigation', () => {
  it('accepts a plain click on a link to another page of this site', () => {
    const lot = anchor({ href: 'https://site.example/lots/024-civic' });
    expect(startsPageNavigation(plainClick, lot, here)).toBe(true);
  });

  it('accepts the same page with another query, such as the next page of results', () => {
    const next = anchor({ href: 'https://site.example/auctions?city=lahore&page=2' });
    expect(startsPageNavigation(plainClick, next, here)).toBe(true);
  });

  it('ignores the current address and places on the current page', () => {
    const same = anchor({ href: 'https://site.example/auctions?city=lahore' });
    const place = anchor({ href: 'https://site.example/auctions?city=lahore#results' });
    expect(startsPageNavigation(plainClick, same, here)).toBe(false);
    expect(startsPageNavigation(plainClick, place, here)).toBe(false);
  });

  it('ignores clicks that open the link elsewhere', () => {
    const lot = anchor({ href: 'https://site.example/lots/024-civic' });
    expect(startsPageNavigation({ ...plainClick, metaKey: true }, lot, here)).toBe(false);
    expect(startsPageNavigation({ ...plainClick, ctrlKey: true }, lot, here)).toBe(false);
    expect(startsPageNavigation({ ...plainClick, shiftKey: true }, lot, here)).toBe(false);
    expect(startsPageNavigation({ ...plainClick, button: 1 }, lot, here)).toBe(false);
    const newTab = anchor({ href: 'https://site.example/lots/024-civic', target: '_blank' });
    expect(startsPageNavigation(plainClick, newTab, here)).toBe(false);
  });

  it('ignores other sites, downloads, API documents and links that are not addresses', () => {
    const cases = [
      anchor({ href: 'https://elsewhere.example/lots/024-civic' }),
      anchor({ href: 'https://site.example/invoice.pdf', download: '' }),
      anchor({ href: 'https://site.example/api/v1/me/invoices/1' }),
      anchor({ href: 'mailto:help@site.example' }),
      anchor({}),
    ];
    for (const link of cases) expect(startsPageNavigation(plainClick, link, here)).toBe(false);
  });
});

describe('NavigationProgress', () => {
  const line = () => document.querySelector('[data-navigation-progress]');

  beforeEach(() => {
    vi.useFakeTimers();
    address.pathname = '/auctions';
    address.search = 'city=lahore';
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  function renderWithLinks() {
    return render(
      <>
        <NavigationProgress />
        {/* eslint-disable-next-line @next/next/no-html-link-for-pages -- a plain anchor is what is tested */}
        <a href="/lots/024-civic">
          <span>2022 Honda Civic RS</span>
        </a>
        <a href="#results">Skip to results</a>
      </>,
    );
  }

  it('shows nothing until a link to another page is followed', () => {
    const view = renderWithLinks();
    expect(line()).toBeNull();

    fireEvent.click(view.getByText('Skip to results'));
    expect(line()).toBeNull();

    // The click lands on an element inside the link.
    fireEvent.click(view.getByText('2022 Honda Civic RS'));
    expect(line()).not.toBeNull();
    expect(line()).toHaveAttribute('aria-hidden', 'true');
  });

  it('withdraws the line when the new page arrives', () => {
    const view = renderWithLinks();
    fireEvent.click(view.getByText('2022 Honda Civic RS'));
    expect(line()).not.toBeNull();

    address.pathname = '/lots/024-civic';
    address.search = '';
    view.rerender(
      <>
        <NavigationProgress />
        <a href="/auctions">Back to auctions</a>
      </>,
    );
    expect(line()).toBeNull();
  });

  it('gives up on a click that led nowhere', () => {
    const view = renderWithLinks();
    fireEvent.click(view.getByText('2022 Honda Civic RS'));

    act(() => {
      vi.advanceTimersByTime(9_999);
    });
    expect(line()).not.toBeNull();
    act(() => {
      vi.advanceTimersByTime(1);
    });
    expect(line()).toBeNull();
  });
});
