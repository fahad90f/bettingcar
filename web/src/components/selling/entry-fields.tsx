'use client';

import type { ReactNode } from 'react';
import { Field } from '@/components/ui/field';
import { Input, Textarea } from '@/components/ui/input';
import { useEntryProblem } from './entry-list';

interface EntryFieldProps {
  /** The field's path in the draft, from `EntryContext.path`. */
  path: string;
  label: string;
  hint?: ReactNode;
  optional?: boolean;
  value: string | null | undefined;
  className?: string;
}

export function EntryText({
  path,
  value,
  maxLength,
  rows,
  placeholder,
  onChange,
  ...field
}: EntryFieldProps & {
  maxLength: number;
  /** Given for a text of several lines. */
  rows?: number;
  placeholder?: string;
  onChange: (value: string) => void;
}) {
  const { error, ...focus } = useEntryProblem(path);
  const common = { value: value ?? '', maxLength, placeholder, ...focus };
  return (
    <Field error={error} {...field}>
      {rows ? (
        <Textarea rows={rows} onChange={(event) => onChange(event.target.value)} {...common} />
      ) : (
        <Input autoComplete="off" onChange={(event) => onChange(event.target.value)} {...common} />
      )}
    </Field>
  );
}

/** A day on the calendar, or nothing when it is not known. */
export function EntryDate({
  path,
  value,
  onChange,
  ...field
}: EntryFieldProps & { onChange: (value: string | null) => void }) {
  const { error, ...focus } = useEntryProblem(path);
  return (
    <Field error={error} {...field}>
      <Input
        type="date"
        value={value ?? ''}
        onChange={(event) => onChange(event.target.value || null)}
        {...focus}
      />
    </Field>
  );
}
