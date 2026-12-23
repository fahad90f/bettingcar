'use client';

import { useId, useState } from 'react';
import { z } from 'zod';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { FormErrorSummary } from '@/components/ui/form-error-summary';
import { Textarea } from '@/components/ui/input';
import { Notice } from '@/components/ui/notice';
import type { Schema } from '@/lib/api/types';
import { submissionProblem, type AskQuestion } from './submissions';

/* The limits of QuestionInput in the contract. */
const questionSchema = z.object({
  body: z
    .string()
    .trim()
    .min(5, 'Write your question in at least 5 characters')
    .max(1000, 'Shorten your question to 1,000 characters or fewer'),
});

export interface QuestionFormProps {
  /** Sends the question. Rejections are shown in the form. */
  onAsk: AskQuestion;
}

/** The form that sends a question to moderation and says what happens to it next. */
export function QuestionForm({ onAsk }: QuestionFormProps) {
  const fieldId = `${useId()}-body`;
  const [fieldError, setFieldError] = useState<string>();
  const [problem, setProblem] = useState<string>();
  const [pending, setPending] = useState(false);
  const [sent, setSent] = useState<Schema<'SubmittedQuestion'>>();
  // A new key gives the next question an empty box.
  const [round, setRound] = useState(0);

  const handleSubmit = async (data: FormData) => {
    if (pending) return;
    setProblem(undefined);
    setSent(undefined);
    const parsed = questionSchema.safeParse({ body: data.get('body') });
    if (!parsed.success) {
      setFieldError(parsed.error.issues[0]?.message);
      return;
    }
    setFieldError(undefined);
    setPending(true);
    try {
      setSent(await onAsk(parsed.data));
      setRound((current) => current + 1);
    } catch (error) {
      const outcome = submissionProblem(
        error,
        'Your question could not be sent. Try again in a moment.',
      );
      if (outcome.fields.body) setFieldError(outcome.fields.body);
      else setProblem(outcome.message);
    } finally {
      setPending(false);
    }
  };

  return (
    <Form onSubmit={handleSubmit} className="flex max-w-2xl flex-col gap-4">
      <FormErrorSummary errors={fieldError ? [{ message: fieldError, fieldId }] : []} />
      {problem && (
        <Notice tone="error" title="Your question was not sent" live="assertive">
          {problem}
        </Notice>
      )}
      {sent && (
        <Notice tone="success" title="Question sent for review" live="polite">
          <p>
            It appears here once staff have read and published it, with the answer when there is
            one. Until then nobody else can see it.
          </p>
          <p className="mt-2 break-words whitespace-pre-line text-graphite">
            You asked: &ldquo;{sent.body}&rdquo;
          </p>
        </Notice>
      )}
      <Field
        label="Your question"
        id={fieldId}
        hint="Between 5 and 1,000 characters. Ask about the car; where and when to meet is arranged through a viewing request."
        error={fieldError}
        required
      >
        <Textarea key={round} name="body" rows={4} />
      </Field>
      <div>
        <Button type="submit" loading={pending} loadingLabel="Sending your question">
          Send question
        </Button>
      </div>
    </Form>
  );
}
