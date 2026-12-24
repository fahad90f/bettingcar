'use client';

import { useCallback, useState } from 'react';
import { isApiError, type ApiError } from '@/lib/api/client';

export interface Submission {
  busy: boolean;
  /** What went wrong with the last attempt, to show above the form. */
  message: string | null;
  /** Messages for single fields, by the names the API uses. */
  fields: Readonly<Record<string, string>>;
  /** Shows a problem found in the browser, before anything is sent. */
  reject: (fields: Record<string, string>, message?: string) => void;
  /**
   * Runs a request. Returns its result, or undefined after showing what went wrong.
   * `words` can replace the API's explanation for the codes a page wants to word itself.
   */
  run: <T>(
    request: () => Promise<T>,
    words?: (error: ApiError) => string | undefined,
  ) => Promise<T | undefined>;
}

const CHECK = 'Check the form and try again.';

export function waitWords(error: ApiError): string {
  const seconds = error.retryAfterSeconds ?? 0;
  if (!seconds) return 'Too many attempts. Wait a few minutes and try again.';
  const minutes = Math.ceil(seconds / 60);
  return `Too many attempts. Try again in ${minutes === 1 ? 'a minute' : `${minutes} minutes`}.`;
}

/** The state every form shares: busy, one message, messages for fields. */
export function useSubmission(): Submission {
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState<string | null>(null);
  const [fields, setFields] = useState<Record<string, string>>({});

  const reject = useCallback((next: Record<string, string>, text: string = CHECK) => {
    setFields(next);
    setMessage(text);
  }, []);

  const run = useCallback<Submission['run']>(async (request, words) => {
    setBusy(true);
    setMessage(null);
    setFields({});
    try {
      return await request();
    } catch (error) {
      if (!isApiError(error)) throw error;
      const byField = error.fieldErrorMap();
      setFields(byField);
      setMessage(
        words?.(error) ??
          (error.status === 429
            ? waitWords(error)
            : Object.keys(byField).length > 0
              ? CHECK
              : (error.detail ?? 'That did not work. Try again in a moment.')),
      );
      return undefined;
    } finally {
      setBusy(false);
    }
  }, []);

  return { busy, message, fields, reject, run };
}
