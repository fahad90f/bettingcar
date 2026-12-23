import { describe, expect, it } from 'vitest';
import { ApiError } from '@/lib/api/errors';
import { submissionProblem } from './submissions';

const FALLBACK = 'It could not be sent.';

describe('submissionProblem', () => {
  it('uses the explanation the API gives', () => {
    const error = new ApiError(409, {
      code: 'questions_closed',
      detail: 'Questions closed when the auction ended.',
    });
    expect(submissionProblem(error, FALLBACK)).toEqual({
      message: 'Questions closed when the auction ended.',
      fields: {},
    });
  });

  it('puts field errors on their fields', () => {
    const error = new ApiError(400, {
      code: 'validation_failed',
      detail: 'The request is not valid.',
      errors: [{ field: 'body', code: 'too_short', message: 'Write at least 5 characters' }],
    });
    expect(submissionProblem(error, FALLBACK)).toEqual({
      message: 'Check the form and send it again.',
      fields: { body: 'Write at least 5 characters' },
    });
  });

  it('never shows the text of an unexpected error', () => {
    expect(submissionProblem(new TypeError('x is undefined'), FALLBACK)).toEqual({
      message: FALLBACK,
      fields: {},
    });
    expect(submissionProblem(new ApiError(500, { code: 'internal' }), FALLBACK).message).toBe(
      FALLBACK,
    );
  });
});
