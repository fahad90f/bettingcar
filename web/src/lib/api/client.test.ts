import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api, getCsrfToken, isApiError, resetCsrfToken, unwrap } from './client';
import type { ApiClient } from './types';

/*
 * The browser client against a scripted fetch. Paths are exercised through
 * `request` so these tests do not depend on which endpoints the contract has today.
 */

type Handler = (request: Request) => Response | Promise<Response>;

const json = (body: unknown, status = 200, type = 'application/json') =>
  new Response(JSON.stringify(body), { status, headers: { 'content-type': type } });

const csrfInvalid = () =>
  json({ code: 'csrf_invalid', title: 'Forbidden', status: 403 }, 403, 'application/problem+json');

let calls: Request[];
let handlers: Record<string, Handler>;
let sessionTokens: string[];

function route(request: Request): Response | Promise<Response> {
  const { pathname } = new URL(request.url);
  if (pathname === '/api/v1/session' && request.method === 'GET') {
    return json({ csrf_token: sessionTokens.shift() ?? 'token-final', user: null });
  }
  const handler = handlers[`${request.method} ${pathname}`];
  if (!handler)
    return json({ code: 'not_found', title: 'Not found' }, 404, 'application/problem+json');
  return handler(request);
}

// The contract's paths are typed; these tests call paths by string.
const client = api as unknown as {
  request: (
    method: string,
    path: string,
    init?: Record<string, unknown>,
  ) => ReturnType<ApiClient['GET']>;
};
const call = (method: string, path: string, init?: Record<string, unknown>) =>
  client.request(method, path, init) as Promise<{ data?: unknown; response: Response }>;

beforeEach(() => {
  calls = [];
  handlers = {};
  sessionTokens = ['token-1', 'token-2'];
  resetCsrfToken();
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const request =
        input instanceof Request ? input : new Request(new URL(String(input), location.href), init);
      calls.push(request.clone());
      return route(request);
    }),
  );
});

afterEach(() => {
  resetCsrfToken();
});

const sessionCalls = () => calls.filter((request) => request.url.endsWith('/api/v1/session'));

describe('browser API client', () => {
  it('sends requests to /api on this origin with the session cookie', async () => {
    handlers['GET /api/v1/meta'] = () => json({ ok: true });
    const { data } = await call('get', '/v1/meta');

    expect(data).toEqual({ ok: true });
    expect(new URL(calls[0]!.url).pathname).toBe('/api/v1/meta');
    expect(calls[0]!.credentials).toBe('same-origin');
    expect(calls[0]!.headers.get('accept')).toBe('application/json');
  });

  it('does not fetch a CSRF token for reads', async () => {
    handlers['GET /api/v1/meta'] = () => json({});
    await call('get', '/v1/meta');
    expect(sessionCalls()).toHaveLength(0);
    expect(calls[0]!.headers.has('x-csrf-token')).toBe(false);
  });

  it.each(['post', 'put', 'patch', 'delete'])(
    'attaches the CSRF token to %s requests',
    async (method) => {
      handlers[`${method.toUpperCase()} /api/v1/me/watchlist/abc`] = () => json({ ok: true });
      await call(method, '/v1/me/watchlist/abc');

      const sent = calls.find((request) => request.method === method.toUpperCase());
      expect(sent?.headers.get('x-csrf-token')).toBe('token-1');
    },
  );

  it('fetches the token once and reuses it', async () => {
    handlers['POST /api/v1/a'] = () => json({});
    await Promise.all([call('post', '/v1/a'), call('post', '/v1/a'), call('post', '/v1/a')]);
    expect(sessionCalls()).toHaveLength(1);
  });

  it('refreshes the token once and repeats the request when it was rejected as stale', async () => {
    let attempts = 0;
    handlers['POST /api/v1/bids'] = async (request) => {
      attempts += 1;
      const body = await request.json();
      return request.headers.get('x-csrf-token') === 'token-2'
        ? json({ accepted: true, body })
        : csrfInvalid();
    };

    const { data } = await call('post', '/v1/bids', { body: { amount: '8475000' } });

    expect(attempts).toBe(2);
    expect(sessionCalls()).toHaveLength(2);
    // The repeated request carries the same body as the first.
    expect(data).toEqual({ accepted: true, body: { amount: '8475000' } });
    await expect(getCsrfToken()).resolves.toBe('token-2');
  });

  it('gives up after one refresh', async () => {
    let attempts = 0;
    handlers['POST /api/v1/bids'] = () => {
      attempts += 1;
      return csrfInvalid();
    };

    const failure = await call('post', '/v1/bids').catch((error: unknown) => error);

    expect(attempts).toBe(2);
    expect(isApiError(failure, 'csrf_invalid')).toBe(true);
  });

  it('does not retry other 403 responses', async () => {
    let attempts = 0;
    handlers['POST /api/v1/bids'] = () => {
      attempts += 1;
      return json({ code: 'forbidden', title: 'Forbidden' }, 403, 'application/problem+json');
    };
    const failure = await call('post', '/v1/bids').catch((error: unknown) => error);
    expect(attempts).toBe(1);
    expect(isApiError(failure, 'forbidden')).toBe(true);
  });

  it('rejects with a typed ApiError built from the problem document', async () => {
    handlers['POST /api/v1/bids'] = () =>
      json(
        {
          code: 'bid_too_low',
          title: 'Bid too low',
          status: 422,
          detail: 'The minimum bid is now PKR 8,500,000.',
          errors: [{ field: 'amount', code: 'too_low', message: 'Enter PKR 8,500,000 or more' }],
        },
        422,
        'application/problem+json',
      );

    const failure = await call('post', '/v1/bids').catch((error: unknown) => error);

    if (!isApiError(failure)) throw new Error('expected an ApiError');
    expect(failure.status).toBe(422);
    expect(failure.code).toBe('bid_too_low');
    expect(failure.detail).toBe('The minimum bid is now PKR 8,500,000.');
    expect(failure.fieldError('amount')).toBe('Enter PKR 8,500,000 or more');
  });

  it('turns a network failure into an ApiError', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')));
    const failure = await call('get', '/v1/meta').catch((error: unknown) => error);
    if (!isApiError(failure)) throw new Error('expected an ApiError');
    expect(failure.isNetworkError).toBe(true);
    expect(failure.status).toBe(0);
  });

  it('fails clearly when the session response has no token, and tries again next time', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(json({ user: null })));
    const failure = await getCsrfToken().catch((error: unknown) => error);
    expect(isApiError(failure, 'unexpected_response')).toBe(true);

    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(json({ csrf_token: 'fresh' })));
    await expect(getCsrfToken()).resolves.toBe('fresh');
  });

  it('forgets the token on request, for use after signing in or out', async () => {
    await expect(getCsrfToken()).resolves.toBe('token-1');
    resetCsrfToken();
    await expect(getCsrfToken()).resolves.toBe('token-2');
  });
});

describe('unwrap', () => {
  it('returns the response body', async () => {
    handlers['GET /api/v1/meta'] = () => json({ brand: 'x' });
    await expect(unwrap(call('get', '/v1/meta'))).resolves.toEqual({ brand: 'x' });
  });

  it('rejects when the call fails', async () => {
    await expect(unwrap(call('get', '/v1/missing'))).rejects.toMatchObject({
      code: 'not_found',
      status: 404,
    });
  });
});
