'use client';

import { TriangleAlert } from 'lucide-react';
import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { FormProblem } from '@/components/auth/form-problem';
import { useSubmission } from '@/components/auth/use-submission';
import { FileUpload } from '@/components/uploads/file-upload';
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
import { Icon } from '@/components/ui/icon';
import { Textarea } from '@/components/ui/input';
import { Select, SelectItem } from '@/components/ui/select';
import { Text } from '@/components/ui/typography';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { disputeReasons } from './settlement-words';

type Reason = Schema<'DisputeReason'>;

/** Opens a dispute: what is wrong, in the person's words, with evidence only staff read. */
export function OpenDispute({ settlementId }: { settlementId: string }) {
  const router = useRouter();
  const form = useSubmission();
  const [open, setOpen] = useState(false);
  const [reason, setReason] = useState<Reason | ''>('');
  const [files, setFiles] = useState<{ id: string; name: string }[]>([]);

  async function send(data: FormData) {
    const details = String(data.get('details') ?? '').trim();
    if (!reason || details.length < 10) {
      form.reject({
        ...(reason ? {} : { reason_code: 'Choose what is wrong.' }),
        ...(details.length >= 10
          ? {}
          : { details: 'Describe the problem in at least 10 characters.' }),
      });
      return;
    }
    const result = await form.run(() =>
      unwrap(
        api.POST('/v1/me/settlements/{id}/disputes', {
          params: { path: { id: settlementId } },
          body: {
            reason_code: reason,
            details,
            ...(files.length > 0 ? { evidence_asset_ids: files.map((file) => file.id) } : {}),
          },
        }),
      ),
    );
    if (result) {
      setOpen(false);
      router.refresh();
    }
  }

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button variant="secondary" iconStart={<Icon icon={TriangleAlert} />}>
          Report a problem
        </Button>
      </DialogTrigger>
      <DialogContent
        title="Report a problem with this sale"
        description="The sale is put on hold and staff take the case. The other side is told that you reported a problem."
      >
        <Form onSubmit={send}>
          <DialogBody className="flex flex-col gap-5">
            <FormProblem message={form.message} />
            <Field label="What is wrong?" error={form.fields.reason_code}>
              <Select
                value={reason}
                onValueChange={(value) => setReason(value as Reason)}
                placeholder="Choose a reason"
              >
                {(Object.keys(disputeReasons) as Reason[]).map((code) => (
                  <SelectItem key={code} value={code}>
                    {disputeReasons[code]}
                  </SelectItem>
                ))}
              </Select>
            </Field>
            <Field label="What happened, and what would put it right?" error={form.fields.details}>
              <Textarea name="details" rows={5} maxLength={4000} />
            </Field>
            <FileUpload
              key={files.length}
              label="Photographs or documents (optional)"
              hint="Only our staff can open them."
              target={{ purpose: 'dispute_evidence', settlement_id: settlementId }}
              onUploaded={(asset) =>
                setFiles((list) => [
                  ...list,
                  { id: asset.id, name: asset.original_filename ?? 'File' },
                ])
              }
            />
            {files.length > 0 && (
              <ul className="text-small text-graphite">
                {files.map((file) => (
                  <li key={file.id}>{file.name}</li>
                ))}
              </ul>
            )}
          </DialogBody>
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="secondary">Cancel</Button>
            </DialogClose>
            <Button type="submit" loading={form.busy} loadingLabel="Sending">
              Send to staff
            </Button>
          </DialogFooter>
        </Form>
      </DialogContent>
    </Dialog>
  );
}

/** Writes to the staff who handle a case about this sale. */
export function CaseMessageForm({
  settlementId,
  caseNumber,
}: {
  settlementId: string;
  caseNumber: number;
}) {
  const router = useRouter();
  const form = useSubmission();
  const [body, setBody] = useState('');

  async function send() {
    if (!body.trim()) {
      form.reject({ body: 'Write a message.' });
      return;
    }
    const result = await form.run(() =>
      unwrap(
        api.POST('/v1/me/settlements/{id}/messages', {
          params: { path: { id: settlementId } },
          body: { case_number: caseNumber, body: body.trim() },
        }),
      ),
    );
    if (result) {
      setBody('');
      router.refresh();
    }
  }

  return (
    <Form onSubmit={send} className="flex max-w-xl flex-col gap-4">
      <FormProblem message={form.message} />
      <Field label="Message to staff" error={form.fields.body}>
        <Textarea
          rows={3}
          maxLength={4000}
          value={body}
          onChange={(event) => setBody(event.target.value)}
        />
      </Field>
      <div className="flex flex-wrap items-center gap-4">
        <Button type="submit" variant="secondary" loading={form.busy} loadingLabel="Sending">
          Send message
        </Button>
        <Text size="small" tone="muted">
          The other side of the sale does not see it.
        </Text>
      </div>
    </Form>
  );
}
