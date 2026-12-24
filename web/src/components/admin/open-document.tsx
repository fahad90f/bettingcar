'use client';

import { ArrowUpRight } from 'lucide-react';
import { useState } from 'react';
import { useSubmission } from '@/components/auth/use-submission';
import { FormProblem } from '@/components/auth/form-problem';
import { Button, type ButtonSize } from '@/components/ui/button';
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
import { buttonClasses } from '@/components/ui/button-styles';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import { formatBytes, formatTime } from '@/lib/format';
import { reasonProblem } from './action-problem.logic';

/** The API keeps up to this much of the reason for opening a file. */
const ACCESS_REASON_MAX = 500;

/**
 * Opens the original of a private file. The person says why, the API records who asked
 * and answers with a link that works for a few minutes, and only then is there anything
 * to open: the page itself never holds the address of a private file.
 */
export function OpenDocument({
  assetId,
  name,
  size = 'sm',
}: {
  assetId: string;
  /** What the file is, for the button's name and the dialog: "Ownership document". */
  name: string;
  size?: ButtonSize;
}) {
  const [open, setOpen] = useState(false);
  const [access, setAccess] = useState<Schema<'AdminMediaAccess'> | null>(null);
  const form = useSubmission();

  async function ask(data: FormData) {
    const reason = String(data.get('reason') ?? '').trim();
    const missing = reasonProblem(reason);
    if (missing) {
      form.reject({ reason: missing }, 'Say why the file is being opened.');
      return;
    }
    const granted = await form.run(() =>
      unwrap(
        api.GET('/v1/admin/media/{asset_id}/access', {
          params: { path: { asset_id: assetId }, query: { reason } },
        }),
      ),
    );
    if (granted) setAccess(granted);
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        setAccess(null);
        setOpen(next);
      }}
    >
      <DialogTrigger asChild>
        <Button variant="secondary" size={size} aria-label={`Open: ${name}`}>
          Open
        </Button>
      </DialogTrigger>
      <DialogContent
        title={`Open: ${name}`}
        description="A private file. Each time one is opened, your name, the time and your reason go into the audit log. Do not copy it or pass the link on."
        size="sm"
      >
        {access ? (
          <DialogBody className="flex flex-col items-start gap-4">
            <p role="status" className="text-body">
              The link is ready and works until{' '}
              <span className="tabular">{formatTime(access.expires_at)}</span>.
            </p>
            {/* A plain link: the router must not fetch the file ahead of the click. */}
            <a
              href={access.url}
              target="_blank"
              rel="noopener noreferrer"
              className={buttonClasses({ variant: 'primary' })}
            >
              <span>Open the file</span>
              <Icon icon={ArrowUpRight} size="sm" />
              <span className="sr-only">(opens in a new tab)</span>
            </a>
            <p className="text-small wrap-anywhere text-graphite">
              {access.filename ?? 'No file name'}, {access.content_type},{' '}
              {formatBytes(access.byte_size)}
            </p>
          </DialogBody>
        ) : (
          <Form onSubmit={ask}>
            <DialogBody className="flex flex-col gap-5">
              <FormProblem message={form.message} />
              <Field label="Why do you need to see it?" error={form.fields.reason}>
                <Textarea name="reason" rows={3} maxLength={ACCESS_REASON_MAX} />
              </Field>
            </DialogBody>
            <DialogFooter>
              <DialogClose asChild>
                <Button variant="secondary">Cancel</Button>
              </DialogClose>
              <Button type="submit" loading={form.busy} loadingLabel="Asking for the link">
                Get the link
              </Button>
            </DialogFooter>
          </Form>
        )}
      </DialogContent>
    </Dialog>
  );
}
