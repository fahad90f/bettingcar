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
import type { Schema } from '@/lib/api/types';

type Reply = Schema<'ViewingResponseInput'>['status'];

const words = {
  confirmed: {
    open: 'Confirm',
    title: 'Confirm this viewing',
    description: 'Tell them when and where to meet. Only they, you and staff can read it.',
    label: 'When and where to meet',
    noteNeeded: true,
    send: 'Confirm the viewing',
    done: 'The viewing is confirmed',
    variant: 'primary',
  },
  declined: {
    open: 'Decline',
    title: 'Decline this viewing',
    description: 'They are told that this viewing will not take place.',
    label: 'A reason or another time',
    noteNeeded: false,
    send: 'Decline the viewing',
    done: 'The viewing is declined',
    variant: 'secondary',
  },
  cancelled: {
    open: 'Cancel the viewing',
    title: 'Cancel this viewing',
    description: 'You had confirmed it. They are told at once that it will not take place.',
    label: 'What has changed',
    noteNeeded: false,
    send: 'Cancel the viewing',
    done: 'The viewing is cancelled',
    variant: 'secondary',
  },
} as const satisfies Record<Reply, object>;

/** Replies to somebody who asked to see the car. */
export function ViewingResponse({
  requestId,
  reply,
  subject,
}: {
  requestId: string;
  reply: Reply;
  /** Whose request it is, for a screen reader: "Bidder 4". */
  subject: string;
}) {
  const router = useRouter();
  const form = useSubmission();
  const [open, setOpen] = useState(false);
  const text = words[reply];

  async function send(data: FormData) {
    const note = String(data.get('response_note') ?? '').trim();
    if (text.noteNeeded && !note) {
      form.reject({ response_note: 'Say when and where to meet.' });
      return;
    }
    const sent = await form.run(() =>
      unwrap(
        api.POST('/v1/seller/viewing-requests/{id}/respond', {
          params: { path: { id: requestId } },
          body: { status: reply, ...(note ? { response_note: note } : {}) },
        }),
      ),
    );
    if (!sent) return;
    setOpen(false);
    announce(text.done);
    router.refresh();
  }

  return (
    <Dialog open={open} onOpenChange={(next) => !form.busy && setOpen(next)}>
      <DialogTrigger asChild>
        <Button size="sm" variant={text.variant}>
          {text.open}
          <span className="sr-only">: {subject}</span>
        </Button>
      </DialogTrigger>
      <DialogContent title={text.title} description={text.description}>
        <Form onSubmit={send}>
          <DialogBody className="flex flex-col gap-4">
            <FormProblem message={form.message} />
            <Field label={text.label} optional={!text.noteNeeded} error={form.fields.response_note}>
              <Textarea name="response_note" rows={4} maxLength={1000} />
            </Field>
          </DialogBody>
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="secondary">Back</Button>
            </DialogClose>
            <Button type="submit" loading={form.busy} loadingLabel="Sending">
              {text.send}
            </Button>
          </DialogFooter>
        </Form>
      </DialogContent>
    </Dialog>
  );
}
