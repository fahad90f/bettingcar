/*
 * API access from the browser. Requests go to /api on this origin (rewritten to the
 * Go API), carry the session cookie, and state-changing requests carry the CSRF
 * token from GET /v1/session. Import only from client components.
 *
 *   import { api, unwrap } from '@/lib/api/client';
 *   const quote = await unwrap(api.POST('/v1/auctions/{auction_id}/bid-quotes', { ... }));
 *
 * Failures reject with ApiError (see errors.ts).
 */
import createClient, { type Middleware } from 'openapi-fetch';
import { ApiError, UNEXPECTED_RESPONSE, apiErrorFromFailure, apiErrorFromResponse } from './errors';
import { throwApiErrors } from './middleware';
import type { paths } from './schema';

export { ApiError, isApiError, type FieldError } from './errors';
export { unwrap } from './middleware';

const BASE_URL = '/api';
const CSRF_HEADER = 'X-CSRF-Token';
const CSRF_INVALID = 'csrf_invalid';
const STATE_CHANGING = new Set(['POST', 'PUT', 'PATCH', 'DELETE']);

let csrfToken: Promise<string> | undefined;

async function requestCsrfToken(): Promise<string> {
  let response: Response;
  try {
    response = await fetch(`${BASE_URL}/v1/session`, {
      credentials: 'same-origin',
      cache: 'no-store',
      headers: { Accept: 'application/json' },
    });
  } catch (cause) {
    throw apiErrorFromFailure(cause);
  }
  if (!response.ok) {
    throw await apiErrorFromResponse(response);
  }
  const body: unknown = await response.json().catch(() => null);
  const token =
    typeof body === 'object' && body !== null
      ? (body as { csrf_token?: unknown }).csrf_token
      : null;
  if (typeof token !== 'string' || token === '') {
    throw new ApiError(response.status, {
      code: UNEXPECTED_RESPONSE,
      title: 'Session unavailable',
      detail: 'The session response did not include a CSRF token.',
    });
  }
  return token;
}

/** The CSRF token for the current session, fetched once and reused. */
export function getCsrfToken(): Promise<string> {
  csrfToken ??= requestCsrfToken().catch((error: unknown) => {
    csrfToken = undefined;
    throw error;
  });
  return csrfToken;
}

/** Forget the cached token. Call after signing in or out: the session, and its token, changed. */
export function resetCsrfToken(): void {
  csrfToken = undefined;
}

/*
 * A copy of each state-changing request is kept until its response arrives, so that
 * one rejected for a stale token can be sent again once with a fresh one.
 */
const awaitingResponse = new Map<string, Request>();

const csrf: Middleware = {
  async onRequest({ request, id }) {
    if (!STATE_CHANGING.has(request.method)) return undefined;
    request.headers.set(CSRF_HEADER, await getCsrfToken());
    awaitingResponse.set(id, request.clone());
    return request;
  },
  async onResponse({ response, id, options }) {
    const copy = awaitingResponse.get(id);
    awaitingResponse.delete(id);
    if (!copy || response.status !== 403) return undefined;
    const { code } = await apiErrorFromResponse(response);
    if (code !== CSRF_INVALID) return undefined;
    resetCsrfToken();
    copy.headers.set(CSRF_HEADER, await getCsrfToken());
    return options.fetch(copy);
  },
  onError({ id }) {
    awaitingResponse.delete(id);
  },
};

export const api = createClient<paths>({
  baseUrl: BASE_URL,
  credentials: 'same-origin',
  cache: 'no-store',
  headers: { Accept: 'application/json' },
  // Looked up on each call, so instrumentation and tests that replace fetch are honoured.
  fetch: (request) => fetch(request),
});

// Response handlers run in reverse order: the CSRF retry first, then error conversion.
api.use(throwApiErrors, csrf);
