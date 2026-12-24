'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { FormProblem } from '@/components/auth/form-problem';
import { useSubmission } from '@/components/auth/use-submission';
import { FileUpload } from '@/components/uploads/file-upload';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { Input } from '@/components/ui/input';
import { Text } from '@/components/ui/typography';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';

/** The details staff need to approve a bidder. Saving and sending are one step. */
export function BidderForm({ profile }: { profile: Schema<'BidderProfile'> }) {
  const router = useRouter();
  const form = useSubmission();
  const [document, setDocument] = useState(profile.id_document_asset_id);

  async function send(data: FormData, submit: boolean) {
    const text = (name: string) => String(data.get(name) ?? '').trim();
    const national = text('national_id_number');
    const saved = await form.run(async () => {
      await unwrap(
        api.PUT('/v1/me/bidder-profile', {
          body: {
            legal_name: text('legal_name') || null,
            address_line: text('address_line') || null,
            city: text('city') || null,
            id_document_asset_id: document,
            ...(national ? { national_id_number: national } : {}),
          },
        }),
      );
      if (submit) await unwrap(api.POST('/v1/me/bidder-profile/submit'));
      return true;
    });
    if (saved) router.refresh();
  }

  return (
    <Form
      onSubmit={(data, event) => {
        const { submitter } = event.nativeEvent as SubmitEvent;
        return send(data, submitter?.getAttribute('value') !== 'draft');
      }}
      className="flex max-w-lg flex-col gap-6"
    >
      <FormProblem message={form.message} />
      <Field
        label="Full legal name"
        hint="As on your identity document."
        error={form.fields.legal_name}
      >
        <Input
          name="legal_name"
          autoComplete="name"
          maxLength={160}
          defaultValue={profile.legal_name ?? ''}
        />
      </Field>
      <Field label="Address" error={form.fields.address_line}>
        <Input
          name="address_line"
          autoComplete="street-address"
          maxLength={240}
          defaultValue={profile.address_line ?? ''}
        />
      </Field>
      <Field label="City" error={form.fields.city}>
        <Input
          name="city"
          autoComplete="address-level2"
          maxLength={80}
          defaultValue={profile.city ?? ''}
        />
      </Field>
      <Field
        label="National identity number"
        hint={
          profile.national_id_last4
            ? `A number ending in ${profile.national_id_last4} is stored. Fill this in only to replace it.`
            : 'Encrypted when we receive it. Nobody can read it back in full on this page.'
        }
        error={form.fields.national_id_number}
      >
        <Input
          name="national_id_number"
          autoComplete="off"
          inputMode="numeric"
          maxLength={32}
          placeholder="00000-0000000-0"
        />
      </Field>
      <FileUpload
        label="Identity document"
        hint="A photograph or scan of your identity card. Private: only the staff who review it can open it."
        target={{ purpose: 'identity_document' }}
        current={document ? { name: null } : null}
        error={form.fields.id_document_asset_id}
        onUploaded={(asset) => setDocument(asset.id)}
      />
      <div className="flex flex-wrap gap-3">
        <Button type="submit" value="submit" loading={form.busy} loadingLabel="Sending">
          Send for approval
        </Button>
        <Button type="submit" value="draft" variant="secondary" disabled={form.busy}>
          Save for later
        </Button>
      </div>
      <Text size="small" tone="muted">
        This is not a credit check. Staff compare the details with your document.
      </Text>
    </Form>
  );
}
