import { render, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { Pagination } from './pagination';
import { pageHref, paginationRange } from './pagination.logic';

describe('paginationRange', () => {
  it('lists every page when there are few', () => {
    expect(paginationRange(1, 1)).toEqual([1]);
    expect(paginationRange(2, 5)).toEqual([1, 2, 3, 4, 5]);
  });

  it('keeps the first, last and neighbouring pages, with gaps', () => {
    expect(paginationRange(1, 12)).toEqual([1, 2, 'gap', 12]);
    expect(paginationRange(6, 12)).toEqual([1, 'gap', 5, 6, 7, 'gap', 12]);
    expect(paginationRange(12, 12)).toEqual([1, 'gap', 11, 12]);
  });

  it('shows a single hidden page instead of a gap', () => {
    expect(paginationRange(4, 12)).toEqual([1, 2, 3, 4, 5, 'gap', 12]);
    expect(paginationRange(9, 12)).toEqual([1, 'gap', 8, 9, 10, 11, 12]);
    expect(paginationRange(3, 12)).toEqual([1, 2, 3, 4, 'gap', 12]);
  });

  it('clamps a page outside the range', () => {
    expect(paginationRange(0, 12)).toEqual([1, 2, 'gap', 12]);
    expect(paginationRange(99, 12)).toEqual([1, 'gap', 11, 12]);
  });

  it('can show more neighbours', () => {
    expect(paginationRange(6, 12, 2)).toEqual([1, 'gap', 4, 5, 6, 7, 8, 'gap', 12]);
  });
});

describe('pageHref', () => {
  it('keeps every other query parameter', () => {
    expect(pageHref('/auctions', { make: 'honda', sort: 'ending_soon' }, 3)).toBe(
      '/auctions?make=honda&sort=ending_soon&page=3',
    );
  });

  it('drops the page parameter on page 1', () => {
    expect(pageHref('/auctions', { make: 'honda', page: '4' }, 1)).toBe('/auctions?make=honda');
    expect(pageHref('/auctions', undefined, 1)).toBe('/auctions');
  });

  it('replaces the current page rather than adding another', () => {
    expect(pageHref('/auctions', { page: '2', city: 'Lahore' }, 5)).toBe(
      '/auctions?city=Lahore&page=5',
    );
  });

  it('keeps repeated parameters and skips undefined ones', () => {
    expect(pageHref('/auctions', { body: ['suv', 'pickup'], city: undefined }, 2)).toBe(
      '/auctions?body=suv&body=pickup&page=2',
    );
  });

  it('accepts URLSearchParams and encodes values', () => {
    const params = new URLSearchParams('q=civic rs&page=9');
    expect(pageHref('/auctions', params, 2)).toBe('/auctions?q=civic+rs&page=2');
  });

  it('supports another parameter name', () => {
    expect(pageHref('/account/bids', { p: '1', page: 'kept' }, 2, 'p')).toBe(
      '/account/bids?page=kept&p=2',
    );
  });
});

describe('Pagination', () => {
  const props = { pathname: '/auctions', searchParams: { make: 'honda' } };

  it('renders nothing for a single page', () => {
    const { container } = render(<Pagination page={1} totalPages={1} {...props} />);
    expect(container).toBeEmptyDOMElement();
  });

  it('marks the current page and links the others', () => {
    render(<Pagination page={6} totalPages={12} label="Live auctions" {...props} />);
    const nav = screen.getByRole('navigation', { name: 'Live auctions' });

    expect(within(nav).getByText('6').closest('[aria-current="page"]')).not.toBeNull();
    expect(within(nav).getByRole('link', { name: 'Page 5' })).toHaveAttribute(
      'href',
      '/auctions?make=honda&page=5',
    );
    expect(within(nav).getByRole('link', { name: 'Page 1' })).toHaveAttribute(
      'href',
      '/auctions?make=honda',
    );
    expect(within(nav).getByRole('link', { name: 'Previous' })).toHaveAttribute(
      'href',
      '/auctions?make=honda&page=5',
    );
    expect(within(nav).getByRole('link', { name: 'Next' })).toHaveAttribute(
      'href',
      '/auctions?make=honda&page=7',
    );
    expect(within(nav).getByText('Page 6 of 12')).toBeInTheDocument();
  });

  it('has no previous link on the first page and no next link on the last', () => {
    const { rerender } = render(<Pagination page={1} totalPages={3} {...props} />);
    expect(screen.queryByRole('link', { name: 'Previous' })).toBeNull();
    expect(screen.getByRole('link', { name: 'Next' })).toBeInTheDocument();

    rerender(<Pagination page={3} totalPages={3} {...props} />);
    expect(screen.queryByRole('link', { name: 'Next' })).toBeNull();
    expect(screen.getByRole('link', { name: 'Previous' })).toBeInTheDocument();
  });
});
