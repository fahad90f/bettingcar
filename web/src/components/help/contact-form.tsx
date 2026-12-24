'use client';

import { useState } from 'react';
import { submissionProblem, type SubmissionProblem } from '@/components/lot/submissions';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Form } from '@/components/ui/form';
import { Input, Textarea } from '@/components/ui/input';
import { Notice } from '@/components/ui/notice';
import { Select, SelectItem } from '@/components/ui/select';
import { api, unwrap } from '@/lib/api/client';
import type { Schema } from '@/lib/api/types';

type Topic = Schema<'SupportTopic'>;

const topics: Record<Topic, string> = {
  buying: 'Buying and bidding',
  selling: 'Selling a car',
  payments: 'Payments and refunds',
  account: 'My account',
  dispute: 'A problem with a sale',
  privacy: 'Privacy and my data',
  other: 'Something else',
};

export interface ContactFormProps {
  /** Filled in for somebody who is signed in. */
  name?: string;
  email?: string;
}

/** Sends a question to the support team (POST /v1/support/requests). */
export function ContactForm({
  name: initialName = '',
  email: initialEmail = '',
}: ContactFormProps) {
  const [topic, setTopic] = useState<Topic | ''>('');
  const [problem, setProblem] = useState<SubmissionProblem | null>(null);
  const [busy, setBusy] = useState(false);
  const [receipt, setReceipt] = useState<Schema<'SubmissionReceipt'> | null>(null);

  async function send(data: FormData) {
    const body = {
      name: String(data.get('name') ?? '').trim(),
      email: String(data.get('email') ?? '').trim(),
      message: String(data.get('message') ?? '').trim(),
    };
    const fields: Record<string, string> = {};
    if (!body.name) fields.name = 'Enter your name.';
    if (!body.email.includes('@')) fields.email = 'Enter an email address we can reply to.';
    if (!topic) fields.topic = 'Choose a topic.';
    if (body.message.length < 10) fields.message = 'Tell us a little more, at least 10 characters.';
    if (!topic || Object.keys(fields).length > 0) {
      setProblem({ message: 'Check the form and send it again.', fields });
      return;
    }
    setBusy(true);
    setProblem(null);
    try {
      setReceipt(await unwrap(api.POST('/v1/support/requests', { body: { ...body, topic } })));
    } catch (error) {
      setProblem(submissionProblem(error, 'Your message was not sent. Try again in a moment.'));
    } finally {
      setBusy(false);
    }
  }

  if (receipt) {
    return (
      <Notice tone="success" title="Message received" live="polite">
        {receipt.case_number !== null && `Your case number is ${receipt.case_number}. `}
        The support team will reply by email.
      </Notice>
    );
  }

  return (
    <Form onSubmit={send} className="flex max-w-xl flex-col gap-5">
      {problem && (
        <Notice tone="error" live="assertive">
          {problem.message}
        </Notice>
      )}
      <Field label="Name" error={problem?.fields.name}>
        <Input name="name" autoComplete="name" defaultValue={initialName} maxLength={120} />
      </Field>
      <Field label="Email address" error={problem?.fields.email}>
        <Input
          name="email"
          type="email"
          autoComplete="email"
          defaultValue={initialEmail}
          maxLength={254}
        />
      </Field>
      <Field label="Topic" error={problem?.fields.topic}>
        <Select
          value={topic}
          onValueChange={(value) => setTopic(value as Topic)}
          placeholder="Choose a topic"
        >
          {(Object.keys(topics) as Topic[]).map((code) => (
            <SelectItem key={code} value={code}>
              {topics[code]}
            </SelectItem>
          ))}
        </Select>
      </Field>
      <Field
        label="Message"
        hint="Include the lot number if it is about a car. Leave out passwords, bank details and identity numbers."
        error={problem?.fields.message}
      >
        <Textarea name="message" rows={6} maxLength={4000} />
      </Field>
      <div>
        <Button type="submit" loading={busy} loadingLabel="Sending your message">
          Send message
        </Button>
      </div>
    </Form>
  );
}
