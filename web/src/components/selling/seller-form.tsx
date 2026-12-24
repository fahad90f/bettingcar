'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { FormProblem } from '@/components/auth/form-problem';
import { useSubmission } from '@/components/auth/use-submission';
import { FileUpload } from '@/components/uploads/file-upload';
import { announce } from '@/components/ui/announcer';
import { Button } from '@/components/ui/button';
import { Radio, RadioGroup } from '@/components/ui/choice';
import { Field } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { Input } from '@/components/ui/input';
import { Text } from '@/components/ui/typography';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';

/** Who is selling: a person or a dealer. Saving and sending for review are one step. */
export function SellerForm({ profile }: { profile: Schema<'SellerProfile'> }) {
  const router = useRouter();
  const form = useSubmission();
  const [type, setType] = useState(profile.seller_type);
  const [document, setDocument] = useState(profile.id_document_asset_id);
  const [saved, setSaved] = useState(false);
  const dealer = type === 'dealer';

  async function send(data: FormData, submit: boolean) {
    const text = (name: string) => String(data.get(name) ?? '').trim();
    const national = text('national_id_number');
    setSaved(false);
    const done = await form.run(async () => {
      await unwrap(
        api.PUT('/v1/seller/profile', {
          body: {
            seller_type: type,
            legal_name: text('legal_name') || null,
            business_name: dealer ? text('business_name') || null : null,
            address_line: text('address_line') || null,
            city: text('city') || null,
            id_document_asset_id: document,
            ...(national ? { national_id_number: national } : {}),
          },
        }),
      );
      if (submit) await unwrap(api.POST('/v1/seller/profile/submit'));
      return true;
    });
    if (!done) return;
    if (submit) announce('Your seller profile is with staff');
    else setSaved(true);
    router.refresh();
  }

  return (
    <Form
      onSubmit={(data, event) => {
        const { submitter } = event.nativeEvent as SubmitEvent;
        return send(data, submitter?.getAttribute('value') !== 'draft');
      }}
      onChange={() => setSaved(false)}
      className="flex max-w-lg flex-col gap-6"
    >
      <FormProblem message={form.message} />
      <div>
        <p id="seller-type" className="mb-2 text-small font-medium text-ink">
          Who is selling?
        </p>
        <RadioGroup
          value={type}
          onValueChange={(value) => setType(value as Schema<'SellerType'>)}
          aria-labelledby="seller-type"
        >
          <Radio value="individual" description="You sell your own car, or one for somebody else.">
            A private person
          </Radio>
          <Radio
            value="dealer"
            description="You sell for a business. Its trading name is not published."
          >
            A dealer
          </Radio>
        </RadioGroup>
      </div>
      {dealer && (
        <Field label="Trading name" error={form.fields.business_name}>
          <Input
            name="business_name"
            autoComplete="organization"
            maxLength={120}
            defaultValue={profile.business_name ?? ''}
          />
        </Field>
      )}
      <Field
        label="Full legal name"
        hint={
          dealer
            ? 'Of the person who answers for the business, as on the identity document.'
            : 'As on your identity document.'
        }
        error={form.fields.legal_name}
      >
        <Input
          name="legal_name"
          autoComplete="name"
          maxLength={120}
          defaultValue={profile.legal_name ?? ''}
        />
      </Field>
      <Field label="Address" hint="Never published." error={form.fields.address_line}>
        <Input
          name="address_line"
          autoComplete="street-address"
          maxLength={200}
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
      <div className="flex flex-wrap items-center gap-3">
        <Button type="submit" value="submit" loading={form.busy} loadingLabel="Sending">
          Send for review
        </Button>
        <Button type="submit" value="draft" variant="secondary" disabled={form.busy}>
          Save for later
        </Button>
        <span role="status" className="text-small text-graphite">
          {saved && 'Saved. It has not been sent yet.'}
        </span>
      </div>
      <Text size="small" tone="muted">
        You can already prepare a listing, and submit it once the profile has been sent.
      </Text>
    </Form>
  );
}
