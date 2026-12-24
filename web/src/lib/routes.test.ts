import { describe, expect, it } from 'vitest';
import { legalDocuments } from '@/config/market';
import {
  adminRecordPath,
  devLotMediaPath,
  legalKindFromSlug,
  legalPath,
  legalSlug,
  lotPath,
  safeNextPath,
  signInPath,
  withNextPath,
  withQuery,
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

  it.each([
    '/.//evil.example',
    '/..//evil.example/x',
    '/account/..//evil.example',
    '/%2e//evil.example',
  ])('rejects %s, which names another host once its dot segments are gone', (candidate) => {
    expect(safeNextPath(candidate)).toBe('/');
    expect(signInPath(candidate)).toBe('/sign-in');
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

describe('devLotMediaPath', () => {
  it('addresses a demo plate under the local lot preview', () => {
    expect(devLotMediaPath('lot-024/01-cover.jpg')).toBe('/dev/lot/media/lot-024/01-cover.jpg');
  });

  it('asks for a narrower rendition', () => {
    expect(devLotMediaPath('lot-024/01-cover.jpg', 480)).toBe(
      '/dev/lot/media/lot-024/01-cover.jpg?w=480',
    );
  });

  it('encodes each part of the path and keeps the separators', () => {
    expect(devLotMediaPath('lot 024/a?b#c.jpg')).toBe('/dev/lot/media/lot%20024/a%3Fb%23c.jpg');
  });
});

describe('staff paths', () => {
  it('names the page of a record', () => {
    expect(adminRecordPath('case', '3bac3577-dd3e-4881-ae8d-a12f40a50d80')).toBe(
      '/admin/cases/3bac3577-dd3e-4881-ae8d-a12f40a50d80',
    );
    expect(adminRecordPath('user', '../staff')).toBe('/admin/users/..%2Fstaff');
  });

  it('leaves empty values out of a query', () => {
    expect(withQuery('/admin/cases', { type: 'report', status: '', page: null })).toBe(
      '/admin/cases?type=report',
    );
    expect(withQuery('/admin/cases', { q: undefined })).toBe('/admin/cases');
    expect(withQuery('/admin/audit', { before: 412, action: 'auction.published' })).toBe(
      '/admin/audit?before=412&action=auction.published',
    );
  });
});
