/*
 * Errors from the API. Every failed call, on the server or in the browser, surfaces
 * as an ApiError built from the RFC 9457 problem document the API returns.
 */

export interface FieldError {
  /** Path of the offending field, for example "amount" or "vehicle.mileage_km". */
  field: string;
  code: string;
  message: string;
}

export interface ProblemDocument {
  type?: string;
  title?: string;
  status?: number;
  code?: string;
  detail?: string;
  request_id?: string;
  errors?: FieldError[];
  retry_after_seconds?: number;
  [extension: string]: unknown;
}

/** Codes the web application raises itself when no problem document is available. */
export const NETWORK_ERROR = 'network_error';
export const UNEXPECTED_RESPONSE = 'unexpected_response';

export class ApiError extends Error {
  override readonly name = 'ApiError';
  /** HTTP status, or 0 when the request never reached the API. */
  readonly status: number;
  /** Stable machine-readable code from the contract, such as `quote_stale`. */
  readonly code: string;
  readonly title: string;
  /** Human-readable explanation, safe to show to the user. */
  readonly detail: string | undefined;
  readonly fieldErrors: readonly FieldError[];
  readonly requestId: string | undefined;
  /** Present on rate-limit responses. */
  readonly retryAfterSeconds: number | undefined;
  /** The whole problem document, for extensions such as `blockers` or `state`. */
  readonly problem: ProblemDocument;

  constructor(status: number, problem: ProblemDocument, options?: ErrorOptions) {
    super(problem.detail ?? problem.title ?? `API request failed (${status})`, options);
    this.status = status;
    this.code = problem.code ?? UNEXPECTED_RESPONSE;
    this.title = problem.title ?? 'Request failed';
    this.detail = problem.detail;
    this.fieldErrors = Array.isArray(problem.errors) ? problem.errors : [];
    this.requestId = problem.request_id;
    this.retryAfterSeconds = problem.retry_after_seconds;
    this.problem = problem;
  }

  /** The message for one field, if the API reported one. */
  fieldError(field: string): string | undefined {
    return this.fieldErrors.find((error) => error.field === field)?.message;
  }

  /** Field errors as `{ field: message }`, the shape <Field error> and forms expect. */
  fieldErrorMap(): Record<string, string> {
    return Object.fromEntries(this.fieldErrors.map((error) => [error.field, error.message]));
  }

  /** The API could not be reached at all. */
  get isNetworkError(): boolean {
    return this.code === NETWORK_ERROR;
  }
}

/** Narrows an unknown error, optionally to one or more codes. */
export function isApiError(error: unknown, ...codes: string[]): error is ApiError {
  return error instanceof ApiError && (codes.length === 0 || codes.includes(error.code));
}

function isProblemDocument(value: unknown): value is ProblemDocument {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

/** Builds the error for a non-2xx response. Never throws; a malformed body still yields an error. */
export async function apiErrorFromResponse(response: Response): Promise<ApiError> {
  let problem: ProblemDocument = {};
  const contentType = response.headers.get('content-type') ?? '';
  if (contentType.includes('json')) {
    try {
      const body: unknown = await response.clone().json();
      if (isProblemDocument(body)) problem = body;
    } catch {
      // Fall through with an empty document.
    }
  }
  if (problem.retry_after_seconds === undefined) {
    const retryAfter = Number(response.headers.get('retry-after'));
    if (Number.isFinite(retryAfter) && retryAfter > 0) problem.retry_after_seconds = retryAfter;
  }
  problem.title ??= response.statusText || undefined;
  problem.request_id ??= response.headers.get('x-request-id') ?? undefined;
  return new ApiError(response.status, problem);
}

/** Builds the error for a request that failed before any response arrived. */
export function apiErrorFromFailure(cause: unknown): ApiError {
  return new ApiError(
    0,
    {
      code: NETWORK_ERROR,
      title: 'Service unavailable',
      detail: 'We could not reach the service. Check your connection and try again.',
    },
    { cause },
  );
}
