import type { Metadata } from 'next';
import { brand, market } from '@/config/market';

type OpenGraph = NonNullable<Metadata['openGraph']>;

/** Open Graph fields shared by every page. A page's own `openGraph` replaces the layout's, so they are repeated. */
export const siteOpenGraph = {
  type: 'website',
  siteName: brand.name,
  locale: market.locale.replace('-', '_'),
} satisfies OpenGraph;

export interface PageMetadataInput {
  /** Page title without the site name; the root layout appends it. */
  title: string;
  /** Use `title` exactly as given, without the site name appended (the home page). */
  absoluteTitle?: boolean;
  description?: string;
  /** Canonical path of the page, starting with "/". */
  path: string;
  /** Keep the page out of search engines (private areas are also marked by the proxy). */
  noindex?: boolean;
  /** Open Graph image, as an absolute URL or a path on this site. */
  image?: { url: string; width?: number; height?: number; alt?: string };
}

/**
 * Metadata for one page: title, description, canonical URL and Open Graph fields.
 * Every page exports this from `metadata` or `generateMetadata`.
 *
 *   export const metadata = pageMetadata({ title: 'Live auctions', path: '/auctions' });
 */
export function pageMetadata(input: PageMetadataInput): Metadata {
  const description = input.description ?? brand.tagline;
  return {
    title: input.absoluteTitle ? { absolute: input.title } : input.title,
    description,
    alternates: { canonical: input.path },
    // Omitted rather than undefined when the page may be indexed, so that the
    // layout's rule for non-production environments still applies.
    ...(input.noindex ? { robots: { index: false, follow: false } } : {}),
    openGraph: {
      ...siteOpenGraph,
      title: input.title,
      description,
      url: input.path,
      ...(input.image ? { images: [input.image] } : {}),
    },
  };
}
