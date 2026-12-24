import type * as ReactModule from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const incoming = new Headers();
const redirect = vi.fn((url: string) => {
  throw new Error(`REDIRECT ${url}`);
});
const notFound = vi.fn(() => {
  throw new Error('NOT_FOUND');
});

let requestHeaders: () => Promise<Headers> = () => Promise.resolve(incoming);
vi.mock('next/headers', () => ({ headers: () => requestHeaders() }));
vi.mock('next/navigation', () => ({ redirect, notFound }));
// React's per-request cache only exists while rendering server components.
vi.mock('react', async (original) => ({
  ...(await original<typeof ReactModule>()),
  cache: <T>(fn: T) => fn,
}));

const { getSession, requireStaff, requireUser } = await import('./session');

const json = (payload: unknown, status = 200) =>
  new Response(JSON.stringify(payload), {
    status,
    headers: { 'content-type': 'application/json' },
  });

/** A response body in the shape of the contract's Session schema. */
function body(overrides: Record<string, unknown> = {}) {
  return {
    authenticated: true,
    user: { id: 'u1', display_name: 'Ayesha Khan', email: 'ayesha@example.test' },
    roles: [],
    is_staff: false,
    email_verified: true,
    phone_verified: true,
    mfa: { required: false, enrolled: false, verified: false },
    csrf_token: 'c2FtcGxlLWNzcmYtdG9rZW4=',
    bidder_status: 'approved',
    seller_status: null,
    unread_notifications: 2,
    ...overrides,
  };
}

const visitor = body({
  authenticated: false,
  user: null,
  email_verified: false,
  phone_verified: false,
  bidder_status: null,
  unread_notifications: 0,
});
const buyer = body();
const reviewer = body({
  user: { id: 'u2', display_name: 'Rabia (Review)', email: 'reviewer@example.test' },
  roles: ['reviewer'],
  is_staff: true,
  mfa: { required: true, enrolled: true, verified: true },
  bidder_status: null,
});

let fetchMock: ReturnType<typeof vi.fn>;

/** Answers every call with a fresh response; a Response body can be read only once. */
const respond = (payload: unknown, status = 200) =>
  fetchMock.mockImplementation(async () => json(payload, status));

beforeEach(() => {
  for (const key of [...incoming.keys()]) incoming.delete(key);
  fetchMock = vi.fn();
  vi.stubGlobal('fetch', fetchMock);
  vi.stubEnv('API_INTERNAL_URL', 'http://api.internal:8080/');
  vi.spyOn(console, 'error').mockImplementation(() => undefined);
});

afterEach(() => {
  redirect.mockClear();
  notFound.mockClear();
});

describe('getSession', () => {
  it('asks the API directly, forwarding the cookie and the visitor address', async () => {
    incoming.set('cookie', 'session=abc');
    incoming.set('x-forwarded-for', '203.0.113.7');
    incoming.set('authorization', 'Bearer should-not-be-forwarded');
    respond(buyer);

    await getSession();

    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('http://api.internal:8080/v1/session');
    expect(init.cache).toBe('no-store');
    expect(init.headers).toMatchObject({ cookie: 'session=abc', 'x-forwarded-for': '203.0.113.7' });
    expect(init.headers).not.toHaveProperty('authorization');
  });

  it('describes a signed-in buyer in the fields of the contract', async () => {
    respond(buyer);
    await expect(getSession()).resolves.toEqual({
      state: 'signed_in',
      user: { id: 'u1', display_name: 'Ayesha Khan', email: 'ayesha@example.test' },
      roles: [],
      is_staff: false,
      email_verified: true,
      phone_verified: true,
      mfa: { required: false, enrolled: false, verified: false },
      bidder_status: 'approved',
      seller_status: null,
      unread_notifications: 2,
    });
  });

  it('never passes the CSRF token on to components', async () => {
    respond(buyer);
    expect(JSON.stringify(await getSession())).not.toContain('csrf');
  });

  it('reports staff roles', async () => {
    respond(reviewer);
    expect(await getSession()).toMatchObject({
      state: 'signed_in',
      is_staff: true,
      roles: ['reviewer'],
    });
  });

  it('treats a visitor as signed out', async () => {
    respond(visitor);
    await expect(getSession()).resolves.toEqual({ state: 'signed_out' });
  });

  it('tolerates the API being down', async () => {
    fetchMock.mockRejectedValue(new TypeError('fetch failed'));
    await expect(getSession()).resolves.toEqual({ state: 'unavailable' });

    fetchMock.mockResolvedValue(new Response('Bad gateway', { status: 502 }));
    await expect(getSession()).resolves.toEqual({ state: 'unavailable' });

    respond({ code: 'rate_limited' }, 429);
    await expect(getSession()).resolves.toEqual({ state: 'unavailable' });
  });

  it('lets Next.js know that the page depends on the request', async () => {
    // While building, headers() rejects to stop a page from being rendered in advance.
    const signal = new Error('Dynamic server usage: headers');
    requestHeaders = () => Promise.reject(signal);
    try {
      await expect(getSession()).rejects.toBe(signal);
      expect(fetchMock).not.toHaveBeenCalled();
    } finally {
      requestHeaders = () => Promise.resolve(incoming);
    }
  });

  it('does not trust a body it cannot read', async () => {
    respond({ authenticated: true, user: { id: 42 } });
    await expect(getSession()).resolves.toEqual({ state: 'unavailable' });

    fetchMock.mockResolvedValue(new Response('<html>maintenance</html>', { status: 200 }));
    await expect(getSession()).resolves.toEqual({ state: 'unavailable' });
  });
});

describe('requireUser', () => {
  it('returns the session when signed in', async () => {
    respond(buyer);
    await expect(requireUser()).resolves.toMatchObject({ state: 'signed_in', user: { id: 'u1' } });
    expect(redirect).not.toHaveBeenCalled();
  });

  it('redirects a visitor to sign in and back to the page being rendered', async () => {
    incoming.set('x-current-path', '/account/bids?page=2');
    respond(visitor);

    await expect(requireUser()).rejects.toThrow('REDIRECT');
    expect(redirect).toHaveBeenCalledWith('/sign-in?next=%2Faccount%2Fbids%3Fpage%3D2');
  });

  it('prefers an explicit return path', async () => {
    respond(visitor);
    await expect(requireUser('/selling/listings/new')).rejects.toThrow('REDIRECT');
    expect(redirect).toHaveBeenCalledWith('/sign-in?next=%2Fselling%2Flistings%2Fnew');
  });

  it('never redirects to another site', async () => {
    incoming.set('x-current-path', '//evil.example/account');
    respond(visitor);
    await expect(requireUser()).rejects.toThrow('REDIRECT');
    expect(redirect).toHaveBeenCalledWith('/sign-in?next=%2F');

    await expect(requireUser('https://evil.example')).rejects.toThrow('REDIRECT');
    expect(redirect).toHaveBeenLastCalledWith('/sign-in?next=%2F');
  });

  it('fails with a service error, not a redirect, when the API is down', async () => {
    fetchMock.mockRejectedValue(new TypeError('fetch failed'));
    await expect(requireUser()).rejects.toMatchObject({ name: 'ApiError', code: 'network_error' });
    expect(redirect).not.toHaveBeenCalled();
  });
});

describe('requireStaff', () => {
  it('returns the session of a member of staff', async () => {
    respond(reviewer);
    await expect(requireStaff()).resolves.toMatchObject({ user: { id: 'u2' }, is_staff: true });
  });

  it('hides the staff area from signed-in accounts without a role', async () => {
    respond(buyer);
    await expect(requireStaff()).rejects.toThrow('NOT_FOUND');
  });

  it('checks for one of the roles asked for, and lets admins through', async () => {
    respond(reviewer);
    await expect(requireStaff(['finance'])).rejects.toThrow('NOT_FOUND');
    await expect(requireStaff(['finance', 'reviewer'])).resolves.toMatchObject({
      user: { id: 'u2' },
    });

    respond({ ...reviewer, roles: ['admin'] });
    await expect(requireStaff(['finance'])).resolves.toMatchObject({ user: { id: 'u2' } });
  });

  it('sends staff who have not passed a second factor to set one up', async () => {
    respond({ ...reviewer, mfa: { required: true, enrolled: false, verified: false } });
    await expect(requireStaff()).rejects.toThrow('REDIRECT');
    expect(redirect).toHaveBeenCalledWith('/account/security');
  });

  it('sends a visitor to sign in first', async () => {
    incoming.set('x-current-path', '/admin/cases');
    respond(visitor);
    await expect(requireStaff()).rejects.toThrow('REDIRECT');
    expect(redirect).toHaveBeenCalledWith('/sign-in?next=%2Fadmin%2Fcases');
  });
});
