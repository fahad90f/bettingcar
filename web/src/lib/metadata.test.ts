import { describe, expect, it } from 'vitest';
import { brand } from '@/config/market';
import { pageMetadata } from './metadata';

describe('pageMetadata', () => {
  it('sets the title, description, canonical path and Open Graph fields', () => {
    const metadata = pageMetadata({
      title: 'Live auctions',
      description: 'Every lot open for bidding now.',
      path: '/auctions',
    });
    expect(metadata.title).toBe('Live auctions');
    expect(metadata.description).toBe('Every lot open for bidding now.');
    expect(metadata.alternates).toEqual({ canonical: '/auctions' });
    expect(metadata.openGraph).toMatchObject({
      type: 'website',
      siteName: brand.name,
      locale: 'en_PK',
      title: 'Live auctions',
      url: '/auctions',
    });
  });

  it('falls back to the brand tagline for the description', () => {
    expect(pageMetadata({ title: 'Results', path: '/results' }).description).toBe(brand.tagline);
  });

  it('leaves robots to the layout unless the page opts out of indexing', () => {
    expect('robots' in pageMetadata({ title: 'Results', path: '/results' })).toBe(false);
    expect(
      pageMetadata({ title: 'Your bids', path: '/account/bids', noindex: true }).robots,
    ).toEqual({
      index: false,
      follow: false,
    });
  });

  it('can use the title as it is', () => {
    expect(pageMetadata({ title: 'Home', path: '/', absoluteTitle: true }).title).toEqual({
      absolute: 'Home',
    });
  });

  it('adds an Open Graph image when one is given', () => {
    const metadata = pageMetadata({
      title: 'Lot 024',
      path: '/lots/024',
      image: { url: '/media/024.jpg', width: 1200, height: 800, alt: 'Front view' },
    });
    expect(metadata.openGraph?.images).toEqual([
      { url: '/media/024.jpg', width: 1200, height: 800, alt: 'Front view' },
    ]);
  });
});
