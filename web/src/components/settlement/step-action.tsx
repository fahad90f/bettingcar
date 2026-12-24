'use client';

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
import { Textarea } from '@/components/ui/input';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';
import type { SaleRole } from '@/lib/routes';

type Code = Schema<'HandoverStepCode'>;

interface StepWords {
  button: string;
  title: string;
  text: Record<SaleRole, string>;
  evidence?: {
    purpose: 'handover_evidence' | 'transfer_evidence';
    label: string;
    required: boolean;
  };
}

const words: Partial<Record<Code, StepWords>> = {
  documents_ready: {
    button: 'Documents are ready',
    title: 'Are the ownership documents ready?',
    text: {
      seller:
        'Confirm that you have the registration book or smart card and the signed transfer papers, ready to hand over with the car.',
      buyer: '',
    },
  },
  vehicle_collected: {
    button: 'Confirm collection',
    title: 'Has the car changed hands?',
    text: {
      buyer:
        'Compare the car with its lot page first: condition, odometer, chassis number and documents. If something is wrong, report a problem instead.',
      seller: 'Confirm that the buyer has taken the car and its documents.',
    },
    evidence: {
      purpose: 'handover_evidence',
      label: 'Handover receipt or photograph (optional)',
      required: false,
    },
  },
  transfer_submitted: {
    button: 'Application submitted',
    title: 'Have you applied for the transfer?',
    text: {
      buyer: 'Confirm once the transfer application is with the excise authority.',
      seller: '',
    },
  },
  transfer_completed: {
    button: 'Add transfer evidence',
    title: 'Upload the transfer evidence',
    text: {
      buyer:
        'Upload the new registration or the authority’s receipt. The seller and our staff can open it.',
      seller: '',
    },
    evidence: {
      purpose: 'transfer_evidence',
      label: 'Transfer receipt or new registration',
      required: true,
    },
  },
  completion_confirmed: {
    button: 'Confirm the handover',
    title: 'Is everything complete?',
    text: {
      buyer:
        'Confirm only when you have the car, its documents and the transfer. The seller’s proceeds become due when both of you have confirmed.',
      seller: 'Confirm that the car, the documents and the transfer are done.',
    },
  },
};

/** The one thing the person can do for a step of the handover, asked before it is recorded. */
export function StepAction({
  settlementId,
  code,
  side,
}: {
  settlementId: string;
  code: Code;
  side: SaleRole;
}) {
  const router = useRouter();
  const form = useSubmission();
  const [open, setOpen] = useState(false);
  const [evidence, setEvidence] = useState<string | null>(null);
  const step = words[code];
  if (!step) return null;

  async function confirm(data: FormData) {
    if (step?.evidence?.required && !evidence) {
      form.reject({ evidence_asset_id: 'Upload the evidence first.' });
      return;
    }
    const note = String(data.get('note') ?? '').trim();
    const result = await form.run(() =>
      unwrap(
        api.POST('/v1/me/settlements/{id}/steps/{code}/confirm', {
          params: { path: { id: settlementId, code } },
          body: {
            ...(evidence ? { evidence_asset_id: evidence } : {}),
            ...(note ? { note } : {}),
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
        <Button size="sm">{step.button}</Button>
      </DialogTrigger>
      <DialogContent title={step.title} description={step.text[side]}>
        <Form onSubmit={confirm}>
          <DialogBody className="flex flex-col gap-5">
            <FormProblem message={form.message} />
            {step.evidence && (
              <FileUpload
                label={step.evidence.label}
                target={{ purpose: step.evidence.purpose, settlement_id: settlementId }}
                error={form.fields.evidence_asset_id}
                onUploaded={(asset) => setEvidence(asset.id)}
              />
            )}
            <Field label="Note" optional error={form.fields.note}>
              <Textarea name="note" rows={2} maxLength={500} />
            </Field>
          </DialogBody>
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="secondary">Not yet</Button>
            </DialogClose>
            <Button type="submit" loading={form.busy} loadingLabel="Recording">
              Confirm
            </Button>
          </DialogFooter>
        </Form>
      </DialogContent>
    </Dialog>
  );
}
