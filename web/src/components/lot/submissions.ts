import { isApiError } from '@/lib/api/errors';
import type { Schema } from '@/lib/api/types';

/**
 * Sends a question for moderation (POST /v1/auctions/{auction_id}/questions).
 * Resolves with the stored question; rejects with an `ApiError`.
 */
export type AskQuestion = (input: Schema<'QuestionInput'>) => Promise<Schema<'SubmittedQuestion'>>;

/**
 * Sends a viewing request (POST /v1/auctions/{auction_id}/viewing-requests).
 * Resolves with the stored request; rejects with an `ApiError`.
 */
export type RequestViewing = (
  input: Schema<'ViewingRequestInput'>,
) => Promise<Schema<'ViewingRequest'>>;

export interface SubmissionProblem {
  /** What to tell the person, in the page. */
  message: string;
  /** Messages for single fields, by the field names of the request body. */
  fields: Record<string, string>;
}

/**
 * Turns a rejected submission into something to show. The API's own explanation is
 * used when there is one; anything unexpected becomes `fallback`.
 */
export function submissionProblem(error: unknown, fallback: string): SubmissionProblem {
  if (!isApiError(error)) return { message: fallback, fields: {} };
  const fields = error.fieldErrorMap();
  if (Object.keys(fields).length > 0) {
    return { message: 'Check the form and send it again.', fields };
  }
  return { message: error.detail ?? fallback, fields: {} };
}
