import { describe, expect, it } from 'vitest';
import { contentSecurityPolicy, hasPathPrefix, securityHeaders } from './headers';

const production = {
  nonce: 'Tm9uY2U=',
  isDevelopment: false,
  mediaOrigins: [],
  host: 'www.example.test',
  upgradeInsecureRequests: true,
};

function directive(policy: string, name: string): string[] {
  const entry = policy.split('; ').find((part) => part === name || part.startsWith(`${name} `));
  return entry ? entry.split(' ').slice(1) : [];
}

describe('contentSecurityPolicy', () => {
  it('allows scripts only by nonce in production', () => {
    const policy = contentSecurityPolicy(production);
    expect(directive(policy, 'script-src')).toEqual([
      "'self'",
      "'nonce-Tm9uY2U='",
      "'strict-dynamic'",
    ]);
    expect(policy).not.toContain('unsafe-eval');
  });

  it('never allows inline style elements in production, only style attributes', () => {
    const policy = contentSecurityPolicy(production);
    expect(directive(policy, 'style-src')).toEqual(["'self'", "'nonce-Tm9uY2U='"]);
    expect(directive(policy, 'style-src-attr')).toEqual(["'unsafe-inline'"]);
  });

  it('locks down everything else', () => {
    const policy = contentSecurityPolicy(production);
    expect(directive(policy, 'default-src')).toEqual(["'self'"]);
    expect(directive(policy, 'img-src')).toEqual(["'self'", 'data:', 'blob:']);
    expect(directive(policy, 'font-src')).toEqual(["'self'"]);
    expect(directive(policy, 'connect-src')).toEqual(["'self'"]);
    expect(directive(policy, 'object-src')).toEqual(["'none'"]);
    expect(directive(policy, 'base-uri')).toEqual(["'self'"]);
    expect(directive(policy, 'form-action')).toEqual(["'self'"]);
    expect(directive(policy, 'frame-ancestors')).toEqual(["'none'"]);
    expect(policy.endsWith('upgrade-insecure-requests')).toBe(true);
  });

  it('adds the media origin to images only', () => {
    const policy = contentSecurityPolicy({
      ...production,
      mediaOrigins: ['https://media.example.test'],
    });
    expect(directive(policy, 'img-src')).toContain('https://media.example.test');
    expect(directive(policy, 'script-src')).not.toContain('https://media.example.test');
    expect(directive(policy, 'connect-src')).not.toContain('https://media.example.test');
  });

  it('relaxes only what the development server needs', () => {
    const policy = contentSecurityPolicy({
      ...production,
      isDevelopment: true,
      host: 'localhost:3000',
      upgradeInsecureRequests: false,
    });
    expect(directive(policy, 'script-src')).toContain("'unsafe-eval'");
    expect(directive(policy, 'script-src')).toContain("'nonce-Tm9uY2U='");
    expect(directive(policy, 'style-src')).toEqual(["'self'", "'unsafe-inline'"]);
    expect(directive(policy, 'connect-src')).toEqual([
      "'self'",
      'ws://localhost:3000',
      'wss://localhost:3000',
    ]);
    expect(policy).not.toContain('upgrade-insecure-requests');
    expect(directive(policy, 'frame-ancestors')).toEqual(["'none'"]);
  });
});

describe('securityHeaders', () => {
  const base = {
    contentSecurityPolicy: "default-src 'self'",
    isProduction: true,
    isPrivate: false,
    discourageIndexing: false,
  };

  it('sets the standard headers on every page', () => {
    const headers = securityHeaders(base);
    expect(headers['Content-Security-Policy']).toBe("default-src 'self'");
    expect(headers['Referrer-Policy']).toBe('strict-origin-when-cross-origin');
    expect(headers['X-Content-Type-Options']).toBe('nosniff');
    expect(headers['X-Frame-Options']).toBe('DENY');
    expect(headers['Permissions-Policy']).toContain('camera=()');
    expect(headers['Permissions-Policy']).toContain('publickey-credentials-get=(self)');
    expect(headers['Strict-Transport-Security']).toMatch(/^max-age=\d+; includeSubDomains$/);
  });

  it('leaves public pages cacheable and indexable in production', () => {
    const headers = securityHeaders(base);
    expect(headers['Cache-Control']).toBeUndefined();
    expect(headers['X-Robots-Tag']).toBeUndefined();
  });

  it('marks private areas as uncacheable and unindexed', () => {
    const headers = securityHeaders({ ...base, isPrivate: true });
    expect(headers['Cache-Control']).toBe('private, no-store');
    expect(headers['X-Robots-Tag']).toBe('noindex');
  });

  it('keeps non-production environments out of search engines', () => {
    expect(securityHeaders({ ...base, discourageIndexing: true })['X-Robots-Tag']).toBe('noindex');
  });

  it('sends HSTS only from a production build', () => {
    expect(
      securityHeaders({ ...base, isProduction: false })['Strict-Transport-Security'],
    ).toBeUndefined();
  });
});

describe('hasPathPrefix', () => {
  const prefixes = ['/account', '/selling', '/admin', '/watchlist', '/dev'];

  it('matches the prefix itself and anything beneath it', () => {
    expect(hasPathPrefix('/account', prefixes)).toBe(true);
    expect(hasPathPrefix('/account/bids', prefixes)).toBe(true);
    expect(hasPathPrefix('/admin/cases/12', prefixes)).toBe(true);
  });

  it('does not match a public page that shares the first letters', () => {
    expect(hasPathPrefix('/accounting', prefixes)).toBe(false);
    expect(hasPathPrefix('/sell', prefixes)).toBe(false);
    expect(hasPathPrefix('/', prefixes)).toBe(false);
    expect(hasPathPrefix('/lots/admin', prefixes)).toBe(false);
  });
});
