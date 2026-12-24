import type { Middleware } from 'openapi-fetch';
import { apiErrorFromFailure, apiErrorFromResponse, isApiError } from './errors';

/**
 * Turns every failure into an ApiError: non-2xx responses from their problem
 * document, network failures into `network_error`. With this installed a call either
 * resolves with `data` or rejects; `error` in the result is never set.
 */
export const throwApiErrors: Middleware = {
  async onResponse({ response }) {
    if (!response.ok) {
      throw await apiErrorFromResponse(response);
    }
  },
  onError({ error }) {
    return isApiError(error) ? error : apiErrorFromFailure(error);
  },
};

/**
 * Awaits a call and returns its body. Use it when a rejected promise is the right
 * way to handle failure (most server components, and client code inside try/catch):
 *
 *   const lot = await unwrap(api.GET('/v1/lots/{lot_number}', { params: { path: { lot_number } } }));
 */
export async function unwrap<T>(call: Promise<{ data?: T; response: Response }>): Promise<T> {
  const { data } = await call;
  return data as T;
}
