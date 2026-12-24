'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { FormProblem } from '@/components/auth/form-problem';
import { useSubmission } from '@/components/auth/use-submission';
import { announce } from '@/components/ui/announcer';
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
import { Textarea } from '@/components/ui/input';
import { api, unwrap } from '@/lib/api/client';

/** Answers a published question. Staff read the answer before anybody else does. */
export function AnswerForm({
  questionId,
  question,
  again,
}: {
  questionId: string;
  question: string;
  /** Whether an earlier answer was refused. */
  again: boolean;
}) {
  const router = useRouter();
  const form = useSubmission();
  const [open, setOpen] = useState(false);

  async function send(data: FormData) {
    const body = String(data.get('body') ?? '').trim();
    if (!body) {
      form.reject({ body: 'Write an answer first.' });
      return;
    }
    const sent = await form.run(() =>
      unwrap(
        api.POST('/v1/seller/questions/{id}/answer', {
          params: { path: { id: questionId } },
          body: { body },
        }),
      ),
    );
    if (!sent) return;
    setOpen(false);
    announce('Your answer is with staff. It is published once they have read it.');
    router.refresh();
  }

  return (
    <Dialog open={open} onOpenChange={(next) => !form.busy && setOpen(next)}>
      <DialogTrigger asChild>
        <Button size="sm">
          {again ? 'Write another answer' : 'Answer'}
          <span className="sr-only">: {question}</span>
        </Button>
      </DialogTrigger>
      <DialogContent
        title="Answer the question"
        description="Staff read your answer first. Once published it counts as your statement about the car."
      >
        <Form onSubmit={send}>
          <DialogBody className="flex flex-col gap-5">
            <FormProblem message={form.message} />
            <blockquote className="border-l-2 border-control pl-4 break-words whitespace-pre-line">
              {question}
            </blockquote>
            <Field label="Your answer" hint="No contact details." error={form.fields.body}>
              <Textarea name="body" rows={5} maxLength={2000} />
            </Field>
          </DialogBody>
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="secondary">Cancel</Button>
            </DialogClose>
            <Button type="submit" loading={form.busy} loadingLabel="Sending">
              Send the answer
            </Button>
          </DialogFooter>
        </Form>
      </DialogContent>
    </Dialog>
  );
}
