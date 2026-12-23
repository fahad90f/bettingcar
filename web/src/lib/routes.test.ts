import { describe, expect, it } from 'vitest';
import { legalDocuments } from '@/config/market';
import {
  legalKindFromSlug,
  legalPath,
  legalSlug,
  lotPath,
  safeNextPath,
  signInPath,
  withNextPath,
} from './routes';

describe('safeNextPath', () => {
  it.each([
    '/account',
    '/account/bids?page=2',
    '/lots/024-2022-honda-civic-rs#bids',
    '/selling/listings/new',
    '/',
  ])('keeps the same-site path %s', (path) => {
    expect(safeNextPath(path)).toBe(path);
  });

  it.each([
    ['an absolute URL', 'https://evil.example/account'],
    ['a protocol-relative URL', '//evil.example/account'],
    ['a backslash trick', '/\\evil.example'],
    ['a backslash later in the path', '/account\\..\\evil'],
    ['a javascript URL', 'javascript:alert(1)'],
    ['a data URL', 'data:text/html,hello'],
    ['a relative path', 'account/bids'],
    ['an encoded scheme', '/%09/evil.example'.replace('%09', '\t')],
    ['a newline', '/account\n/evil'],
    ['the empty string', ''],
    ['whitespace before the slash', ' /account'],
  ])('rejects %s', (_, candidate) => {
    expect(safeNextPath(candidate)).toBe('/');
  });

  it('rejects null and undefined', () => {
    expect(safeNextPath(null)).toBe('/');
    expect(safeNextPath(undefined, '/account')).toBe('/account');
  });

  it('never sends the visitor back to the API, build assets or the sign-in pages', () => {
    expect(safeNextPath('/api/v1/session')).toBe('/');
    expect(safeNextPath('/_next/static/chunk.js')).toBe('/');
    expect(safeNextPath('/sign-in?next=/account')).toBe('/');
    expect(safeNextPath('/sign-up')).toBe('/');
    expect(safeNextPath('/recover/reset')).toBe('/');
    // A page that merely starts with the same letters is fine.
    expect(safeNextPath('/sign-in-help')).toBe('/sign-in-help');
  });

  it('normalises dot segments instead of trusting them', () => {
    expect(safeNextPath('/account/../admin')).toBe('/admin');
    expect(safeNextPath('/account/../../sign-in')).toBe('/');
  });

  it('rejects absurdly long values', () => {
    expect(safeNextPath(`/${'a'.repeat(3000)}`)).toBe('/');
  });
});

describe('signInPath', () => {
  it('carries a validated return path', () => {
    expect(signInPath('/account/bids?page=2')).toBe('/sign-in?next=%2Faccount%2Fbids%3Fpage%3D2');
  });

  it('drops an unsafe return path', () => {
    expect(signInPath('https://evil.example')).toBe('/sign-in');
    expect(signInPath()).toBe('/sign-in');
  });
});

describe('withNextPath', () => {
  it('adds a validated return path to a page that finishes a task', () => {
    expect(withNextPath('/verify/contact', '/lots/024-2022-honda-civic-rs')).toBe(
      '/verify/contact?next=%2Flots%2F024-2022-honda-civic-rs',
    );
    expect(withNextPath('/sign-in', '/lots/024-2022-honda-civic-rs')).toBe(
      signInPath('/lots/024-2022-honda-civic-rs'),
    );
  });

  it('drops an unsafe return path and keeps the page', () => {
    expect(withNextPath('/account/bidder-approval', 'https://evil.example')).toBe(
      '/account/bidder-approval',
    );
    expect(withNextPath('/account/bidder-approval')).toBe('/account/bidder-approval');
  });
});

describe('legal document paths', () => {
  it('uses hyphenated slugs', () => {
    expect(legalSlug('buyer_terms')).toBe('buyer-terms');
    expect(legalPath('privacy_notice')).toBe('/legal/privacy-notice');
    expect(legalPath('auction_rules', '0.1-draft')).toBe('/legal/auction-rules/0.1-draft');
  });

  it('round-trips every configured document', () => {
    for (const document of legalDocuments) {
      expect(legalKindFromSlug(legalSlug(document.kind))).toBe(document.kind);
    }
    expect(legalKindFromSlug('cookie-policy')).toBeUndefined();
  });
});

describe('lotPath', () => {
  it('points at the lot page', () => {
    expect(lotPath('024-2022-honda-civic-rs')).toBe('/lots/024-2022-honda-civic-rs');
  });
});
