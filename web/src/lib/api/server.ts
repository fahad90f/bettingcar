/*
 * API access from server components, route handlers and server functions. Calls go
 * straight to the Go API at API_INTERNAL_URL.
 *
 *   const api = await serverApi();
 *   const lot = await unwrap(api.GET('/v1/lots/{lot_number}', { params: { path: { lot_number: 24 } } }));
 *
 * Failures reject with ApiError (see errors.ts).
 */
import 'server-only';

import { headers } from 'next/headers';
import { notFound } from 'next/navigation';
import createClient from 'openapi-fetch';
import { cache } from 'react';
import { apiInternalUrl } from '@/lib/env';
import { isApiError } from './errors';
import { throwApiErrors, unwrap } from './middleware';
import type { paths } from './schema';
import type { ApiClient } from './types';

export { ApiError, isApiError, type FieldError } from './errors';
export { unwrap } from './middleware';

/** Request headers passed on to the API so that it sees the real caller. */
const FORWARDED = ['cookie', 'x-forwarded-for', 'user-agent', 'x-request-id'] as const;

/** Headers for an API call made on behalf of the current visitor. */
export const forwardedHeaders = cache(async (): Promise<Record<string, string>> => {
  const incoming = await headers();
  const forwarded: Record<string, string> = { Accept: 'application/json' };
  for (const name of FORWARDED) {
    const value = incoming.get(name);
    if (value) forwarded[name] = value;
  }
  return forwarded;
});

/**
 * The API client for the current request. It forwards the visitor's session cookie
 * and address, and never caches: prices, auction state and anything private must be
 * read fresh. One client is shared by everything rendered for the same request.
 */
export const serverApi = cache(async (): Promise<ApiClient> => {
  const client = createClient<paths>({
    baseUrl: apiInternalUrl(),
    headers: await forwardedHeaders(),
    fetch: (request) => fetch(request, { cache: 'no-store' }),
  });
  client.use(throwApiErrors);
  return client;
});

/**
 * An anonymous client whose responses are cached and shared between visitors for
 * `revalidateSeconds`. Only for public reference data that is the same for
 * everyone: market metadata, legal documents, the fee schedule. It sends no cookie,
 * so it can never cache a personalised response.
 */
export function cachedServerApi(revalidateSeconds: number): ApiClient {
  const client = createClient<paths>({
    baseUrl: apiInternalUrl(),
    headers: { Accept: 'application/json' },
    fetch: (request) => fetch(request, { next: { revalidate: revalidateSeconds } }),
  });
  client.use(throwApiErrors);
  return client;
}

/**
 * `unwrap` for detail pages: a 404 from the API renders the not-found page instead of
 * the error page. Everything else still rejects with ApiError.
 *
 *   const lot = await unwrapOrNotFound(api.GET('/v1/lots/{lot_number}', { params }));
 */
export async function unwrapOrNotFound<T>(
  call: Promise<{ data?: T; response: Response }>,
): Promise<T> {
  try {
    return await unwrap(call);
  } catch (error) {
    if (isApiError(error) && error.status === 404) notFound();
    throw error;
  }
}
