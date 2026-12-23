'use client';

import { CalendarCheck } from 'lucide-react';
import { useEffect, useId, useRef, useState } from 'react';
import { z } from 'zod';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogBody,
  DialogClose,
  DialogContent,
  DialogFooter,
  DialogTrigger,
} from '@/components/ui/dialog';
import { Field } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { FormErrorSummary, type FormErrorItem } from '@/components/ui/form-error-summary';
import { Icon } from '@/components/ui/icon';
import { Input, Textarea } from '@/components/ui/input';
import { Notice } from '@/components/ui/notice';
import type { Schema } from '@/lib/api/types';
import { submissionProblem, type RequestViewing } from './submissions';

/* The limits of ViewingRequestInput in the contract. */
const viewingSchema = z.object({
  preferred_window: z
    .string()
    .trim()
    .min(3, 'Say when you could come to see the car')
    .max(200, 'Shorten when you could come to 200 characters or fewer'),
  message: z.string().trim().max(1000, 'Shorten your message to 1,000 characters or fewer'),
});

type ViewingField = keyof z.infer<typeof viewingSchema>;

export interface ViewingRequestProps {
  /** The vehicle's name, for the dialog: "2022 Honda Civic RS". */
  lotTitle: string;
  /** Sends the request. Rejections are shown in the dialog. */
  onRequest: RequestViewing;
}

/**
 * "Request a viewing": a button that opens the request form in a dialog and, once
 * the request is stored, is replaced by what was sent and what happens next.
 */
export function ViewingRequest({ lotTitle, onRequest }: ViewingRequestProps) {
  const formId = useId();
  const fieldId = (name: ViewingField) => `${formId}-${name}`;
  const confirmationRef = useRef<HTMLDivElement>(null);

  const [open, setOpen] = useState(false);
  const [errors, setErrors] = useState<Partial<Record<ViewingField, string>>>({});
  const [problem, setProblem] = useState<string>();
  const [pending, setPending] = useState(false);
  const [request, setRequest] = useState<Schema<'ViewingRequest'>>();

  // The button that opened the dialog is gone once a request exists, so focus moves
  // to the confirmation that took its place.
  useEffect(() => {
    if (request) confirmationRef.current?.focus();
  }, [request]);

  const handleSubmit = async (data: FormData) => {
    if (pending) return;
    setProblem(undefined);
    const parsed = viewingSchema.safeParse({
      preferred_window: data.get('preferred_window'),
      message: data.get('message'),
    });
    if (!parsed.success) {
      const next: Partial<Record<ViewingField, string>> = {};
      for (const issue of parsed.error.issues) {
        const field = issue.path[0] as ViewingField;
        next[field] ??= issue.message;
      }
      setErrors(next);
      return;
    }
    setErrors({});
    setPending(true);
    try {
      const { preferred_window, message } = parsed.data;
      const stored = await onRequest(
        message ? { preferred_window, message } : { preferred_window },
      );
      setRequest(stored);
      setOpen(false);
    } catch (error) {
      const outcome = submissionProblem(
        error,
        'Your request could not be sent. Try again in a moment.',
      );
      setErrors({
        preferred_window: outcome.fields.preferred_window,
        message: outcome.fields.message,
      });
      if (!outcome.fields.preferred_window && !outcome.fields.message) setProblem(outcome.message);
    } finally {
      setPending(false);
    }
  };

  if (request) {
    return (
      <div ref={confirmationRef} tabIndex={-1} className="max-w-2xl rounded-md">
        <Notice tone="success" title="Viewing requested" live="polite">
          <p>
            The seller has your request. It is a request, not a booking: the seller confirms or
            declines it, and the reply, with the place to meet, appears in your account.
          </p>
          <p className="mt-2 break-words text-graphite">
            You said you could come: &ldquo;{request.preferred_window}&rdquo;
          </p>
        </Notice>
      </div>
    );
  }

  const summary: FormErrorItem[] = (['preferred_window', 'message'] as const).flatMap((field) =>
    errors[field] ? [{ message: errors[field], fieldId: fieldId(field) }] : [],
  );

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button variant="secondary" iconStart={<Icon icon={CalendarCheck} />}>
          Request a viewing
        </Button>
      </DialogTrigger>
      <DialogContent
        title="Request a viewing"
        description={`Ask the seller of the ${lotTitle} for a time to see the car. This is a request, not a booking.`}
      >
        <Form onSubmit={handleSubmit} className="flex min-h-0 flex-1 flex-col">
          <DialogBody className="flex flex-col gap-5">
            <FormErrorSummary errors={summary} />
            {problem && (
              <Notice tone="error" title="Your request was not sent" live="assertive">
                {problem}
              </Notice>
            )}
            <Field
              label="When could you come?"
              id={fieldId('preferred_window')}
              hint="In your own words, for example: Saturday or Sunday morning, before noon."
              error={errors.preferred_window}
              required
            >
              <Input name="preferred_window" autoComplete="off" />
            </Field>
            <Field
              label="Message to the seller"
              id={fieldId('message')}
              hint="Anything the seller should know, such as bringing your own mechanic. The seller replies through your account."
              error={errors.message}
              optional
            >
              <Textarea name="message" rows={3} />
            </Field>
          </DialogBody>
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="secondary">Cancel</Button>
            </DialogClose>
            <Button type="submit" loading={pending} loadingLabel="Sending your request">
              Send request
            </Button>
          </DialogFooter>
        </Form>
      </DialogContent>
    </Dialog>
  );
}
