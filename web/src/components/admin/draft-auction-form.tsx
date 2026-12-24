'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { Textarea } from '@/components/ui/input';
import { LinkButton } from '@/components/ui/link';
import { toast } from '@/components/ui/toast';
import { api, isApiError, unwrap } from '@/lib/api/client';
import { serverNow } from '@/lib/clock';
import { fromMarketInput } from '@/lib/format';
import { adminRecordPath } from '@/lib/routes';
import { ActionNotice } from './action-notice';
import {
  describeProblem,
  reasonProblem,
  REASON_MAX,
  type ActionProblem,
} from './action-problem.logic';
import { AuctionTermsFields } from './auction-terms-fields';
import { termsProblems, type AuctionTermsValues } from './auction-terms.logic';

/** Drafts the auction of an approved listing. A draft is not public and binds nobody. */
export function DraftAuctionForm({
  listingId,
  recordedReserve,
  initial,
}: {
  listingId: string;
  /** The reserve on the listing, or null when the seller set none. */
  recordedReserve: string | null;
  initial: AuctionTermsValues;
}) {
  const router = useRouter();
  const [values, setValues] = useState(initial);
  const [errors, setErrors] = useState<Readonly<Record<string, string>>>({});
  const [problem, setProblem] = useState<ActionProblem | null>(null);
  const [busy, setBusy] = useState(false);

  async function submit(data: FormData) {
    const reason = String(data.get('reason') ?? '').trim();
    const missing = reasonProblem(reason);
    const found: Record<string, string> = {
      ...termsProblems(values, recordedReserve, serverNow()),
      ...(missing ? { reason: missing } : {}),
    };
    setErrors(found);
    setProblem(null);
    const starts = fromMarketInput(values.starts);
    const ends = fromMarketInput(values.ends);
    if (Object.keys(found).length > 0 || !starts || !ends) {
      requestAnimationFrame(() =>
        document.querySelector<HTMLElement>('main [aria-invalid="true"]')?.focus(),
      );
      return;
    }
    setBusy(true);
    try {
      const auction = await unwrap(
        api.POST('/v1/admin/auctions', {
          body: {
            listing_id: listingId,
            opening_bid: values.opening,
            increment: values.increment,
            reserve: values.reserveChoice === 'reserve' ? values.reserve : null,
            starts_at: starts,
            ends_at: ends,
            reason,
          },
        }),
      );
      toast({ title: 'Draft saved' });
      router.push(adminRecordPath('auction', auction.auction_id));
      router.refresh();
    } catch (error) {
      if (!isApiError(error)) throw error;
      const fields = error.fieldErrorMap();
      setErrors({
        ...fields,
        ...(fields.opening_bid ? { opening: fields.opening_bid } : {}),
        ...(fields.starts_at ? { starts: fields.starts_at } : {}),
        ...(fields.ends_at ? { ends: fields.ends_at } : {}),
      });
      setProblem(describeProblem(error));
      setBusy(false);
    }
  }

  return (
    <Form onSubmit={submit} className="flex max-w-2xl flex-col gap-6">
      {problem && <ActionNotice problem={problem} onReload={() => router.refresh()} />}
      <AuctionTermsFields values={values} onChange={setValues} errors={errors} />
      <Field label="Reason" hint="Stored in the audit log with your name." error={errors.reason}>
        <Textarea name="reason" rows={3} maxLength={REASON_MAX} />
      </Field>
      <div className="flex flex-wrap gap-3">
        <Button type="submit" loading={busy} loadingLabel="Saving the draft">
          Save the draft
        </Button>
        <LinkButton variant="secondary" href={adminRecordPath('listing', listingId)}>
          Back to the listing
        </LinkButton>
      </div>
    </Form>
  );
}
