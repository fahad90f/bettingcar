import { describe, expect, it } from 'vitest';
import { ApiError, apiErrorFromFailure, apiErrorFromResponse, isApiError } from './errors';

const problem = (body: unknown, init: ResponseInit = {}) =>
  new Response(JSON.stringify(body), {
    status: 422,
    ...init,
    headers: { 'content-type': 'application/problem+json', ...init.headers },
  });

describe('apiErrorFromResponse', () => {
  it('reads the code, status, detail and field errors of a problem document', async () => {
    const error = await apiErrorFromResponse(
      problem({
        type: 'https://example.test/problems/validation',
        title: 'Validation failed',
        status: 422,
        code: 'validation_failed',
        detail: 'Check the highlighted fields.',
        request_id: 'req_123',
        errors: [
          { field: 'amount', code: 'too_low', message: 'Enter PKR 8,475,000 or more' },
          { field: 'quote_id', code: 'required', message: 'A quote is required' },
        ],
      }),
    );

    expect(error).toBeInstanceOf(ApiError);
    expect(error).toBeInstanceOf(Error);
    expect(error.status).toBe(422);
    expect(error.code).toBe('validation_failed');
    expect(error.title).toBe('Validation failed');
    expect(error.detail).toBe('Check the highlighted fields.');
    expect(error.message).toBe('Check the highlighted fields.');
    expect(error.requestId).toBe('req_123');
    expect(error.fieldErrors).toHaveLength(2);
    expect(error.fieldError('amount')).toBe('Enter PKR 8,475,000 or more');
    expect(error.fieldError('missing')).toBeUndefined();
    expect(error.fieldErrorMap()).toEqual({
      amount: 'Enter PKR 8,475,000 or more',
      quote_id: 'A quote is required',
    });
  });

  it('keeps extension members such as the current state on a stale quote', async () => {
    const error = await apiErrorFromResponse(
      problem(
        { code: 'quote_stale', title: 'Quote is stale', state: { version: 15 } },
        { status: 409 },
      ),
    );
    expect(error.code).toBe('quote_stale');
    expect(error.problem.state).toEqual({ version: 15 });
  });

  it('reads the retry delay of a rate limit from the body or the header', async () => {
    const fromBody = await apiErrorFromResponse(
      problem({ code: 'rate_limited', retry_after_seconds: 30 }, { status: 429 }),
    );
    expect(fromBody.retryAfterSeconds).toBe(30);

    const fromHeader = await apiErrorFromResponse(
      problem({ code: 'rate_limited' }, { status: 429, headers: { 'retry-after': '12' } }),
    );
    expect(fromHeader.retryAfterSeconds).toBe(12);
  });

  it('still produces an error when the body is not a problem document', async () => {
    const html = new Response('<html>Bad gateway</html>', {
      status: 502,
      statusText: 'Bad Gateway',
      headers: { 'content-type': 'text/html' },
    });
    const error = await apiErrorFromResponse(html);
    expect(error.status).toBe(502);
    expect(error.code).toBe('unexpected_response');
    expect(error.title).toBe('Bad Gateway');
    expect(error.fieldErrors).toEqual([]);

    const broken = new Response('{not json', {
      status: 500,
      headers: { 'content-type': 'application/json' },
    });
    expect((await apiErrorFromResponse(broken)).status).toBe(500);
  });

  it('leaves the response body readable for the caller', async () => {
    const response = problem({ code: 'not_found' }, { status: 404 });
    await apiErrorFromResponse(response);
    await expect(response.json()).resolves.toEqual({ code: 'not_found' });
  });
});

describe('apiErrorFromFailure', () => {
  it('describes a request that never reached the API', () => {
    const cause = new TypeError('fetch failed');
    const error = apiErrorFromFailure(cause);
    expect(error.status).toBe(0);
    expect(error.code).toBe('network_error');
    expect(error.isNetworkError).toBe(true);
    expect(error.cause).toBe(cause);
  });
});

describe('isApiError', () => {
  it('narrows by type and, optionally, by code', async () => {
    const error = await apiErrorFromResponse(problem({ code: 'already_leading' }));
    expect(isApiError(error)).toBe(true);
    expect(isApiError(error, 'already_leading')).toBe(true);
    expect(isApiError(error, 'bid_too_low', 'already_leading')).toBe(true);
    expect(isApiError(error, 'bid_too_low')).toBe(false);
    expect(isApiError(new Error('other'))).toBe(false);
    expect(isApiError(null)).toBe(false);
  });
});
