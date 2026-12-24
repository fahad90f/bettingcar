'use client';

import { Flag } from 'lucide-react';
import { useState } from 'react';
import { submissionProblem, type SubmissionProblem } from '@/components/lot/submissions';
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
import { Input, Textarea } from '@/components/ui/input';
import { Notice } from '@/components/ui/notice';
import { Select, SelectItem } from '@/components/ui/select';
import { Text } from '@/components/ui/typography';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';

type Reason = Schema<'ReportReason'>;

const reasons: Record<Reason, string> = {
  inaccurate_description: 'The description is not accurate',
  misleading_photos: 'The photographs are misleading',
  suspected_fraud: 'I suspect fraud',
  ownership_concern: 'I doubt the seller may sell this car',
  other: 'Something else',
};

/** Reports a lot to staff. Open to visitors, who leave an address for the reply. */
export function ReportLot({ auctionId, signedIn }: { auctionId: string; signedIn: boolean }) {
  const [open, setOpen] = useState(false);
  const [reason, setReason] = useState<Reason | ''>('');
  const [details, setDetails] = useState('');
  const [email, setEmail] = useState('');
  const [problem, setProblem] = useState<SubmissionProblem | null>(null);
  const [busy, setBusy] = useState(false);
  const [reference, setReference] = useState<number | null>(null);
  const [sent, setSent] = useState(false);

  async function send() {
    const fields: Record<string, string> = {};
    if (!reason) fields.reason_code = 'Choose what is wrong.';
    if (details.trim().length < 10)
      fields.details = 'Describe the problem in at least 10 characters.';
    if (!signedIn && !email.trim()) fields.reporter_email = 'Enter an address staff can reply to.';
    if (!reason || Object.keys(fields).length > 0) {
      setProblem({ message: 'Check the form and send it again.', fields });
      return;
    }
    setBusy(true);
    setProblem(null);
    try {
      const receipt = await unwrap(
        api.POST('/v1/auctions/{auction_id}/reports', {
          params: { path: { auction_id: auctionId } },
          body: {
            reason_code: reason,
            details: details.trim(),
            ...(signedIn ? {} : { reporter_email: email.trim() }),
          },
        }),
      );
      setReference(receipt.case_number);
      setSent(true);
      setDetails('');
    } catch (error) {
      setProblem(submissionProblem(error, 'The report was not sent. Try again in a moment.'));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (next) {
          setSent(false);
          setProblem(null);
        }
      }}
    >
      <DialogTrigger asChild>
        <Button variant="quiet" size="sm" iconStart={<Icon icon={Flag} size="sm" />}>
          Report a problem with this lot
        </Button>
      </DialogTrigger>
      <DialogContent
        title="Report a problem"
        description="Staff read every report. The seller is not told who sent it."
      >
        {sent ? (
          <>
            <DialogBody>
              <Notice tone="success" title="Report received" live="polite">
                {reference !== null && `Your case number is ${reference}. `}
                Staff will review the lot and may contact you.
              </Notice>
            </DialogBody>
            <DialogFooter>
              <DialogClose asChild>
                <Button>Close</Button>
              </DialogClose>
            </DialogFooter>
          </>
        ) : (
          <Form onSubmit={send}>
            <DialogBody className="flex flex-col gap-5">
              {problem && (
                <Notice tone="error" live="assertive">
                  {problem.message}
                </Notice>
              )}
              <Field label="What is wrong?" error={problem?.fields.reason_code}>
                <Select
                  value={reason}
                  onValueChange={(value) => setReason(value as Reason)}
                  placeholder="Choose a reason"
                >
                  {(Object.keys(reasons) as Reason[]).map((code) => (
                    <SelectItem key={code} value={code}>
                      {reasons[code]}
                    </SelectItem>
                  ))}
                </Select>
              </Field>
              <Field label="Details" error={problem?.fields.details}>
                <Textarea
                  value={details}
                  maxLength={2000}
                  onChange={(event) => setDetails(event.target.value)}
                />
              </Field>
              {!signedIn && (
                <Field
                  label="Your email address"
                  hint="Only staff see it."
                  error={problem?.fields.reporter_email}
                >
                  <Input
                    type="email"
                    autoComplete="email"
                    value={email}
                    onChange={(event) => setEmail(event.target.value)}
                  />
                </Field>
              )}
              <Text size="small" tone="muted">
                Do not include passwords, bank details or copies of documents.
              </Text>
            </DialogBody>
            <DialogFooter>
              <DialogClose asChild>
                <Button variant="secondary">Cancel</Button>
              </DialogClose>
              <Button type="submit" loading={busy} loadingLabel="Sending your report">
                Send report
              </Button>
            </DialogFooter>
          </Form>
        )}
      </DialogContent>
    </Dialog>
  );
}
