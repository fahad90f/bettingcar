// @vitest-environment node
import {
  getRewrittenUrl,
  isRewrite,
  unstable_doesMiddlewareMatch as doesProxyMatch,
} from 'next/experimental/testing/server';
import { NextRequest } from 'next/server';
import { describe, expect, it, vi } from 'vitest';
import { config, proxy } from './proxy';

const respond = (path: string) => proxy(new NextRequest(`https://site.example${path}`));

describe('proxy', () => {
  it('issues a new nonce for every request and passes it to the page', () => {
    vi.stubEnv('APP_ENV', 'production');
    const first = respond('/').headers.get('content-security-policy') ?? '';
    const second = respond('/').headers.get('content-security-policy') ?? '';

    expect(first).toMatch(/script-src 'self' 'nonce-[A-Za-z0-9+/]{24}' 'strict-dynamic'/);
    expect(first).not.toBe(second);
    // Next.js forwards overridden request headers under this prefix.
    const forwarded = respond('/lots/024').headers;
    expect(forwarded.get('x-middleware-request-x-nonce')).toMatch(/^[A-Za-z0-9+/]{24}$/);
    expect(forwarded.get('x-middleware-request-x-current-path')).toBe('/lots/024');
  });

  it('keeps private areas out of caches and search engines', () => {
    vi.stubEnv('APP_ENV', 'production');
    for (const path of ['/account', '/selling/listings/1', '/admin/users', '/watchlist']) {
      const { headers } = respond(path);
      expect(headers.get('cache-control'), path).toBe('private, no-store');
      expect(headers.get('x-robots-tag'), path).toBe('noindex');
    }
    const publicPage = respond('/auctions').headers;
    expect(publicPage.get('cache-control')).toBeNull();
    expect(publicPage.get('x-robots-tag')).toBeNull();
  });

  it('keeps every page out of search engines outside the production environment', () => {
    vi.stubEnv('APP_ENV', 'staging');
    expect(respond('/auctions').headers.get('x-robots-tag')).toBe('noindex');
  });

  it('answers "not found" for the local tools in every other environment', () => {
    for (const environment of ['production', 'staging', 'test']) {
      vi.stubEnv('APP_ENV', environment);
      for (const path of ['/dev', '/dev/styleguide', '/dev/mailbox/42?x=1']) {
        const response = respond(path);
        expect(isRewrite(response), `${environment} ${path}`).toBe(true);
        expect(new URL(getRewrittenUrl(response) ?? '').pathname).toBe('/_not-found');
      }
    }
  });

  it('serves the local tools locally, and never mistakes a similar path for them', () => {
    vi.stubEnv('APP_ENV', 'local');
    expect(isRewrite(respond('/dev/styleguide'))).toBe(false);

    vi.stubEnv('APP_ENV', 'production');
    expect(isRewrite(respond('/developers'))).toBe(false);
    expect(isRewrite(respond('/'))).toBe(false);
  });

  it('runs for pages and their data, and leaves the API and static files alone', () => {
    const matches = (url: string) => doesProxyMatch({ config, url });
    expect(matches('/')).toBe(true);
    expect(matches('/dev/mailbox')).toBe(true);
    expect(matches('/lots/024-civic?_rsc=abc')).toBe(true);
    expect(matches('/api/v1/session')).toBe(false);
    expect(matches('/_next/static/chunks/main.js')).toBe(false);
  });

  it('covers a page whose last segment looks like a file, and the files beside it', () => {
    const matches = (url: string) =>
      doesProxyMatch({ config, nextConfig: {}, url: `https://site.example${url}` });

    // Dynamic segments accept any text, so an extension does not make it a file.
    expect(matches('/lots/024-civic.png')).toBe(true);
    expect(matches('/account/wins/4711.jpg')).toBe(true);
    expect(matches('/admin/users/x.txt')).toBe(true);
    expect(matches('/icons/icon-192.png')).toBe(true);
    expect(matches('/manifest.webmanifest')).toBe(true);
  });
});
